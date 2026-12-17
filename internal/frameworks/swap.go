package frameworks

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/heylatch/latchadmin/internal/fsx"
)

// keepBackups is how many backups of each framework's old folders are kept (they hold the config files, Spell-Box's
// database password included).
const keepBackups = 3

// journalName is the file in a backup folder that says a swap into resources/ is under way.
const journalName = ".swap.json"

type swapPair struct {
	Old string `json:"old"` // the old folder's name on disk, now in the backup
	New string `json:"new"` // the new folder that replaces it in resources/
}

// swapJournal lists what an install moves, written before the first folder moves and removed when it's done.
type swapJournal struct {
	Framework string     `json:"framework"`
	Version   string     `json:"version"`
	Previous  string     `json:"previous"`
	Moved     []swapPair `json:"moved"`
	New       []string   `json:"new"` // every folder of the new release
}

func writeJournal(backup string, j swapJournal) error {
	if err := os.MkdirAll(backup, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(j, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(backup, journalName), raw, 0o600)
}

// RecoverSwaps finishes or undoes framework installs the panel didn't live through (it was stopped or crashed while
// moving folders). Call it when the panel starts, before the server is started. For each backup with a journal:
//
//   - every new folder and every old one in the backup is there: the swap had finished, only copying the owner's
//     files may have been cut off. That is done again (it only fills gaps) and the journal goes.
//   - otherwise the new folders that made it into resources/ are moved out and the old ones back in.
//
// It returns one line per backup it touched, for the server's console.
func RecoverSwaps(serverDir string) []string {
	var out []string
	backups := filepath.Join(serverDir, "backups")
	entries, _ := os.ReadDir(backups)
	for _, e := range entries {
		dir := filepath.Join(backups, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, journalName))
		if err != nil {
			continue
		}
		var j swapJournal
		f, ok := (*Framework)(nil), false
		if json.Unmarshal(raw, &j) == nil {
			f, ok = ByID(j.Framework)
		}
		if !ok || !safeNames(j) {
			out = append(out, fmt.Sprintf("backups/%s has an unreadable install journal; check that folder against resources/ by hand", e.Name()))
			continue
		}
		out = append(out, f.recover(serverDir, dir, j))
	}
	// Leftover download folders of installs that were cut off.
	for _, f := range all {
		_ = os.RemoveAll(filepath.Join(serverDir, "."+f.ID+"-staging"))
	}
	return out
}

// finishPending runs the recovery for this framework's own unfinished swaps before a new install, so an install
// never starts on top of a half-done one. It returns what it did, and an error when one still can't be resolved.
func (f *Framework) finishPending(serverDir string) ([]string, error) {
	var lines []string
	backups := filepath.Join(serverDir, "backups")
	entries, _ := os.ReadDir(backups)
	for _, e := range entries {
		dir := filepath.Join(backups, e.Name())
		raw, err := os.ReadFile(filepath.Join(dir, journalName))
		if err != nil {
			continue
		}
		var j swapJournal
		if json.Unmarshal(raw, &j) != nil || j.Framework != f.ID {
			continue
		}
		if !safeNames(j) {
			return lines, fmt.Errorf("backups/%s has an unreadable install journal; check that folder against resources/ by hand, then delete its %s", e.Name(), journalName)
		}
		line := f.recover(serverDir, dir, j)
		lines = append(lines, line)
		if _, err := os.Stat(filepath.Join(dir, journalName)); err == nil {
			return lines, errors.New(line)
		}
	}
	return lines, nil
}

// safeNames makes sure a journal only names plain folders, so a changed file can't move anything else.
func safeNames(j swapJournal) bool {
	ok := func(n string) bool {
		return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, `/\:`) && filepath.Base(n) == n
	}
	for _, p := range j.Moved {
		if !ok(p.Old) || !ok(p.New) {
			return false
		}
	}
	for _, n := range j.New {
		if !ok(n) {
			return false
		}
	}
	return true
}

func (f *Framework) recover(serverDir, backup string, j swapJournal) string {
	resDir := filepath.Join(serverDir, "resources")
	name := filepath.Base(backup)
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	complete := true
	for _, n := range j.New {
		complete = complete && exists(filepath.Join(resDir, n))
	}
	for _, p := range j.Moved {
		complete = complete && exists(filepath.Join(backup, p.Old))
	}
	if complete {
		var problems []string
		for _, p := range j.Moved {
			if _, err := keepRuntimeFiles(filepath.Join(backup, p.Old), filepath.Join(resDir, p.New)); err != nil {
				problems = append(problems, fmt.Sprintf("%s: %v", p.New, err))
			}
		}
		if len(problems) == 0 {
			_ = os.Remove(filepath.Join(backup, journalName))
			if len(j.Moved) == 0 {
				_ = os.Remove(backup)
			}
			return fmt.Sprintf("%s %s: finished an install that was cut off when LatchAdmin stopped (the old resources' own files were copied over from backups/%s).", f.Name, j.Version, name)
		}
		// Copying failed: fall through and put the old version back.
	}

	// Undo: new folders out (into the backup, under .new/), old ones back in.
	var problems []string
	aside := filepath.Join(backup, ".new")
	out := map[string]bool{}
	movedNew := map[string]bool{}
	for _, p := range j.Moved {
		movedNew[strings.ToLower(p.New)] = true
	}
	for _, p := range j.Moved {
		if !exists(filepath.Join(backup, p.Old)) {
			continue // never moved: the old folder is still in resources/
		}
		if exists(filepath.Join(resDir, p.New)) {
			if err := moveAside(resDir, aside, p.New); err != nil {
				problems = append(problems, err.Error())
				out[strings.ToLower(p.New)] = true
			}
		}
	}
	for _, n := range j.New {
		// A resource new in this release had no old folder: if it's in resources/, the install put it there.
		if !movedNew[strings.ToLower(n)] && exists(filepath.Join(resDir, n)) {
			if err := moveAside(resDir, aside, n); err != nil {
				problems = append(problems, err.Error())
			}
		}
	}
	_ = os.MkdirAll(resDir, 0o755)
	for _, p := range j.Moved {
		src := filepath.Join(backup, p.Old)
		if !exists(src) {
			continue
		}
		if out[strings.ToLower(p.New)] {
			problems = append(problems, "resources/"+p.Old+" (old version) is still in the backup")
			continue
		}
		if err := fsx.Rename(src, filepath.Join(resDir, p.Old)); err != nil {
			problems = append(problems, fsx.InUse("resources/"+p.Old, err).Error())
		}
	}
	prev := orNone(j.Previous)
	if len(problems) > 0 {
		return fmt.Sprintf("%s: an install of %s was cut off when LatchAdmin stopped, and putting %s back failed: %s. The old folders are in backups/%s; LatchAdmin tries again at its next start", f.Name, j.Version, prev, strings.TrimRight(strings.Join(problems, "; "), "."), name)
	}
	_ = os.RemoveAll(aside)
	_ = os.Remove(filepath.Join(backup, journalName))
	_ = os.Remove(backup) // only if empty
	if j.Previous == "" {
		return fmt.Sprintf("%s: a first install of %s was cut off when LatchAdmin stopped; what it had put into resources/ was taken out again.", f.Name, j.Version)
	}
	return fmt.Sprintf("%s: an update to %s was cut off when LatchAdmin stopped; the %s resources were put back from backups/%s.", f.Name, j.Version, prev, name)
}

func moveAside(resDir, aside, n string) error {
	if err := os.MkdirAll(aside, 0o755); err != nil {
		return err
	}
	if err := fsx.Rename(filepath.Join(resDir, n), filepath.Join(aside, n)); err != nil {
		return fsx.InUse("resources/"+n+" (new version)", err)
	}
	return nil
}

var backupStamp = regexp.MustCompile(`-(\d{8}-\d{6})$`)

// pruneBackups keeps the newest keep backups of the framework's old folders and deletes the older ones. A backup
// with a journal (an install that didn't finish) is never deleted.
func (f *Framework) pruneBackups(serverDir string, keep int) {
	dir := filepath.Join(serverDir, "backups")
	entries, _ := os.ReadDir(dir)
	type item struct{ name, stamp string }
	var list []item
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), f.ID+"-") {
			continue
		}
		m := backupStamp.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), journalName)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		list = append(list, item{e.Name(), m[1]})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].stamp != list[j].stamp {
			return list[i].stamp > list[j].stamp
		}
		return list[i].name > list[j].name
	})
	for i := keep; i < len(list); i++ {
		_ = os.RemoveAll(filepath.Join(dir, list[i].name))
	}
}
