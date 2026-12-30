// Package bridge holds the "latchadmin" resource LatchAdmin puts into a server's resources/ folder: in-game notices
// (announcements, restart warnings), the admin menu for linked panel users, and the whitelist and ban check at the
// door. The files are built into the panel (no download; source in resource-src, `npm run build` writes resource/),
// written only into a folder that is LatchAdmin's own, and replaced when their version changes.
package bridge

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/heylatch/latchadmin/internal/archive"
	"github.com/heylatch/latchadmin/internal/fsx"
)

//go:embed resource
var files embed.FS

// Folder is the resource's folder name inside resources/.
const Folder = "latchadmin"

type manifest struct {
	Version    string `json:"version"`
	LatchAdmin struct {
		Managed bool `json:"managed"`
	} `json:"latchadmin"`
}

func readManifest(raw []byte) (manifest, error) {
	var m manifest
	err := json.Unmarshal(raw, &m)
	return m, err
}

// Version is the version of the built-in resource.
func Version() string {
	raw, _ := files.ReadFile("resource/package.json")
	m, _ := readManifest(raw)
	return m.Version
}

// ErrNotOurs means resources/latchadmin exists but wasn't put there by LatchAdmin.
var ErrNotOurs = errors.New("resources/latchadmin exists and isn't LatchAdmin's own resource; rename it to use LatchAdmin's in-game features (notices, admin menu, whitelist and bans)")

// Work folders next to resources/, never inside it: the server would load a leftover copy there as a second
// resource.
const (
	stagingDir = ".latchadmin-bridge-new"
	oldDir     = ".latchadmin-bridge-old"
)

// legacy are the files of the 1.x resource (notices only). A folder an interrupted update left with some of them is
// still LatchAdmin's; the next install replaces it whole, so none of them stays.
var legacy = map[string]bool{"server.js": false, "client.js": false, "ui": true, "ui/index.html": false}

// ours reports whether target is LatchAdmin's own resource folder: its package.json says "latchadmin":
// {"managed": true}, or, when package.json is missing or cut off, every file in it has the name of one of the
// resource's own files, current or 1.x (what an interrupted update leaves). Anything else belongs to someone else.
func ours(target string) bool {
	info, err := os.Lstat(target)
	if err != nil || archive.IsLink(info) || !info.IsDir() {
		return false
	}
	raw, err := os.ReadFile(filepath.Join(target, "package.json"))
	if err == nil && json.Valid(raw) {
		m, err := readManifest(raw)
		return err == nil && m.LatchAdmin.Managed
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	own := map[string]bool{}
	for name, dir := range legacy {
		own[name] = dir
	}
	_ = fs.WalkDir(files, "resource", func(p string, d fs.DirEntry, err error) error {
		if err == nil && p != "resource" {
			own[strings.TrimPrefix(p, "resource/")] = d.IsDir()
		}
		return nil
	})
	only := true
	_ = filepath.WalkDir(target, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !only {
			only = false
			return fs.SkipAll
		}
		if p == target {
			return nil
		}
		rel, _ := filepath.Rel(target, p)
		rel = filepath.ToSlash(rel)
		dir, known := own[rel]
		// A file cut off while it was written (archive and atomic writes use this suffix) is ours too.
		if !known && strings.HasSuffix(rel, ".latchadmin-tmp") {
			dir, known = own[strings.TrimSuffix(rel, ".latchadmin-tmp")]
		}
		if !known || dir != d.IsDir() || d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			only = false
			return fs.SkipAll
		}
		return nil
	})
	return only
}

// Installed reports whether serverDir has LatchAdmin's own resource.
func Installed(serverDir string) bool { return ours(filepath.Join(serverDir, "resources", Folder)) }

// Install writes the resource into serverDir/resources/latchadmin when it's missing, older or incomplete. It
// reports whether anything changed. The new copy is written outside resources/ and swapped in: the old folder moves
// out first and comes back if the new one can't move in, so a file another program holds never leaves a half
// resource behind.
func Install(serverDir string) (bool, error) {
	target := filepath.Join(serverDir, "resources", Folder)
	exists := false
	if _, err := os.Lstat(target); err == nil {
		if !ours(target) {
			return false, ErrNotOurs
		}
		raw, _ := os.ReadFile(filepath.Join(target, "package.json"))
		if cur, err := readManifest(raw); err == nil && cur.Version == Version() && complete(target) {
			return false, nil
		}
		exists = true
	}
	tmp := filepath.Join(serverDir, stagingDir)
	old := filepath.Join(serverDir, oldDir)
	_ = os.RemoveAll(tmp)
	_ = os.RemoveAll(old)
	err := fs.WalkDir(files, "resource", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(p, "resource"), "/")
		out := filepath.Join(tmp, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		raw, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(out, raw, 0o644)
	})
	if err != nil {
		_ = os.RemoveAll(tmp)
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return false, err
	}
	if exists {
		if err := fsx.Rename(target, old); err != nil {
			_ = os.RemoveAll(tmp)
			return false, fsx.InUse("resources/"+Folder, err)
		}
	}
	if err := fsx.Rename(tmp, target); err != nil {
		_ = os.RemoveAll(tmp)
		if exists {
			if perr := fsx.Rename(old, target); perr != nil {
				return false, fmt.Errorf("%v, and the old copy couldn't be put back (%v)", fsx.InUse("resources/"+Folder, err), perr)
			}
		}
		return false, fsx.InUse("resources/"+Folder, err)
	}
	_ = os.RemoveAll(old) // a file still held here is outside resources/ and goes next time
	return true, nil
}

// complete reports whether every built-in file is present and unchanged.
func complete(target string) bool {
	ok := true
	_ = fs.WalkDir(files, "resource", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !ok {
			return err
		}
		want, _ := files.ReadFile(p)
		got, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(strings.TrimPrefix(p, "resource/"))))
		ok = err == nil && bytes.Equal(got, want)
		return nil
	})
	return ok
}

// Remove deletes the resource, but only LatchAdmin's own. It moves out of resources/ first, so a file another
// program holds can't leave part of it there.
func Remove(serverDir string) error {
	target := filepath.Join(serverDir, "resources", Folder)
	if _, err := os.Lstat(target); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	if !ours(target) {
		return ErrNotOurs
	}
	old := filepath.Join(serverDir, oldDir)
	_ = os.RemoveAll(old)
	if err := fsx.Rename(target, old); err != nil {
		return fsx.InUse("resources/"+Folder, err)
	}
	_ = os.RemoveAll(old)
	return nil
}

// Notice is what a player's screen shows.
type Notice struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"` // announce | restart
	Label   string `json:"label"`
	Title   string `json:"title,omitempty"`
	Text    string `json:"text,omitempty"`
	Seconds int    `json:"seconds,omitempty"` // restart: countdown
	Now     string `json:"now,omitempty"`     // restart: shown when the countdown ends
	// announce: where it was written ("panel", "game" for the in-game menu, "script") and by whom
	Source string `json:"source,omitempty"`
	By     string `json:"by,omitempty"`
}

var texts = map[string]map[string]string{
	"en": {
		"announce":     "Announcement",
		"announceFrom": "Announcement from %s",
		"restartLabel": "Scheduled restart",
		"restartTitle": "The server restarts in %s",
		"restartText":  "Finish what you're doing and find a safe spot.",
		"restartNow":   "Restarting now",
		"minute":       "1 minute",
		"minutes":      "%d minutes",
	},
	"tr": {
		"announce":     "Duyuru",
		"announceFrom": "%s tarafından duyuru",
		"restartLabel": "Planlı yeniden başlatma",
		"restartTitle": "Sunucu %s sonra yeniden başlıyor",
		"restartText":  "Yaptığın işi bitir ve güvenli bir yere geç.",
		"restartNow":   "Şimdi yeniden başlıyor",
		"minute":       "1 dakika",
		"minutes":      "%d dakika",
	},
	"de": {
		"announce":     "Ankündigung",
		"announceFrom": "Ankündigung von %s",
		"restartLabel": "Geplanter Neustart",
		"restartTitle": "Der Server startet in %s neu",
		"restartText":  "Bring zu Ende, was du gerade tust, und such dir einen sicheren Ort.",
		"restartNow":   "Neustart läuft",
		"minute":       "1 Minute",
		"minutes":      "%d Minuten",
	},
	"es": {
		"announce":     "Anuncio",
		"announceFrom": "Anuncio de %s",
		"restartLabel": "Reinicio programado",
		"restartTitle": "El servidor se reinicia en %s",
		"restartText":  "Termina lo que estás haciendo y busca un lugar seguro.",
		"restartNow":   "Reiniciando ahora",
		"minute":       "1 minuto",
		"minutes":      "%d minutos",
	},
	"fr": {
		"announce":     "Annonce",
		"announceFrom": "Annonce de %s",
		"restartLabel": "Redémarrage prévu",
		"restartTitle": "Le serveur redémarre dans %s",
		"restartText":  "Termine ce que tu fais et mets-toi à l'abri.",
		"restartNow":   "Redémarrage en cours",
		"minute":       "1 minute",
		"minutes":      "%d minutes",
	},
	"it": {
		"announce":     "Annuncio",
		"announceFrom": "Annuncio di %s",
		"restartLabel": "Riavvio programmato",
		"restartTitle": "Il server si riavvia tra %s",
		"restartText":  "Finisci quello che stai facendo e mettiti al sicuro.",
		"restartNow":   "Riavvio in corso",
		"minute":       "1 minuto",
		"minutes":      "%d minuti",
	},
	"pt": {
		"announce":     "Anúncio",
		"announceFrom": "Anúncio de %s",
		"restartLabel": "Reinício programado",
		"restartTitle": "O servidor reinicia em %s",
		"restartText":  "Termine o que está fazendo e procure um lugar seguro.",
		"restartNow":   "Reiniciando agora",
		"minute":       "1 minuto",
		"minutes":      "%d minutos",
	},
	"ru": {
		"announce":     "Объявление",
		"announceFrom": "Объявление от %s",
		"restartLabel": "Плановый перезапуск",
		"restartTitle": "Сервер перезапустится через %s",
		"restartText":  "Закончи то, что делаешь, и найди безопасное место.",
		"restartNow":   "Перезапуск",
		"minute":       "1 минуту",
		"minutes":      "%d минут", // see ruMinutes for the other forms
	},
}

func text(lang, key string) string {
	if t, ok := texts[lang]; ok {
		return t[key]
	}
	return texts["en"][key]
}

// Announcement builds an announcement notice. author is shown only when given.
func Announcement(lang, title, body, author string) Notice {
	label := text(lang, "announce")
	if author != "" {
		label = fmt.Sprintf(text(lang, "announceFrom"), author)
	}
	return Notice{Kind: "announce", Label: label, Title: title, Text: body}
}

// RestartWarning builds a countdown notice for a restart in `seconds`.
func RestartWarning(lang string, seconds int) Notice {
	mins := (seconds + 59) / 60
	when := text(lang, "minute")
	if lang == "ru" {
		when = ruMinutes(mins)
	} else if mins != 1 {
		when = fmt.Sprintf(text(lang, "minutes"), mins)
	}
	return Notice{Kind: "restart", Label: text(lang, "restartLabel"), Title: fmt.Sprintf(text(lang, "restartTitle"), when),
		Text: text(lang, "restartText"), Seconds: seconds, Now: text(lang, "restartNow")}
}

// ruMinutes is "N минуту / минуты / минут" (accusative after "через") by Russian plural rules.
func ruMinutes(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("%d минуту", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return fmt.Sprintf("%d минуты", n)
	default:
		return fmt.Sprintf("%d минут", n)
	}
}
