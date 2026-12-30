// Package players keeps what the panel knows about a server's players: the whitelist and its requests, bans,
// warnings, reports, staff notes, the queue's priority list and everyone seen on the server. Each server has one JSON file (<dir>/<serverID>.json), written like the
// panel's own state: to a temporary file, flushed to disk and renamed over it, with the copy from before the last
// change kept as .bak. Joins, leaves and admin actions go to a log next to it (<serverID>-log.jsonl), rotated to .1
// at 10 MB.
package players

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Limits on what a book keeps. Requests beyond MaxRequests drop the oldest; lifted and expired bans, warnings and
// players not seen for the longest go first when their lists grow past these.
const (
	MaxRequests = 100
	maxBans     = 2000
	maxWarnings = 2000
	maxSeen     = 20000
	maxNames    = 10
	// maxIdents caps the index of reported identifiers; past it the ones reported longest ago go first.
	maxIdents = 60000
	// maxIdentAccounts is how many accounts an index entry keeps: two already show that the value is shared.
	maxIdentAccounts = 4
)

// TrustSessions is how many sessions in a row an identifier must be reported for an account, by no other account,
// before the panel trusts it enough to pre-select it for a ban.
const TrustSessions = 3

// Field limits for text that admins type or the game reports.
const (
	MaxReason = 200
	MaxNote   = 200
	MaxName   = 64
	MaxHours  = 8760
	maxIdent  = 128
)

// ErrNotFound means the player, request, ban or warning isn't in the book.
var ErrNotFound = errors.New("not found")

// Book is everything kept for one server.
type Book struct {
	Whitelist Whitelist        `json:"whitelist"`
	Requests  []Request        `json:"requests"`           // newest first
	Bans      []Ban            `json:"bans"`               // oldest first
	Warnings  []Warning        `json:"warnings"`           // oldest first
	Players   map[string]*Seen `json:"players"`            // by accountId
	Reports   []Report         `json:"reports,omitempty"`  // oldest first
	Notes     []Note           `json:"notes,omitempty"`    // oldest first
	Priority  []Entry          `json:"priority,omitempty"` // who goes ahead in the connection queue
	// Idents remembers which accounts reported each identifier ("steamId:7656…"), so a value another account also
	// reported (a faked one, or a shared machine) isn't trusted for a ban.
	Idents map[string]*IdentSeen `json:"idents,omitempty"`
	// BanResets is when an account was last banned by a ban the full list has dropped since, for the accounts that
	// still have a warning from before it: an automatic ban doesn't count those warnings again.
	BanResets map[string]time.Time `json:"banResets,omitempty"`
}

// IdentSeen is one reported identifier in the index: the accounts that reported it (at most a few) and when it was
// last reported.
type IdentSeen struct {
	Accounts []string  `json:"accounts"`
	LastAt   time.Time `json:"lastAt"`
}

// Whitelist lets only the listed accounts join while On. With AdminsOnly on top, the list isn't used either: only
// linked admins get in. On stays set then, so a LatchAdmin from before AdminsOnly (0.5.0) that reads this file keeps
// the server closed to everyone but the list and the admins instead of opening it.
type Whitelist struct {
	On         bool    `json:"on"`
	AdminsOnly bool    `json:"adminsOnly,omitempty"`
	Entries    []Entry `json:"entries"`
}

// JoinMode is who can join a server. Linked admins get in with every mode, banned players with none.
type JoinMode string

const (
	JoinEveryone  JoinMode = "everyone"
	JoinAdmins    JoinMode = "admins"
	JoinWhitelist JoinMode = "whitelist"
)

// ValidJoinMode reports whether m is one of the join modes.
func ValidJoinMode(m JoinMode) bool {
	return m == JoinEveryone || m == JoinAdmins || m == JoinWhitelist
}

// Mode returns who can join.
func (w Whitelist) Mode() JoinMode {
	switch {
	case !w.On:
		return JoinEveryone
	case w.AdminsOnly:
		return JoinAdmins
	}
	return JoinWhitelist
}

// SetMode changes who can join. The list itself stays as it is.
func (w *Whitelist) SetMode(m JoinMode) {
	w.On, w.AdminsOnly = m != JoinEveryone, m == JoinAdmins
}

// Entry is one account on the whitelist or the queue's priority list.
type Entry struct {
	AccountID string    `json:"accountId"`
	Name      string    `json:"name"`
	Note      string    `json:"note,omitempty"`
	AddedBy   string    `json:"addedBy"`
	AddedAt   time.Time `json:"addedAt"`
}

// Request is a player the whitelist turned away; an admin approves or denies it. Tries counts the attempts.
type Request struct {
	AccountID   string    `json:"accountId"`
	Name        string    `json:"name"`
	DiscordName string    `json:"discordName,omitempty"`
	Tries       int       `json:"tries"`
	FirstAt     time.Time `json:"firstAt"`
	LastAt      time.Time `json:"lastAt"`
}

// IDs are the identifiers besides accountId that the game reports for a player. The client reports them, so they can
// be faked: bans match on them too (faking one only gets the faker turned away), nothing else trusts them.
type IDs struct {
	SteamID    string `json:"steamId,omitempty"`
	DiscordID  string `json:"discordId,omitempty"`
	HardwareID string `json:"hardwareId,omitempty"`
}

// Merge fills the empty identifiers of ids from o.
func (ids IDs) Merge(o IDs) IDs {
	if ids.SteamID == "" {
		ids.SteamID = o.SteamID
	}
	if ids.DiscordID == "" {
		ids.DiscordID = o.DiscordID
	}
	if ids.HardwareID == "" {
		ids.HardwareID = o.HardwareID
	}
	return ids
}

// Clean drops placeholder and malformed identifiers.
func (ids IDs) Clean() IDs {
	return IDs{SteamID: CleanIdent(ids.SteamID), DiscordID: CleanIdent(ids.DiscordID), HardwareID: CleanIdent(ids.HardwareID)}
}

// IdentKinds are the kinds of identifier besides accountId, as the game and the API name them.
var IdentKinds = []string{"steamId", "discordId", "hardwareId"}

// ValidKind reports whether kind is one of IdentKinds.
func ValidKind(kind string) bool { return slices.Contains(IdentKinds, kind) }

// Get returns the identifier of a kind ("" for an unknown kind).
func (ids IDs) Get(kind string) string {
	switch kind {
	case "steamId":
		return ids.SteamID
	case "discordId":
		return ids.DiscordID
	case "hardwareId":
		return ids.HardwareID
	}
	return ""
}

// Set changes the identifier of a kind; an unknown kind is ignored.
func (ids *IDs) Set(kind, v string) {
	switch kind {
	case "steamId":
		ids.SteamID = v
	case "discordId":
		ids.DiscordID = v
	case "hardwareId":
		ids.HardwareID = v
	}
}

// IdentRef names one identifier: a kind and its value.
type IdentRef struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// Ident is a known identifier of an account with how far the panel trusts it. Sessions counts the sessions in a row
// it was reported in; SharedWithOthers says another account reported the same value. Trusted needs both:
// TrustSessions sessions and no other account.
type Ident struct {
	Kind             string `json:"kind"`
	Value            string `json:"value"`
	Sessions         int    `json:"sessions"`
	Trusted          bool   `json:"trusted"`
	SharedWithOthers bool   `json:"sharedWithOthers"`
}

// Ban keeps an account (and the other identifiers it had) off the server until Until, or for good when Until is
// zero. A lifted ban stays in the list with LiftedBy and LiftedAt. Auto marks a ban the server's warning rule made:
// By is then whoever gave the warning that reached it, not someone who chose to ban.
type Ban struct {
	ID        string `json:"id"`
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	IDs
	Reason   string    `json:"reason"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Until    time.Time `json:"until,omitzero"`
	LiftedBy string    `json:"liftedBy,omitempty"`
	LiftedAt time.Time `json:"liftedAt,omitzero"`
	Auto     bool      `json:"auto,omitempty"`
}

// Active reports whether the ban still keeps the player out at now.
func (b Ban) Active(now time.Time) bool {
	return b.LiftedAt.IsZero() && (b.Until.IsZero() || now.Before(b.Until))
}

// Warning is shown to the player in game until they acknowledge it (SeenAt).
type Warning struct {
	ID        string    `json:"id"`
	AccountID string    `json:"accountId"`
	Name      string    `json:"name"`
	Reason    string    `json:"reason"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
	SeenAt    time.Time `json:"seenAt,omitzero"`
}

// Seen is what's known about an account that played on the server.
type Seen struct {
	AccountID   string   `json:"accountId"`
	Name        string   `json:"name"`
	Names       []string `json:"names"` // the last 10 distinct names, newest first
	DiscordName string   `json:"discordName,omitempty"`
	IDs
	// Runs counts, per kind, the sessions in a row the current identifier was reported in.
	Runs        map[string]int `json:"runs,omitempty"`
	FirstAt     time.Time      `json:"firstAt"`
	LastAt      time.Time      `json:"lastAt"`
	Sessions    int            `json:"sessions"`
	PlaytimeSec int64          `json:"playtimeSec"`
}

// Player is a player as the game reports it.
type Player struct {
	AccountID   string `json:"accountId"`
	Name        string `json:"name"`
	DiscordName string `json:"discordName,omitempty"`
	IDs
}

var accountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// AccountID checks a game account id (32 hex characters) and returns it in lower case.
func AccountID(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	return s, accountRe.MatchString(s)
}

// Text trims s, drops control characters (line breaks too) and cuts it to max characters.
func Text(s string, max int) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > max {
		s = strings.TrimSpace(string([]rune(s)[:max]))
	}
	return s
}

// CleanIdent returns a reported identifier, or "" when it's empty, a placeholder ("0", "null", …) or malformed.
func CleanIdent(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxIdent {
		return ""
	}
	switch strings.ToLower(s) {
	case "0", "-", "-1", "null", "nil", "none", "undefined", "unknown", "false", "n/a":
		return ""
	}
	if strings.Trim(s, "0") == "" {
		return ""
	}
	for _, r := range s {
		if r <= 32 || r >= 127 {
			return ""
		}
	}
	// Compared case-insensitively everywhere (the resource lowercases too), so one value can't be two.
	return strings.ToLower(s)
}

// NewID returns a short random id with a prefix ("b" for bans, "w" for warnings, "r" for reports, "n" for notes).
func NewID(prefix string) string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// ---------- whitelist and requests ----------

// Whitelisted reports whether an account is on the whitelist.
func (b *Book) Whitelisted(accountID string) bool {
	return slices.ContainsFunc(b.Whitelist.Entries, func(e Entry) bool { return e.AccountID == accountID })
}

// WhitelistIDs returns the whitelisted accounts, sorted.
func (b *Book) WhitelistIDs() []string {
	out := make([]string, 0, len(b.Whitelist.Entries))
	for _, e := range b.Whitelist.Entries {
		out = append(out, e.AccountID)
	}
	sort.Strings(out)
	return out
}

// AddEntry puts an account on the whitelist (an existing entry is replaced) and drops its request.
func (b *Book) AddEntry(e Entry) {
	b.dropRequest(e.AccountID)
	for i := range b.Whitelist.Entries {
		if b.Whitelist.Entries[i].AccountID == e.AccountID {
			b.Whitelist.Entries[i] = e
			return
		}
	}
	b.Whitelist.Entries = append(b.Whitelist.Entries, e)
}

// RemoveEntry takes an account off the whitelist.
func (b *Book) RemoveEntry(accountID string) (Entry, error) {
	for i, e := range b.Whitelist.Entries {
		if e.AccountID == accountID {
			b.Whitelist.Entries = slices.Delete(b.Whitelist.Entries, i, i+1)
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

// AddRequest records a player the whitelist turned away: a new request goes first, a repeated one counts a try and
// moves to the front. Whitelisted accounts get none.
func (b *Book) AddRequest(p Player, now time.Time) {
	if b.Whitelisted(p.AccountID) || b.BumpRequest(p, now) {
		return
	}
	r := Request{AccountID: p.AccountID, Name: p.Name, DiscordName: p.DiscordName, Tries: 1, FirstAt: now, LastAt: now}
	b.Requests = append([]Request{r}, b.Requests...)
	if len(b.Requests) > MaxRequests {
		b.Requests = b.Requests[:MaxRequests]
	}
}

// BumpRequest counts another try of an existing request (moving it to the front) and reports whether there was one.
func (b *Book) BumpRequest(p Player, now time.Time) bool {
	for i, x := range b.Requests {
		if x.AccountID != p.AccountID {
			continue
		}
		x.Tries++
		x.LastAt = now
		if p.Name != "" {
			x.Name = p.Name
		}
		if p.DiscordName != "" {
			x.DiscordName = p.DiscordName
		}
		if i > 0 {
			copy(b.Requests[1:i+1], b.Requests[:i])
		}
		b.Requests[0] = x
		return true
	}
	return false
}

// Request returns the request of an account.
func (b *Book) Request(accountID string) (Request, bool) {
	for _, r := range b.Requests {
		if r.AccountID == accountID {
			return r, true
		}
	}
	return Request{}, false
}

func (b *Book) dropRequest(accountID string) bool {
	n := len(b.Requests)
	b.Requests = slices.DeleteFunc(b.Requests, func(r Request) bool { return r.AccountID == accountID })
	return len(b.Requests) != n
}

// Approve puts a requesting account on the whitelist and removes the request.
func (b *Book) Approve(accountID, by string, now time.Time) (Entry, error) {
	r, ok := b.Request(accountID)
	if !ok {
		return Entry{}, ErrNotFound
	}
	e := Entry{AccountID: accountID, Name: r.Name, AddedBy: by, AddedAt: now}
	b.AddEntry(e)
	return e, nil
}

// Deny removes a request; the player can try again and shows up again.
func (b *Book) Deny(accountID string) (Request, error) {
	r, ok := b.Request(accountID)
	if !ok {
		return Request{}, ErrNotFound
	}
	b.dropRequest(accountID)
	return r, nil
}

// ---------- bans ----------

// AddBan stores a ban. Earlier active bans of the same account are lifted by it, so one account has one active ban.
// Past maxBans the oldest ban that ended is dropped; the warnings it reset stay reset (see BanResets).
func (b *Book) AddBan(ban Ban, now time.Time) {
	for i := range b.Bans {
		if x := &b.Bans[i]; x.AccountID == ban.AccountID && x.Active(now) {
			x.LiftedBy, x.LiftedAt = ban.By, now
		}
	}
	b.Bans = append(b.Bans, ban)
	for len(b.Bans) > maxBans {
		i := slices.IndexFunc(b.Bans, func(x Ban) bool { return !x.Active(now) })
		if i < 0 {
			break
		}
		b.keepReset(b.Bans[i])
		b.Bans = slices.Delete(b.Bans, i, i+1)
	}
}

// LiftBan ends a ban early.
func (b *Book) LiftBan(id, by string, now time.Time) (Ban, error) {
	for i := range b.Bans {
		if x := &b.Bans[i]; x.ID == id {
			if !x.Active(now) {
				return *x, errors.New("this ban isn't active anymore")
			}
			x.LiftedBy, x.LiftedAt = by, now
			return *x, nil
		}
	}
	return Ban{}, ErrNotFound
}

// ActiveBans returns the bans in force at now, oldest first.
func (b *Book) ActiveBans(now time.Time) []Ban {
	out := []Ban{}
	for _, x := range b.Bans {
		if x.Active(now) {
			out = append(out, x)
		}
	}
	return out
}

// BanOf returns the active ban of an account.
func (b *Book) BanOf(accountID string, now time.Time) (Ban, bool) {
	for i := len(b.Bans) - 1; i >= 0; i-- {
		if x := b.Bans[i]; x.AccountID == accountID && x.Active(now) {
			return x, true
		}
	}
	return Ban{}, false
}

// BansOf returns every ban of an account, newest first.
func (b *Book) BansOf(accountID string) []Ban {
	out := []Ban{}
	for i := len(b.Bans) - 1; i >= 0; i-- {
		if b.Bans[i].AccountID == accountID {
			out = append(out, b.Bans[i])
		}
	}
	return out
}

// ---------- warnings ----------

// AddWarning stores a warning.
func (b *Book) AddWarning(w Warning) {
	b.Warnings = append(b.Warnings, w)
	for len(b.Warnings) > maxWarnings {
		i := slices.IndexFunc(b.Warnings, func(x Warning) bool { return !x.SeenAt.IsZero() })
		if i < 0 {
			i = 0
		}
		b.Warnings = slices.Delete(b.Warnings, i, i+1)
	}
}

// WarningsOf returns an account's warnings, newest first.
func (b *Book) WarningsOf(accountID string) []Warning {
	out := []Warning{}
	for i := len(b.Warnings) - 1; i >= 0; i-- {
		if b.Warnings[i].AccountID == accountID {
			out = append(out, b.Warnings[i])
		}
	}
	return out
}

// Unseen returns an account's warnings not acknowledged yet, oldest first.
func (b *Book) Unseen(accountID string) []Warning {
	var out []Warning
	for _, w := range b.Warnings {
		if w.AccountID == accountID && w.SeenAt.IsZero() {
			out = append(out, w)
		}
	}
	return out
}

// SeeWarning marks a warning as acknowledged by its player. It reports whether it changed anything.
func (b *Book) SeeWarning(id, accountID string, now time.Time) bool {
	for i := range b.Warnings {
		if w := &b.Warnings[i]; w.ID == id && w.AccountID == accountID && w.SeenAt.IsZero() {
			w.SeenAt = now
			return true
		}
	}
	return false
}

// ---------- players seen ----------

// See records a player on the server at now; join counts a new session.
func (b *Book) See(p Player, join bool, now time.Time) *Seen {
	if b.Players == nil {
		b.Players = map[string]*Seen{}
	}
	s := b.Players[p.AccountID]
	if s == nil {
		s = &Seen{AccountID: p.AccountID, FirstAt: now}
		b.Players[p.AccountID] = s
		b.pruneSeen()
	}
	if p.Name != "" {
		s.Name = p.Name
		s.Names = append([]string{p.Name}, slices.DeleteFunc(s.Names, func(n string) bool { return n == p.Name })...)
		if len(s.Names) > maxNames {
			s.Names = s.Names[:maxNames]
		}
	}
	if p.DiscordName != "" {
		s.DiscordName = p.DiscordName
	}
	ids := p.IDs.Clean()
	for _, kind := range IdentKinds {
		v := ids.Get(kind)
		if v == "" {
			// not reported this time (a game or client without it): neither counts nor breaks the run
			continue
		}
		if s.Runs == nil {
			s.Runs = map[string]int{}
		}
		switch {
		case s.IDs.Get(kind) != v:
			// a new value starts over; seen mid-session (not at a join) it hasn't had a session yet
			s.Runs[kind] = 0
			if join {
				s.Runs[kind] = 1
			}
		case join:
			s.Runs[kind]++
		}
		s.IDs.Set(kind, v)
		b.noteIdent(kind, v, p.AccountID, now)
	}
	s.LastAt = now
	if join {
		s.Sessions++
	}
	return s
}

func identKey(kind, v string) string { return kind + ":" + v }

// noteIdent records that an account reported an identifier.
func (b *Book) noteIdent(kind, v, accountID string, now time.Time) {
	if b.Idents == nil {
		b.Idents = map[string]*IdentSeen{}
	}
	k := identKey(kind, v)
	e := b.Idents[k]
	if e == nil {
		e = &IdentSeen{}
		b.Idents[k] = e
		defer b.pruneIdents()
	}
	e.LastAt = now
	if !slices.Contains(e.Accounts, accountID) && len(e.Accounts) < maxIdentAccounts {
		e.Accounts = append(e.Accounts, accountID)
	}
}

// pruneIdents drops the tenth of the index reported longest ago once it grows past maxIdents.
func (b *Book) pruneIdents() {
	if len(b.Idents) <= maxIdents {
		return
	}
	keys := make([]string, 0, len(b.Idents))
	for k := range b.Idents {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return b.Idents[keys[i]].LastAt.Before(b.Idents[keys[j]].LastAt) })
	for _, k := range keys[:len(keys)-maxIdents*9/10] {
		delete(b.Idents, k)
	}
}

// FillIdents builds the index from the players seen, for a book written before it existed. It does nothing when the
// index is already there.
func (b *Book) FillIdents() {
	if b.Idents != nil {
		return
	}
	for acc, s := range b.Players {
		for _, kind := range IdentKinds {
			if v := s.IDs.Get(kind); v != "" {
				b.noteIdent(kind, v, acc, s.LastAt)
			}
		}
	}
}

// SharedWithOthers reports whether an account other than accountID reported the identifier.
func (b *Book) SharedWithOthers(kind, v, accountID string) bool {
	e := b.Idents[identKey(kind, v)]
	if e == nil {
		return false
	}
	return slices.ContainsFunc(e.Accounts, func(a string) bool { return a != accountID })
}

// IdentsOf returns the identifiers last reported for an account, with how far each is trusted. Empty, never nil, for
// an account never seen or without any.
func (b *Book) IdentsOf(accountID string) []Ident {
	out := []Ident{}
	s := b.Players[accountID]
	if s == nil {
		return out
	}
	for _, kind := range IdentKinds {
		v := s.IDs.Get(kind)
		if v == "" {
			continue
		}
		id := Ident{Kind: kind, Value: v, Sessions: s.Runs[kind], SharedWithOthers: b.SharedWithOthers(kind, v, accountID)}
		id.Trusted = id.Sessions >= TrustSessions && !id.SharedWithOthers
		out = append(out, id)
	}
	return out
}

// AddPlaytime adds time played to an account.
func (b *Book) AddPlaytime(accountID string, d time.Duration, now time.Time) {
	if s := b.Players[accountID]; s != nil && d > 0 {
		s.PlaytimeSec += int64(d / time.Second)
		s.LastAt = now
	}
}

func (b *Book) pruneSeen() {
	if len(b.Players) <= maxSeen {
		return
	}
	var oldest string
	var at time.Time
	for id, s := range b.Players {
		if oldest == "" || s.LastAt.Before(at) {
			oldest, at = id, s.LastAt
		}
	}
	delete(b.Players, oldest)
}

// SeenCopy returns a copy of what's known about an account.
func (b *Book) SeenCopy(accountID string) (Seen, bool) {
	s := b.Players[accountID]
	if s == nil {
		return Seen{}, false
	}
	c := *s
	c.Names = append([]string{}, s.Names...)
	if s.Runs != nil {
		c.Runs = make(map[string]int, len(s.Runs))
		for k, v := range s.Runs {
			c.Runs[k] = v
		}
	}
	return c, true
}

// NameOf returns the last known name of an account ("" when unknown).
func (b *Book) NameOf(accountID string) string {
	if s := b.Players[accountID]; s != nil {
		return s.Name
	}
	for _, e := range b.Whitelist.Entries {
		if e.AccountID == accountID {
			return e.Name
		}
	}
	if r, ok := b.Request(accountID); ok {
		return r.Name
	}
	for _, e := range b.Priority {
		if e.AccountID == accountID {
			return e.Name
		}
	}
	return ""
}
