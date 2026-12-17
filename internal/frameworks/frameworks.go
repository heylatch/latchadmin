// Package frameworks installs and updates the ready-made gameplay frameworks LatchAdmin knows: sets of resources
// that are released together under one version and replace each other as a unit.
//
//   - HMP Foundations (github.com/arcane-mp/foundations): the open-source gameplay framework for Arcane MP, thirty
//     hmp-* resources plus example config files for data/.
//   - Spell-Box (github.com/Trident40/spell-box, by Trident): a roleplay framework for Arcane MP built around school
//     life, fifteen sb-* resources that write their own config/ folders on first start.
//
// Releases come from GitHub through the panel's allow-list. An update replaces every resource folder the release
// has; the old folders are kept under backups/ (the newest three per framework), and whatever the server or its
// owner added to a resource folder (config/, data/, database files, pictures) is copied back into the new one.
// <prefix>* folders the release doesn't have are left alone and named.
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
	"github.com/heylatch/latchadmin/internal/fsx"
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

// versionRe is x.y.z with an optional suffix ("0.3.0-beta.1"). A release tagged with a suffix but published as the
// latest release is installed like any other; its asset and version file carry the full version.
var versionRe = regexp.MustCompile(`^\d{1,4}\.\d{1,4}\.\d{1,4}(-[0-9A-Za-z][0-9A-Za-z.]{0,39})?$`)

// Compare compares two framework versions: x.y.z by number, and a version with a suffix ("0.3.0-beta.1") before the
// same version without one. Two suffixes compare part by part (numbers as numbers), like semver.
func Compare(a, b string) int {
	ac, as, _ := strings.Cut(a, "-")
	bc, bs, _ := strings.Cut(b, "-")
	ap, bp := strings.Split(ac, "."), strings.Split(bc, ".")
	for i := 0; i < max(len(ap), len(bp)); i++ {
		if c := compareNum(part(ap, i), part(bp, i)); c != 0 {
			return c
		}
	}
	switch {
	case as == bs:
		return 0
	case as == "":
		return 1
	case bs == "":
		return -1
	}
	ai, bi := strings.Split(as, "."), strings.Split(bs, ".")
	for i := 0; i < max(len(ai), len(bi)); i++ {
		x, y := part(ai, i), part(bi, i)
		if x == y {
			continue
		}
		if x == "" {
			return -1
		}
		if y == "" {
			return 1
		}
		xn, yn := isNum(x), isNum(y)
		switch {
		case xn && yn:
			return compareNum(x, y)
		case xn:
			return -1
		case yn:
			return 1
		}
		return strings.Compare(x, y)
	}
	return 0
}

func part(p []string, i int) string {
	if i < len(p) {
		return p[i]
	}
	return ""
}

func isNum(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// compareNum compares two strings of digits ("" counts as 0) by value.
func compareNum(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		if len(a) < len(b) {
			return -1
		}
		return 1
	}
	return strings.Compare(a, b)
}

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

// Present reports whether the framework is in the server: its core resource folder (hmp-core, sb-core) is there,
// whatever its version. A single resource with the prefix (a lone hmp-discord) doesn't count; Conflicts names it.
func (f *Framework) Present(serverDir string) bool {
	dir := filepath.Join(serverDir, "resources")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.EqualFold(e.Name(), f.Core) {
			// Stat follows a link: a core linked into a checkout counts.
			if info, err := os.Stat(filepath.Join(dir, e.Name())); err == nil && info.IsDir() {
				return true
			}
		}
	}
	return false
}

// hasPrefix reports whether a folder name starts with the framework's prefix, in any case ("SB-Core" too).
func (f *Framework) hasPrefix(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), f.Prefix)
}

// Linked lists the resource folders that are links (symlinks or junctions) to another folder, and where the first
// one points. That's a development setup where resources/ points into a checkout; LatchAdmin doesn't replace those,
// the checkout is updated with git.
func (f *Framework) Linked(serverDir string) (names []string, target string) {
	dir := filepath.Join(serverDir, "resources")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !f.hasPrefix(e.Name()) {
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

// LinkedResources reports a server whose resources/ folder itself is a link (symlink or junction) into another
// folder: a development setup. It returns the error an install gives, or nil.
func (f *Framework) LinkedResources(serverDir string) error {
	p := filepath.Join(serverDir, "resources")
	info, err := os.Lstat(p)
	if err != nil || !archive.IsLink(info) {
		return nil
	}
	where := "another folder"
	if t, err := os.Readlink(p); err == nil && t != "" {
		where = t
	}
	return fmt.Errorf("resources/ in this server is a link to %s (probably a %s checkout). Update that checkout with git; LatchAdmin doesn't replace linked folders", where, f.Name)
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
	// NotInRelease are folders with the framework's prefix that the new release doesn't have. They're left where
	// they are: one may be the owner's own add-on, another a resource an older release had.
	NotInRelease []string `json:"notInRelease"`
	// RolledBack: the install failed after folders had moved, and the old version was put back.
	RolledBack bool `json:"rolledBack,omitempty"`
	// Recovered: an earlier install that was cut off (the panel stopped) was finished or undone first.
	Recovered []string `json:"recovered,omitempty"`
}

// ErrNotRestored marks an install that failed and couldn't put the old version fully back: the server's resources
// are not as they were, so it must not be started until the owner has looked.
var ErrNotRestored = errors.New("the old version couldn't be put back")

// Install downloads rel and puts its resources into serverDir. The server must be stopped.
func (f *Framework) Install(ctx context.Context, serverDir string, rel Release, progress func(stage string)) (Result, error) {
	fail := func(err error) (Result, error) {
		return Result{Version: rel.Version, Previous: f.Installed(serverDir), Configs: []string{}, Kept: []string{}, NotInRelease: []string{}}, err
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
	res := Result{Version: version, Previous: f.Installed(serverDir), Configs: []string{}, Kept: []string{}, NotInRelease: []string{}}
	root := f.root(version)
	if err := f.check(zr, root, version); err != nil {
		return res, err
	}

	// Checked before anything moves, so a linked folder halfway through can't leave a mixed install.
	if err := f.LinkedResources(serverDir); err != nil {
		return res, err
	}
	if names, target := f.Linked(serverDir); len(names) > 0 {
		return res, f.LinkedError(names, target)
	}
	recovered, err := f.finishPending(serverDir)
	res.Recovered = recovered
	if err != nil {
		return res, err
	}
	res.Previous = f.Installed(serverDir) // may have changed back
	resDir := filepath.Join(serverDir, "resources")
	existing, err := f.folders(resDir)
	if err != nil {
		return res, err
	}

	progress("install")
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
	var names []string
	inRelease := map[string]bool{}
	for _, e := range news {
		if e.IsDir() && f.hasPrefix(e.Name()) {
			names = append(names, e.Name())
			inRelease[strings.ToLower(e.Name())] = true
		}
	}
	// Folders the release doesn't have stay where they are, and are named in the result.
	for lower, name := range existing {
		if !inRelease[lower] {
			res.NotInRelease = append(res.NotInRelease, name)
		}
	}
	sort.Strings(res.NotInRelease)

	// The old folder of each new one, by its real name on disk ("SB-Core" is replaced by "sb-core").
	var pairs []swapPair
	for _, n := range names {
		old, ok := existing[strings.ToLower(n)]
		if !ok {
			continue // new resource in this release
		}
		info, err := os.Lstat(filepath.Join(resDir, old))
		if err != nil {
			continue
		}
		if archive.IsLink(info) {
			return res, fmt.Errorf("resources/%s is a link; LatchAdmin won't replace it", old)
		}
		pairs = append(pairs, swapPair{Old: old, New: n})
	}

	// The swap is all or nothing: every old folder moves to backups/ first, then every new one moves in, then the
	// owner's files are copied over. If any step fails, the new folders go back out and the old ones back in, so a
	// locked file can't leave a server with half the resources updated. A journal in the backup folder lets the
	// next panel start finish or undo a swap the panel didn't live through (RecoverSwaps).
	stamp := time.Now().Format("20060102-150405")
	backup := filepath.Join(serverDir, "backups", f.ID+"-"+orNone(res.Previous)+"-"+stamp)
	j := swapJournal{Framework: f.ID, Version: version, Previous: res.Previous, Moved: pairs, New: names}
	if err := writeJournal(backup, j); err != nil {
		return res, err
	}
	var moved []swapPair // old folders now in backup
	var placed []string  // new folders now in resources/
	var configs []string // example configs copied into data/
	undo := func(cause error) (Result, error) {
		for _, c := range configs {
			_ = os.Remove(filepath.Join(serverDir, "data", c))
		}
		res.Configs, res.Kept = []string{}, []string{}
		if err := rollback(resDir, staging, backup, moved, placed); err != nil {
			res.Backup = filepath.Base(backup)
			return res, fmt.Errorf("%s. %w: %s. The old folders are in backups/%s; LatchAdmin tries again to put them back when it next starts", strings.TrimRight(cause.Error(), "."), ErrNotRestored, strings.TrimRight(err.Error(), "."), res.Backup)
		}
		res.RolledBack = len(moved) > 0 || len(placed) > 0
		return res, fmt.Errorf("%s; nothing was changed", strings.TrimRight(cause.Error(), "."))
	}
	for _, p := range pairs {
		if err := fsx.Rename(filepath.Join(resDir, p.Old), filepath.Join(backup, p.Old)); err != nil {
			return undo(fsx.InUse("resources/"+p.Old, err))
		}
		moved = append(moved, p)
	}
	for _, n := range names {
		if err := fsx.Rename(filepath.Join(staging, n), filepath.Join(resDir, n)); err != nil {
			return undo(fsx.InUse("resources/"+n, err))
		}
		placed = append(placed, n)
	}
	for _, p := range moved {
		kept, err := keepRuntimeFiles(filepath.Join(backup, p.Old), filepath.Join(resDir, p.New))
		for _, k := range kept {
			res.Kept = append(res.Kept, p.New+"/"+k)
		}
		if err != nil {
			return undo(fmt.Errorf("couldn't copy resources/%s's own files into the new version: %w", p.Old, err))
		}
	}
	if f.examples {
		c, err := copyExampleConfigs(zr, root, filepath.Join(serverDir, "data"))
		configs = c
		if err != nil {
			return undo(fmt.Errorf("couldn't copy the example configs into data/: %w", err))
		}
		res.Configs = c
	}

	// Done: the journal goes, an empty backup (a first install) too, and only the newest backups are kept.
	_ = os.Remove(filepath.Join(backup, journalName))
	if len(moved) > 0 {
		res.Backup = filepath.Base(backup)
	} else {
		_ = os.Remove(backup)
	}
	res.Resources = len(placed)
	f.pruneBackups(serverDir, keepBackups)
	return res, nil
}

// folders maps the lower-case name of every folder in resDir with the framework's prefix to its name on disk. Two
// folders that differ only in case (possible on Linux) are refused: it isn't clear which one the server loads.
func (f *Framework) folders(resDir string) (map[string]string, error) {
	out := map[string]string{}
	entries, err := os.ReadDir(resDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !f.hasPrefix(e.Name()) {
			continue
		}
		info, err := os.Lstat(filepath.Join(resDir, e.Name()))
		if err != nil || !(info.IsDir() || archive.IsLink(info)) {
			continue
		}
		lower := strings.ToLower(e.Name())
		if other, dup := out[lower]; dup {
			return nil, fmt.Errorf("resources/ has both %s and %s, which differ only in upper and lower case. Remove or rename one of them first", other, e.Name())
		}
		out[lower] = e.Name()
	}
	return out, nil
}

// rollback undoes a swap: each new folder goes back into staging, then each old folder back into resources/. It
// says what couldn't be put back (nil when everything is as it was).
func rollback(resDir, staging, backup string, moved []swapPair, placed []string) error {
	var problems []string
	out := map[string]bool{} // new folders still in resources/
	for i := len(placed) - 1; i >= 0; i-- {
		n := placed[i]
		if err := fsx.Rename(filepath.Join(resDir, n), filepath.Join(staging, n)); err != nil {
			problems = append(problems, fsx.InUse("resources/"+n+" (new version)", err).Error())
			out[strings.ToLower(n)] = true
		}
	}
	for i := len(moved) - 1; i >= 0; i-- {
		p := moved[i]
		if out[strings.ToLower(p.New)] {
			problems = append(problems, "resources/"+p.Old+" (old version) is still in the backup")
			continue
		}
		if err := fsx.Rename(filepath.Join(backup, p.Old), filepath.Join(resDir, p.Old)); err != nil {
			problems = append(problems, fsx.InUse("resources/"+p.Old+" (old version)", err).Error())
		}
	}
	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	_ = os.Remove(filepath.Join(backup, journalName))
	_ = os.Remove(backup) // only if empty
	return nil
}

// keepRuntimeFiles copies every file of the old resource folder that the new release doesn't have into the new
// folder, at any depth: config/ folders, data/, database files, pictures the owner put into images/, anything the
// server or the owner created, except the old build's dist/ code. A folder the release doesn't have is copied whole and listed as one entry. It copies
// rather than moves, so the backup stays complete. Links inside the old folder are not followed or copied, and a
// file never replaces a folder of the release (or the other way round).
func keepRuntimeFiles(oldDir, newDir string) ([]string, error) {
	var kept []string
	err := filepath.WalkDir(oldDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == oldDir {
			return nil
		}
		if d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return nil
		}
		rel, err := filepath.Rel(oldDir, p)
		if err != nil {
			return err
		}
		// dist/ is the release's built code: files an older build had there are leftovers, not the owner's.
		if d.IsDir() && strings.EqualFold(rel, "dist") {
			return fs.SkipDir
		}
		dst := filepath.Join(newDir, rel)
		info, err := os.Lstat(dst)
		switch {
		case err == nil && d.IsDir() && info.IsDir():
			return nil // in the release too: look inside
		case err == nil:
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil // the release ships this one
		case !errors.Is(err, fs.ErrNotExist):
			return err
		case d.IsDir():
			if err := copyTree(p, dst); err != nil {
				return err
			}
			kept = append(kept, filepath.ToSlash(rel))
			return fs.SkipDir
		case d.Type().IsRegular():
			if err := copyFile(p, dst); err != nil {
				return err
			}
			kept = append(kept, filepath.ToSlash(rel))
		}
		return nil
	})
	return kept, err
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
