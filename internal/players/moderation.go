package players

import (
	"errors"
	"slices"
	"sort"
	"time"
)

// Player reports, staff notes, the queue's priority list and the warnings an automatic ban counts.

// Limits on reports, notes and the priority list. Reports past MaxReports drop closed ones first. Notes and priority
// entries are never dropped on their own: a full list refuses new ones until something is removed.
const (
	MaxReports        = 300
	MaxOpenReports    = 5 // per account, claimed ones included
	MaxNearby         = 5
	MinReportText     = 5
	MaxReportText     = 300
	MaxOutcome        = 200
	MaxClosedShown    = 100
	MaxNoteText       = 500
	MaxNotesPerPlayer = 50
	MaxNotes          = 5000
	MaxPriority       = 1000
)

// Errors of the lists above.
var (
	ErrTooManyOpen = errors.New("too many open reports")
	ErrReportState = errors.New("the report's status doesn't allow this")
	ErrPlayerNotes = errors.New("too many notes about this player")
	ErrNotes       = errors.New("too many notes on this server")
	ErrPriority    = errors.New("the priority list is full")
)

// Report states.
const (
	ReportOpen    = "open"
	ReportClaimed = "claimed"
	ReportClosed  = "closed"
)

// Report is something a player told the staff from the game. Outcome is a staff note; the player never sees it.
type Report struct {
	ID        string         `json:"id"`
	AccountID string         `json:"accountId"`
	Name      string         `json:"name"`
	Text      string         `json:"text"`
	Nearby    []ReportPlayer `json:"nearby"` // nearest first
	At        time.Time      `json:"at"`
	Status    string         `json:"status"`
	ClaimedBy string         `json:"claimedBy,omitempty"`
	ClaimedAt time.Time      `json:"claimedAt,omitzero"`
	ClosedBy  string         `json:"closedBy,omitempty"`
	ClosedAt  time.Time      `json:"closedAt,omitzero"`
	Outcome   string         `json:"outcome,omitempty"`
}

// ReportPlayer is a player who was near the reporter. Distance is in metres.
type ReportPlayer struct {
	AccountID string `json:"accountId"`
	Name      string `json:"name"`
	Distance  int    `json:"distance"`
}

// Note is something staff wrote down about a player. Players never see notes.
type Note struct {
	ID        string    `json:"id"`
	AccountID string    `json:"accountId"`
	Text      string    `json:"text"`
	By        string    `json:"by"`
	At        time.Time `json:"at"`
}

// ---------- reports ----------

// AddReport stores a new report, unless its account already has MaxOpenReports that aren't closed.
func (b *Book) AddReport(r Report) error {
	open := 0
	for _, x := range b.Reports {
		if x.AccountID == r.AccountID && x.Status != ReportClosed {
			open++
		}
	}
	if open >= MaxOpenReports {
		return ErrTooManyOpen
	}
	b.Reports = append(b.Reports, r)
	for len(b.Reports) > MaxReports {
		i := max(slices.IndexFunc(b.Reports, func(x Report) bool { return x.Status == ReportClosed }), 0)
		b.Reports = slices.Delete(b.Reports, i, i+1)
	}
	return nil
}

func (b *Book) report(id string) *Report {
	for i := range b.Reports {
		if b.Reports[i].ID == id {
			return &b.Reports[i]
		}
	}
	return nil
}

// ClaimReport marks a report as handled by someone, taking it over from whoever had it. changed is false when they
// already had it. A closed report has to be reopened first (ErrReportState).
func (b *Book) ClaimReport(id, by string, now time.Time) (r Report, changed bool, err error) {
	x := b.report(id)
	switch {
	case x == nil:
		return Report{}, false, ErrNotFound
	case x.Status == ReportClosed:
		return *x, false, ErrReportState
	case x.Status == ReportClaimed && x.ClaimedBy == by:
		return *x, false, nil
	}
	x.Status, x.ClaimedBy, x.ClaimedAt = ReportClaimed, by, now
	return *x, true, nil
}

// CloseReport closes an open or claimed report.
func (b *Book) CloseReport(id, by, outcome string, now time.Time) (Report, error) {
	x := b.report(id)
	if x == nil {
		return Report{}, ErrNotFound
	}
	if x.Status == ReportClosed {
		return *x, ErrReportState
	}
	x.Status, x.ClosedBy, x.ClosedAt, x.Outcome = ReportClosed, by, now, outcome
	return *x, nil
}

// ReopenReport makes a closed report open again, claimed by nobody.
func (b *Book) ReopenReport(id string) (Report, error) {
	x := b.report(id)
	if x == nil {
		return Report{}, ErrNotFound
	}
	if x.Status != ReportClosed {
		return *x, ErrReportState
	}
	x.Status, x.Outcome = ReportOpen, ""
	x.ClaimedBy, x.ClaimedAt, x.ClosedBy, x.ClosedAt = "", time.Time{}, "", time.Time{}
	return *x, nil
}

// OpenReports is how many reports aren't closed.
func (b *Book) OpenReports() int {
	n := 0
	for _, x := range b.Reports {
		if x.Status != ReportClosed {
			n++
		}
	}
	return n
}

// ListReports returns copies of the reports: with open the ones not closed (newest first), then with closed the
// MaxClosedShown closed last.
func (b *Book) ListReports(open, closed bool) []Report {
	out, done := []Report{}, []Report{}
	for i := len(b.Reports) - 1; i >= 0; i-- {
		r := b.Reports[i]
		r.Nearby = append([]ReportPlayer{}, r.Nearby...)
		if r.Status == ReportClosed {
			done = append(done, r)
		} else if open {
			out = append(out, r)
		}
	}
	if closed {
		sort.SliceStable(done, func(i, j int) bool { return done[i].ClosedAt.After(done[j].ClosedAt) })
		out = append(out, done[:min(len(done), MaxClosedShown)]...)
	}
	return out
}

// ---------- notes ----------

// AddNote stores a note, unless the player or the server has as many as it can keep.
func (b *Book) AddNote(n Note) error {
	if len(b.Notes) >= MaxNotes {
		return ErrNotes
	}
	of := 0
	for _, x := range b.Notes {
		if x.AccountID == n.AccountID {
			of++
		}
	}
	if of >= MaxNotesPerPlayer {
		return ErrPlayerNotes
	}
	b.Notes = append(b.Notes, n)
	return nil
}

// Note returns a note.
func (b *Book) Note(id string) (Note, bool) {
	for _, n := range b.Notes {
		if n.ID == id {
			return n, true
		}
	}
	return Note{}, false
}

// RemoveNote deletes a note.
func (b *Book) RemoveNote(id string) {
	b.Notes = slices.DeleteFunc(b.Notes, func(n Note) bool { return n.ID == id })
}

// NotesOf returns the notes about an account, newest first.
func (b *Book) NotesOf(accountID string) []Note {
	out := []Note{}
	for i := len(b.Notes) - 1; i >= 0; i-- {
		if b.Notes[i].AccountID == accountID {
			out = append(out, b.Notes[i])
		}
	}
	return out
}

// ---------- queue priority ----------

// AddPriority puts an account on the queue's priority list (an existing entry is replaced).
func (b *Book) AddPriority(e Entry) error {
	for i := range b.Priority {
		if b.Priority[i].AccountID == e.AccountID {
			b.Priority[i] = e
			return nil
		}
	}
	if len(b.Priority) >= MaxPriority {
		return ErrPriority
	}
	b.Priority = append(b.Priority, e)
	return nil
}

// RemovePriority takes an account off the priority list.
func (b *Book) RemovePriority(accountID string) (Entry, error) {
	for i, e := range b.Priority {
		if e.AccountID == accountID {
			b.Priority = slices.Delete(b.Priority, i, i+1)
			return e, nil
		}
	}
	return Entry{}, ErrNotFound
}

// PriorityIDs returns the accounts on the priority list, sorted.
func (b *Book) PriorityIDs() []string {
	out := make([]string, 0, len(b.Priority))
	for _, e := range b.Priority {
		out = append(out, e.AccountID)
	}
	sort.Strings(out)
	return out
}

// ---------- automatic bans ----------

// WarningsSinceBan counts an account's warnings newer than its last ban (lifted or not, still in the list or dropped
// from it) and, when since is set, not older than since.
func (b *Book) WarningsSinceBan(accountID string, since time.Time) int {
	last := b.BanResets[accountID]
	for _, x := range b.Bans {
		if x.AccountID == accountID && x.At.After(last) {
			last = x.At
		}
	}
	n := 0
	for _, w := range b.Warnings {
		if w.AccountID == accountID && w.At.After(last) && !w.At.Before(since) {
			n++
		}
	}
	return n
}

// keepReset remembers the time of a ban that is about to be dropped from the full list, so the account's warnings up
// to it stay out of WarningsSinceBan. Accounts with no warning that old left are forgotten, so BanResets never holds
// more accounts than there are warnings.
func (b *Book) keepReset(x Ban) {
	if b.BanResets == nil {
		b.BanResets = map[string]time.Time{}
	}
	if x.At.After(b.BanResets[x.AccountID]) {
		b.BanResets[x.AccountID] = x.At
	}
	oldest := map[string]time.Time{}
	for _, w := range b.Warnings {
		if at, ok := oldest[w.AccountID]; !ok || w.At.Before(at) {
			oldest[w.AccountID] = w.At
		}
	}
	for acc, reset := range b.BanResets {
		if at, ok := oldest[acc]; !ok || at.After(reset) {
			delete(b.BanResets, acc)
		}
	}
	if len(b.BanResets) == 0 {
		b.BanResets = nil
	}
}
