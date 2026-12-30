package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/notify"
	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// Player actions shared by the panel's Players tab and the in-game admin menu. Each one changes the server's player
// book, writes the player log and the panel's audit log, and wakes the server's resource so the game sees it at once.

// Actor is who does a player action: a panel user, in the panel (Source "panel") or in game through their linked
// account (Source "game", AccountID set), or a script on the server (Source "script", Script set, User "script
// <label>"). A script is no panel user: it ranks below all of them.
type Actor struct {
	User      string
	UserID    string // the panel user's id; found by User when empty
	AccountID string
	Source    string
	Script    string
}

// ScriptActor is a server script acting through the resource, by the label it gave.
func ScriptActor(label string) Actor {
	return Actor{User: "script " + label, Script: label, Source: players.SourceScript}
}

// source is where the action came from, as commands to the resource name it.
func (by Actor) source() string {
	if by.Source == "" {
		return players.SourcePanel
	}
	return by.Source
}

func (by Actor) log(e players.LogEntry) players.LogEntry {
	e.Source, e.Actor, e.ActorID = by.Source, by.User, by.AccountID
	if e.Source == "" {
		e.Source = players.SourcePanel
	}
	return e
}

func (a *App) audit(by Actor, action, server string, detail map[string]string) {
	if by.Source == players.SourceGame || by.Source == players.SourceScript {
		if detail == nil {
			detail = map[string]string{}
		}
		detail["via"] = by.Source
	}
	a.Store.Audit(by.User, action, server, detail)
}

// errInput is an error in what the admin entered; the message tells them what to fix.
type errInput struct{ msg string }

func (e *errInput) Error() string { return e.msg }

// IsInput reports whether err is about the admin's input (shown as is, with status 400).
func IsInput(err error) bool {
	var e *errInput
	return errors.As(err, &e)
}

func inputf(format string, a ...any) error { return &errInput{fmt.Sprintf(format, a...)} }

// ErrProtected refuses an action on the game account of a panel user the actor doesn't outrank.
var ErrProtected = errors.New("this player is linked to a panel user with rights you don't have, so you can't do that to them")

// ErrProtectedIdent refuses a ban carrying an identifier that such a protected player has also reported.
var ErrProtectedIdent = fmt.Errorf("%w (one of the picked IDs was also reported by their game account; untick it)", ErrProtected)

// userOf returns the panel user acting. A script is none.
func (a *App) userOf(by Actor) (store.User, bool) {
	var found store.User
	ok := false
	if by.Script != "" || by.Source == players.SourceScript {
		return found, false
	}
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if (by.UserID != "" && u.ID == by.UserID) || (by.UserID == "" && strings.EqualFold(u.Username, by.User)) {
				found, ok = u, true
			}
		}
	})
	return found, ok
}

// guardTarget refuses an action on a game account linked to a panel user the actor doesn't outrank (see
// store.User.Outranks). Acting on your own account is fine.
func (a *App) guardTarget(id string, by Actor, accountID string) error {
	actor, ok := a.userOf(by)
	var target store.User
	linked := false
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			// Only users with access to this server have a rank here; anyone else is a player like any other on it.
			if u.GameAccountID == accountID && u.CanServer(id) {
				target, linked = u, true
			}
		}
	})
	if !linked || (ok && (target.ID == actor.ID || actor.Outranks(target))) {
		return nil
	}
	return ErrProtected
}

// guardIdents refuses a ban whose Steam, Discord or hardware ID some account the actor may not act on has also
// reported: otherwise banning a low account with a higher user's identifier would lock that user out.
func (a *App) guardIdents(id string, by Actor, ids players.IDs) error {
	var accounts []string
	err := a.Players.Read(id, func(b *players.Book) {
		for _, kind := range []string{"steamId", "discordId", "hardwareId"} {
			v := ids.Get(kind)
			if v == "" {
				continue
			}
			if e := b.Idents[kind+":"+v]; e != nil {
				accounts = append(accounts, e.Accounts...)
			}
		}
	})
	if err != nil {
		return err
	}
	for _, acc := range accounts {
		if a.guardTarget(id, by, acc) != nil {
			return ErrProtectedIdent
		}
	}
	return nil
}

func reason(s string) (string, error) {
	r := players.Text(s, players.MaxReason+1)
	if r == "" {
		return "", inputf("Write a reason.")
	}
	if len([]rune(r)) > players.MaxReason {
		return "", inputf("Keep the reason under %d characters.", players.MaxReason)
	}
	return r, nil
}

func account(s string) (string, error) {
	id, ok := players.AccountID(s)
	if !ok {
		return "", inputf("That isn't an account id: it has 32 characters, 0-9 and a-f.")
	}
	return id, nil
}

func (a *App) serverName(id string) (store.Server, error) {
	sv, ok := a.Store.Server(id)
	if !ok {
		return sv, store.ErrNotFound
	}
	return sv, nil
}

// nameOf returns the best known name of an account on a server.
func (a *App) nameOf(id, accountID string) string {
	if p, ok := a.OnlinePlayerOf(id, accountID); ok && p.Name != "" {
		return p.Name
	}
	name := ""
	_ = a.Players.Read(id, func(b *players.Book) { name = b.NameOf(accountID) })
	return name
}

// KickPlayer removes an online player from the server, showing them the reason.
func (a *App) KickPlayer(id string, by Actor, accountID, why string) error {
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	if accountID, err = account(accountID); err != nil {
		return err
	}
	if why, err = reason(why); err != nil {
		return err
	}
	if err := a.guardTarget(id, by, accountID); err != nil {
		return err
	}
	p, ok := a.OnlinePlayerOf(id, accountID)
	if !ok {
		return inputf("That player isn't online.")
	}
	text := fill(textsFor(sv.NoticeLang)["kicked"], map[string]string{"reason": why})
	a.game.pushCommand(id, Command{ID: newNoticeID(), Type: "kick", AccountID: accountID, Reason: text, Why: why, By: by.User, Source: by.source()})
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "kick", Target: p.Name, TargetID: accountID, Detail: why}))
	a.audit(by, "player.kick", sv.Name, map[string]string{"player": p.Name, "accountId": accountID, "reason": why})
	a.notifyModeration(sv, "player.kick", "", p.Name, "log", byField(by.User), reasonField(why))
	return nil
}

// Warned is a stored warning, with the automatic ban it led to (nil for none).
type Warned struct {
	players.Warning
	Ban *players.Ban
}

// BanUntil is when the automatic ban ends as RFC 3339, "" without one or for a permanent ban.
func (w Warned) BanUntil() string {
	if w.Ban == nil {
		return ""
	}
	return untilText(*w.Ban)
}

// WarnPlayer stores a warning. An online player sees it at once, an offline one when they next join; they must
// acknowledge it. When the server bans players by their number of warnings and this one reaches it, the player is
// banned too, whether or not the author may ban: the owner set the rule. Someone already banned isn't banned again, so
// the rule can't shorten a ban.
func (a *App) WarnPlayer(id string, by Actor, accountID, why string) (Warned, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return Warned{}, err
	}
	if accountID, err = account(accountID); err != nil {
		return Warned{}, err
	}
	if why, err = reason(why); err != nil {
		return Warned{}, err
	}
	if err := a.guardTarget(id, by, accountID); err != nil {
		return Warned{}, err
	}
	now := time.Now().UTC()
	w := Warned{Warning: players.Warning{ID: players.NewID("w"), AccountID: accountID, Name: a.nameOf(id, accountID), Reason: why, By: by.User, At: now}}
	// In one change with the warning, so two warnings at once can't ban twice.
	if err := a.Players.Update(id, func(b *players.Book) error {
		b.AddWarning(w.Warning)
		w.Ban = autoBan(sv, b, w.Warning)
		if w.Ban != nil {
			b.AddBan(*w.Ban, now)
		}
		return nil
	}); err != nil {
		w.Ban = nil
		return w, err
	}
	if _, online := a.OnlinePlayerOf(id, accountID); online {
		a.game.pushCommand(id, Command{ID: newNoticeID(), Type: "warn", AccountID: accountID, WarnID: w.ID, Reason: why, By: by.User, Source: by.source()})
		a.nudge(id)
	}
	a.Players.Log(id, by.log(players.LogEntry{Action: "warn", Target: w.Name, TargetID: accountID, Detail: why}))
	a.audit(by, "player.warn", sv.Name, map[string]string{"player": w.Name, "accountId": accountID, "reason": why})
	a.notifyModeration(sv, "player.warn", "", w.Name, "log", byField(by.User), reasonField(why))
	if w.Ban != nil {
		a.banned(sv, by, *w.Ban, sv.AutoBan.Hours, true)
	}
	return w, nil
}

// autoBan returns the ban a new warning (already in the book) leads to under the server's rule, nil for none.
func autoBan(sv store.Server, b *players.Book, w players.Warning) *players.Ban {
	rule := sv.AutoBan
	if rule.Warnings < store.MinAutoBanWarnings {
		return nil
	}
	if _, already := b.BanOf(w.AccountID, w.At); already {
		return nil
	}
	var since time.Time
	if rule.Days > 0 {
		since = w.At.AddDate(0, 0, -rule.Days)
	}
	n := b.WarningsSinceBan(w.AccountID, since)
	if n < rule.Warnings {
		return nil
	}
	why := players.Text(fill(autoBanText(sv.NoticeLang), map[string]string{"count": fmt.Sprint(n), "reason": w.Reason}), players.MaxReason)
	ban := newBan(w.AccountID, w.Name, why, w.By, players.IDs{}, rule.Hours, w.At)
	ban.Auto = true
	return &ban
}

// BanInput is a new ban. Hours 0 bans for good. A missing name is filled from what the panel knows about the account.
// Idents are the other identifiers the ban also covers, as the admin picked them: only those, nothing is added.
type BanInput struct {
	AccountID string
	Name      string
	Reason    string
	Hours     int
	Idents    []players.IdentRef
}

// MaxBanIdents is the most identifiers a ban takes besides the account (one of each kind).
const MaxBanIdents = 3

// banIdents checks the identifiers picked for a ban: a known kind, a usable value, one value per kind. The value
// doesn't have to be one the panel has seen.
func banIdents(refs []players.IdentRef) (players.IDs, error) {
	var ids players.IDs
	if len(refs) > MaxBanIdents {
		return ids, inputf("A ban covers at most one Steam, Discord and hardware ID.")
	}
	for _, r := range refs {
		kind := strings.TrimSpace(r.Kind)
		if !players.ValidKind(kind) {
			return ids, inputf("%q isn't a kind of identifier: use steamId, discordId or hardwareId.", players.Text(r.Kind, 20))
		}
		v := players.CleanIdent(r.Value)
		if v == "" {
			return ids, inputf("%q isn't a usable identifier: up to 128 characters without spaces, and not a placeholder like 0.", players.Text(r.Value, 40))
		}
		if cur := ids.Get(kind); cur != "" && cur != v {
			return ids, inputf("Pick one value per kind of identifier.")
		}
		ids.Set(kind, v)
	}
	return ids, nil
}

// BanPlayer bans an account (and the other identifiers picked) and kicks it when it's online.
func (a *App) BanPlayer(id string, by Actor, in BanInput) (players.Ban, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Ban{}, err
	}
	acc, err := account(in.AccountID)
	if err != nil {
		return players.Ban{}, err
	}
	why, err := reason(in.Reason)
	if err != nil {
		return players.Ban{}, err
	}
	if in.Hours < 0 || in.Hours > players.MaxHours {
		return players.Ban{}, inputf("A ban lasts 1 to %d hours, or 0 for a permanent ban.", players.MaxHours)
	}
	ids, err := banIdents(in.Idents)
	if err != nil {
		return players.Ban{}, err
	}
	if err := a.guardTarget(id, by, acc); err != nil {
		return players.Ban{}, err
	}
	if err := a.guardIdents(id, by, ids); err != nil {
		return players.Ban{}, err
	}
	now := time.Now().UTC()
	ban := newBan(acc, players.Text(in.Name, players.MaxName), why, by.User, ids, in.Hours, now)
	if online, ok := a.OnlinePlayerOf(id, acc); ok && ban.Name == "" {
		ban.Name = online.Name
	}
	err = a.Players.Update(id, func(b *players.Book) error {
		if ban.Name == "" {
			ban.Name = b.NameOf(acc)
		}
		b.AddBan(ban, now)
		return nil
	})
	if err != nil {
		return ban, err
	}
	a.banned(sv, by, ban, in.Hours, false)
	return ban, nil
}

func newBan(accountID, name, why, by string, ids players.IDs, hours int, now time.Time) players.Ban {
	ban := players.Ban{ID: players.NewID("b"), AccountID: accountID, Name: name, IDs: ids, Reason: why, By: by, At: now}
	if hours > 0 {
		ban.Until = now.Add(time.Duration(hours) * time.Hour)
	}
	return ban
}

// banned carries out a ban that was just stored: it kicks the player when they're online, wakes the resource, and
// writes the logs and the Discord message. auto marks a ban the warning rule made. For a warning from the game the
// resource learns of the ban from the warning's answer.
func (a *App) banned(sv store.Server, by Actor, ban players.Ban, hours int, auto bool) {
	if _, online := a.OnlinePlayerOf(sv.ID, ban.AccountID); online {
		cb := &CommandBan{ID: ban.ID, Reason: ban.Reason, Hours: hours, Until: untilText(ban), Auto: auto}
		a.game.pushCommand(sv.ID, Command{ID: newNoticeID(), Type: "kick", AccountID: ban.AccountID, Reason: banText(sv.NoticeLang, ban), By: by.User, Source: by.source(), Ban: cb})
	}
	a.nudge(sv.ID)
	length := "permanent"
	if hours > 0 {
		length = fmt.Sprintf("%dh", hours)
	}
	detail := map[string]string{"player": ban.Name, "accountId": ban.AccountID, "reason": ban.Reason, "hours": fmt.Sprint(hours)}
	if auto {
		// The panel and the in-game menu read this marker in the player log's detail: "24h, automatic: <reason>".
		length += ", automatic"
		detail["automatic"] = "true"
	}
	a.Players.Log(sv.ID, by.log(players.LogEntry{Action: "ban", Target: ban.Name, TargetID: ban.AccountID, Detail: length + ": " + ban.Reason}))
	for _, kind := range players.IdentKinds {
		if v := ban.IDs.Get(kind); v != "" {
			detail[kind] = v
		}
	}
	a.audit(by, "player.ban", sv.Name, detail)
	a.notifyBan(sv, ban, hours, auto)
}

// untilText is when a ban ends as RFC 3339, "" for a permanent ban.
func untilText(b players.Ban) string {
	if b.Until.IsZero() {
		return ""
	}
	return b.Until.UTC().Format(time.RFC3339)
}

// banText is what a banned player sees, in the server's language.
func banText(lang string, b players.Ban) string {
	t := textsFor(lang)
	if b.Until.IsZero() {
		return fill(t["banned"], map[string]string{"reason": b.Reason})
	}
	return fill(t["bannedUntil"], map[string]string{"reason": b.Reason, "until": b.Until.UTC().Format("2006-01-02 15:04") + " UTC"})
}

// LiftBan ends a ban early.
func (a *App) LiftBan(id string, by Actor, banID string) (players.Ban, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Ban{}, err
	}
	var ban players.Ban
	err = a.Players.Update(id, func(b *players.Book) error {
		var err error
		ban, err = b.LiftBan(strings.TrimSpace(banID), by.User, time.Now().UTC())
		if errors.Is(err, players.ErrNotFound) {
			return store.ErrNotFound
		}
		if err != nil {
			return inputf("This ban isn't active anymore.")
		}
		return nil
	})
	if err != nil {
		return ban, err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "unban", Target: ban.Name, TargetID: ban.AccountID, Detail: ban.Reason}))
	a.audit(by, "player.unban", sv.Name, map[string]string{"player": ban.Name, "accountId": ban.AccountID, "ban": ban.ID})
	a.notifyModeration(sv, "player.unban", "", ban.Name, "bans", byField(by.User), notify.Field{Label: "f.banReason", Value: notify.Plain(ban.Reason)})
	return ban, nil
}

// SetJoinMode changes who can join a server: everyone, only linked admins, or the whitelist (and linked admins).
// Players who are online stay.
func (a *App) SetJoinMode(id string, by Actor, mode players.JoinMode) error {
	if !players.ValidJoinMode(mode) {
		return inputf("Pick who can join: everyone, admins or whitelist.")
	}
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	changed := false
	if err := a.Players.Update(id, func(b *players.Book) error {
		changed = b.Whitelist.Mode() != mode
		b.Whitelist.SetMode(mode)
		return nil
	}); err != nil {
		return err
	}
	if !changed {
		return nil
	}
	a.nudge(id)
	action := "join." + string(mode)
	a.Players.Log(id, by.log(players.LogEntry{Action: action}))
	a.audit(by, action, sv.Name, nil)
	return nil
}

// WhitelistAdd puts an account on the whitelist (and drops its request).
func (a *App) WhitelistAdd(id string, by Actor, accountID, name, note string) (players.Entry, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Entry{}, err
	}
	e, err := a.listEntry(id, by, accountID, name, note)
	if err != nil {
		return e, err
	}
	if err := a.Players.Update(id, func(b *players.Book) error { b.AddEntry(e); return nil }); err != nil {
		return e, err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "whitelist.add", Target: e.Name, TargetID: e.AccountID, Detail: e.Note}))
	a.audit(by, "whitelist.add", sv.Name, map[string]string{"player": e.Name, "accountId": e.AccountID})
	return e, nil
}

// listEntry checks what an admin entered for the whitelist or the queue's priority list. A missing name is filled
// from what the panel knows about the account.
func (a *App) listEntry(id string, by Actor, accountID, name, note string) (players.Entry, error) {
	accountID, err := account(accountID)
	if err != nil {
		return players.Entry{}, err
	}
	name = players.Text(name, players.MaxName+1)
	note = players.Text(note, players.MaxNote+1)
	if len([]rune(name)) > players.MaxName {
		return players.Entry{}, inputf("Keep the name under %d characters.", players.MaxName)
	}
	if len([]rune(note)) > players.MaxNote {
		return players.Entry{}, inputf("Keep the note under %d characters.", players.MaxNote)
	}
	if name == "" {
		name = a.nameOf(id, accountID)
	}
	return players.Entry{AccountID: accountID, Name: name, Note: note, AddedBy: by.User, AddedAt: time.Now().UTC()}, nil
}

// WhitelistRemove takes an account off the whitelist.
func (a *App) WhitelistRemove(id string, by Actor, accountID string) error {
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	if accountID, err = account(accountID); err != nil {
		return err
	}
	var e players.Entry
	if err := a.Players.Update(id, func(b *players.Book) error {
		var err error
		if e, err = b.RemoveEntry(accountID); err != nil {
			return store.ErrNotFound
		}
		return nil
	}); err != nil {
		return err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "whitelist.remove", Target: e.Name, TargetID: accountID}))
	a.audit(by, "whitelist.remove", sv.Name, map[string]string{"player": e.Name, "accountId": accountID})
	return nil
}

// ApproveRequest puts a player the whitelist turned away on it.
func (a *App) ApproveRequest(id string, by Actor, accountID string) (players.Entry, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Entry{}, err
	}
	if accountID, err = account(accountID); err != nil {
		return players.Entry{}, err
	}
	var e players.Entry
	if err := a.Players.Update(id, func(b *players.Book) error {
		var err error
		if e, err = b.Approve(accountID, by.User, time.Now().UTC()); err != nil {
			return store.ErrNotFound
		}
		return nil
	}); err != nil {
		return e, err
	}
	a.nudge(id)
	a.Players.Log(id, by.log(players.LogEntry{Action: "request.approve", Target: e.Name, TargetID: accountID}))
	a.audit(by, "whitelist.approve", sv.Name, map[string]string{"player": e.Name, "accountId": accountID})
	return e, nil
}

// DenyRequest removes a whitelist request; the player shows up again if they try again.
func (a *App) DenyRequest(id string, by Actor, accountID string) error {
	sv, err := a.serverName(id)
	if err != nil {
		return err
	}
	if accountID, err = account(accountID); err != nil {
		return err
	}
	var r players.Request
	if err := a.Players.Update(id, func(b *players.Book) error {
		var err error
		if r, err = b.Deny(accountID); err != nil {
			return store.ErrNotFound
		}
		return nil
	}); err != nil {
		return err
	}
	a.Players.Log(id, by.log(players.LogEntry{Action: "request.deny", Target: r.Name, TargetID: accountID}))
	a.audit(by, "whitelist.deny", sv.Name, map[string]string{"player": r.Name, "accountId": accountID})
	return nil
}

// ---------- calls from the in-game menu ----------

// CallActor is the player the resource says made a call, taken from the server's own player object, or the script
// that asked for it through the resource's exports (Script, the label it gave; AccountID is empty then).
type CallActor struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Script    string `json:"script,omitempty"`
}

// scriptOps are the calls a script may make: moderation and announcements, never the lists, reports, notes or rights
// changes.
var scriptOps = map[string]bool{
	"announce": true, "kick": true, "warn": true, "ban": true, "unban": true, "whitelist.add": true, "whitelist.remove": true,
}

// scriptLabel is what a script may call itself in logs: 1 to 40 letters, digits, spaces and _ . : -, no space at
// either end.
var scriptLabel = regexp.MustCompile(`^[A-Za-z0-9_.:-]([A-Za-z0-9 _.:-]{0,38}[A-Za-z0-9_.:-])?$`)

// ValidScriptLabel reports whether s can name a script.
func ValidScriptLabel(s string) bool { return scriptLabel.MatchString(s) }

// CallResult answers a call. Code is a stable name for the error, for the menu to show its own text.
type CallResult struct {
	OK    bool   `json:"ok"`
	Data  any    `json:"data,omitempty"`
	Error string `json:"error,omitempty"`
	Code  string `json:"code,omitempty"`
}

func failed(code, msg string) CallResult { return CallResult{Error: msg, Code: code} }

// callPerms is the permission each call needs ("" = checked by the call itself).
var callPerms = map[string]string{
	"link": "", "announce": "console.write", "kick": "players.kick", "warn": "players.kick", "ban": "players.ban",
	"unban": "players.ban", "whitelist.set": "players.whitelist", "whitelist.add": "players.whitelist",
	"whitelist.remove": "players.whitelist", "request.approve": "players.whitelist", "request.deny": "players.whitelist",
	"lists": "", "history": "", "report": "", "reports": "players.reports", "report.claim": "players.reports",
	"report.close": "players.reports", "report.reopen": "players.reports", "note.add": "players.kick", "note.remove": "",
}

// gameActorOps are the calls a player makes from the game itself; the panel takes them only from a player its list
// says is on the server.
var gameActorOps = map[string]bool{
	"link": true, "announce": true, "kick": true, "warn": true, "ban": true, "unban": true, "whitelist.set": true,
	"whitelist.add": true, "whitelist.remove": true, "request.approve": true, "request.deny": true, "lists": true,
	"history": true, "report": true, "reports": true, "report.claim": true, "report.close": true, "report.reopen": true,
	"note.add": true, "note.remove": true,
}

// CallArgs are the arguments a call may carry.
type CallArgs struct {
	Code      string `json:"code"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	Hours     int    `json:"hours"`
	BanID     string `json:"banId"`
	Note      string `json:"note"`
	// Mode is who can join (whitelist.set).
	Mode players.JoinMode `json:"mode"`
	// Idents are the identifiers a ban also covers, as the admin picked them.
	Idents []players.IdentRef `json:"idents"`
	// Nearby are the players near a reporter (report).
	Nearby   []NearbyArg `json:"nearby"`
	ReportID string      `json:"reportId"`
	Outcome  string      `json:"outcome"`
	// Status is which reports to list (reports): open, closed or all.
	Status string `json:"status"`
	NoteID string `json:"noteId"`
}

// BridgeCall runs an admin action from the in-game menu. The error is only for a bad key or a resource that's off;
// everything else is in the result.
func (a *App) BridgeCall(key, op string, actor CallActor, rawArgs json.RawMessage) (CallResult, error) {
	sv, err := a.bridgeServer(key)
	if err != nil {
		return CallResult{}, err
	}
	id := sv.ID
	a.markSeen(id)
	a.game.mu.Lock()
	a.game.init()
	calls := a.game.calls
	a.game.mu.Unlock()
	if ok, _ := calls.Take(id); !ok {
		return failed("rateLimited", "Too many requests. Wait a moment."), nil
	}
	need, known := callPerms[op]
	if !known {
		return failed("unknownOp", "Unknown action."), nil
	}
	if actor.Script != "" {
		return a.scriptCall(sv, op, actor, rawArgs), nil
	}
	acc, ok := players.AccountID(actor.AccountID)
	if !ok {
		return failed("invalid", "The player's account id is missing."), nil
	}
	var args CallArgs
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return failed("invalid", "Invalid arguments."), nil
		}
	}
	if gameActorOps[op] {
		if _, online := a.OnlinePlayerOf(id, acc); !online {
			return failed("notOnline", "LatchAdmin doesn't see you on this server yet. Wait a moment and try again."), nil
		}
	}
	if op == "link" {
		return a.callLink(sv, acc, players.Text(actor.Name, players.MaxName), args.Code), nil
	}
	// The only call besides link that needs no panel user.
	if op == "report" {
		return a.callReport(sv, acc, players.Text(actor.Name, players.MaxName), args), nil
	}
	u, ok := a.linkedUser(acc)
	if !ok {
		return failed("notLinked", "Your game account isn't linked to a panel user."), nil
	}
	if !u.CanServer(id) || (need != "" && !perms.Has(u.Permissions, need)) {
		return failed("forbidden", "You don't have permission to do this."), nil
	}
	by := Actor{User: u.Username, UserID: u.ID, AccountID: acc, Source: players.SourceGame}
	return callAnswer(a.runCall(sv, u, by, op, args)), nil
}

// callAnswer turns an action's error into the answer's code and text.
func callAnswer(res CallResult, err error) CallResult {
	switch {
	case err == nil:
		return res
	case errors.Is(err, ErrProtected):
		return failed("protected", sentenceCase(err.Error()))
	case errors.Is(err, ErrNoteOwner):
		return failed("forbidden", sentenceCase(err.Error()))
	case IsInput(err):
		return failed("invalid", err.Error())
	case errors.Is(err, store.ErrNotFound):
		return failed("notFound", "Not found: it may have been removed meanwhile.")
	default:
		return failed("failed", err.Error())
	}
}

// scriptCall runs a call a server script made through the resource's exports. The script has no panel user: it may
// only moderate and announce, and ranks below every panel user (it can't kick, warn or ban an account linked to a
// panel user with access to this server, nor ban an identifier such an account reported).
func (a *App) scriptCall(sv store.Server, op string, actor CallActor, rawArgs json.RawMessage) CallResult {
	if actor.AccountID != "" {
		return failed("invalid", "A call comes from a player or a script, not both.")
	}
	if !ValidScriptLabel(actor.Script) {
		return failed("invalid", "A script's label is 1 to 40 letters, digits, spaces or _ . : - (no space at either end).")
	}
	if !scriptOps[op] {
		return failed("forbidden", "Scripts can't do this.")
	}
	var args CallArgs
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return failed("invalid", "Invalid arguments.")
		}
	}
	by := ScriptActor(actor.Script)
	return callAnswer(a.runCall(sv, store.User{Username: by.User}, by, op, args))
}

func (a *App) linkedUser(accountID string) (store.User, bool) {
	var found store.User
	ok := false
	a.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if u.GameAccountID == accountID {
				found, ok = u, true
			}
		}
	})
	return found, ok
}

func (a *App) callLink(sv store.Server, accountID, name, code string) CallResult {
	a.game.mu.Lock()
	a.game.init()
	fails, failsAcc := a.game.linkFails, a.game.linkFailsAcc
	a.game.mu.Unlock()
	if ok, _ := failsAcc.Take(accountID); !ok {
		return failed("rateLimited", "Too many wrong codes. Wait a few minutes.")
	}
	if ok, _ := fails.Take(sv.ID); !ok {
		failsAcc.Refund(accountID)
		return failed("rateLimited", "Too many wrong codes. Wait a few minutes.")
	}
	userID, ok := a.takeLinkCode(code)
	if !ok {
		return failed("badCode", "That code is wrong or expired. Make a new one in the panel (your account, In-game account).")
	}
	fails.Refund(sv.ID)
	failsAcc.Refund(accountID)
	u, err := a.LinkGame(userID, accountID, name)
	if err != nil {
		return failed("failed", "The panel user for this code is gone.")
	}
	a.Players.Log(sv.ID, players.LogEntry{Source: players.SourceGame, Actor: name, ActorID: accountID, Action: "link", Detail: u.Username})
	a.Store.Audit(u.Username, "game.link", sv.Name, map[string]string{"accountId": accountID, "player": name, "via": "game"})
	return CallResult{OK: true, Data: map[string]string{"user": u.Username}}
}

// ListsData answers the menu's "lists" call: the parts the user may see.
type ListsData struct {
	Whitelist *ListsWhitelist    `json:"whitelist,omitempty"`
	Requests  []players.Request  `json:"requests,omitempty"`
	Bans      []players.Ban      `json:"bans,omitempty"`
	Log       []players.LogEntry `json:"log,omitempty"`
	Reports   *ReportsInfo       `json:"reports,omitempty"`
}

// ListsWhitelist is who can join and the whitelist in a lists answer.
type ListsWhitelist struct {
	Mode    players.JoinMode `json:"mode"`
	Entries []players.Entry  `json:"entries"`
}

// HistoryData answers the menu's "history" call. Seen is null for an account never seen. Idents are the account's
// identifiers with how far each is trusted (for the ban form). A user with players.ban but not players.view gets
// only the identifiers.
type HistoryData struct {
	Seen     *players.Seen     `json:"seen"`
	Warnings []players.Warning `json:"warnings"`
	Bans     []players.Ban     `json:"bans"`
	Idents   []players.Ident   `json:"idents"`
	Notes    []players.Note    `json:"notes"`
}

func (a *App) runCall(sv store.Server, u store.User, by Actor, op string, args CallArgs) (CallResult, error) {
	id := sv.ID
	ok := CallResult{OK: true}
	switch op {
	case "announce":
		title, text := CleanNotice(args.Title, args.Text)
		if _, err := a.announce(id, title, text, u.Username, by.source()); err != nil {
			return ok, inputf("%s", sentenceCase(err.Error()))
		}
		a.Players.Log(id, by.log(players.LogEntry{Action: "announce", Detail: strings.TrimSpace(title + " " + text)}))
		a.audit(by, "server.announce", sv.Name, map[string]string{"title": title, "text": text})
		return ok, nil
	case "kick":
		return ok, a.KickPlayer(id, by, args.AccountID, args.Reason)
	case "warn":
		w, err := a.WarnPlayer(id, by, args.AccountID, args.Reason)
		data := map[string]any{"warnId": w.ID, "banned": w.Ban != nil, "until": w.BanUntil()}
		if w.Ban != nil {
			data["banId"], data["banReason"] = w.Ban.ID, w.Ban.Reason
		}
		ok.Data = data
		return ok, err
	case "ban":
		b, err := a.BanPlayer(id, by, BanInput{AccountID: args.AccountID, Name: args.Name, Reason: args.Reason, Hours: args.Hours, Idents: args.Idents})
		ok.Data = map[string]string{"banId": b.ID, "until": untilText(b)}
		return ok, err
	case "unban":
		b, err := a.LiftBan(id, by, args.BanID)
		ok.Data = map[string]string{"banId": b.ID, "accountId": b.AccountID, "name": b.Name}
		return ok, err
	case "whitelist.set":
		return ok, a.SetJoinMode(id, by, args.Mode)
	case "whitelist.add":
		_, err := a.WhitelistAdd(id, by, args.AccountID, args.Name, args.Note)
		return ok, err
	case "whitelist.remove":
		return ok, a.WhitelistRemove(id, by, args.AccountID)
	case "request.approve":
		_, err := a.ApproveRequest(id, by, args.AccountID)
		return ok, err
	case "request.deny":
		return ok, a.DenyRequest(id, by, args.AccountID)
	case "lists":
		canWL, canBan, canView := perms.Has(u.Permissions, "players.whitelist"), perms.Has(u.Permissions, "players.ban"), perms.Has(u.Permissions, "players.view")
		canReports := CanReports(u.Permissions)
		if !canWL && !canBan && !canView && !canReports && !perms.Has(u.Permissions, "players.kick") {
			return failed("forbidden", "You don't have permission to do this."), nil
		}
		var d ListsData
		now := time.Now()
		if err := a.Players.Read(id, func(b *players.Book) {
			if canWL {
				d.Whitelist = &ListsWhitelist{Mode: b.Whitelist.Mode(), Entries: append([]players.Entry{}, b.Whitelist.Entries...)}
				d.Requests = append([]players.Request{}, b.Requests...)
			}
			if canBan {
				d.Bans = b.ActiveBans(now)
			}
			if canReports {
				d.Reports = &ReportsInfo{On: sv.Reports, Open: b.OpenReports()}
			}
		}); err != nil {
			return ok, err
		}
		if canView {
			d.Log = a.Players.LogTail(id, players.LogQuery{Limit: 50})
		}
		ok.Data = d
		return ok, nil
	case "history":
		canView := perms.Has(u.Permissions, "players.view")
		if !canView && !perms.Has(u.Permissions, "players.ban") {
			return failed("forbidden", "You don't have permission to do this."), nil
		}
		acc, err := account(args.AccountID)
		if err != nil {
			return ok, err
		}
		d := HistoryData{Warnings: []players.Warning{}, Bans: []players.Ban{}, Notes: []players.Note{}}
		if err := a.Players.Read(id, func(b *players.Book) {
			d.Idents = b.IdentsOf(acc)
			if !canView {
				return
			}
			if s, found := b.SeenCopy(acc); found {
				d.Seen = &s
			}
			d.Warnings, d.Bans, d.Notes = b.WarningsOf(acc), b.BansOf(acc), b.NotesOf(acc)
		}); err != nil {
			return ok, err
		}
		ok.Data = d
		return ok, nil
	case "reports":
		list, err := a.Reports(id, args.Status)
		ok.Data = map[string]any{"reports": list}
		return ok, err
	case "report.claim":
		r, err := a.ClaimReport(id, by, args.ReportID)
		ok.Data = map[string]any{"report": r}
		return ok, err
	case "report.close":
		r, err := a.CloseReport(id, by, args.ReportID, args.Outcome)
		ok.Data = map[string]any{"report": r}
		return ok, err
	case "report.reopen":
		r, err := a.ReopenReport(id, by, args.ReportID)
		ok.Data = map[string]any{"report": r}
		return ok, err
	case "note.add":
		n, err := a.AddNote(id, by, args.AccountID, args.Text)
		ok.Data = map[string]any{"note": n}
		return ok, err
	case "note.remove":
		_, err := a.RemoveNote(id, by, u.Permissions, "", args.NoteID)
		return ok, err
	}
	return failed("unknownOp", "Unknown action."), nil
}

// sentenceCase starts s with a capital letter and ends it with a full stop.
func sentenceCase(s string) string {
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}
