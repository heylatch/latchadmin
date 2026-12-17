// Package dbsetup connects to a MySQL or MariaDB server (XAMPP, a standalone install, a hosted database) to test
// a connection or to create a database and a user for a game server, like txAdmin does.
//
// It never installs a database server and never stores the administrator login it is given: that is used once to
// create the database and a user whose rights stop at that database, and only the new user's login is kept (as the
// server's secret variables).
package dbsetup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Conn is a login to a MySQL/MariaDB server.
type Conn struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	User     string `json:"user"`
	Password string `json:"password"`
	Database string `json:"database"`
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,32}$`)
var hostRe = regexp.MustCompile(`^[A-Za-z0-9.\-:\[\]]{1,253}$`)

// Validate checks the fields before anything is sent to the network.
func (c *Conn) Validate(needDatabase bool) error {
	c.Host, c.User = strings.TrimSpace(c.Host), strings.TrimSpace(c.User)
	if c.Host == "" {
		c.Host = "127.0.0.1"
	}
	if c.Port == 0 {
		c.Port = 3306
	}
	switch {
	case !hostRe.MatchString(c.Host):
		return errors.New("enter the database host, for example 127.0.0.1")
	case c.Port < 1 || c.Port > 65535:
		return errors.New("the port must be between 1 and 65535")
	case c.User == "" || len(c.User) > 80 || strings.ContainsAny(c.User, "'\"`\\\x00"):
		return errors.New("enter the database user")
	case len(c.Password) > 200:
		return errors.New("the password is too long")
	case blockedHost(c.Host):
		return errors.New("that address can't be used for a database")
	case needDatabase && !nameRe.MatchString(c.Database):
		return errors.New("the database name may use letters, numbers and underscores (up to 32)")
	}
	return nil
}

func (c Conn) open(withDB bool) (*sql.DB, error) {
	cfg := mysql.NewConfig()
	cfg.User, cfg.Passwd, cfg.Net = c.User, c.Password, "tcp"
	cfg.Addr = net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	if withDB {
		cfg.DBName = c.Database
	}
	cfg.Timeout, cfg.ReadTimeout, cfg.WriteTimeout = 8*time.Second, 15*time.Second, 15*time.Second
	cfg.AllowNativePasswords = true
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)
	return db, nil
}

// Test connects with c and checks that the database can be used.
func Test(ctx context.Context, c Conn) error {
	db, err := c.open(true)
	if err != nil {
		return err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return explain(err)
	}
	return nil
}

// Create uses an administrator login to create the database (utf8mb4) and a user with a new random password and
// rights on that database only. It refuses a database or a user that already exists: another server may use them,
// and changing that user's password would lock it out. The returned Conn is the new user's login.
func Create(ctx context.Context, admin Conn, database, user string) (Conn, error) {
	if !nameRe.MatchString(database) {
		return Conn{}, errors.New("the database name may use letters, numbers and underscores (up to 32)")
	}
	if !nameRe.MatchString(user) {
		return Conn{}, errors.New("the user name may use letters, numbers and underscores (up to 32)")
	}
	db, err := admin.open(false)
	if err != nil {
		return Conn{}, err
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		return Conn{}, explain(err)
	}
	// Checked first, so the owner gets a clear answer before anything is created. The CREATE statements below
	// (without IF NOT EXISTS) refuse them too, if one appears in between.
	var n int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM INFORMATION_SCHEMA.SCHEMATA WHERE SCHEMA_NAME = ?", database).Scan(&n); err == nil && n > 0 {
		return Conn{}, ErrDatabaseExists{database}
	}
	// mysql.user can't be read by every administrator login; CREATE USER below still refuses an existing user.
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM mysql.user WHERE User = ?", user).Scan(&n); err == nil && n > 0 {
		return Conn{}, ErrUserExists{user}
	}
	password := randomPassword()
	// Identifiers and the password are checked above (letters, numbers, underscores), so quoting them is safe;
	// MySQL doesn't take placeholders in these statements.
	hosts := []string{"%"}
	if isLocal(admin.Host) {
		hosts = []string{"localhost", "127.0.0.1", "::1"}
	}
	// Whatever this call created is taken back if a later step fails, so a retry starts clean.
	createdDB := false
	var createdUsers []string
	undo := func() {
		bg, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		for _, h := range createdUsers {
			_, _ = db.ExecContext(bg, fmt.Sprintf("DROP USER '%s'@'%s'", user, h))
		}
		if createdDB {
			_, _ = db.ExecContext(bg, "DROP DATABASE `"+database+"`")
		}
	}
	if _, err := db.ExecContext(ctx, "CREATE DATABASE `"+database+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"); err != nil {
		return Conn{}, explainCreate(err, database, user)
	}
	createdDB = true
	for _, h := range hosts {
		if _, err := db.ExecContext(ctx, fmt.Sprintf("CREATE USER '%s'@'%s' IDENTIFIED BY '%s'", user, h, password)); err != nil {
			undo()
			return Conn{}, explainCreate(err, database, user)
		}
		createdUsers = append(createdUsers, h)
		if _, err := db.ExecContext(ctx, fmt.Sprintf("GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%s'", database, user, h)); err != nil {
			undo()
			return Conn{}, explain(err)
		}
	}
	if _, err := db.ExecContext(ctx, "FLUSH PRIVILEGES"); err != nil {
		undo()
		return Conn{}, explain(err)
	}
	out := Conn{Host: admin.Host, Port: admin.Port, User: user, Password: password, Database: database}
	if err := Test(ctx, out); err != nil {
		undo()
		return Conn{}, fmt.Errorf("the new user couldn't sign in (%w), so the database and user were removed again", err)
	}
	return out, nil
}

// ErrDatabaseExists: Create was asked for a database name that is already taken.
type ErrDatabaseExists struct{ Name string }

func (e ErrDatabaseExists) Error() string {
	return fmt.Sprintf("a database named %s already exists. Pick another name, or choose \"Use an existing database\" to use that one", e.Name)
}

// ErrUserExists: Create was asked for a user name that is already taken.
type ErrUserExists struct{ Name string }

func (e ErrUserExists) Error() string {
	return fmt.Sprintf("a database user named %s already exists, maybe used by another server. Pick another user name, or choose \"Use an existing database\" and enter that user's login", e.Name)
}

// explainCreate is explain, with the answers for a name that is already taken.
func explainCreate(err error, database, user string) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1007:
			return ErrDatabaseExists{database}
		case 1396:
			return ErrUserExists{user}
		}
	}
	return explain(err)
}

// maxName is the longest database and user name Create takes (MySQL user names stop at 32 characters).
const maxName = 32

// DefaultName is a database or user name for one server: base, an underscore and the server's name in lower case
// with anything but letters and numbers turned into underscores ("spellbox" and "Main Server" make
// "spellbox_main_server"), cut to 32 characters.
func DefaultName(base, server string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(server) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			under = false
		} else if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	slug := strings.TrimRight(b.String(), "_")
	if slug == "" {
		return base
	}
	out := base + "_" + slug
	if len(out) > maxName {
		out = strings.TrimRight(out[:maxName], "_")
	}
	return out
}

// blockedHost refuses link-local addresses (169.254.0.0/16, fe80::/10), where cloud providers serve instance
// metadata and credentials, so the database form can't be used to reach them.
func blockedHost(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		return strings.EqualFold(host, "metadata.google.internal")
	}
	return ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

func isLocal(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func randomPassword() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

// explain turns driver errors into something a server owner can act on.
func explain(err error) error {
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1045:
			return errors.New("the user name or password is wrong")
		case 1044, 1142, 1227:
			return errors.New("this user isn't allowed to do that; use an administrator login such as root")
		case 1049:
			return errors.New("that database doesn't exist")
		}
		return fmt.Errorf("the database answered: %s", me.Message)
	}
	var ne net.Error
	if errors.As(err, &ne) || strings.Contains(err.Error(), "connection refused") || strings.Contains(err.Error(), "actively refused") {
		return errors.New("can't reach a database server there. Is MySQL/MariaDB (or XAMPP's MySQL) running, and is the host and port right?")
	}
	return err
}
