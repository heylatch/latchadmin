package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/app"
	"github.com/heylatch/latchadmin/internal/bridge"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// ---------- Players tab ----------

func (s *Server) playerRoutes() {
	m := s.mux
	m.HandleFunc("GET /api/me", s.api(signedIn, s.me))
	m.HandleFunc("POST /api/me/game-link", s.api(signedIn, s.gameLinkCode))
	m.HandleFunc("DELETE /api/me/game-link", s.api(signedIn, s.gameUnlinkSelf))
	m.HandleFunc("DELETE /api/users/{id}/game-link", s.api("panel.users", s.gameUnlinkUser))
	m.HandleFunc("GET /api/servers/{id}/players", s.api("players.view", s.playersOnline))
	m.HandleFunc("GET /api/servers/{id}/players/history", s.api("players.view", s.playersHistory))
	m.HandleFunc("GET /api/servers/{id}/players/{account}", s.api("players.view", s.playerDetail))
	m.HandleFunc("POST /api/servers/{id}/players/{account}/kick", s.api("players.kick", s.playerKick))
	m.HandleFunc("POST /api/servers/{id}/players/{account}/warn", s.api("players.kick", s.playerWarn))
	m.HandleFunc("GET /api/servers/{id}/whitelist", s.api("players.whitelist", s.whitelist))
	m.HandleFunc("PUT /api/servers/{id}/whitelist", s.api("players.whitelist", s.whitelistSet))
	m.HandleFunc("POST /api/servers/{id}/whitelist", s.api("players.whitelist", s.whitelistAdd))
	m.HandleFunc("DELETE /api/servers/{id}/whitelist/{account}", s.api("players.whitelist", s.whitelistRemove))
	m.HandleFunc("POST /api/servers/{id}/whitelist/requests/{account}", s.api("players.whitelist", s.requestApprove))
	m.HandleFunc("DELETE /api/servers/{id}/whitelist/requests/{account}", s.api("players.whitelist", s.requestDeny))
	m.HandleFunc("GET /api/servers/{id}/bans", s.api("players.ban", s.bans))
	m.HandleFunc("POST /api/servers/{id}/bans", s.api("players.ban", s.banAdd))
	m.HandleFunc("DELETE /api/servers/{id}/bans/{ban}", s.api("players.ban", s.banLift))
	m.HandleFunc("GET /api/servers/{id}/player-log", s.api("players.view", s.playerLog))
	s.moderationRoutes()
}

// gameView is a user's linked game account, or nil.
func gameView(u store.User) any {
	if u.GameAccountID == "" {
		return nil
	}
	return map[string]any{"accountId": u.GameAccountID, "name": u.GameName, "linkedAt": u.GameLinkedAt}
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	writeJSON(w, 200, userView(u.User))
	return nil
}

// gameLinkCode makes a link code. Linking gives a game account the user's in-game rights, so it asks for the password
// again (and the authenticator code when 2FA is on), like the other account changes: a session left open on someone
// else's computer isn't enough.
func (s *Server) gameLinkCode(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Password, Code string }
	if err := decode(r, &in); err != nil {
		return err
	}
	if err := s.reauth(u, in.Password, in.Code); err != nil {
		return err
	}
	code, exp := s.App.NewGameLinkCode(u.ID)
	writeJSON(w, 200, map[string]any{"code": code, "expiresAt": exp})
	return nil
}

func (s *Server) gameUnlinkSelf(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	was, err := s.App.UnlinkGame(u.ID)
	if err != nil {
		return err
	}
	if was != "" {
		s.App.Store.Audit(u.Username, "game.unlink", u.Username, map[string]string{"accountId": was})
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) gameUnlinkUser(w http.ResponseWriter, r *http.Request, me ctxUser) error {
	id := r.PathValue("id")
	var target store.User
	s.App.Store.Read(func(st *store.State) {
		for _, u := range st.Users {
			if u.ID == id {
				target = u
			}
		}
	})
	if target.ID == "" {
		return errNotFound
	}
	if target.ID != me.ID && !outranks(me, target) {
		return errForbidden
	}
	was, err := s.App.UnlinkGame(id)
	if err != nil {
		return err
	}
	if was != "" {
		s.App.Store.Audit(me.Username, "game.unlink", target.Username, map[string]string{"accountId": was})
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

// panelActor is the signed-in user acting from the panel.
func panelActor(u ctxUser) app.Actor {
	return app.Actor{User: u.Username, UserID: u.ID, Source: players.SourcePanel}
}

// playerErr turns an action's error into an API error.
func playerErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, app.ErrNoteOwner):
		return fail(403, "forbidden", "Only the user who wrote a note, or someone who can ban players, can remove it.")
	case errors.Is(err, app.ErrProtected):
		return fail(403, "protected", "This player is linked to a panel user with rights you don't have, so you can't do that to them.")
	case app.IsInput(err):
		return fail(400, "invalid", err.Error())
	case errors.Is(err, store.ErrNotFound):
		return errNotFound
	}
	return fail(500, "failed", sentence(err.Error()))
}

func accountParam(r *http.Request) (string, error) {
	id, ok := players.AccountID(r.PathValue("account"))
	if !ok {
		return "", fail(400, "badAccount", "That isn't an account id: it has 32 characters, 0-9 and a-f.")
	}
	return id, nil
}

// bookRead reads a server's player book, answering a damaged one with a message that says what to do.
func (s *Server) bookRead(id string, fn func(b *players.Book)) error {
	if err := s.App.Players.Read(id, fn); err != nil {
		return fail(500, "playersDamaged", sentence(err.Error()))
	}
	return nil
}

func (s *Server) playersOnline(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	mode := players.JoinEveryone
	if err := s.bookRead(sv.ID, func(b *players.Book) { mode = b.Whitelist.Mode() }); err != nil {
		return err
	}
	info := s.App.GameInfoOf(sv.ID)
	writeJSON(w, 200, map[string]any{
		"connected": s.App.NoticesConnected(sv.ID), "enabled": !sv.NoticesOff, "caps": info.Caps, "game": info.Game,
		"version": info.Version, "menuKey": sv.Menu(), "online": s.App.OnlineViews(sv.ID), "joinMode": mode,
	})
	return nil
}

// historyRow is one account in the player history.
type historyRow struct {
	players.Seen
	Idents      []players.Ident `json:"idents"`
	Online      bool            `json:"online"`
	Whitelisted bool            `json:"whitelisted"`
	Banned      bool            `json:"banned"`
	Warnings    int             `json:"warnings"`
	Notes       int             `json:"notes"`
}

func (s *Server) playersHistory(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	limit := queryLimit(r, 100, 1000)
	online := map[string]bool{}
	for _, p := range s.App.Online(sv.ID) {
		online[p.AccountID] = true
	}
	now := time.Now()
	out := []historyRow{}
	if err := s.bookRead(sv.ID, func(b *players.Book) {
		warns := map[string]int{}
		for _, x := range b.Warnings {
			warns[x.AccountID]++
		}
		notes := map[string]int{}
		for _, x := range b.Notes {
			notes[x.AccountID]++
		}
		for acc := range b.Players {
			seen, _ := b.SeenCopy(acc)
			if q != "" && !matchSeen(seen, q) {
				continue
			}
			_, banned := b.BanOf(acc, now)
			out = append(out, historyRow{Seen: seen, Online: online[acc], Whitelisted: b.Whitelisted(acc), Banned: banned, Warnings: warns[acc], Notes: notes[acc]})
		}
		sortHistory(out)
		if len(out) > limit {
			out = out[:limit]
		}
		// Identifiers only for the rows sent.
		for i := range out {
			out[i].Idents = b.IdentsOf(out[i].AccountID)
		}
	}); err != nil {
		return err
	}
	writeJSON(w, 200, out)
	return nil
}

// sortHistory puts the players seen last first.
func sortHistory(out []historyRow) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastAt.Equal(out[j].LastAt) {
			return out[i].AccountID < out[j].AccountID
		}
		return out[i].LastAt.After(out[j].LastAt)
	})
}

func matchSeen(p players.Seen, q string) bool {
	if strings.Contains(p.AccountID, q) || strings.Contains(strings.ToLower(p.DiscordName), q) {
		return true
	}
	for _, v := range []string{p.SteamID, p.DiscordID, p.HardwareID} {
		if v != "" && strings.Contains(strings.ToLower(v), q) {
			return true
		}
	}
	for _, n := range append([]string{p.Name}, p.Names...) {
		if strings.Contains(strings.ToLower(n), q) {
			return true
		}
	}
	return false
}

func queryLimit(r *http.Request, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return def
	}
	return min(n, max)
}

// banView is a ban with whether it's still in force.
type banView struct {
	players.Ban
	Active bool `json:"active"`
}

func banViews(list []players.Ban, now time.Time) []banView {
	out := make([]banView, 0, len(list))
	for _, b := range list {
		out = append(out, banView{Ban: b, Active: b.Active(now)})
	}
	return out
}

func (s *Server) playerDetail(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	now := time.Now()
	var seen *players.Seen
	var whitelisted bool
	var warnings []players.Warning
	var bans []players.Ban
	var idents []players.Ident
	var notes []players.Note
	if err := s.bookRead(sv.ID, func(b *players.Book) {
		if x, ok := b.SeenCopy(acc); ok {
			seen = &x
		}
		idents = b.IdentsOf(acc)
		whitelisted = b.Whitelisted(acc)
		warnings, bans, notes = b.WarningsOf(acc), b.BansOf(acc), b.NotesOf(acc)
	}); err != nil {
		return err
	}
	var online any
	if p, ok := s.App.OnlinePlayerOf(sv.ID, acc); ok {
		online = p
	}
	if seen == nil && online == nil && len(bans) == 0 && len(warnings) == 0 && len(notes) == 0 && !whitelisted {
		return errNotFound
	}
	writeJSON(w, 200, map[string]any{
		"accountId": acc, "seen": seen, "idents": idents, "online": online, "whitelisted": whitelisted, "warnings": warnings,
		"bans": banViews(bans, now), "notes": notes, "log": s.App.Players.LogTail(sv.ID, players.LogQuery{AccountID: acc, Limit: 100}),
	})
	return nil
}

func (s *Server) playerKick(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Reason string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if err := s.App.KickPlayer(sv.ID, panelActor(u), acc, in.Reason); err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
	return nil
}

func (s *Server) playerWarn(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Reason string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	wn, err := s.App.WarnPlayer(sv.ID, panelActor(u), acc, in.Reason)
	if err != nil {
		return playerErr(err)
	}
	_, online := s.App.OnlinePlayerOf(sv.ID, acc)
	writeJSON(w, 200, map[string]any{"warning": wn.Warning, "delivered": online, "banned": wn.Ban != nil, "until": wn.BanUntil()})
	return nil
}

// whitelistView is who can join a server, the whitelist and its requests, and the panel users who always get in.
func (s *Server) whitelistView(id string) (map[string]any, error) {
	out := map[string]any{"admins": s.App.JoinAdminUsers(id)}
	err := s.bookRead(id, func(b *players.Book) {
		out["mode"] = b.Whitelist.Mode()
		out["entries"] = append([]players.Entry{}, b.Whitelist.Entries...)
		out["requests"] = append([]players.Request{}, b.Requests...)
	})
	return out, err
}

func (s *Server) whitelist(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	v, err := s.whitelistView(sv.ID)
	if err != nil {
		return err
	}
	writeJSON(w, 200, v)
	return nil
}

func (s *Server) whitelistSet(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ Mode players.JoinMode }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	if err := s.App.SetJoinMode(sv.ID, panelActor(u), in.Mode); err != nil {
		return playerErr(err)
	}
	return s.whitelist(w, r, u)
}

func (s *Server) whitelistAdd(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct{ AccountID, Name, Note string }
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	if _, err := s.App.WhitelistAdd(sv.ID, panelActor(u), in.AccountID, in.Name, in.Note); err != nil {
		return playerErr(err)
	}
	return s.whitelist(w, r, u)
}

func (s *Server) whitelistRemove(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if err := s.App.WhitelistRemove(sv.ID, panelActor(u), acc); err != nil {
		return playerErr(err)
	}
	return s.whitelist(w, r, u)
}

func (s *Server) requestApprove(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if _, err := s.App.ApproveRequest(sv.ID, panelActor(u), acc); err != nil {
		return playerErr(err)
	}
	return s.whitelist(w, r, u)
}

func (s *Server) requestDeny(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	acc, err := accountParam(r)
	if err != nil {
		return err
	}
	if err := s.App.DenyRequest(sv.ID, panelActor(u), acc); err != nil {
		return playerErr(err)
	}
	return s.whitelist(w, r, u)
}

func (s *Server) bans(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	var list []players.Ban
	if err := s.bookRead(sv.ID, func(b *players.Book) { list = append([]players.Ban{}, b.Bans...) }); err != nil {
		return err
	}
	// Newest first.
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	writeJSON(w, 200, banViews(list, time.Now()))
	return nil
}

func (s *Server) banAdd(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	var in struct {
		AccountID, Name, Reason string
		Hours                   int
		// Idents are the other identifiers the ban covers, exactly as picked: nothing is filled in.
		Idents []players.IdentRef
	}
	if err := decode(r, &in); err != nil {
		return err
	}
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	b, err := s.App.BanPlayer(sv.ID, panelActor(u), app.BanInput{AccountID: in.AccountID, Name: in.Name, Reason: in.Reason, Hours: in.Hours, Idents: in.Idents})
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 201, banView{Ban: b, Active: b.Active(time.Now())})
	return nil
}

func (s *Server) banLift(w http.ResponseWriter, r *http.Request, u ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	b, err := s.App.LiftBan(sv.ID, panelActor(u), r.PathValue("ban"))
	if err != nil {
		return playerErr(err)
	}
	writeJSON(w, 200, banView{Ban: b, Active: b.Active(time.Now())})
	return nil
}

func (s *Server) playerLog(w http.ResponseWriter, r *http.Request, _ ctxUser) error {
	sv, err := s.server(r)
	if err != nil {
		return err
	}
	q := players.LogQuery{Q: strings.TrimSpace(r.URL.Query().Get("q")), Limit: queryLimit(r, 100, 500)}
	if v := r.URL.Query().Get("before"); v != "" {
		t, err := time.Parse(time.RFC3339Nano, v)
		if err != nil {
			return fail(400, "badBefore", "before must be a time like 2026-12-18T10:00:00Z.")
		}
		q.Before = t
	}
	writeJSON(w, 200, s.App.Players.LogTail(sv.ID, q))
	return nil
}

// ---------- the resource's bridge ----------

func bearer(r *http.Request) (string, bool) {
	key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return key, ok && len(key) >= 32
}

// bridgeFail answers a bridge request that can't be served: 410 for a resource that's off (it stops asking quietly
// instead of complaining every minute), 401 for a bad key.
func bridgeFail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, app.ErrNoticesOff):
		http.Error(w, "the latchadmin resource is off for this server", http.StatusGone)
	case r.Context().Err() != nil:
	default:
		http.Error(w, "unauthorized", http.StatusUnauthorized)
	}
}

// Body limits for the resource's requests.
const (
	maxReportBody = 512 << 10
	maxCallBody   = 16 << 10
)

// BridgeHandler serves the latchadmin resource. main runs it on a loopback-only listener, apart from the panel
// itself, so it's out of reach of anything but this machine. The resource proves which server it is with the key
// LatchAdmin gave that server.
func (s *Server) BridgeHandler() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /bridge/poll", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Query().Get("v") == "2" {
			res, err := s.App.BridgePollV2(r.Context(), key, r.URL.Query().Get("rev"))
			if err != nil {
				bridgeFail(w, r, err)
				return
			}
			writeJSON(w, 200, res)
			return
		}
		notices, err := s.App.BridgePoll(r.Context(), key)
		if err != nil {
			bridgeFail(w, r, err)
			return
		}
		if notices == nil {
			notices = []bridge.Notice{}
		}
		writeJSON(w, 200, map[string]any{"notices": notices})
	})
	m.HandleFunc("POST /bridge/report", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in struct {
			Events []json.RawMessage `json:"events"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReportBody)).Decode(&in); err != nil {
			// Too big: the resource splits the batch and sends the halves.
			var big *http.MaxBytesError
			if errors.As(err, &big) {
				http.Error(w, "report too large", http.StatusRequestEntityTooLarge)
				return
			}
			http.Error(w, "invalid report", http.StatusBadRequest)
			return
		}
		if err := s.App.BridgeReport(key, in.Events); err != nil {
			bridgeFail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /bridge/call", func(w http.ResponseWriter, r *http.Request) {
		key, ok := bearer(r)
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in struct {
			Op    string          `json:"op"`
			Actor app.CallActor   `json:"actor"`
			Args  json.RawMessage `json:"args"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxCallBody)).Decode(&in); err != nil {
			http.Error(w, "invalid call", http.StatusBadRequest)
			return
		}
		res, err := s.App.BridgeCall(key, in.Op, in.Actor, in.Args)
		if err != nil {
			bridgeFail(w, r, err)
			return
		}
		writeJSON(w, 200, res)
	})
	return m
}
