package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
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

func TestAuditIsBounded(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.auditLimit = 20000
	long := strings.Repeat("é", 1<<20)
	for i := 0; i < 60; i++ {
		s.Audit("u"+strconv.Itoa(i), "test", "", nil)
		if i%6 == 0 {
			s.Audit(long, long, long, map[string]string{"a": long})
		}
	}
	size := int64(0)
	for _, f := range []string{"audit.jsonl", "audit.jsonl.1"} {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			t.Fatal(err)
		}
		size += fi.Size()
	}
	if size > 2*s.auditLimit {
		t.Errorf("the log takes %d bytes", size)
	}
	// The newest entries come back in order, also those from before the new file started.
	s.auditLimit = 1
	s.Audit("last", "test", "", nil)
	list := s.AuditTail(4)
	if len(list) != 4 || list[0].User != "last" || list[1].User != "u59" || list[3].User != "u57" {
		t.Fatalf("got %+v", list)
	}
	s.auditLimit = 20000
	s.Audit(long, "test", "", map[string]string{"a": long})
	if e := s.AuditTail(1)[0]; len(e.User) > maxAuditText+3 || len(e.Detail["a"]) > maxAuditDetail+3 || !strings.HasSuffix(e.User, "é…") {
		t.Errorf("long texts kept: %d and %d bytes", len(e.User), len(e.Detail["a"]))
	}
}
