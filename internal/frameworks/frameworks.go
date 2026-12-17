// Package frameworks installs and updates the ready-made gameplay frameworks LatchAdmin knows: sets of resources
// that are released together under one version and replace each other as a unit.
//
//   - HMP Foundations (github.com/arcane-mp/foundations): the open-source gameplay framework for Arcane MP, thirty
//     hmp-* resources plus example config files for data/.
//   - Spell-Box (github.com/Trident40/spell-box, by Trident): a roleplay framework for Arcane MP built around school
//     life, fifteen sb-* resources that write their own config/ folders on first start.
//
// Releases come from GitHub through the panel's allow-list. An update replaces every <prefix>* resource folder; the
// old folders are kept under backups/, and whatever the server or its owner added to a resource folder (config/,
// data/, database files) is copied back into the new one.
package frameworks

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/archive"
	"github.com/heylatch/latchadmin/internal/netx"
)

// Framework describes one framework and where its releases come from.
type Framework struct {
	ID        string // "foundations", "spellbox"
	Name      string // shown in the panel
	Author    string // "" when it's a community project without one name
	AuthorURL string
	Repo      string // GitHub owner/name
	Game      string // the game it runs on
	Prefix    string // every resource folder starts with this
	Core      string // the resource whose package.json holds the installed version
	DocsURL   string
	Beta      bool

	// Database: default names when LatchAdmin creates one, and the file the login goes into ("" = the server's
	// environment variables).
	DBName, DBUser string
	DBFile         string

	asset    func(version string) string // release asset file name
	root     func(version string) string // folder at the top of the zip, with a trailing slash
	check    func(zr *zip.Reader, root, version string) error
	overlap  []string // single resources that must not run next to it
	clashes  []string // folder prefixes that must not run next to it (other frameworks, rp-*)
	examples bool     // copy examples/config/data/*.json into data/
}

// Foundations is HMP Foundations.
var Foundations = &Framework{
	ID:      "foundations",
	Name:    "HMP Foundations",
	Repo:    "arcane-mp/foundations",
	Game:    "arcane-mp",
	Prefix:  "hmp-",
	Core:    "hmp-core",
	DocsURL: "https://github.com/arcane-mp/foundations",
	DBName:  "arcanemp",
	DBUser:  "arcanemp",
	asset:   func(v string) string { return "hmp-foundations-v" + v + ".zip" },
	root:    func(string) string { return "hmp-foundations/" },
	check:   checkFoundations,
	// From its INSTALL.md.
	overlap: []string{"hmp-discord", "charselect", "interactables", "breakables", "roles", "house", "housepoints",
		"audio", "blips", "doors", "emotes", "spells", "progression", "spellupgrades", "duels", "pvp", "blips-dev"},
	clashes:  []string{"rp-", "sb-"},
	examples: true,
}

// SpellBox is Spell-Box by Trident.
var SpellBox = &Framework{
	ID:        "spellbox",
	Name:      "Spell-Box",
	Author:    "Trident",
	AuthorURL: "https://github.com/Trident40",
	Repo:      "Trident40/spell-box",
	Game:      "arcane-mp",
	Prefix:    "sb-",
	Core:      "sb-core",
	DocsURL:   "https://trident40.github.io/spell-box-docs",
	Beta:      true,
	DBName:    "spellbox",
	DBUser:    "spellbox",
	DBFile:    filepath.Join("resources", "sb-core", "config", "core.json"),
	asset:     func(v string) string { return "spell-box-" + v + ".zip" },
	root:      func(v string) string { return "spell-box-" + v + "/" },
	check:     checkSpellBox,
	clashes:   []string{"hmp-"},
}

var all = []*Framework{Foundations, SpellBox}

// All lists every framework.
func All() []*Framework { return all }

// ByID finds a framework.
func ByID(id string) (*Framework, bool) {
	for _, f := range all {
		if f.ID == id {
			return f, true
		}
	}
	return nil, false
}

// ForGame lists the frameworks for a game, in the order the panel shows them.
func ForGame(game string) []*Framework {
	var out []*Framework
	for _, f := range all {
		if f.Game == game {
			out = append(out, f)
		}
	}
	return out
}

var versionRe = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}$`)

// configName is the only shape of example config file that is copied into data/ (no separators, no "..").
var configName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,80}\.json$`)

// Release is the latest published version.
type Release struct {
	Version  string `json:"version"`
	URL      string `json:"url"` // release page
	assetURL string // zip download
}

// Latest asks GitHub for the newest release.
func (f *Framework) Latest(ctx context.Context) (Release, error) {
	var gh struct {
		TagName string `json:"tag_name"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
		} `json:"assets"`
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := netx.JSON(ctx, http.MethodGet, "https://api.github.com/repos/"+f.Repo+"/releases/latest", http.Header{"Accept": {"application/vnd.github+json"}}, nil, &gh); err != nil {
		return Release{}, fmt.Errorf("couldn't check %s releases: %w", f.Name, err)
	}
	v := strings.TrimPrefix(gh.TagName, "v")
	if !versionRe.MatchString(v) {
		return Release{}, fmt.Errorf("unexpected %s release tag %q", f.Name, gh.TagName)
	}
	r := Release{Version: v, URL: "https://github.com/" + f.Repo + "/releases/tag/" + gh.TagName}
	for _, a := range gh.Assets {
		if a.Name == f.asset(v) {
			r.assetURL = a.URL
		}
	}
	if r.assetURL == "" {
		return Release{}, fmt.Errorf("%s %s has no %s", f.Name, v, f.asset(v))
	}
	return r, nil
}

// Installed returns the version in a server folder ("" when it isn't installed).
func (f *Framework) Installed(serverDir string) string {
	raw, err := os.ReadFile(filepath.Join(serverDir, "resources", f.Core, "package.json"))
	if err != nil {
		return ""
	}
	var p struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &p) != nil || !versionRe.MatchString(p.Version) {
		return ""
	}
	return p.Version
}

// Present reports whether any of the framework's resource folders is in the server, installed fully or not.
func (f *Framework) Present(serverDir string) bool {
	entries, _ := os.ReadDir(filepath.Join(serverDir, "resources"))
	for _, e := range entries {
		if strings.HasPrefix(strings.ToLower(e.Name()), f.Prefix) {
			return true
		}
	}
	return false
}

// Linked lists the resource folders that are links (symlinks or junctions) to another folder, and where the first
// one points. That's a development setup where resources/ points into a checkout; LatchAdmin doesn't replace those,
// the checkout is updated with git.
func (f *Framework) Linked(serverDir string) (names []string, target string) {
	dir := filepath.Join(serverDir, "resources")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), f.Prefix) {
			continue
		}
		p := filepath.Join(dir, e.Name())
		info, err := os.Lstat(p)
		if err != nil || !archive.IsLink(info) {
			continue
		}
		names = append(names, e.Name())
		if target == "" {
			if t, err := os.Readlink(p); err == nil {
				target = filepath.Dir(t)
			}
		}
	}
	return names, target
}

// LinkedError is what an update says when resources are links.
func (f *Framework) LinkedError(names []string, target string) error {
	where := "another folder"
	if target != "" {
		where = target
	}
	return fmt.Errorf("%d %s resources in this server are links to %s (a %s checkout). Update that checkout with git; LatchAdmin doesn't replace linked folders", len(names), f.Name, where, f.Name)
}

// Conflicts lists resource folders that clash with the framework: single resources that own the same systems, and
// the folders of other full frameworks.
func (f *Framework) Conflicts(serverDir string) []string {
	var out []string
	entries, _ := os.ReadDir(filepath.Join(serverDir, "resources"))
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() {
			continue
		}
		lower := strings.ToLower(name)
		clash := false
		for _, o := range f.overlap {
			clash = clash || lower == o
		}
		for _, p := range f.clashes {
			clash = clash || strings.HasPrefix(lower, p)
		}
		if clash {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Result says what an install changed.
type Result struct {
	Version   string   `json:"version"`
	Previous  string   `json:"previous,omitempty"`
	Resources int      `json:"resources"`
	Configs   []string `json:"configs"` // example config files copied into data/ (existing ones are left alone)
	Kept      []string `json:"kept"`    // files and folders of the old resources copied into the new ones
	Backup    string   `json:"backup,omitempty"`
}

// Install downloads rel and puts its resources into serverDir. The server must be stopped.
func (f *Framework) Install(ctx context.Context, serverDir string, rel Release, progress func(stage string)) (Result, error) {
	fail := func(err error) (Result, error) {
		return Result{Version: rel.Version, Previous: f.Installed(serverDir), Configs: []string{}, Kept: []string{}}, err
	}
	progress("download")
	resp, err := netx.Get(ctx, rel.assetURL, nil)
	if err != nil {
		return fail(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fail(fmt.Errorf("%s download: HTTP %d", f.Name, resp.StatusCode))
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 128<<20))
	if err != nil {
		return fail(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fail(fmt.Errorf("%s package: %w", f.Name, err))
	}
	return f.install(zr, serverDir, rel.Version, progress)
}

// install puts a downloaded release into serverDir.
func (f *Framework) install(zr *zip.Reader, serverDir, version string, progress func(stage string)) (Result, error) {
	res := Result{Version: version, Previous: f.Installed(serverDir), Configs: []string{}, Kept: []string{}}
	root := f.root(version)
	if err := f.check(zr, root, version); err != nil {
		return res, err
	}

	// Checked before anything moves, so a linked folder halfway through can't leave a mixed install.
	if names, target := f.Linked(serverDir); len(names) > 0 {
		return res, f.LinkedError(names, target)
	}

	progress("install")
	resDir := filepath.Join(serverDir, "resources")
	staging := filepath.Join(serverDir, "."+f.ID+"-staging")
	_ = os.RemoveAll(staging)
	if err := os.MkdirAll(staging, 0o755); err != nil {
		return res, err
	}
	defer os.RemoveAll(staging)
	// Only resources/: the SDK and examples in a Spell-Box release are for developers, not the server.
	if _, err := archive.Extract(zr, staging, archive.Options{Prefix: root + "resources/", MaxBytes: 1 << 30}); err != nil {
		return res, err
	}
	news, err := os.ReadDir(staging)
	if err != nil {
		return res, err
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return res, err
	}
	// The swap is all or nothing: every old folder moves to backups/ first, then every new one moves in. If any step
	// fails, what already moved goes back, so a locked file can't leave a server with half the resources updated.
	stamp := time.Now().Format("20060102-150405")
	backup := filepath.Join(serverDir, "backups", f.ID+"-"+orNone(res.Previous)+"-"+stamp)
	var names []string
	for _, e := range news {
		if e.IsDir() && strings.HasPrefix(e.Name(), f.Prefix) {
			names = append(names, e.Name())
		}
	}
	var moved []string // old folders now in backup
	putBack := func() {
		for _, n := range moved {
			_ = rename(filepath.Join(backup, n), filepath.Join(resDir, n))
		}
		_ = os.Remove(backup) // only if empty
	}
	for _, n := range names {
		target := filepath.Join(resDir, n)
		info, err := os.Lstat(target)
		if err != nil {
			continue // new resource in this release
		}
		if archive.IsLink(info) {
			putBack()
			return res, fmt.Errorf("resources/%s is a link; LatchAdmin won't replace it", n)
		}
		if err := os.MkdirAll(backup, 0o755); err != nil {
			putBack()
			return res, err
		}
		if err := rename(target, filepath.Join(backup, n)); err != nil {
			putBack()
			return res, inUse(n, err)
		}
		moved = append(moved, n)
	}
	var placed []string // new folders now in resources/
	for _, n := range names {
		if err := rename(filepath.Join(staging, n), filepath.Join(resDir, n)); err != nil {
			for _, p := range placed {
				_ = os.RemoveAll(filepath.Join(resDir, p))
			}
			putBack()
			return res, inUse(n, err)
		}
		placed = append(placed, n)
	}
	if len(moved) > 0 {
		res.Backup = filepath.Base(backup)
	}
	res.Resources = len(placed)
	for _, n := range moved {
		kept, err := keepRuntimeFiles(filepath.Join(backup, n), filepath.Join(resDir, n))
		for _, k := range kept {
			res.Kept = append(res.Kept, n+"/"+k)
		}
		if err != nil {
			return res, fmt.Errorf("couldn't copy resources/%s's own files into the new version (they're still in backups/%s): %w", n, res.Backup, err)
		}
	}

	if f.examples {
		configs, err := copyExampleConfigs(zr, root, filepath.Join(serverDir, "data"))
		res.Configs = configs
		if err != nil {
			return res, err
		}
	}
	return res, nil
}

// keepRuntimeFiles copies every top-level entry of the old resource folder that the new release doesn't have into
// the new folder: config/ folders, data/, database files, anything the server or the owner created. It copies rather
// than moves, so the backup stays complete. Links inside the old folder are not followed or copied.
func keepRuntimeFiles(oldDir, newDir string) ([]string, error) {
	entries, err := os.ReadDir(oldDir)
	if err != nil {
		return nil, err
	}
	var kept []string
	for _, e := range entries {
		dst := filepath.Join(newDir, e.Name())
		if _, err := os.Lstat(dst); err == nil {
			continue // the release ships this one
		}
		if e.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			continue
		}
		if err := copyTree(filepath.Join(oldDir, e.Name()), dst); err != nil {
			return kept, err
		}
		kept = append(kept, e.Name())
	}
	return kept, nil
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		out := filepath.Join(dst, rel)
		switch {
		case d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0:
			return nil
		case d.IsDir():
			return os.MkdirAll(out, 0o755)
		case d.Type().IsRegular():
			return copyFile(p, out)
		}
		return nil
	})
}

func copyFile(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	w, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, in)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}

// copyExampleConfigs fills gaps in data/ with Foundations' example configs: a server's own data/*.json is never
// replaced.
func copyExampleConfigs(zr *zip.Reader, root, dataDir string) ([]string, error) {
	configs := []string{}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return configs, err
	}
	for _, f := range zr.File {
		name, ok := strings.CutPrefix(f.Name, root+"examples/config/data/")
		if !ok || !configName.MatchString(name) || strings.Contains(name, "..") {
			continue
		}
		out := filepath.Join(dataDir, name)
		if filepath.Dir(out) != filepath.Clean(dataDir) {
			continue
		}
		if _, err := os.Lstat(out); err == nil {
			continue
		}
		if err := copyEntry(f, out); err != nil {
			return configs, err
		}
		configs = append(configs, name)
	}
	return configs, nil
}

// resourceNames lists the resource folders under root+"resources/" in a zip.
func resourceNames(zr *zip.Reader, root, prefix string) map[string]bool {
	out := map[string]bool{}
	for _, f := range zr.File {
		if rest, ok := strings.CutPrefix(f.Name, root+"resources/"); ok {
			if name, _, ok := strings.Cut(rest, "/"); ok && strings.HasPrefix(name, prefix) {
				out[name] = true
			}
		}
	}
	return out
}

func readEntry(zr *zip.Reader, name string) []byte {
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return nil
		}
		b, _ := io.ReadAll(io.LimitReader(rc, 1<<20))
		rc.Close()
		if b == nil {
			b = []byte{}
		}
		return b
	}
	return nil
}

// checkFoundations makes sure the zip is Foundations at the expected version before anything is written.
func checkFoundations(zr *zip.Reader, root, version string) error {
	meta := readEntry(zr, root+"foundations.json")
	if meta == nil || !resourceNames(zr, root, "hmp-")["hmp-core"] {
		return errors.New("this doesn't look like a Foundations release (no foundations.json or hmp-core)")
	}
	if !bytes.Contains(meta, []byte(`"`+version+`"`)) {
		return fmt.Errorf("the package isn't Foundations %s", version)
	}
	return nil
}

// checkSpellBox makes sure the zip is Spell-Box at the expected version before anything is written.
func checkSpellBox(zr *zip.Reader, root, version string) error {
	v := readEntry(zr, root+"VERSION")
	if v == nil || !resourceNames(zr, root, "sb-")["sb-core"] {
		return errors.New("this doesn't look like a Spell-Box release (no VERSION or sb-core)")
	}
	if strings.TrimPrefix(strings.TrimSpace(string(v)), "v") != version {
		return fmt.Errorf("the package isn't Spell-Box %s", version)
	}
	return nil
}

func copyEntry(f *zip.File, out string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	w, err := os.OpenFile(out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, io.LimitReader(rc, 8<<20))
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}

func orNone(v string) string {
	if v == "" {
		return "none"
	}
	return v
}

// rename moves a folder, trying again for a few seconds: on Windows a virus scanner or the search indexer can hold a
// file for a moment right after the server stops.
func rename(from, to string) error {
	var err error
	for i := 0; i < 6; i++ {
		if err = os.Rename(from, to); err == nil || !errors.Is(err, fs.ErrPermission) && !isSharingViolation(err) {
			return err
		}
		time.Sleep(time.Duration(250*(i+1)) * time.Millisecond)
	}
	return err
}

// inUse explains a folder that can't be moved because something has a file in it open. Nothing has changed by then.
func inUse(name string, err error) error {
	if errors.Is(err, fs.ErrPermission) || isSharingViolation(err) {
		return fmt.Errorf("resources/%s is in use: another program has a file in it open (a server started outside LatchAdmin, an editor, a terminal or a File Explorer window in that folder). Close it and try again; nothing was changed", name)
	}
	return fmt.Errorf("moving resources/%s: %w; nothing was changed", name, err)
}
