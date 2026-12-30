// Package web serves the panel's API and its embedded web UI.
//
// Security: sessions are random tokens in an HttpOnly, SameSite=Strict cookie (only their SHA-256 is stored). Every
// state-changing request must carry the X-LatchAdmin header, which a browser only sends from the panel's own pages
// (there is no CORS), and its Origin, when present, must match the panel's host. Logins are rate limited per IP.
package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/heylatch/latchadmin/internal/app"
	"github.com/heylatch/latchadmin/internal/auth"
	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/store"
)

const cookieName = "latchadmin_session"
const sessionTTL = 7 * 24 * time.Hour

type Server struct {
	App    *app.App
	UI     fs.FS // built web UI; nil serves a placeholder
	mux    *http.ServeMux
	logins *auth.Limiter // per address (IPv6 per /64)
	names  *auth.Limiter // per username, so rotating addresses doesn't buy more guesses
	setups *auth.Limiter
	checks *auth.Limiter // per signed-in user: asking for the password again (settings, linking a game account)
	// setupFails counts wrong setup PINs since start. Past maxSetupFails setup is closed until the panel restarts,
	// so the 6-digit PIN can't be guessed from many addresses.
	setupFails atomic.Int32
	OnPIN      func(pin string) // prints a rotated setup PIN to the console
}

const maxSetupFails = 50

func New(a *app.App, ui fs.FS) *Server {
	s := &Server{App: a, UI: ui, mux: http.NewServeMux(), logins: auth.NewLimiter(10, 15*time.Minute), names: auth.NewLimiter(30, 15*time.Minute), setups: auth.NewLimiter(20, 15*time.Minute), checks: auth.NewLimiter(10, 15*time.Minute)}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Frame-Options", "DENY")
	h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.TLS != nil {
		h.Set("Strict-Transport-Security", "max-age=31536000")
	}
	timeBody(w, r, strangerBodyTime)
	s.mux.ServeHTTP(w, r)
}

// ---------- helpers ----------

type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string { return e.Message }

func fail(status int, code, msg string) error { return &apiError{status, code, msg} }

var (
	errUnauthorized = fail(401, "unauthorized", "Sign in again.")
	errForbidden    = fail(403, "forbidden", "You don't have permission to do this.")
	errNotFound     = fail(404, "notFound", "Not found.")
)

func badRequest(err error) error { return fail(400, "invalid", err.Error()) }

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if errors.As(err, &ae) {
		writeJSON(w, ae.Status, map[string]any{"error": map[string]string{"code": ae.Code, "message": ae.Message}})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, errNotFound)
		return
	}
	writeJSON(w, 400, map[string]any{"error": map[string]string{"code": "failed", "message": err.Error()}})
}

// maxPublicBody is the most a request without a session may send: a sign-in or the setup form.
const maxPublicBody = 8 << 10

// How long a request body may take to arrive, before and after the sender's session is checked. Uploads have no limit.
var (
	strangerBodyTime = 15 * time.Second
	bodyTime         = 2 * time.Minute
)

// timeBody gives a request's body until d from now to arrive, or as long as it takes when d is 0. A request without a
// body is left alone: the server watches its connection to notice a client that leaves, and a deadline running out
// there would end a live stream. Once a body has been read, the server lifts the deadline itself for the same reason.
func timeBody(w http.ResponseWriter, r *http.Request, d time.Duration) {
	if r.Body == nil || r.Body == http.NoBody {
		return
	}
	var until time.Time
	if d > 0 {
		until = time.Now().Add(d)
	}
	_ = http.NewResponseController(w).SetReadDeadline(until)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fail(400, "invalid", "Invalid request: "+err.Error())
	}
	return nil
}

// trusted are the reverse proxies (--trusted-proxy) whose X-Forwarded-For and X-Forwarded-Proto are believed.
// Nobody else's are: anyone can send those headers.
var trusted []*net.IPNet

// TrustProxies sets the trusted reverse proxies from a comma-separated list of addresses or CIDR ranges.
func TrustProxies(list string) error {
	trusted = nil
	for _, p := range strings.Split(list, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		if !strings.Contains(p, "/") {
			if ip := net.ParseIP(p); ip != nil && ip.To4() != nil {
				p += "/32"
			} else {
				p += "/128"
			}
		}
		_, n, err := net.ParseCIDR(p)
		if err != nil {
			return fmt.Errorf("--trusted-proxy: %q isn't an address or CIDR range", p)
		}
		trusted = append(trusted, n)
	}
	return nil
}

func peerIP(r *http.Request) net.IP {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host, _, _ = strings.Cut(host, "%") // the zone of a link-local IPv6 address
	return net.ParseIP(host)
}

func isTrusted(ip net.IP) bool {
	for _, n := range trusted {
		if ip != nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

func fromProxy(r *http.Request) bool { return isTrusted(peerIP(r)) }

// forwarded lists a header's comma-separated values over all its lines, in order. Proxies may add a line of their own
// instead of extending the one that is there.
func forwarded(r *http.Request, name string) []string {
	return strings.Split(strings.Join(r.Header.Values(name), ","), ",")
}

// clientIP is the address of whoever sent the request: the peer, or behind a trusted proxy the last address in
// X-Forwarded-For that isn't a trusted proxy itself. What stands before that one was sent by the visitor.
func clientIP(r *http.Request) string {
	ip := peerIP(r)
	if ip == nil {
		return r.RemoteAddr
	}
	if isTrusted(ip) {
		list := forwarded(r, "X-Forwarded-For")
		for i := len(list) - 1; i >= 0 && isTrusted(ip); i-- {
			next := net.ParseIP(strings.TrimSpace(list[i]))
			if next == nil {
				break
			}
			ip = next
		}
	}
	return ip.String()
}

// isLocal reports whether the visitor is on this machine (directly or through an SSH tunnel). A request a proxy passed
// on never is, whatever address its headers name.
func isLocal(r *http.Request) bool {
	for _, h := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "X-Forwarded-Host", "X-Real-Ip", "Forwarded", "Via"} {
		if len(r.Header.Values(h)) > 0 {
			return false
		}
	}
	ip := peerIP(r)
	return ip != nil && ip.IsLoopback()
}

// limitKey groups IPv6 addresses by /64: one host usually holds a whole /64 and could rotate through it.
func limitKey(ip string) string {
	p := net.ParseIP(ip)
	if p == nil || p.To4() != nil {
		return ip
	}
	return p.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

// isHTTPS reports whether the browser reached the panel over HTTPS, directly or through a trusted proxy. The last
// X-Forwarded-Proto counts: it's the one the proxy wrote.
func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	list := forwarded(r, "X-Forwarded-Proto")
	return fromProxy(r) && strings.EqualFold(strings.TrimSpace(list[len(list)-1]), "https")
}

// ---------- sessions ----------

type ctxUser struct {
	store.User
	token string
}

func (s *Server) user(r *http.Request) (ctxUser, bool) {
	c, err := r.Cookie(cookieName)
	if err != nil || c.Value == "" {
		return ctxUser{}, false
	}
	hash := auth.HashToken(c.Value)
	var out ctxUser
	ok := false
	s.App.Store.Read(func(st *store.State) {
		for _, se := range st.Sessions {
			if se.TokenHash == hash && time.Now().Before(se.ExpiresAt) {
				for _, u := range st.Users {
					if u.ID == se.UserID {
						out, ok = ctxUser{User: u, token: c.Value}, true
					}
				}
			}
		}
	})
	return out, ok
}

func (s *Server) newSession(w http.ResponseWriter, r *http.Request, userID string) error {
	token := auth.NewToken()
	now := time.Now().UTC()
	err := s.App.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		for _, se := range st.Sessions {
			if now.Before(se.ExpiresAt) {
				kept = append(kept, se)
			}
		}
		st.Sessions = append(kept, store.Session{TokenHash: auth.HashToken(token), UserID: userID, ExpiresAt: now.Add(sessionTTL), CreatedAt: now, IP: clientIP(r)})
		return nil
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: isHTTPS(r), MaxAge: int(sessionTTL.Seconds())})
	return nil
}

func (s *Server) endSessions(userID, exceptHash string) {
	_ = s.App.Store.Update(func(st *store.State) error {
		kept := st.Sessions[:0]
		for _, se := range st.Sessions {
			if se.UserID != userID || se.TokenHash == exceptHash {
				kept = append(kept, se)
			}
		}
		st.Sessions = kept
		return nil
	})
}

// ---------- middleware ----------

type handler func(w http.ResponseWriter, r *http.Request, u ctxUser) error

// sameOrigin is the CSRF check for state-changing requests.
func sameOrigin(r *http.Request) bool {
	if r.Header.Get("X-LatchAdmin") != "1" {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" {
		o = strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://")
		return strings.EqualFold(o, r.Host)
	}
	return true
}

// Access levels for api(): public needs no session, signedIn any session, anything else is a permission.
const (
	public   = "-"
	signedIn = ""
)

// api wraps a handler with the CSRF check and, unless public, a session holding perm.
func (s *Server) api(perm string, h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if perm == public {
			r.Body = http.MaxBytesReader(w, r.Body, maxPublicBody)
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			writeErr(w, fail(403, "csrf", "Request blocked: it didn't come from the panel."))
			return
		}
		var u ctxUser
		if perm != public {
			var ok bool
			if u, ok = s.user(r); !ok {
				writeErr(w, errUnauthorized)
				return
			}
			if perm != signedIn && !perms.Has(u.Permissions, perm) {
				writeErr(w, errForbidden)
				return
			}
			// Per-server access: a server the user can't access answers as if it didn't exist.
			if id := r.PathValue("id"); id != "" && strings.HasPrefix(r.URL.Path, "/api/servers/") && !u.CanServer(id) {
				writeErr(w, errNotFound)
				return
			}
			timeBody(w, r, bodyTime)
		}
		if err := h(w, r, u); err != nil {
			writeErr(w, err)
		}
	}
}
