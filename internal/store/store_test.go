package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpdateRollbackRestoresEmptyFields(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) error {
		st.Servers = append(st.Servers, Server{ID: "a", Name: "One", ScriptPolicy: map[string]string{"x": ScriptManual}})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	err = s.Update(func(st *State) error {
		st.PlayerRecords = map[string]int{"a": 9}
		st.Notified = map[string]bool{"k": true}
		st.Servers[0].Name = "Changed"
		st.Servers[0].ScriptPolicy["y"] = ScriptNow
		st.Servers[0].RestartWarnings = []int{5}
		st.Servers = append(st.Servers, Server{ID: "b"})
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	s.Read(func(st *State) {
		if st.PlayerRecords != nil || st.Notified != nil {
			t.Errorf("maps that were empty kept their keys: %v %v", st.PlayerRecords, st.Notified)
		}
		if len(st.Servers) != 1 {
			t.Fatalf("servers = %d, want 1", len(st.Servers))
		}
		sv := st.Servers[0]
		if sv.Name != "One" || sv.RestartWarnings != nil || len(sv.ScriptPolicy) != 1 {
			t.Errorf("server not restored: %+v", sv)
		}
	})
}

func TestUpdateSkipsUnchangedSave(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) error { st.Servers = append(st.Servers[:0:0], st.Servers...); return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("an update that changed nothing wrote the file")
	}
	if err := s.Update(func(st *State) error { st.Settings.PanelName = "Other"; return nil }); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s2.Read(func(st *State) {
		if st.Settings.PanelName != "Other" {
			t.Errorf("panel name = %q", st.Settings.PanelName)
		}
	})
}

func TestCrashLimitsDefaults(t *testing.T) {
	// Servers saved before the setting existed have zeros: they get 5 in 15 minutes.
	if n, m := (Server{}).CrashLimits(); n != DefaultCrashLimit || m != DefaultCrashWindow {
		t.Fatalf("defaults %d/%d", n, m)
	}
	if n, m := (Server{CrashLimit: 3, CrashWindow: 60}).CrashLimits(); n != 3 || m != 60 {
		t.Fatalf("set %d/%d", n, m)
	}
	var sv Server
	if err := json.Unmarshal([]byte(`{"id":"x","autoRestart":true}`), &sv); err != nil {
		t.Fatal(err)
	}
	if n, m := sv.CrashLimits(); n != 5 || m != 15 {
		t.Fatalf("old data %d/%d", n, m)
	}
}

func TestRestartsKeepOldFormat(t *testing.T) {
	// LatchAdmin 0.2 wrote plain "HH:MM" strings; they load as every-day restarts.
	var sv Server
	if err := json.Unmarshal([]byte(`{"id":"x","restarts":["04:00",{"at":"16:00","days":[1,3]}]}`), &sv); err != nil {
		t.Fatal(err)
	}
	if len(sv.Restarts) != 2 || sv.Restarts[0].At != "04:00" || sv.Restarts[0].Days != nil || sv.Restarts[1].At != "16:00" || len(sv.Restarts[1].Days) != 2 {
		t.Fatalf("restarts = %+v", sv.Restarts)
	}
	if !sv.Restarts[0].On(time.Sunday) || sv.Restarts[1].On(time.Sunday) || !sv.Restarts[1].On(time.Wednesday) {
		t.Error("weekdays read wrong")
	}
	// Every-day restarts are written back as strings, as 0.2 wrote them.
	b, err := json.Marshal(sv.Restarts)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `["04:00",{"at":"16:00","days":[1,3]}]` {
		t.Errorf("written as %s", b)
	}
	// A clone doesn't share weekday slices with the original.
	c := sv.Clone()
	c.Restarts[1].Days[0] = 6
	if sv.Restarts[1].Days[0] != 1 {
		t.Error("clone shares weekdays")
	}
	// Unset one-off and skip times stay out of the file.
	if b, _ := json.Marshal(Server{ID: "y"}); strings.Contains(string(b), "restartOnce") || strings.Contains(string(b), "skipRestart") {
		t.Errorf("zero times written: %s", b)
	}
}

func TestEmptyWaitDefault(t *testing.T) {
	// A server saved before this setting existed waits the default; nothing new is written for it.
	var sv Server
	if err := json.Unmarshal([]byte(`{"id":"a","gameUpdate":"restart","restarts":["04:00"]}`), &sv); err != nil {
		t.Fatal(err)
	}
	if sv.EmptyWaitHours() != DefaultEmptyWait || sv.RestartWhenEmpty {
		t.Errorf("old server: wait %d, when empty %v", sv.EmptyWaitHours(), sv.RestartWhenEmpty)
	}
	b, _ := json.Marshal(sv)
	if strings.Contains(string(b), "emptyWait") || strings.Contains(string(b), "restartWhenEmpty") {
		t.Errorf("defaults written out: %s", b)
	}
	sv.EmptyWait = 6
	if sv.EmptyWaitHours() != 6 {
		t.Errorf("wait = %d, want 6", sv.EmptyWaitHours())
	}
}

func TestAlertRulesDefaultsAndMerge(t *testing.T) {
	// A file from before alert rules has none: every preset shows, off, in display order.
	var st State
	if err := json.Unmarshal([]byte(`{"instanceId":"x","settings":{}}`), &st); err != nil {
		t.Fatal(err)
	}
	rules := mergeAlertRules(st.AlertRules)
	if len(rules) != len(AlertKinds) {
		t.Fatalf("rules %+v", rules)
	}
	for i, r := range rules {
		if r.Kind != AlertKinds[i] || r.Enabled || r.CooldownMinutes() != DefaultAlertCooldown {
			t.Errorf("default %+v", r)
		}
		l, ok := AlertLimits[r.Kind]
		if !ok || r.Threshold < l.Min || r.Threshold > l.Max || r.Minutes < l.MinMinutes || r.Minutes > l.MaxMinutes {
			t.Errorf("default outside its limits: %+v", r)
		}
	}
	// A saved rule replaces its preset; unknown kinds are ignored.
	saved := []AlertRule{{Kind: AlertHostMem, Enabled: true, Threshold: 80, Minutes: 2, Cooldown: 60}, {Kind: "nope", Enabled: true}}
	rules = mergeAlertRules(saved)
	if len(rules) != len(AlertKinds) {
		t.Fatalf("rules %+v", rules)
	}
	for _, r := range rules {
		if r.Kind == AlertHostMem && (!r.Enabled || r.Threshold != 80 || r.CooldownMinutes() != 60) {
			t.Errorf("saved rule lost: %+v", r)
		}
	}
	// Nothing new is written for a panel that never saved rules.
	if b, _ := json.Marshal(st); strings.Contains(string(b), "alertRules") {
		t.Errorf("written: %s", b)
	}
}

// Each save keeps the previous file as latchadmin.json.bak, and a damaged or empty file falls back to it.
func TestOpenFallsBackToBak(t *testing.T) {
	for _, damage := range []string{"", "null", `{"users":[`} {
		dir := t.TempDir()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Update(func(st *State) error { st.Settings.PanelName = "First"; return nil }); err != nil {
			t.Fatal(err)
		}
		if err := s.Update(func(st *State) error { st.Settings.PanelName = "Second"; return nil }); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "latchadmin.json"), []byte(damage), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err = Open(dir)
		if err != nil {
			t.Fatalf("%q: %v", damage, err)
		}
		name := ""
		s.Read(func(st *State) { name = st.Settings.PanelName })
		if name != "First" {
			t.Fatalf("%q: started from %q", damage, name)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "latchadmin.json.damaged")); string(b) != damage {
			t.Fatalf("damaged copy = %q", b)
		}
		// The file on disk is the one in use again.
		if _, err := Open(dir); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenDamagedWithoutBak(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "latchadmin.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("%v", err)
	}
}

// A change that can't be saved isn't kept in memory either.
func TestUpdateSaveFailureUndoes(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A folder where the temporary file goes makes the write fail.
	if err := os.Mkdir(filepath.Join(dir, "latchadmin.json.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := s.Update(func(st *State) error { st.Settings.PanelName = "Lost"; return nil }); err == nil {
		t.Fatal("save didn't fail")
	}
	s.Read(func(st *State) {
		if st.Settings.PanelName != "LatchAdmin" {
			t.Fatalf("memory has %q", st.Settings.PanelName)
		}
	})
}

func auditSize(t *testing.T, dir string) (n int64) {
	t.Helper()
	list, err := filepath.Glob(filepath.Join(dir, "audit*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range list {
		fi, err := os.Stat(f)
		if err != nil {
			t.Fatal(err)
		}
		n += fi.Size()
	}
	return n
}

// Commands and failed sign-ins, however many, don't remove a change from the log, and the whole log has a hard limit.
func TestAuditFloodKeepsChanges(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.auditLimit = 8000
	s.Audit("owner", "user.create", "mallory", map[string]string{"permissions": "console.write"})
	for i := 0; i < 300; i++ {
		s.Audit("mallory", "console.command", "Main", map[string]string{"command": "say " + strings.Repeat("x", 200)})
		s.Audit("nobody", "login.failed", "", map[string]string{"ip": "203.0.113.9"})
	}
	list := s.AuditTail(50)
	if len(list) != 51 || list[50].Action != "user.create" || list[0].Action != "login.failed" {
		t.Fatalf("%d entries, the oldest %+v", len(list), list[len(list)-1])
	}
	for i := 0; i < 300; i++ {
		s.Audit("owner", "config.save", "Main", map[string]string{"file": strings.Repeat("y", 200)})
	}
	if n := auditSize(t, dir); n > (auditKeep+1+auditBusyKeep+1)*s.auditLimit {
		t.Errorf("the log takes %d bytes", n)
	}
	// The newest entries come back in order across the files.
	for _, e := range [][2]string{{"a", "config.save"}, {"b", "console.command"}, {"c", "login"}} {
		time.Sleep(20 * time.Millisecond) // Windows' clock may stand still for a moment
		s.Audit(e[0], e[1], "", nil)
	}
	if list = s.AuditTail(2); len(list) != 4 || list[0].User != "c" || list[1].User != "b" || list[2].User != "a" {
		t.Fatalf("got %+v", list)
	}
}

// A log from before the split and before the limit still shows, and is brought down to size.
func TestAuditReadsOldFile(t *testing.T) {
	dir := t.TempDir()
	var old bytes.Buffer
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&old, `{"at":"2026-12-01T10:00:00.%06dZ","user":"u%d","action":"%s","target":"Main"}`+"\n", i, i, []string{"console.command", "user.update"}[i%2])
	}
	if err := os.WriteFile(filepath.Join(dir, "audit.jsonl"), old.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.auditLimit = 20000
	if list := s.AuditTail(3); len(list) != 3 || list[0].User != "u999" || list[1].User != "u998" {
		t.Fatalf("got %+v", list)
	}
	s.Audit("owner", "login", "", nil)
	time.Sleep(20 * time.Millisecond)
	s.Audit("owner", "console.command", "Main", nil)
	if list := s.AuditTail(3); len(list) != 4 || list[0].Action != "console.command" || list[1].Action != "login" || list[2].User != "u999" {
		t.Fatalf("after new entries: %+v", list)
	}
	if n := auditSize(t, dir); n > 2*s.auditLimit {
		t.Errorf("%d bytes left", n)
	}
}

func TestAuditTexts(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range [][2]string{
		{"  say hi ", "say hi"},
		{strings.Repeat(" ", 5000) + "quit", "quit"},
		{"say hi" + strings.Repeat(" ", 900) + "quit", "say hi [900 spaces] quit"},
		{"a\tb\nc", "a b c"},
		{"say \u202egnp\u200b\x1b[2K", `say \u{202e}gnp\u{200b}\u{1b}[2K`},
		{"<ş> \"q\" \\ \U0001f468\u200d\U0001f469", "<ş> \"q\" \\ \U0001f468\u200d\U0001f469"},
		{"\u2764\ufe0f\u200d\U0001f525 \u0646\u200c\u0647", "\u2764\ufe0f\u200d\U0001f525 \u0646\u200c\u0647"},
		{"a\u3164\u2800b\u115f", `a\u{3164}\u{2800}b\u{115f}`},
		{"a\ufe0f\ufe0fb \ufe0fc", "a\ufe0f" + `\u{fe0f}b \u{fe0f}c`},
		{"a\u200d\u200db\u200d c\u200d", `a\u{200d}\u{200d}b\u{200d} c\u{200d}`},
		{strings.Repeat("é", 1<<20), strings.Repeat("é", maxAuditDetail/2) + "…"},
	} {
		s.Audit("owner", "console.command", "Main", map[string]string{"command": c[0]})
		if got := s.AuditTail(1)[0].Detail["command"]; got != c[1] {
			t.Errorf("%.40q is logged as %.80q", c[0], got)
		}
	}
	// A command of the longest kind is kept whole, whatever it is padded with.
	for _, pad := range []string{"\u00ad", "\u200b", "\U000e0020", "\"", "\\", "<", "\x01"} {
		cmd := strings.Repeat(pad, 995/len(pad)) + " quit"
		s.Audit("owner", "console.command", "Main", map[string]string{"command": cmd})
		if got := s.AuditTail(1)[0].Detail["command"]; !strings.HasSuffix(got, " quit") {
			t.Errorf("padded with %q: ends with %q", pad, got[len(got)-20:])
		}
	}
	// Characters that grow when they are written don't take a line past its limit.
	big := strings.Repeat(`"\`+"\x01", 1<<20)
	line := auditLine(AuditEntry{User: big, Action: "x", Target: big, Detail: map[string]string{"a": big, "b": big, "c": big, "d": big}})
	var e AuditEntry
	if err := json.Unmarshal(line, &e); err != nil || len(line) > maxAuditLine || len(e.Detail) != 4 || !strings.HasSuffix(e.Detail["d"], "…") {
		t.Errorf("%d bytes, %v", len(line), err)
	}
}

// The settings added in 0.6.0 are off in an older file, and their defaults are filled in.
func TestModerationSettingsDefaults(t *testing.T) {
	dir := t.TempDir()
	old := `{"instanceId":"x","settings":{"panelName":"P"},"users":[],"servers":[{"id":"a","name":"A","game":"arcane-mp","dir":"d","port":1}]}`
	if err := os.WriteFile(filepath.Join(dir, "latchadmin.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	sv, ok := s.Server("a")
	if !ok || sv.Reports || sv.Queue != (Queue{}) || sv.AutoBan != (AutoBan{}) {
		t.Fatalf("server = %+v", sv)
	}
	if sv.ReportCmd() != "report" || sv.Queue.MaxWaiting() != 300 || (Queue{Max: 20}).MaxWaiting() != 20 {
		t.Fatal("defaults")
	}
	for c, want := range map[string]bool{"report": true, "ihbar_2-x": true, "ab": true, "a": false, "": false, "Report": false, "/report": false, "latchadmin": false, "a b": false, "abcdefghijklmnopqrstu": false, "şikayet": false} {
		if ValidReportCommand(c) != want {
			t.Errorf("%q: %v", c, !want)
		}
	}
}

// What players set off, and what each server's player log has too, can't push changes out of the activity log.
func TestAuditBusyActions(t *testing.T) {
	for a, want := range map[string]bool{
		"report": true, "report.claim": true, "note.add": true, "priority.remove": true, "player.ban": true, "whitelist.add": true,
		"login.failed": true, "console.command": true,
		"presets.save": false, "user.create": false, "server.settings": false, "login": false, "reports": false, "webhook.save": false,
	} {
		if busy(a) != want {
			t.Errorf("%s: busy = %v", a, !want)
		}
	}
}
