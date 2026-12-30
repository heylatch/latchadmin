package players

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

func TestReportFlow(t *testing.T) {
	var b Book
	if err := b.AddReport(Report{ID: "r1", AccountID: accA, Status: ReportOpen, At: t0}); err != nil {
		t.Fatal(err)
	}
	steps := []struct {
		name    string
		do      func() (Report, error)
		err     error
		status  string
		claimed string
	}{
		{"reopen an open one", func() (Report, error) { return b.ReopenReport("r1") }, ErrReportState, ReportOpen, ""},
		{"claim", func() (Report, error) { r, _, err := b.ClaimReport("r1", "ann", t0); return r, err }, nil, ReportClaimed, "ann"},
		{"take over", func() (Report, error) { r, _, err := b.ClaimReport("r1", "bob", t0); return r, err }, nil, ReportClaimed, "bob"},
		{"close", func() (Report, error) { return b.CloseReport("r1", "ann", "talked to them", t0) }, nil, ReportClosed, "bob"},
		{"close twice", func() (Report, error) { return b.CloseReport("r1", "bob", "other", t0) }, ErrReportState, ReportClosed, "bob"},
		{"claim a closed one", func() (Report, error) { r, _, err := b.ClaimReport("r1", "ann", t0); return r, err }, ErrReportState, ReportClosed, "bob"},
		{"reopen", func() (Report, error) { return b.ReopenReport("r1") }, nil, ReportOpen, ""},
		{"unknown", func() (Report, error) { return b.CloseReport("nope", "ann", "", t0) }, ErrNotFound, "", ""},
	}
	for _, s := range steps {
		r, err := s.do()
		if !errors.Is(err, s.err) || r.Status != s.status || r.ClaimedBy != s.claimed {
			t.Errorf("%s: %+v, %v", s.name, r, err)
		}
	}
	if r := b.Reports[0]; r.Outcome != "" || r.ClosedBy != "" || !r.ClosedAt.IsZero() || !r.ClaimedAt.IsZero() {
		t.Errorf("reopened report keeps its end: %+v", r)
	}
	if _, changed, _ := b.ClaimReport("r1", "ann", t0); !changed {
		t.Error("claim not reported as a change")
	}
	if _, changed, err := b.ClaimReport("r1", "ann", t0); changed || err != nil {
		t.Errorf("claiming your own again: %v %v", changed, err)
	}
}

func TestReportLimitsAndPruning(t *testing.T) {
	var b Book
	for i := range MaxOpenReports {
		if err := b.AddReport(Report{ID: fmt.Sprint("a", i), AccountID: accA, Status: ReportOpen}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, _ = b.ClaimReport("a0", "ann", t0) // a claimed report still counts
	if err := b.AddReport(Report{ID: "a9", AccountID: accA, Status: ReportOpen}); !errors.Is(err, ErrTooManyOpen) {
		t.Fatalf("sixth open report: %v", err)
	}
	if _, err := b.CloseReport("a1", "ann", "", t0); err != nil {
		t.Fatal(err)
	}
	if err := b.AddReport(Report{ID: "a9", AccountID: accA, Status: ReportOpen}); err != nil {
		t.Fatalf("after closing one: %v", err)
	}
	// Fill up: the closed one goes first, then the oldest.
	for i := len(b.Reports); i < MaxReports+1; i++ {
		_ = b.AddReport(Report{ID: fmt.Sprint("x", i), AccountID: fmt.Sprintf("%032x", i), Status: ReportOpen})
	}
	has := func(id string) bool { return b.report(id) != nil }
	if len(b.Reports) != MaxReports || has("a1") || !has("a0") {
		t.Fatalf("%d kept, a1 %v, a0 %v", len(b.Reports), has("a1"), has("a0"))
	}
	_ = b.AddReport(Report{ID: "last", AccountID: accB, Status: ReportOpen})
	if len(b.Reports) != MaxReports || has("a0") || !has("last") {
		t.Fatal("the oldest open report should go once none is closed")
	}
}

func TestListReports(t *testing.T) {
	var b Book
	for i := range 120 {
		id := fmt.Sprint("c", i)
		_ = b.AddReport(Report{ID: id, AccountID: fmt.Sprintf("%032x", i), Status: ReportOpen})
		_, _ = b.CloseReport(id, "ann", "", t0.Add(time.Duration(i)*time.Minute))
	}
	for _, id := range []string{"o1", "o2", "o3"} {
		_ = b.AddReport(Report{ID: id, AccountID: accA, Status: ReportOpen})
	}
	_, _, _ = b.ClaimReport("o2", "ann", t0)
	ids := func(l []Report) string {
		var out []string
		for _, r := range l[:min(len(l), 5)] {
			out = append(out, r.ID)
		}
		return strings.Join(out, ",")
	}
	all := b.ListReports(true, true)
	if ids(all) != "o3,o2,o1,c119,c118" || len(all) != 3+MaxClosedShown {
		t.Fatalf("all: %s, %d", ids(all), len(all))
	}
	if l := b.ListReports(true, false); ids(l) != "o3,o2,o1" || l[0].Nearby == nil {
		t.Fatalf("open: %s", ids(l))
	}
	if l := b.ListReports(false, true); ids(l) != "c119,c118,c117,c116,c115" {
		t.Fatalf("closed: %s", ids(l))
	}
	if b.OpenReports() != 3 {
		t.Fatal("OpenReports")
	}
	if l := (&Book{}).ListReports(true, true); l == nil {
		t.Fatal("nil list")
	}
}

func TestNotesCaps(t *testing.T) {
	var b Book
	for i := range MaxNotesPerPlayer {
		if err := b.AddNote(Note{ID: fmt.Sprint("a", i), AccountID: accA}); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.AddNote(Note{ID: "more", AccountID: accA}); !errors.Is(err, ErrPlayerNotes) {
		t.Fatalf("over the player's cap: %v", err)
	}
	b.RemoveNote("a0")
	if err := b.AddNote(Note{ID: "more", AccountID: accA}); err != nil {
		t.Fatalf("after removing one: %v", err)
	}
	if n := b.NotesOf(accA); len(n) != MaxNotesPerPlayer || n[0].ID != "more" {
		t.Fatalf("%d notes, first %s", len(n), n[0].ID)
	}
	if b.NotesOf(accB) == nil {
		t.Fatal("nil notes")
	}
	for i := len(b.Notes); i < MaxNotes; i++ {
		b.Notes = append(b.Notes, Note{ID: fmt.Sprint(i), AccountID: fmt.Sprintf("%032x", i)})
	}
	if err := b.AddNote(Note{ID: "z", AccountID: accB}); !errors.Is(err, ErrNotes) {
		t.Fatalf("over the server's cap: %v", err)
	}
}

func TestPriorityList(t *testing.T) {
	var b Book
	_ = b.AddPriority(Entry{AccountID: accB, Name: "Bob"})
	_ = b.AddPriority(Entry{AccountID: accA, Name: "Ann"})
	_ = b.AddPriority(Entry{AccountID: accB, Name: "Bobby"})
	if !slices.Equal(b.PriorityIDs(), []string{accA, accB}) || b.Priority[0].Name != "Bobby" || b.NameOf(accB) != "Bobby" {
		t.Fatalf("priority = %+v", b.Priority)
	}
	if _, err := b.RemovePriority(accB); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RemovePriority(accB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("remove twice: %v", err)
	}
	for i := len(b.Priority); i < MaxPriority; i++ {
		_ = b.AddPriority(Entry{AccountID: fmt.Sprintf("%032x", i)})
	}
	if err := b.AddPriority(Entry{AccountID: accB}); !errors.Is(err, ErrPriority) {
		t.Fatalf("full list: %v", err)
	}
	if err := b.AddPriority(Entry{AccountID: accA, Name: "New"}); err != nil {
		t.Fatalf("changing an entry of a full list: %v", err)
	}
	if (&Book{}).PriorityIDs() == nil {
		t.Fatal("nil ids")
	}
}

func TestWarningsSinceBan(t *testing.T) {
	day := 24 * time.Hour
	b := Book{Warnings: []Warning{
		{AccountID: accA, At: t0.Add(-40 * day)}, {AccountID: accA, At: t0.Add(-10 * day)},
		{AccountID: accB, At: t0.Add(-day)}, {AccountID: accA, At: t0},
	}}
	cases := []struct {
		name  string
		bans  []Ban
		since time.Time
		want  int
	}{
		{"ever", nil, time.Time{}, 3},
		{"30 days", nil, t0.Add(-30 * day), 2},
		{"exactly at the edge", nil, t0.Add(-10 * day), 2},
		{"a ban resets the count", []Ban{{AccountID: accA, At: t0.Add(-5 * day)}}, time.Time{}, 1},
		{"a lifted ban too", []Ban{{AccountID: accA, At: t0.Add(-5 * day), LiftedAt: t0.Add(-4 * day)}}, time.Time{}, 1},
		{"the last ban counts", []Ban{{AccountID: accA, At: t0.Add(-5 * day)}, {AccountID: accA, At: t0.Add(-20 * day)}}, time.Time{}, 1},
		{"someone else's ban", []Ban{{AccountID: accB, At: t0}}, time.Time{}, 3},
	}
	for _, c := range cases {
		b.Bans = c.bans
		if got := b.WarningsSinceBan(accA, c.since); got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
}

// A ban that the full list drops still resets the warnings from before it, also after the book was saved and read
// again; only accounts with such a warning are remembered.
func TestDroppedBanKeepsWarningsReset(t *testing.T) {
	day := 24 * time.Hour
	b := Book{Warnings: []Warning{{AccountID: accA, At: t0.Add(-40 * day)}, {AccountID: accA, At: t0.Add(-10 * day)}, {AccountID: accB, At: t0.Add(-2 * day)}}}
	b.AddBan(Ban{ID: "old", AccountID: accA, At: t0.Add(-20 * day), Until: t0.Add(-19 * day)}, t0)
	b.AddBan(Ban{ID: "first", AccountID: accA, At: t0.Add(-5 * day), Until: t0.Add(-4 * day)}, t0)
	b.AddBan(Ban{ID: "b", AccountID: accB, At: t0.Add(-3 * day), Until: t0.Add(-2*day - time.Hour)}, t0)
	if got := b.WarningsSinceBan(accA, time.Time{}); got != 0 {
		t.Fatalf("before the list is full: %d", got)
	}
	// Enough other bans that ended to push all three out.
	for i := range maxBans {
		b.AddBan(Ban{ID: fmt.Sprint("x", i), AccountID: fmt.Sprintf("%032x", i+1), At: t0.Add(-day), Until: t0.Add(-time.Hour)}, t0)
	}
	if len(b.Bans) != maxBans || len(b.BansOf(accA)) != 0 || len(b.BansOf(accB)) != 0 {
		t.Fatalf("%d bans, %d of the account", len(b.Bans), len(b.BansOf(accA)))
	}
	if got := b.WarningsSinceBan(accA, time.Time{}); got != 0 {
		t.Fatalf("warnings from before the dropped ban count again: %d", got)
	}
	// The later of the account's two bans is the one kept. The other account's warning is newer than its ban, and the
	// accounts without warnings have nothing to reset.
	if len(b.BanResets) != 1 || !b.BanResets[accA].Equal(t0.Add(-5*day)) {
		t.Fatalf("resets = %v", b.BanResets)
	}
	if got := b.WarningsSinceBan(accB, time.Time{}); got != 1 {
		t.Fatalf("the other account: %d", got)
	}
	raw, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	read, err := parseBook(raw)
	if err != nil {
		t.Fatal(err)
	}
	read.AddWarning(Warning{AccountID: accA, At: t0})
	if got := read.WarningsSinceBan(accA, time.Time{}); got != 1 {
		t.Fatalf("after a save and a new warning: %d", got)
	}
	// Once the old warnings are gone, so is the entry.
	read.Warnings = read.Warnings[2:]
	read.AddBan(Ban{ID: "y", AccountID: fmt.Sprintf("%032x", maxBans+1), At: t0.Add(-day), Until: t0.Add(-time.Hour)}, t0)
	if read.BanResets != nil {
		t.Fatalf("resets = %v", read.BanResets)
	}
}

// A book from before 0.6.0 loads, and stays as it was until one of the new lists is used.
func TestOldBookLoads(t *testing.T) {
	dir := t.TempDir()
	oldBan := `{"id":"b1","accountId":"` + accB + `","name":"Bob","reason":"cheats","by":"mod","at":"2026-12-01T00:00:00Z"}`
	old := `{"whitelist":{"on":true,"entries":[{"accountId":"` + accA + `","name":"Ann","addedBy":"x","addedAt":"2026-12-01T00:00:00Z"}]},"requests":null,"bans":[` + oldBan + `],"warnings":null,"players":null,"idents":{}}`
	p := filepath.Join(dir, "s1.json")
	if err := os.WriteFile(p, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	if err := s.Read("s1", func(b *Book) {
		if !b.Whitelisted(accA) || b.OpenReports() != 0 || len(b.Notes) != 0 || len(b.Priority) != 0 || len(b.Bans) != 1 || b.Bans[0].Auto {
			t.Errorf("book = %+v", b)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("s1", func(b *Book) error { b.Whitelist.On = false; return nil }); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(p)
	for _, k := range []string{"reports", "notes", "priority", "banResets", "auto"} {
		if strings.Contains(string(raw), `"`+k+`"`) {
			t.Errorf("an unused list is written: %s", raw)
		}
	}
	// A ban from before the field is written back as it was.
	if !strings.Contains(string(raw), oldBan) {
		t.Errorf("the old ban changed: %s", raw)
	}
}
