package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/heylatch/latchadmin/internal/bridge"
	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/secret"
	"github.com/heylatch/latchadmin/internal/store"
)

const (
	accOwner  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	accMod    = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	accOther  = "cccccccccccccccccccccccccccccccc"
	accViewer = "dddddddddddddddddddddddddddddddd"
	accPlayer = "0123456789abcdef0123456789abcdef"
)

var testKey = strings.Repeat("k1", 32)

// gameApp is a panel with one server (s1, key testKey) and users linked to game accounts: an owner, a moderator on
// s1, a moderator on another server, a console viewer and an unlinked owner.
func gameApp(t *testing.T) *App {
	t.Helper()
	a, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := secret.Seal(testKey)
	if err != nil {
		t.Fatal(err)
	}
	err = a.Store.Update(func(st *store.State) error {
		st.Servers = append(st.Servers, store.Server{ID: "s1", Name: "Main", Game: "arcane-mp", Dir: t.TempDir(), BridgeKey: sealed},
			store.Server{ID: "s2", Name: "Other", Game: "arcane-mp", Dir: t.TempDir()})
		st.Users = append(st.Users,
			store.User{ID: "u1", Username: "owner", Permissions: []string{perms.All}, AllServers: true, GameAccountID: accOwner},
			store.User{ID: "u2", Username: "mod", Permissions: []string{"players.kick", "server.control"}, Servers: []string{"s1"}, GameAccountID: accMod},
			store.User{ID: "u3", Username: "other", Permissions: []string{"players.ban"}, Servers: []string{"s2"}, GameAccountID: accOther},
			store.User{ID: "u4", Username: "viewer", Permissions: []string{"console.view"}, AllServers: true, GameAccountID: accViewer},
			store.User{ID: "u5", Username: "unlinked", Permissions: []string{perms.All}, AllServers: true},
		)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func server(t *testing.T, a *App, id string) store.Server {
	t.Helper()
	sv, ok := a.Store.Server(id)
	if !ok {
		t.Fatal("no server", id)
	}
	return sv
}

func report(t *testing.T, a *App, events ...string) {
	t.Helper()
	var raw []json.RawMessage
	for _, e := range events {
		raw = append(raw, json.RawMessage(e))
	}
	if err := a.BridgeReport(testKey, raw); err != nil {
		t.Fatal(err)
	}
}

func TestBuildSync(t *testing.T) {
	a := gameApp(t)
	now := time.Now()
	s, err := a.BuildSync(server(t, a, "s1"), now)
	if err != nil {
		t.Fatal(err)
	}
	// Only linked users with in-game rights on this server, sorted by account.
	if len(s.Admins) != 2 || s.Admins[0].AccountID != accOwner || s.Admins[1].AccountID != accMod {
		t.Fatalf("admins = %+v", s.Admins)
	}
	if !slices.Equal(s.Admins[0].Perms, perms.InGame) || !slices.Equal(s.Admins[1].Perms, []string{"players.kick"}) {
		t.Fatalf("perms = %v / %v", s.Admins[0].Perms, s.Admins[1].Perms)
	}
	if s.MenuKey != "F10" || s.Texts["warnAck"] != "I understand" || s.Whitelist.On || len(s.Whitelist.IDs) != 0 || len(s.Bans) != 0 {
		t.Fatalf("sync = %+v", s)
	}
	again, _ := a.BuildSync(server(t, a, "s1"), now)
	if again.Rev != s.Rev || s.Rev == "" {
		t.Fatalf("rev not stable: %q %q", s.Rev, again.Rev)
	}

	prev := s.Rev
	step := func(name string, change func(), at time.Time) Sync {
		t.Helper()
		change()
		x, err := a.BuildSync(server(t, a, "s1"), at)
		if err != nil {
			t.Fatal(err)
		}
		if x.Rev == prev {
			t.Fatalf("%s: rev didn't change", name)
		}
		prev = x.Rev
		return x
	}
	panel := Actor{User: "owner", Source: players.SourcePanel}
	x := step("whitelist", func() {
		if _, err := a.WhitelistAdd("s1", panel, accPlayer, "Ann", ""); err != nil {
			t.Fatal(err)
		}
	}, now)
	if !slices.Equal(x.Whitelist.IDs, []string{accPlayer}) {
		t.Fatalf("whitelist ids = %v", x.Whitelist.IDs)
	}
	x = step("admins only", func() {
		if err := a.SetJoinMode("s1", panel, players.JoinAdmins); err != nil {
			t.Fatal(err)
		}
	}, now)
	if !x.Whitelist.On || !x.Whitelist.AdminsOnly || len(x.Whitelist.IDs) != 0 || x.Whitelist.IDs == nil {
		t.Fatalf("admins only = %+v", x.Whitelist)
	}
	x = step("whitelist mode", func() {
		if err := a.SetJoinMode("s1", panel, players.JoinWhitelist); err != nil {
			t.Fatal(err)
		}
	}, now)
	if !x.Whitelist.On || x.Whitelist.AdminsOnly || !slices.Equal(x.Whitelist.IDs, []string{accPlayer}) {
		t.Fatalf("whitelist mode = %+v", x.Whitelist)
	}
	if err := a.SetJoinMode("s1", panel, "nobody"); err == nil {
		t.Fatal("unknown mode accepted")
	}
	x = step("menu key + language", func() {
		_ = a.Store.UpdateServer("s1", func(sv *store.Server) error { sv.MenuKey, sv.NoticeLang = "F7", "tr"; return nil })
	}, now)
	if x.MenuKey != "F7" || x.Texts["warnAck"] != "Anladım" {
		t.Fatalf("sync = %+v", x)
	}
	step("perms", func() {
		_ = a.Store.Update(func(st *store.State) error { st.Users[1].Permissions = []string{"ingame.players"}; return nil })
	}, now)
	x = step("ban", func() {
		_, err := a.BanPlayer("s1", panel, BanInput{AccountID: accPlayer, Reason: "cheating", Hours: 1, Idents: []players.IdentRef{{Kind: "steamId", Value: "7656119"}}})
		if err != nil {
			t.Fatal(err)
		}
	}, now)
	if len(x.Bans) != 1 || x.Bans[0].Until == "" || x.Bans[0].SteamID != "7656119" || x.Bans[0].AccountID != accPlayer {
		t.Fatalf("bans = %+v", x.Bans)
	}
	// The ban runs out: it leaves the sync and the rev changes.
	x = step("ban expired", func() {}, now.Add(2*time.Hour))
	if len(x.Bans) != 0 {
		t.Fatalf("expired ban in sync: %+v", x.Bans)
	}
	// Unlinking drops the admin.
	x = step("unlink", func() {
		if _, err := a.UnlinkGame("u2"); err != nil {
			t.Fatal(err)
		}
	}, now.Add(2*time.Hour))
	if len(x.Admins) != 1 {
		t.Fatalf("admins after unlink = %+v", x.Admins)
	}
}

// While only admins may join, a player turned away is logged but leaves no request.
func TestAdminsOnlyRejection(t *testing.T) {
	a := gameApp(t)
	if err := a.SetJoinMode("s1", Actor{User: "owner", Source: players.SourcePanel}, players.JoinAdmins); err != nil {
		t.Fatal(err)
	}
	report(t, a, `{"type":"rejected","accountId":"`+accOther+`","name":"Cid","why":"adminsOnly"}`)
	_ = a.Players.Read("s1", func(b *players.Book) {
		if len(b.Requests) != 0 {
			t.Errorf("requests = %+v", b.Requests)
		}
	})
	log := a.Players.LogTail("s1", players.LogQuery{Limit: 10})
	if len(log) != 2 || log[0].Action != "rejected" || log[0].Detail != "adminsOnly" || log[1].Action != "join.admins" {
		t.Fatalf("log = %+v", log)
	}
}

func TestReportEvents(t *testing.T) {
	a := gameApp(t)
	report(t, a,
		`{"type":"hello","game":"arcane-mp","version":"2.0.0","caps":{"kick":true,"noclip":false,"bad key!":true}}`,
		`{"type":"join","accountId":"`+strings.ToUpper(accPlayer)+`","name":"Ann","discordName":"ann#1","steamId":"765","hardwareId":"0"}`,
		`{"type":"join","accountId":"short","name":"Nope"}`,
		`{"type":"rejected","accountId":"`+accOther+`","name":"Cid","why":"whitelist"}`,
		`{"type":"rejected","accountId":"`+accViewer+`","name":"Dan","why":"ban","banId":"b1","matchedBy":"hardwareId"}`,
		`{"type":"action","actor":{"accountId":"`+accMod+`","name":"ModInGame"},"action":"noclip.on"}`,
		`{"type":"action","actor":{"accountId":"`+accOther+`","name":"Faker"},"action":"godmode.on"}`,
		`{"type":"action","actor":{"accountId":"`+accMod+`","name":"x"},"action":"format.c"}`,
	)
	info := a.GameInfoOf("s1")
	if info.Game != "arcane-mp" || !info.Caps["kick"] || info.Caps["noclip"] || len(info.Caps) != 2 {
		t.Fatalf("info = %+v", info)
	}
	online := a.Online("s1")
	if len(online) != 1 || online[0].AccountID != accPlayer || online[0].SteamID != "765" || online[0].HardwareID != "" {
		t.Fatalf("online = %+v", online)
	}
	_ = a.Players.Read("s1", func(b *players.Book) {
		if s, ok := b.SeenCopy(accPlayer); !ok || s.Sessions != 1 || s.DiscordName != "ann#1" {
			t.Fatalf("seen = %+v", s)
		}
		if r, ok := b.Request(accOther); !ok || r.Name != "Cid" {
			t.Fatalf("request = %+v", r)
		}
	})
	log := a.Players.LogTail("s1", players.LogQuery{})
	actions := []string{}
	for _, e := range log {
		actions = append(actions, e.Action)
		switch {
		case e.Action == "noclip.on" && (e.Actor != "mod" || e.Unverified):
			t.Errorf("admin action logged as %+v", e)
		case e.Action == "godmode.on" && (!e.Unverified || e.Actor != "Faker"):
			t.Errorf("unverified action logged as %+v", e)
		case e.Action == "ban.evade" && !strings.Contains(e.Detail, "hardwareId"):
			t.Errorf("evade detail %q", e.Detail)
		}
	}
	if strings.Join(actions, ",") != "godmode.on,noclip.on,ban.evade,rejected,join" {
		t.Fatalf("log = %v", actions)
	}

	// A snapshot replaces the list; then the server stops and the time is counted.
	report(t, a, `{"type":"players","players":[{"accountId":"`+accPlayer+`","name":"Ann"},{"accountId":"`+accMod+`","name":"Mod"}]}`)
	if a.OnlineCount("s1") != 2 {
		t.Fatalf("online after snapshot = %d", a.OnlineCount("s1"))
	}
	report(t, a, `{"type":"leave","accountId":"`+accMod+`","name":"Mod"}`)
	if a.OnlineCount("s1") != 1 {
		t.Fatal("leave ignored")
	}
	a.gameStopped("s1")
	if a.OnlineCount("s1") != 0 || a.GameInfoOf("s1").Caps != nil {
		t.Fatal("stop didn't clear the in-game state")
	}
	// A report that arrives after the stop doesn't bring the list back.
	report(t, a, `{"type":"hello","game":"arcane-mp","caps":{"kick":true}}`, `{"type":"players","players":[{"accountId":"`+accPlayer+`","name":"Ann"}]}`, `{"type":"join","accountId":"`+accMod+`","name":"Mod"}`)
	if a.OnlineCount("s1") != 0 || a.GameInfoOf("s1").Caps != nil {
		t.Fatal("a late report re-created the online list")
	}
	a.game.starting("s1") // the next start

	// A warning given while away is delivered at the next join; acknowledging it marks it seen.
	w, err := a.WarnPlayer("s1", Actor{User: "owner", Source: players.SourcePanel}, accPlayer, "no rdm")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.game.takeCommands("s1")) != 0 {
		t.Fatal("warning queued for an offline player")
	}
	report(t, a, `{"type":"join","accountId":"`+accPlayer+`","name":"Ann"}`)
	cmds := a.game.takeCommands("s1")
	if len(cmds) != 1 || cmds[0].Type != "warn" || cmds[0].WarnID != w.ID || cmds[0].By != "owner" {
		t.Fatalf("commands = %+v", cmds)
	}
	report(t, a, `{"type":"warnSeen","warnId":"`+w.ID+`","accountId":"`+accPlayer+`"}`)
	_ = a.Players.Read("s1", func(b *players.Book) {
		if len(b.Unseen(accPlayer)) != 0 {
			t.Fatal("warning not marked seen")
		}
	})
}

func TestPollV2(t *testing.T) {
	a := gameApp(t)
	pollWait, pollCheck = 400*time.Millisecond, 50*time.Millisecond
	defer func() { pollWait, pollCheck = 25*time.Second, 3*time.Second }()
	ctx := context.Background()

	// An unknown rev gets the sync at once.
	start := time.Now()
	res, err := a.BridgePollV2(ctx, testKey, "")
	if err != nil || res.Sync == nil || time.Since(start) > 200*time.Millisecond {
		t.Fatalf("first poll: %+v %v", res, err)
	}
	rev := res.Sync.Rev

	// Up to date and nothing waiting: held until the deadline, then empty.
	start = time.Now()
	res, err = a.BridgePollV2(ctx, testKey, rev)
	if err != nil || res.Sync != nil || len(res.Commands) != 0 || time.Since(start) < 350*time.Millisecond {
		t.Fatalf("idle poll: %+v %v after %v", res, err, time.Since(start))
	}

	// A kick wakes a waiting poll.
	report(t, a, `{"type":"join","accountId":"`+accPlayer+`","name":"Ann"}`)
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = a.KickPlayer("s1", Actor{User: "owner", Source: players.SourcePanel}, accPlayer, "afk")
	}()
	start = time.Now()
	res, err = a.BridgePollV2(ctx, testKey, rev)
	if err != nil || len(res.Commands) != 1 || res.Commands[0].Reason != "Kicked: afk" || time.Since(start) > 300*time.Millisecond {
		t.Fatalf("kick poll: %+v %v", res, err)
	}

	// A change nobody announced (a user's rights) is found by the periodic check.
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = a.Store.Update(func(st *store.State) error { st.Users[1].Permissions = []string{"players.ban"}; return nil })
	}()
	res, err = a.BridgePollV2(ctx, testKey, rev)
	if err != nil || res.Sync == nil || res.Sync.Rev == rev {
		t.Fatalf("rights poll: %+v %v", res, err)
	}

	// Bad key; resource turned off.
	if _, err := a.BridgePollV2(ctx, strings.Repeat("x", 64), ""); err != ErrUnknownKey {
		t.Fatalf("bad key: %v", err)
	}
	// Turned off with a command and a notice waiting: refused, and both stay queued for when it's on again.
	a.game.pushCommand("s1", Command{ID: "c9", Type: "kick", AccountID: accPlayer, Reason: "x"})
	a.notices.push("s1", bridge.Notice{ID: "n9", Kind: "announce"})
	_ = a.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = true; return nil })
	if _, err := a.BridgePollV2(ctx, testKey, ""); err != ErrNoticesOff {
		t.Fatalf("off: %v", err)
	}
	_ = a.Store.UpdateServer("s1", func(sv *store.Server) error { sv.NoticesOff = false; return nil })
	res, err = a.BridgePollV2(ctx, testKey, "")
	if err != nil || len(res.Commands) != 1 || res.Commands[0].ID != "c9" || len(res.Notices) != 1 || res.Notices[0].ID != "n9" {
		t.Fatalf("queue lost while off: %+v %v", res, err)
	}
}

func TestRankProtection(t *testing.T) {
	a := gameApp(t)
	report(t, a, `{"type":"join","accountId":"`+accOwner+`","name":"Owner"}`, `{"type":"join","accountId":"`+accMod+`","name":"Mod"}`)
	modActor := Actor{User: "mod", UserID: "u2", Source: players.SourcePanel}
	if err := a.KickPlayer("s1", modActor, accOwner, "x"); !errors.Is(err, ErrProtected) {
		t.Fatalf("mod kicked the owner: %v", err)
	}
	if _, err := a.WarnPlayer("s1", modActor, accOwner, "x"); !errors.Is(err, ErrProtected) {
		t.Fatalf("mod warned the owner: %v", err)
	}
	if _, err := a.BanPlayer("s1", Actor{User: "other", UserID: "u3"}, BanInput{AccountID: accOwner, Reason: "x"}); !errors.Is(err, ErrProtected) {
		t.Fatalf("banned the owner: %v", err)
	}
	// A ban on an unlinked account can't carry an ID the owner's account also reported.
	report(t, a, `{"type":"leave","accountId":"`+accOwner+`","name":"Owner"}`, `{"type":"join","accountId":"`+accOwner+`","name":"Owner","discordId":"555000111222333444"}`)
	in := BanInput{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "discordId", Value: "555000111222333444"}}}
	if _, err := a.BanPlayer("s1", modActor, in); !errors.Is(err, ErrProtected) {
		t.Fatalf("mod banned the owner's Discord ID: %v", err)
	}
	upper := BanInput{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "hardwareId", Value: "HW-OWNER"}}}
	report(t, a, `{"type":"leave","accountId":"`+accOwner+`","name":"Owner"}`, `{"type":"join","accountId":"`+accOwner+`","name":"Owner","hardwareId":"hw-owner"}`)
	if _, err := a.BanPlayer("s1", modActor, upper); !errors.Is(err, ErrProtected) {
		t.Fatalf("a different letter case got past the check: %v", err)
	}
	if _, err := a.BanPlayer("s1", Actor{User: "owner"}, in); err != nil {
		t.Fatalf("owner can ban any ID: %v", err)
	}
	// In the sync the owner's ban reaches the mod's account by any ID, but never the owner's own.
	sy, err := a.BuildSync(server(t, a, "s1"), time.Now())
	if err != nil || len(sy.Bans) != 1 || !slices.Contains(sy.Bans[0].Exempt, accOwner) || slices.Contains(sy.Bans[0].Exempt, accMod) {
		t.Fatalf("bans = %+v, %v", sy.Bans, err)
	}
	// The owner outranks the mod; anyone may act on themselves (found by name when the id isn't given).
	if err := a.KickPlayer("s1", Actor{User: "owner"}, accMod, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WarnPlayer("s1", Actor{User: "mod"}, accMod, "x"); err != nil {
		t.Fatal(err)
	}
	// Unknown actor and a linked target: refused.
	if err := a.KickPlayer("s1", Actor{User: "ghost"}, accMod, "x"); !errors.Is(err, ErrProtected) {
		t.Fatalf("unknown actor: %v", err)
	}
	// The sync tells the resource whom each admin can't touch.
	s, err := a.BuildSync(server(t, a, "s1"), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Admins) != 2 || len(s.Admins[0].Protected) != 0 || !slices.Equal(s.Admins[1].Protected, []string{accOwner, accViewer}) {
		t.Fatalf("protected = %+v", s.Admins)
	}
}

func TestBridgeKeyChangesEveryStart(t *testing.T) {
	a := gameApp(t)
	t.Cleanup(a.Proc("s1").CloseLog)
	a.BridgeURL = "http://127.0.0.1:1/bridge"
	sv := server(t, a, "s1")
	a.gameStopped("s1")
	first := a.prepareBridge(sv)
	second := a.prepareBridge(server(t, a, "s1"))
	if len(first) != 2 || len(second) != 2 || first[1] == second[1] || !strings.HasPrefix(second[1], "LATCHADMIN_BRIDGE_TOKEN=") {
		t.Fatalf("env = %v / %v", first, second)
	}
	key := strings.TrimPrefix(second[1], "LATCHADMIN_BRIDGE_TOKEN=")
	if got := secret.MustOpen(server(t, a, "s1").BridgeKey); got != key {
		t.Fatal("stored key isn't the one handed to the server")
	}
	if _, err := a.bridgeServer(strings.TrimPrefix(first[1], "LATCHADMIN_BRIDGE_TOKEN=")); err != ErrUnknownKey {
		t.Fatalf("old key still works: %v", err)
	}
	// The start also lets the server report again.
	if err := a.BridgeReport(key, []json.RawMessage{json.RawMessage(`{"type":"join","accountId":"` + accPlayer + `","name":"Ann"}`)}); err != nil || a.OnlineCount("s1") != 1 {
		t.Fatalf("report after start: %v, %d online", err, a.OnlineCount("s1"))
	}
}

func TestWhitelistRequestFlood(t *testing.T) {
	a := gameApp(t)
	t.Cleanup(a.Proc("s1").CloseLog)
	rejected := func(acc string) string {
		return `{"type":"rejected","accountId":"` + acc + `","name":"P","why":"whitelist"}`
	}
	// The same player again and again: one request, tries counted.
	for range 5 {
		report(t, a, rejected(accPlayer))
	}
	_ = a.Players.Read("s1", func(b *players.Book) {
		if r, ok := b.Request(accPlayer); !ok || r.Tries != 5 || len(b.Requests) != 1 {
			t.Fatalf("requests = %+v", b.Requests)
		}
	})
	// Many new accounts in a minute: capped.
	for i := range 25 {
		report(t, a, rejected(fmt.Sprintf("%032x", i+1)))
	}
	_ = a.Players.Read("s1", func(b *players.Book) {
		if len(b.Requests) != newRequestsPerMin {
			t.Fatalf("%d requests kept", len(b.Requests))
		}
	})
}

func TestBanTakesOnlyPickedIdents(t *testing.T) {
	a := gameApp(t)
	report(t, a, `{"type":"join","accountId":"`+accPlayer+`","name":"Ann","discordId":"42","hardwareId":"HW1"}`)
	// Nothing is filled in from what the game reported: only the identifiers picked are banned.
	b, err := a.BanPlayer("s1", Actor{User: "owner", Source: players.SourcePanel}, BanInput{AccountID: accPlayer, Reason: "cheats"})
	if err != nil {
		t.Fatal(err)
	}
	if b.Name != "Ann" || b.IDs != (players.IDs{}) || !b.Until.IsZero() {
		t.Fatalf("ban = %+v", b)
	}
	cmds := a.game.takeCommands("s1")
	if len(cmds) != 1 || cmds[0].Type != "kick" || cmds[0].Reason != "You're banned from this server: cheats" {
		t.Fatalf("commands = %+v", cmds)
	}
	// A value the panel never saw is fine; it only has to be usable.
	b, err = a.BanPlayer("s1", Actor{User: "owner"}, BanInput{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "hardwareId", Value: "HW1"}, {Kind: "steamId", Value: "7656"}}})
	if err != nil || b.HardwareID != "hw1" || b.SteamID != "7656" || b.DiscordID != "" {
		t.Fatalf("picked ban = %+v %v", b, err)
	}
	for _, in := range []BanInput{
		{AccountID: "nope", Reason: "x"},
		{AccountID: accPlayer, Reason: ""},
		{AccountID: accPlayer, Reason: strings.Repeat("r", 201)},
		{AccountID: accPlayer, Reason: "x", Hours: 9000},
		{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "steamId", Value: "has space"}}},
		{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "steamId", Value: "0"}}},
		{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "ip", Value: "1.2.3.4"}}},
		{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "steamId", Value: "1"}, {Kind: "steamId", Value: "2"}}},
		{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "steamId", Value: "1"}, {Kind: "discordId", Value: "2"}, {Kind: "hardwareId", Value: "3"}, {Kind: "steamId", Value: "1"}}},
	} {
		if _, err := a.BanPlayer("s1", Actor{User: "owner"}, in); !IsInput(err) {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

// A server script acting through the resource's exports ranks below every panel user with access to the server, and
// what it does is logged and audited as "script <label>".
func TestScriptActor(t *testing.T) {
	a := gameApp(t)
	report(t, a,
		`{"type":"join","accountId":"`+accOwner+`","name":"Owner","discordId":"555000111222333444"}`,
		`{"type":"join","accountId":"`+accMod+`","name":"Mod"}`,
		`{"type":"join","accountId":"`+accOther+`","name":"Other"}`,
		`{"type":"join","accountId":"`+accPlayer+`","name":"Ann"}`)
	by := ScriptActor("anticheat")
	for _, acc := range []string{accOwner, accMod, accViewer} {
		if err := a.KickPlayer("s1", by, acc, "x"); !errors.Is(err, ErrProtected) {
			t.Errorf("script kicked %s: %v", acc, err)
		}
		if _, err := a.WarnPlayer("s1", by, acc, "x"); !errors.Is(err, ErrProtected) {
			t.Errorf("script warned %s: %v", acc, err)
		}
		if _, err := a.BanPlayer("s1", by, BanInput{AccountID: acc, Reason: "x"}); !errors.Is(err, ErrProtected) {
			t.Errorf("script banned %s: %v", acc, err)
		}
	}
	// An identifier a panel user's account reported can't be banned by a script.
	in := BanInput{AccountID: accPlayer, Reason: "x", Idents: []players.IdentRef{{Kind: "discordId", Value: "555000111222333444"}}}
	if _, err := a.BanPlayer("s1", by, in); !errors.Is(err, ErrProtected) {
		t.Fatalf("script banned the owner's Discord ID: %v", err)
	}
	// A user without access to this server has no rank here.
	if err := a.KickPlayer("s1", by, accOther, "afk"); err != nil {
		t.Fatalf("kick a user of another server: %v", err)
	}
	ban, err := a.BanPlayer("s1", by, BanInput{AccountID: accPlayer, Reason: "cheats", Hours: 24})
	if err != nil || ban.By != "script anticheat" {
		t.Fatalf("ban: %+v %v", ban, err)
	}
	res, err := a.BridgePollV2(context.Background(), testKey, "")
	if err != nil || len(res.Commands) != 2 {
		t.Fatalf("commands: %+v %v", res.Commands, err)
	}
	kick, banKick := res.Commands[0], res.Commands[1]
	if kick.Source != "script" || kick.Why != "afk" || kick.By != "script anticheat" || kick.Ban != nil {
		t.Errorf("kick command = %+v", kick)
	}
	if banKick.Source != "script" || banKick.Ban == nil || banKick.Ban.ID != ban.ID || banKick.Ban.Hours != 24 || banKick.Ban.Reason != "cheats" || banKick.Ban.Until != ban.Until.UTC().Format(time.RFC3339) {
		t.Errorf("ban command = %+v %+v", banKick, banKick.Ban)
	}
	// The ban exempts every panel user's account from its other identifiers: its author outranks nobody.
	sy, err := a.BuildSync(server(t, a, "s1"), time.Now())
	if err != nil || len(sy.Bans) != 1 || !slices.Contains(sy.Bans[0].Exempt, accOwner) || !slices.Contains(sy.Bans[0].Exempt, accMod) {
		t.Fatalf("bans = %+v %v", sy.Bans, err)
	}
	// Logged with source script; audited with via script.
	found := 0
	for _, e := range a.Players.LogTail("s1", players.LogQuery{}) {
		if e.Source == players.SourceScript && e.Actor == "script anticheat" && e.ActorID == "" && (e.Action == "kick" || e.Action == "ban") {
			found++
		}
	}
	if found != 2 {
		t.Errorf("%d script entries in the player log", found)
	}
	audited := false
	for _, e := range a.Store.AuditTail(10) {
		if e.Action == "player.ban" && e.User == "script anticheat" && e.Detail["via"] == "script" {
			audited = true
		}
	}
	if !audited {
		t.Error("script ban not audited")
	}
	// Commands from the panel and the menu say so.
	if err := a.KickPlayer("s1", Actor{User: "owner"}, accMod, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WarnPlayer("s1", Actor{User: "owner", Source: players.SourceGame}, accMod, "x"); err != nil {
		t.Fatal(err)
	}
	res, _ = a.BridgePollV2(context.Background(), testKey, sy.Rev)
	if len(res.Commands) != 2 || res.Commands[0].Source != "panel" || res.Commands[1].Source != "game" {
		t.Fatalf("sources = %+v", res.Commands)
	}
	// Game actions a script reports are logged as the script; a bad label is dropped.
	report(t, a,
		`{"type":"action","actor":{"script":"arena"},"action":"godmode.on","target":{"accountId":"`+accPlayer+`","name":"Ann"}}`,
		`{"type":"action","actor":{"script":"bad/label"},"action":"heal"}`,
		`{"type":"action","actor":{"script":" arena"},"action":"heal"}`,
		`{"type":"action","actor":{"script":"arena"},"action":"teleport","detail":"1, 2, 3"}`,
		`{"type":"action","actor":{"script":"arena"},"action":"kick"}`)
	var got []players.LogEntry
	for _, e := range a.Players.LogTail("s1", players.LogQuery{}) {
		if e.Source == players.SourceScript && strings.HasPrefix(e.Actor, "script arena") {
			got = append(got, e)
		}
	}
	if len(got) != 2 || !slices.ContainsFunc(got, func(e players.LogEntry) bool {
		return e.Action == "godmode.on" && e.TargetID == accPlayer && !e.Unverified
	}) {
		t.Fatalf("script actions = %+v", got)
	}
}

func TestScriptLabels(t *testing.T) {
	for label, ok := range map[string]bool{
		"anticheat": true, "a": true, "my-events: arena_1.2": true, strings.Repeat("x", 40): true,
		"": false, " x": false, "x ": false, strings.Repeat("x", 41): false, "a/b": false, "<b>": false, "é": false,
	} {
		if ValidScriptLabel(label) != ok {
			t.Errorf("%q: %v", label, !ok)
		}
	}
}

// A snapshot that lists a player just before their join arrives doesn't swallow the join: the session is counted, the
// join is logged and a warning that waited for them is sent, all once.
func TestJoinAfterSnapshot(t *testing.T) {
	a := gameApp(t)
	t.Cleanup(a.Proc("s1").CloseLog)
	if _, err := a.WarnPlayer("s1", Actor{User: "owner"}, accPlayer, "Be nice"); err != nil {
		t.Fatal(err)
	}
	a.game.takeCommands("s1")
	join := `{"type":"join","accountId":"` + accPlayer + `","name":"Ann"}`
	report(t, a, `{"type":"players","players":[{"accountId":"`+accPlayer+`","name":"Ann"}]}`, join, join)
	cmds := a.game.takeCommands("s1")
	if len(cmds) != 1 || cmds[0].Type != "warn" || cmds[0].Reason != "Be nice" {
		t.Fatalf("commands = %+v", cmds)
	}
	_ = a.Players.Read("s1", func(b *players.Book) {
		if s, ok := b.SeenCopy(accPlayer); !ok || s.Sessions != 1 {
			t.Fatalf("seen = %+v", s)
		}
	})
	joins := 0
	for _, e := range a.Players.LogTail("s1", players.LogQuery{Limit: 20}) {
		if e.Action == "join" {
			joins++
		}
	}
	if joins != 1 {
		t.Fatalf("%d join entries", joins)
	}
}
