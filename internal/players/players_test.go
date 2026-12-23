package players

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	accA = "0123456789abcdef0123456789abcdef"
	accB = "fedcba9876543210fedcba9876543210"
)

func TestAccountID(t *testing.T) {
	cases := []struct {
		in, want string
		ok       bool
	}{
		{" 0123456789ABCDEF0123456789abcdef ", accA, true},
		{"0123456789abcdef0123456789abcde", "", false},
		{"0123456789abcdef0123456789abcdeg", "", false},
		{"", "", false},
	}
	for _, c := range cases {
		got, ok := AccountID(c.in)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("AccountID(%q) = %q, %v", c.in, got, ok)
		}
	}
}

func TestCleanIdent(t *testing.T) {
	cases := []struct{ in, want string }{
		{"76561198000000000", "76561198000000000"},
		{"0", ""},
		{"000", ""},
		{" null ", ""},
		{"a b", ""},
		{"undefined", ""},
		{"hw-1", "hw-1"},
		{" HW-ABC ", "hw-abc"},
		{strings.Repeat("x", 200), ""},
	}
	for _, c := range cases {
		if got := CleanIdent(c.in); got != c.want {
			t.Errorf("CleanIdent(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRequestApproveDeny(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var b Book
	b.AddRequest(Player{AccountID: accA, Name: "Ann"}, now)
	b.AddRequest(Player{AccountID: accB, Name: "Bob"}, now.Add(time.Minute))
	b.AddRequest(Player{AccountID: accA}, now.Add(2*time.Minute)) // tries again: moves to the front, keeps its name
	if len(b.Requests) != 2 || b.Requests[0].AccountID != accA || b.Requests[0].Tries != 2 || b.Requests[0].Name != "Ann" || !b.Requests[0].FirstAt.Equal(now) {
		t.Fatalf("requests = %+v", b.Requests)
	}
	e, err := b.Approve(accA, "deniz", now)
	if err != nil || e.Name != "Ann" || e.AddedBy != "deniz" || !b.Whitelisted(accA) {
		t.Fatalf("approve: %+v %v", e, err)
	}
	if _, ok := b.Request(accA); ok {
		t.Fatal("approved request is still there")
	}
	// A whitelisted account gets no new request.
	b.AddRequest(Player{AccountID: accA, Name: "Ann"}, now)
	if _, ok := b.Request(accA); ok {
		t.Fatal("whitelisted account got a request")
	}
	if _, err := b.Deny(accB); err != nil || len(b.Requests) != 0 {
		t.Fatalf("deny: %v %+v", err, b.Requests)
	}
	if _, err := b.Deny(accB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deny twice: %v", err)
	}
	// Denied players can try again.
	b.AddRequest(Player{AccountID: accB, Name: "Bob"}, now)
	if r, ok := b.Request(accB); !ok || r.Tries != 1 {
		t.Fatalf("request after deny: %+v", r)
	}
	// Adding by hand drops the request too.
	b.AddEntry(Entry{AccountID: accB, Name: "Bob"})
	if _, ok := b.Request(accB); ok || len(b.WhitelistIDs()) != 2 {
		t.Fatal("manual add kept the request")
	}
	if _, err := b.RemoveEntry(accB); err != nil || b.Whitelisted(accB) {
		t.Fatal("remove failed")
	}
	// The newest 100 requests are kept.
	for i := range 120 {
		b.AddRequest(Player{AccountID: fmt.Sprintf("%032x", i+1000)}, now)
	}
	if len(b.Requests) != MaxRequests {
		t.Fatalf("%d requests kept", len(b.Requests))
	}
}

func TestBans(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		ban    Ban
		at     time.Time
		active bool
	}{
		{"permanent", Ban{}, now.Add(1000 * time.Hour), true},
		{"before expiry", Ban{Until: now.Add(time.Hour)}, now.Add(59 * time.Minute), true},
		{"at expiry", Ban{Until: now.Add(time.Hour)}, now.Add(time.Hour), false},
		{"lifted", Ban{LiftedAt: now}, now, false},
	}
	for _, c := range cases {
		if got := c.ban.Active(c.at); got != c.active {
			t.Errorf("%s: Active = %v", c.name, got)
		}
	}
	var b Book
	b.AddBan(Ban{ID: "b1", AccountID: accA, By: "deniz", Until: now.Add(time.Hour)}, now)
	b.AddBan(Ban{ID: "b2", AccountID: accB, By: "deniz"}, now)
	if got := b.ActiveBans(now.Add(2 * time.Hour)); len(got) != 1 || got[0].ID != "b2" {
		t.Fatalf("after expiry: %+v", got)
	}
	// A new ban replaces the account's active one.
	b.AddBan(Ban{ID: "b3", AccountID: accB, By: "ayse"}, now.Add(time.Minute))
	if x, ok := b.BanOf(accB, now.Add(time.Minute)); !ok || x.ID != "b3" {
		t.Fatalf("BanOf = %+v", x)
	}
	if bans := b.BansOf(accB); len(bans) != 2 || bans[1].LiftedBy != "ayse" {
		t.Fatalf("BansOf = %+v", bans)
	}
	if _, err := b.LiftBan("b3", "deniz", now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := b.LiftBan("b3", "deniz", now.Add(3*time.Minute)); err == nil {
		t.Fatal("lifted twice")
	}
	if _, err := b.LiftBan("nope", "deniz", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lift unknown: %v", err)
	}
}

func TestWarningsAndSeen(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var b Book
	b.AddWarning(Warning{ID: "w1", AccountID: accA, Reason: "rdm"})
	if len(b.Unseen(accA)) != 1 || b.SeeWarning("w1", accB, now) {
		t.Fatal("warning seen by the wrong player")
	}
	if !b.SeeWarning("w1", accA, now) || len(b.Unseen(accA)) != 0 || b.SeeWarning("w1", accA, now) {
		t.Fatal("SeeWarning")
	}
	b.See(Player{AccountID: accA, Name: "Ann", IDs: IDs{SteamID: "765", HardwareID: "0"}}, true, now)
	b.See(Player{AccountID: accA, Name: "Annie", IDs: IDs{DiscordID: "123"}}, true, now.Add(time.Hour))
	b.See(Player{AccountID: accA, Name: "Ann"}, false, now.Add(2*time.Hour))
	b.AddPlaytime(accA, 90*time.Second, now.Add(2*time.Hour))
	s, _ := b.SeenCopy(accA)
	if s.Sessions != 2 || s.Name != "Ann" || strings.Join(s.Names, ",") != "Ann,Annie" || s.PlaytimeSec != 90 || !s.FirstAt.Equal(now) {
		t.Fatalf("seen = %+v", s)
	}
	if s.SteamID != "765" || s.DiscordID != "123" || s.HardwareID != "" {
		t.Fatalf("ids = %+v", s.IDs)
	}
	if b.NameOf(accA) != "Ann" || b.NameOf(accB) != "" {
		t.Fatal("NameOf")
	}
}

func TestJoinMode(t *testing.T) {
	var w Whitelist
	if w.Mode() != JoinEveryone {
		t.Fatalf("empty = %s", w.Mode())
	}
	// Files from 0.5.0 have only "on".
	if (Whitelist{On: true}).Mode() != JoinWhitelist {
		t.Fatal("an old file's whitelist")
	}
	for _, m := range []JoinMode{JoinAdmins, JoinWhitelist, JoinAdmins, JoinEveryone} {
		w.SetMode(m)
		if w.Mode() != m {
			t.Fatalf("set %s, got %s", m, w.Mode())
		}
		// 0.5.0 reads only "on": it must not open a server that isn't open to everyone.
		if w.On != (m != JoinEveryone) {
			t.Fatalf("%s: on = %v", m, w.On)
		}
	}
	if ValidJoinMode("") || ValidJoinMode("nobody") || !ValidJoinMode(JoinAdmins) {
		t.Fatal("ValidJoinMode")
	}
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	if err := s.Update("srv1", func(b *Book) error {
		b.Whitelist.On = true
		b.AddEntry(Entry{AccountID: accA, Name: "Ann"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A failing change is undone.
	if err := s.Update("srv1", func(b *Book) error { b.Whitelist.On = false; return errors.New("no") }); err == nil {
		t.Fatal("error lost")
	}
	_ = s.Read("srv1", func(b *Book) {
		if !b.Whitelist.On {
			t.Fatal("failed change was kept")
		}
	})
	if err := s.Update("srv1", func(b *Book) error { b.AddBan(Ban{ID: "b1", AccountID: accB}, time.Now()); return nil }); err != nil {
		t.Fatal(err)
	}
	// Touch waits; Flush writes.
	s.Touch("srv1", func(b *Book) { b.See(Player{AccountID: accB, Name: "Bob"}, true, time.Now()) })
	s.Flush()

	s2 := Open(dir)
	_ = s2.Read("srv1", func(b *Book) {
		if !b.Whitelist.On || !b.Whitelisted(accA) || len(b.Bans) != 1 || b.Players[accB] == nil {
			t.Fatalf("reopened book = %+v", b)
		}
	})

	// A damaged file falls back to the .bak (the state before the last write).
	path := filepath.Join(dir, "srv1.json")
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	s3 := Open(dir)
	if err := s3.Read("srv1", func(b *Book) {
		if !b.Whitelisted(accA) || len(b.Bans) != 1 {
			t.Fatalf("from .bak: %+v", b)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".damaged"); err != nil {
		t.Fatal("damaged copy not kept")
	}
	// Neither readable: the book refuses changes instead of starting empty.
	_ = os.WriteFile(path, []byte("{broken"), 0o600)
	_ = os.WriteFile(path+".bak", nil, 0o600)
	s4 := Open(dir)
	if err := s4.Update("srv1", func(b *Book) error { return nil }); err == nil {
		t.Fatal("damaged book accepted a change")
	}

	// Bad ids never reach the file system.
	if err := s.Update("../x", func(b *Book) error { return nil }); err == nil {
		t.Fatal("bad server id accepted")
	}

	s.Log("srv1", LogEntry{Source: SourceGame, Actor: "Ann", ActorID: accA, Action: "join"})
	s.Forget("srv1")
	for _, p := range []string{"srv1.json", "srv1.json.bak", "srv1-log.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, p)); !os.IsNotExist(err) {
			t.Errorf("%s left after Forget", p)
		}
	}
}

func TestLogRotationAndQuery(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	s.LogLimit = 2000
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	for i := range 60 {
		e := LogEntry{At: start.Add(time.Duration(i) * time.Second), Source: SourceGame, Actor: fmt.Sprintf("p%d", i), ActorID: accA, Action: "join"}
		if i%10 == 0 {
			e.ActorID, e.Action, e.Detail = accB, "rejected", "whitelist"
		}
		s.Log("srv1", e)
	}
	cur, err := os.Stat(filepath.Join(dir, "srv1-log.jsonl"))
	if err != nil || cur.Size() > 2000 {
		t.Fatalf("current log: %v %v", cur, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "srv1-log.jsonl.1")); err != nil {
		t.Fatal("no rotated log")
	}
	got := s.LogTail("srv1", LogQuery{Limit: 5})
	if len(got) != 5 || got[0].Actor != "p59" || got[4].Actor != "p55" {
		t.Fatalf("tail = %+v", got)
	}
	// Paging with before continues across the rotated file.
	older := s.LogTail("srv1", LogQuery{Before: got[4].At, Limit: 1000})
	if len(older) == 0 || older[0].Actor != "p54" {
		t.Fatalf("older = %+v", older)
	}
	if len(older)+5 >= 60 {
		t.Fatalf("rotation kept everything (%d)", len(older)+5)
	}
	rej := s.LogTail("srv1", LogQuery{AccountID: accB, Limit: 100})
	for _, e := range rej {
		if e.ActorID != accB {
			t.Fatalf("account filter let %+v through", e)
		}
	}
	if q := s.LogTail("srv1", LogQuery{Q: "WHITELIST"}); len(q) != len(rej) {
		t.Fatalf("q found %d, account %d", len(q), len(rej))
	}
}

func TestIdentTrust(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var b Book
	join := func(acc string, ids IDs) { b.See(Player{AccountID: acc, IDs: ids}, true, now) }
	find := func(acc, kind string) Ident {
		for _, id := range b.IdentsOf(acc) {
			if id.Kind == kind {
				return id
			}
		}
		return Ident{}
	}
	join(accA, IDs{SteamID: "765", DiscordID: "42"})
	join(accA, IDs{SteamID: "765", DiscordID: "42"})
	if id := find(accA, "steamId"); id.Sessions != 2 || id.Trusted || id.SharedWithOthers {
		t.Fatalf("two sessions = %+v", id)
	}
	// A session without a value neither counts nor breaks the run; a snapshot (no join) doesn't count.
	join(accA, IDs{DiscordID: "42"})
	b.See(Player{AccountID: accA, IDs: IDs{SteamID: "765"}}, false, now)
	if id := find(accA, "steamId"); id.Sessions != 2 || id.Trusted {
		t.Fatalf("run = %+v", id)
	}
	join(accA, IDs{SteamID: "765", DiscordID: "42"})
	if id := find(accA, "steamId"); id.Sessions != 3 || !id.Trusted || id.Value != "765" {
		t.Fatalf("three sessions = %+v", id)
	}
	if id := find(accA, "discordId"); id.Sessions != 4 || !id.Trusted {
		t.Fatalf("discord = %+v", id)
	}
	// Another account reports the same Discord ID: no longer trusted, for either of them.
	join(accB, IDs{DiscordID: "42"})
	if id := find(accA, "discordId"); id.Trusted || !id.SharedWithOthers {
		t.Fatalf("shared discord for A = %+v", id)
	}
	if id := find(accB, "discordId"); id.Trusted || !id.SharedWithOthers || id.Sessions != 1 {
		t.Fatalf("shared discord for B = %+v", id)
	}
	// ... and it stays shared after B moves on: the index remembers every account that ever reported it.
	join(accB, IDs{DiscordID: "43"})
	if id := find(accA, "discordId"); !id.SharedWithOthers {
		t.Fatalf("history forgotten = %+v", id)
	}
	// A new value starts over.
	join(accA, IDs{SteamID: "999"})
	if id := find(accA, "steamId"); id.Sessions != 1 || id.Trusted || id.Value != "999" {
		t.Fatalf("new value = %+v", id)
	}
	// Placeholders are never tracked; unknown accounts have none.
	join(accA, IDs{HardwareID: "0"})
	if find(accA, "hardwareId").Kind != "" || len(b.IdentsOf("nobody")) != 0 || b.IdentsOf("nobody") == nil {
		t.Fatal("placeholder or unknown account")
	}
	// A book written before the index builds it from the players seen.
	old := Book{Players: map[string]*Seen{accA: {AccountID: accA, IDs: IDs{SteamID: "1"}}, accB: {AccountID: accB, IDs: IDs{SteamID: "1"}}}}
	old.FillIdents()
	if !old.SharedWithOthers("steamId", "1", accA) || old.SharedWithOthers("steamId", "2", accA) {
		t.Fatalf("filled index = %+v", old.Idents)
	}
}

func TestIdentIndexPrune(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var b Book
	for i := range maxIdents + 1 {
		b.noteIdent("hardwareId", fmt.Sprint("hw", i), accA, now.Add(time.Duration(i)*time.Second))
	}
	if len(b.Idents) != maxIdents*9/10 || b.Idents["hardwareId:hw0"] != nil || b.Idents[fmt.Sprint("hardwareId:hw", maxIdents)] == nil {
		t.Fatalf("pruned to %d", len(b.Idents))
	}
}

func TestBumpRequest(t *testing.T) {
	now := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	var b Book
	if b.BumpRequest(Player{AccountID: accA}, now) {
		t.Fatal("bumped a request that isn't there")
	}
	b.AddRequest(Player{AccountID: accA, Name: "Ann"}, now)
	b.AddRequest(Player{AccountID: accB, Name: "Bob"}, now)
	if !b.BumpRequest(Player{AccountID: accA}, now.Add(time.Minute)) {
		t.Fatal("no bump")
	}
	r := b.Requests[0]
	if len(b.Requests) != 2 || r.AccountID != accA || r.Tries != 2 || r.Name != "Ann" || !r.LastAt.Equal(now.Add(time.Minute)) || b.Requests[1].AccountID != accB {
		t.Fatalf("requests = %+v", b.Requests)
	}
}

func TestKnownAndForget(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	known := map[string]bool{"srv1": true}
	s.Known = func(id string) bool { return known[id] }
	s.Touch("gone", func(b *Book) { b.See(Player{AccountID: accA}, true, time.Now()) })
	s.Log("gone", LogEntry{Action: "join"})
	if err := s.Update("gone", func(b *Book) error { return nil }); !errors.Is(err, ErrUnknownServer) {
		t.Fatalf("update of an unknown server: %v", err)
	}
	s.Flush()
	if left, _ := filepath.Glob(filepath.Join(dir, "gone*")); len(left) != 0 {
		t.Fatalf("files for an unknown server: %v", left)
	}
	// A server removed while a delayed save waits: nothing comes back.
	s.Touch("srv1", func(b *Book) { b.See(Player{AccountID: accA}, true, time.Now()) })
	s.Log("srv1", LogEntry{Action: "join"})
	s.Forget("srv1")
	delete(known, "srv1")
	s.Touch("srv1", func(b *Book) { b.See(Player{AccountID: accB}, true, time.Now()) })
	s.Log("srv1", LogEntry{Action: "leave"})
	s.Flush()
	if left, _ := filepath.Glob(filepath.Join(dir, "srv1*")); len(left) != 0 {
		t.Fatalf("files back after Forget: %v", left)
	}
}

func TestLogRing(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir)
	start := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	// Long details, so the file is several read chunks and lines cross chunk borders.
	pad := strings.Repeat("d", 350)
	for i := range 700 {
		e := LogEntry{At: start.Add(time.Duration(i) * time.Second), Source: SourceGame, Actor: fmt.Sprint("p", i), ActorID: accA, Action: "join", Detail: pad}
		if i%100 == 7 {
			e.ActorID, e.Action = accB, "rejected"
		}
		s.Log("srv1", e)
	}
	if fi, err := os.Stat(filepath.Join(dir, "srv1-log.jsonl")); err != nil || fi.Size() < 3*64<<10 {
		t.Fatalf("log too small for the test: %v %v", fi, err)
	}
	// Everything in the files is read back in order, from memory or from the end of the files.
	all := s.LogTail("srv1", LogQuery{Limit: 1000})
	if len(all) != 700 {
		t.Fatalf("got %d entries", len(all))
	}
	for i, e := range all {
		if e.Actor != fmt.Sprint("p", 699-i) {
			t.Fatalf("entry %d = %s", i, e.Actor)
		}
	}
	// The newest come from the ring, and new writes join it.
	s.Log("srv1", LogEntry{At: start.Add(time.Hour), Actor: "late", ActorID: accA, Action: "leave"})
	if got := s.LogTail("srv1", LogQuery{Limit: 2}); len(got) != 2 || got[0].Actor != "late" || got[1].Actor != "p699" {
		t.Fatalf("tail = %+v", got)
	}
	// A rare match past the ring is still found in the files.
	rej := s.LogTail("srv1", LogQuery{AccountID: accB, Limit: 100})
	if len(rej) != 7 || rej[6].Actor != "p7" {
		t.Fatalf("rejected = %d", len(rej))
	}
	// A page older than the ring.
	if got := s.LogTail("srv1", LogQuery{Before: start.Add(10 * time.Second), Limit: 3}); len(got) != 3 || got[0].Actor != "p9" {
		t.Fatalf("old page = %+v", got)
	}
	// A fresh store fills its ring from the end of the file.
	s2 := Open(dir)
	if got := s2.LogTail("srv1", LogQuery{Limit: 1}); len(got) != 1 || got[0].Actor != "late" {
		t.Fatalf("reopened tail = %+v", got)
	}
}
