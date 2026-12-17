package frameworks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"github.com/heylatch/latchadmin/internal/dbsetup"
)

// Spell-Box reads its database only from resources/sb-core/config/core.json ("database": {"driver": "mysql",
// "mysql": {...}}); it has no environment variables for it. Every other field of that file has a default, so a file
// with only the database is valid, and an existing file keeps everything else, in its order.

// WriteDatabase stores a database login in the framework's own config file (DBFile). An existing file must be valid
// JSON: only database.driver and database.mysql.{host,port,user,password,database} change.
func (f *Framework) WriteDatabase(serverDir string, c dbsetup.Conn) error {
	if f.DBFile == "" {
		return fmt.Errorf("%s doesn't keep its database in a file", f.Name)
	}
	path := filepath.Join(serverDir, f.DBFile)
	root := &object{vals: map[string]json.RawMessage{}}
	raw, err := os.ReadFile(path)
	switch {
	case err == nil:
		if root, err = parseObject(raw); err != nil {
			return fmt.Errorf("%s isn't valid JSON (%v). Fix the file or remove it, then set the database again", filepath.ToSlash(f.DBFile), err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	db := root.child("database")
	mysql := db.child("mysql")
	for _, kv := range []struct {
		k string
		v any
	}{{"host", c.Host}, {"port", c.Port}, {"user", c.User}, {"password", c.Password}, {"database", c.Database}} {
		mysql.set(kv.k, kv.v)
	}
	db.set("driver", "mysql")
	db.setObject("mysql", mysql)
	root.setObject("database", db)

	compact, err := root.MarshalJSON()
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return err
	}
	out.WriteByte('\n')
	return writeAtomic(path, out.Bytes())
}

// Database reads the MySQL login from the framework's config file, without the password. ok is false when there is
// no file, it doesn't use MySQL, or it still holds Spell-Box's sample login.
func (f *Framework) Database(serverDir string) (c dbsetup.Conn, ok bool) {
	if f.DBFile == "" {
		return c, false
	}
	raw, err := os.ReadFile(filepath.Join(serverDir, f.DBFile))
	if err != nil {
		return c, false
	}
	var cfg struct {
		Database struct {
			Driver string `json:"driver"`
			MySQL  struct {
				Host     string `json:"host"`
				Port     int    `json:"port"`
				User     string `json:"user"`
				Password string `json:"password"`
				Database string `json:"database"`
			} `json:"mysql"`
		} `json:"database"`
	}
	if json.Unmarshal(bytes.TrimPrefix(raw, bom), &cfg) != nil || cfg.Database.Driver != "mysql" {
		return c, false
	}
	m := cfg.Database.MySQL
	// Spell-Box writes a sample login ("change-me") on its first start; that isn't a database anyone set up.
	if m.Host == "" || m.Database == "" || m.Password == "" || m.Password == "change-me" {
		return c, false
	}
	return dbsetup.Conn{Host: m.Host, Port: m.Port, User: m.User, Database: m.Database}, true
}

var bom = []byte("\xef\xbb\xbf")

// object is a JSON object that keeps its key order.
type object struct {
	keys []string
	vals map[string]json.RawMessage
}

func parseObject(raw []byte) (*object, error) {
	raw = bytes.TrimPrefix(raw, bom)
	if !json.Valid(raw) {
		return nil, errors.New("it can't be read")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	if d, ok := t.(json.Delim); !ok || d != '{' {
		return nil, errors.New("it isn't a JSON object")
	}
	o := &object{vals: map[string]json.RawMessage{}}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k, _ := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if _, dup := o.vals[k]; !dup {
			o.keys = append(o.keys, k)
		}
		o.vals[k] = v
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("there's more after the closing brace")
	}
	return o, nil
}

// child returns the object under k, or a new one when it's missing or not an object.
func (o *object) child(k string) *object {
	if raw, ok := o.vals[k]; ok {
		if c, err := parseObject(raw); err == nil {
			return c
		}
	}
	return &object{vals: map[string]json.RawMessage{}}
}

func (o *object) put(k string, raw json.RawMessage) {
	if _, ok := o.vals[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.vals[k] = raw
}

func (o *object) set(k string, v any) {
	raw, _ := json.Marshal(v) // strings and ints only
	o.put(k, raw)
}

func (o *object) setObject(k string, c *object) {
	raw, _ := c.MarshalJSON()
	o.put(k, raw)
}

func (o *object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		b.Write(kb)
		b.WriteByte(':')
		b.Write(o.vals[k])
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// writeAtomic replaces path with data through a temporary file in the same folder, readable by the owner only on
// Unix (it holds a password).
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name) // no-op after the rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(name, 0o600); err != nil {
			return err
		}
	}
	return os.Rename(name, path)
}
