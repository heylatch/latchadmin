package store

import (
	"errors"
	"os"
	"testing"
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
