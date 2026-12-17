package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/heylatch/latchadmin/internal/dbsetup"
	"github.com/heylatch/latchadmin/internal/frameworks"
	"github.com/heylatch/latchadmin/internal/games"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
	"github.com/heylatch/latchadmin/internal/supervisor"
)

// ---------- Database ----------

// DatabaseSetup is what the panel asks for: create a database with an administrator login, or use an existing one.
type DatabaseSetup struct {
	Mode     string       `json:"mode"` // "create" or "existing"
	Conn     dbsetup.Conn `json:"conn"`
	Database string       `json:"database"` // create: name of the new database
	User     string       `json:"user"`     // create: name of the new user
}

// PrepareDatabase creates or checks a database for a framework and returns the login the game server will use.
// serverName makes the default names of a new database and user ("spellbox_main_server"), so two servers on one
// MySQL never share them by accident.
func (a *App) PrepareDatabase(ctx context.Context, f *frameworks.Framework, in DatabaseSetup, serverName string) (dbsetup.Conn, error) {
	switch in.Mode {
	case "create":
		if err := in.Conn.Validate(false); err != nil {
			return dbsetup.Conn{}, err
		}
		return dbsetup.Create(ctx, in.Conn, orDefault(in.Database, dbsetup.DefaultName(f.DBName, serverName)), orDefault(in.User, dbsetup.DefaultName(f.DBUser, serverName)))
	case "existing":
		if err := in.Conn.Validate(true); err != nil {
			return dbsetup.Conn{}, err
		}
		return in.Conn, dbsetup.Test(ctx, in.Conn)
	}
	return dbsetup.Conn{}, errors.New("choose how to set up the database")
}

// Foundations reads its database from these variables (they override data/hmp-mysql.json).
const (
	envHost = "HMP_MYSQL_HOST"
	envPort = "HMP_MYSQL_PORT"
	envUser = "HMP_MYSQL_USER"
	envPass = "HMP_MYSQL_PASSWORD"
	envDB   = "HMP_MYSQL_DATABASE"
)

// databaseEnv sets the HMP_MYSQL_* variables on a server (the password as a secret).
func databaseEnv(env []store.EnvVar, c dbsetup.Conn) ([]store.EnvVar, error) {
	sealed, err := secret.Seal(c.Password)
	if err != nil {
		return nil, err
	}
	set := map[string]store.EnvVar{
		envHost: {Key: envHost, Value: c.Host},
		envPort: {Key: envPort, Value: strconv.Itoa(c.Port)},
		envUser: {Key: envUser, Value: c.User},
		envPass: {Key: envPass, Value: sealed, Secret: true},
		envDB:   {Key: envDB, Value: c.Database},
	}
	out := env[:0:0]
	for _, e := range env {
		if _, ok := set[e.Key]; !ok && e.Key != "HMP_MYSQL_URL" { // a URL would win over the parts
			out = append(out, e)
		}
	}
	for _, k := range []string{envHost, envPort, envUser, envPass, envDB} {
		out = append(out, set[k])
	}
	return out, nil
}

// SetDatabase stores a framework's database login on a server: as secret variables for Foundations, in sb-core's
// config file for Spell-Box (the only place it reads it from). It applies from the server's next start.
func (a *App) SetDatabase(id string, f *frameworks.Framework, c dbsetup.Conn, user string) error {
	sv, ok := a.Store.Server(id)
	if !ok {
		return store.ErrNotFound
	}
	if _, err := FrameworkFor(f.ID, sv.Game); err != nil {
		return err
	}
	// An install or update may be replacing sb-core right now.
	if a.Jobs.Active(id) != nil {
		return errBusy
	}
	var err error
	if f.DBFile != "" {
		err = f.WriteDatabase(sv.Dir, c)
	} else {
		err = a.Store.UpdateServer(id, func(sv *store.Server) error {
			env, err := databaseEnv(sv.Env, c)
			sv.Env = env
			return err
		})
	}
	if err == nil {
		a.Store.Audit(user, "server.database", sv.Name, map[string]string{"framework": f.ID, "host": c.Host, "database": c.Database, "user": c.User})
	}
	return err
}

// DatabaseInfo is the database a server uses, without the password.
type DatabaseInfo struct {
	Host     string `json:"host"`
	Port     string `json:"port"`
	User     string `json:"user"`
	Database string `json:"database"`
}

func databaseInfo(sv store.Server, f *frameworks.Framework) *DatabaseInfo {
	if f.DBFile != "" {
		c, ok := f.Database(sv.Dir)
		if !ok {
			return nil
		}
		d := DatabaseInfo{Host: c.Host, User: c.User, Database: c.Database}
		if c.Port != 0 {
			d.Port = strconv.Itoa(c.Port)
		}
		return &d
	}
	var d DatabaseInfo
	for _, e := range sv.Env {
		switch e.Key {
		case envHost:
			d.Host = e.Value
		case envPort:
			d.Port = e.Value
		case envUser:
			d.User = e.Value
		case envDB:
			d.Database = e.Value
		}
	}
	if d.Host == "" || d.Database == "" {
		return nil
	}
	return &d
}

// ---------- Frameworks ----------

type latestEntry struct {
	mu  sync.Mutex
	rel frameworks.Release
	err error
	at  time.Time
}

var latestCache sync.Map // framework id → *latestEntry

// latestFramework asks GitHub at most every 30 minutes per framework (its API allows 60 calls an hour without a
// key), and again after 2 minutes when the last check failed. The check doesn't end with the caller's request (a
// closed browser tab must not be remembered as "GitHub can't be reached"); it has its own time limit.
func latestFramework(ctx context.Context, f *frameworks.Framework) (frameworks.Release, error) {
	v, _ := latestCache.LoadOrStore(f.ID, &latestEntry{})
	e := v.(*latestEntry)
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.at.IsZero() && time.Since(e.at) < 30*time.Minute && (e.err == nil || time.Since(e.at) < 2*time.Minute) {
		return e.rel, e.err
	}
	rel, err := f.Latest(context.WithoutCancel(ctx))
	if err != nil && ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) {
		return rel, err // the caller's own deadline: not GitHub's answer
	}
	e.rel, e.err, e.at = rel, err, time.Now()
	return e.rel, e.err
}

// FrameworkStatus is what the server's Resources tab shows for one framework.
type FrameworkStatus struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Author       string        `json:"author"`
	AuthorURL    string        `json:"authorUrl"`
	Repo         string        `json:"repo"`
	DocsURL      string        `json:"docsUrl"`
	Prefix       string        `json:"prefix"`
	Beta         bool          `json:"beta"`
	DatabaseFile string        `json:"databaseFile"` // where the login is kept ("" = the server's secret variables)
	Installed    string        `json:"installed"`
	Latest       string        `json:"latest"`
	Outdated     bool          `json:"outdated"` // installed and older than latest ("0.3.0-beta.1" is older than "0.3.0")
	URL          string        `json:"url"`
	Error        string        `json:"error,omitempty"`
	Conflicts    []string      `json:"conflicts"`
	Others       []string      `json:"others"`   // ids of other frameworks with folders in this server
	Linked       []string      `json:"linked"`   // resource folders that are links into a checkout (not updated here)
	LinkedTo     string        `json:"linkedTo"` // where the first one points
	Database     *DatabaseInfo `json:"database"`
}

// Frameworks lists the frameworks for a server's game with what is installed (an empty list for other games).
func (a *App) Frameworks(ctx context.Context, id string) ([]FrameworkStatus, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return nil, store.ErrNotFound
	}
	fws := frameworks.ForGame(sv.Game)
	out := make([]FrameworkStatus, len(fws))
	var wg sync.WaitGroup
	for i, f := range fws {
		st := FrameworkStatus{
			ID: f.ID, Name: f.Name, Author: f.Author, AuthorURL: f.AuthorURL, Repo: f.Repo, DocsURL: f.DocsURL, Prefix: f.Prefix, Beta: f.Beta,
			DatabaseFile: f.DBFile, Installed: f.Installed(sv.Dir), Conflicts: f.Conflicts(sv.Dir), Others: []string{}, Database: databaseInfo(sv, f),
		}
		if st.Conflicts == nil {
			st.Conflicts = []string{}
		}
		st.DatabaseFile = strings.ReplaceAll(st.DatabaseFile, "\\", "/")
		st.Linked, st.LinkedTo = f.Linked(sv.Dir)
		if st.Linked == nil {
			st.Linked = []string{}
		}
		for _, o := range fws {
			if o != f && o.Present(sv.Dir) {
				st.Others = append(st.Others, o.ID)
			}
		}
		out[i] = st
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rel, err := latestFramework(ctx, f); err != nil {
				out[i].Error = err.Error()
			} else {
				out[i].Latest, out[i].URL = rel.Version, rel.URL
				out[i].Outdated = out[i].Installed != "" && frameworks.Compare(rel.Version, out[i].Installed) > 0
			}
		}()
	}
	wg.Wait()
	return out, nil
}

// FrameworkFor checks that a framework exists and runs on a game.
func FrameworkFor(fwID, game string) (*frameworks.Framework, error) {
	f, ok := frameworks.ByID(fwID)
	if !ok {
		return nil, errors.New("unknown framework")
	}
	if game != f.Game {
		return nil, fmt.Errorf("%s is for %s servers", f.Name, gameLabel(f.Game))
	}
	return f, nil
}

func gameLabel(id string) string {
	if g, ok := games.ByID(id); ok {
		return g.Label
	}
	return id
}

// InstallFramework installs or updates a framework on a server. A running server is stopped first and started
// again afterwards (all of its resources change together).
func (a *App) InstallFramework(id, fwID, user string) (*Job, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return nil, store.ErrNotFound
	}
	f, err := FrameworkFor(fwID, sv.Game)
	if err != nil {
		return nil, err
	}
	// Refused before the server is stopped, not after.
	if err := f.LinkedResources(sv.Dir); err != nil {
		return nil, err
	}
	if names, target := f.Linked(sv.Dir); len(names) > 0 {
		return nil, f.LinkedError(names, target)
	}
	// One framework per server: they're each a whole roleplay gamemode and clash with each other.
	if err := rivalInstalled(f, sv.Dir); err != nil {
		return nil, err
	}
	return a.Jobs.Start("framework."+f.ID, id, func(ctx context.Context, j *Job) (any, error) {
		j.Set("check", 0, 0)
		rel, err := latestFramework(ctx, f)
		if err != nil {
			return nil, err
		}
		p := a.Proc(id)
		gen := p.StopGen()
		wasUp := p.Status().State == supervisor.Running || p.Status().State == supervisor.Starting
		if wasUp {
			j.Set("stop", 0, 0)
			_ = p.Halt()
		}
		if err := p.SetUpdating(true); err != nil {
			return nil, err
		}
		// Also if the install panics: a server left "updating" can't be started from the panel.
		defer func() { _ = p.SetUpdating(false) }()
		res, err := f.Install(ctx, sv.Dir, rel, func(stage string) { j.Set(stage, 0, 0) })
		_ = p.SetUpdating(false)
		for _, line := range res.Recovered {
			p.Panelf("%s", line)
		}
		if err != nil {
			p.Panelf("%s %s failed: %v", f.Name, rel.Version, err)
		} else {
			p.Panelf("%s", installNote(f, res))
			a.Store.Audit(user, "framework.install", sv.Name, map[string]string{"framework": f.ID, "from": res.Previous, "to": res.Version})
		}
		if len(res.NotInRelease) > 0 {
			p.Panelf("%s", notInReleaseNote(f, res))
		}
		// A failed install puts the old version back, and the server can start on it. If that didn't work out,
		// its resources are a mix: it stays stopped until the owner has looked.
		if wasUp && errors.Is(err, frameworks.ErrNotRestored) {
			p.Panelf("Not starting the server again: its %s resources are not as they were (see above)", f.Name)
		} else if wasUp {
			if serr := a.startAgain(id, p, gen); serr != nil && err == nil {
				err = serr
			}
		}
		return res, err
	})
}

// installNote is the console line after an install.
func installNote(f *frameworks.Framework, res frameworks.Result) string {
	s := fmt.Sprintf("%s %s installed (%d resources).", f.Name, res.Version, res.Resources)
	if len(res.Configs) > 0 {
		s += " New example configs: " + strings.Join(res.Configs, ", ") + "."
	}
	if len(res.Kept) > 0 {
		s += " Kept from the old version: " + strings.Join(res.Kept, ", ") + "."
	}
	if res.Backup != "" {
		s += " The old resources are in backups/" + res.Backup + "."
	}
	return s
}

// notInReleaseNote names the folders with the framework's prefix that the release doesn't have (left in place).
func notInReleaseNote(f *frameworks.Framework, res frameworks.Result) string {
	return fmt.Sprintf("Not part of %s %s: %s. Remove them if they were part of an older release; LatchAdmin left them where they are.", f.Name, res.Version, strings.Join(res.NotInRelease, ", "))
}

func orDefault(v, def string) string {
	if v = strings.TrimSpace(v); v == "" {
		return def
	}
	return v
}

// rivalInstalled refuses f when another framework for the same game is installed in serverDir (its core folder is
// there). Updating a framework that is already there is always allowed.
func rivalInstalled(f *frameworks.Framework, serverDir string) error {
	if f.Present(serverDir) {
		return nil
	}
	for _, o := range frameworks.ForGame(f.Game) {
		if o != f && o.Present(serverDir) {
			return fmt.Errorf("this server runs %s, and only one framework can be installed on a server. To switch, remove its %s* resources first", o.Name, o.Prefix)
		}
	}
	return nil
}
