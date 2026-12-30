package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const maskConfig = `{"port":27015,"password":"join","server-token":"MH-1","id":765611980000000012,"rate":1.0,
	"web":{"host":"0.0.0.0","secret":"nested","pin-key":123456789012345678901,"off-key":0},
	"db":[{"name":"a","password":"pa"},{"name":"b","password":"pb"},{"name":"c","password":""}],
	"apiKeys":["k1","k2","k3"],"auth":{"steam":"s1"}}`

func writeServerJSON(t *testing.T, raw string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "server.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestConfigMasksAtAnyDepth(t *testing.T) {
	dir := writeServerJSON(t, maskConfig)
	raw, err := ReadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{`"join"`, "MH-1", "nested", "123456789012345678901", `"pa"`, `"pb"`, `"k1"`, `"s1"`} {
		if strings.Contains(string(raw), s) {
			t.Errorf("%s is shown", s)
		}
	}
	for _, s := range []string{"27015", "765611980000000012", "0.0.0.0", `"rate": 1.0`, `"off-key": 0`, `"password": ""`} {
		if !strings.Contains(string(raw), s) {
			t.Errorf("%s isn't shown", s)
		}
	}
	// Saved as shown, nothing changes.
	if err := WriteConfig(dir, raw); err != nil {
		t.Fatal(err)
	}
	var want, got any
	saved, _ := os.ReadFile(filepath.Join(dir, "server.json"))
	if decodeJSON([]byte(maskConfig), &want) != nil || decodeJSON(saved, &got) != nil || !reflect.DeepEqual(want, got) {
		t.Fatalf("saved: %s", saved)
	}
	// Damaged JSON that may hold a secret isn't shown.
	if raw, err := ReadConfig(writeServerJSON(t, `{"password":"join",`)); err == nil {
		t.Errorf("shown: %s", raw)
	}
}

func TestSavingMaskedLists(t *testing.T) {
	const old = `{"db":[{"name":"a","password":"pa"},{"name":"b","password":"pb"}],"apiKeys":["k1","k2"]}`
	for _, c := range []struct{ name, in, want string }{
		{"reordered", `{"db":[{"name":"b","password":"********"},{"name":"a","password":"********"}]}`, `{"db":[{"name":"b","password":"pb"},{"name":"a","password":"pa"}]}`},
		{"one removed", `{"db":[{"name":"b","password":"********"}]}`, `{"db":[{"name":"b","password":"pb"}]}`},
		{"one added", `{"db":[{"name":"n","password":"new"},{"name":"a","password":"********"},{"name":"b","password":"********"}]}`, `{"db":[{"name":"n","password":"new"},{"name":"a","password":"pa"},{"name":"b","password":"pb"}]}`},
		{"one renamed", `{"db":[{"name":"a","password":"********"},{"name":"x","password":"********"}]}`, `{"db":[{"name":"a","password":"pa"},{"name":"x","password":"pb"}]}`},
		{"one value replaced", `{"apiKeys":["********","new"]}`, `{"apiKeys":["k1","new"]}`},
		{"moved and renamed", `{"db":[{"name":"b","password":"********"},{"name":"x","password":"********"}]}`, ""},
		{"which one was removed?", `{"apiKeys":["********"]}`, ""},
		{"unknown item", `{"db":[{"name":"n","password":"********"}]}`, ""},
		{"renamed key", `{"tokens":["********","********"]}`, ""},
		{"no stored value", `{"web":{"secret":"********"}}`, ""},
		{"an ordinary text", `{"name":"********"}`, `{"name":"********"}`},
		{"a removed server token", `{"server-token":"********"}`, `{}`},
	} {
		dir := writeServerJSON(t, old)
		err := WriteConfig(dir, []byte(c.in))
		saved, _ := os.ReadFile(filepath.Join(dir, "server.json"))
		want := c.want
		if want == "" {
			want = old
		}
		var a, b any
		_ = json.Unmarshal(saved, &a)
		_ = json.Unmarshal([]byte(want), &b)
		if (err == nil) != (c.want != "") || !reflect.DeepEqual(a, b) {
			t.Errorf("%s: %v, saved %s", c.name, err, saved)
		}
	}
}

func TestDataFileMasks(t *testing.T) {
	dir := t.TempDir()
	const raw = "{\n\t\"password\": \"db-pass\",  \"host\": \"127.0.0.1\", \"id\": 765611980000000012 }\n"
	p := filepath.Join(dir, "data", "db.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDataFile(dir, "db.json", false); err != nil || string(got) != raw {
		t.Fatalf("for an editor: %q, %v", got, err)
	}
	shown, err := ReadDataFile(dir, "db.json", true)
	if err != nil || strings.Contains(string(shown), "db-pass") || !strings.Contains(string(shown), "765611980000000012") {
		t.Fatalf("for a viewer: %s, %v", shown, err)
	}
	// What a viewer saw never overwrites the secret.
	if err := WriteDataFile(dir, "db.json", shown); err == nil {
		t.Fatal("a mask was saved")
	}
	if got, _ := os.ReadFile(p); string(got) != raw {
		t.Fatalf("the file changed: %s", got)
	}
	if err := WriteDataFile(dir, "db.json", []byte(`{"password":"new"}`)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"password":"db-pass",`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDataFile(dir, "db.json", true); err != ErrHiddenFile {
		t.Fatalf("damaged: %s, %v", got, err)
	}
}
