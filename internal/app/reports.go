package app

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// Player reports: a player writes one in the game chat, the staff claims and closes it in the panel or the in-game
// menu, and the player is told in chat.

// Limits on new reports per server; the resource also limits each player.
const (
	newReportsPerServer = 30
	newReportsWindow    = 10 * time.Minute
)

// NearbyArg is a player near the reporter, as the resource measured it.
type NearbyArg struct {
	AccountID string  `json:"accountId"`
	Name      string  `json:"name"`
	Distance  float64 `json:"distance"`
}

// maxNearbyDistance caps a reported distance, in metres.
const maxNearbyDistance = 1000

// cleanNearby keeps up to MaxNearby valid entries, each account once and never the reporter.
func cleanNearby(in []NearbyArg, reporter string) []players.ReportPlayer {
	out := []players.ReportPlayer{}
	seen := map[string]bool{reporter: true}
	for _, n := range in {
		acc, ok := players.AccountID(n.AccountID)
		if !ok || seen[acc] {
			continue
		}
		seen[acc] = true
		d := int(min(max(n.Distance, 0), maxNearbyDistance))
		out = append(out, players.ReportPlayer{AccountID: acc, Name: players.Text(n.Name, players.MaxName), Distance: d})
		if len(out) == players.MaxNearby {
			break
		}
	}
	return out
}

// maxMarks is how many combining marks in a row a report keeps: real text stacks two or three on a letter.
const maxMarks = 4

// blank reports whether a character shows nothing although it isn't a space: the format characters (zero-width
// spaces and joiners, the marks that reorder text, the byte order mark, the soft hyphen, tags) and the empty letters
// of Hangul and Braille.
func blank(r rune) bool {
	switch r {
	case 0x115f, 0x1160, 0x3164, 0xffa0, 0x2800:
		return true
	}
	return unicode.Is(unicode.Cf, r)
}

// isMark reports whether a character only adds to the one before it (an accent, a variation selector).
func isMark(r rune) bool { return unicode.In(r, unicode.Mn, unicode.Me) }

// oneLine turns line breaks, tabs and other control characters into spaces, and drops what a reader can't see: the
// characters that show nothing (they'd make an empty report long enough, and the ones that reorder text could make
// it read as something else) and combining marks past maxMarks in a row.
func oneLine(s string) string {
	marks := 0
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case r < 32, r >= 127 && r < 160, r == 0x2028, r == 0x2029:
			marks = 0
			return ' '
		case blank(r):
			return -1 // a run of marks goes on across it
		case isMark(r):
			if marks++; marks > maxMarks {
				return -1
			}
			return r
		}
		marks = 0
		return r
	}, s)), " ")
}

// shownLen counts the characters of a cleaned text that stand on their own: marks add nothing to read.
func shownLen(s string) int {
	n := 0
	for _, r := range s {
		if !isMark(r) {
			n++
		}
	}
	return n
}

// callReport stores a report from a player, who needs no panel user. The caller has checked that the panel sees them
// on the server. The report is on disk before the player hears that it was sent: the player log and the Discord
// message point at it, and newReportsPerServer keeps a wave of them from rewriting the file too often.
func (a *App) callReport(sv store.Server, accountID, name string, args CallArgs) CallResult {
	if !sv.Reports {
		return failed("reportsOff", "Reports are off on this server.")
	}
	text := oneLine(args.Text)
	switch {
	case shownLen(text) < players.MinReportText:
		return failed("tooShort", "Write what happened in a few words.")
	case len([]rune(text)) > players.MaxReportText:
		return failed("invalid", "Keep the report under 300 characters.")
	}
	if p, ok := a.OnlinePlayerOf(sv.ID, accountID); ok && p.Name != "" {
		name = p.Name
	}
	a.game.mu.Lock()
	a.game.init()
	limit := a.game.reports
	a.game.mu.Unlock()
	if ok, _ := limit.Take(sv.ID); !ok {
		return failed("rateLimited", "This server got too many reports. Try again in a few minutes.")
	}
	now := time.Now().UTC()
	r := players.Report{ID: players.NewID("r"), AccountID: accountID, Name: name, Text: text, Nearby: cleanNearby(args.Nearby, accountID), At: now, Status: players.ReportOpen}
	if err := a.Players.Update(sv.ID, func(b *players.Book) error { return b.AddReport(r) }); err != nil {
		limit.Refund(sv.ID)
		// The player reads the answer in chat, so both come in the server's language, as the sync has them. Claimed
		// reports wait too: only a closed one makes room.
		texts := textsFor(sv.NoticeLang)
		if errors.Is(err, players.ErrTooManyOpen) {
			res := failed("tooManyOpen", fill(texts["reportTooManyOpen"], map[string]string{"count": strconv.Itoa(players.MaxOpenReports)}))
			res.Data = map[string]int{"count": players.MaxOpenReports}
			return res
		}
		// The cause can name files on this machine.
		a.Logf("couldn't save a report on %s: %v", sv.Name, err)
		return failed("failed", texts["reportFailed"])
	}
	// The text stays out of both logs: they're open to users who may not see reports.
	a.Players.Log(sv.ID, players.LogEntry{At: now, Source: players.SourceGame, Actor: name, ActorID: accountID, Action: "report", Detail: r.ID})
	// A player isn't a panel user: usernames have no spaces, so this can't pass for one.
	a.Store.Audit("player "+name, "report", sv.Name, map[string]string{"report": r.ID, "accountId": accountID, "via": players.SourceGame})
	a.notifyReport(sv, r)
	return CallResult{OK: true, Data: map[string]string{"reportId": r.ID}}
}

// Reports returns a server's reports: status "open" (claimed ones included), "closed" or "all" (also "").
func (a *App) Reports(id, status string) ([]players.Report, error) {
	open, closed := status != players.ReportClosed, status != players.ReportOpen
	if status != "" && status != "all" && open && closed {
		return nil, inputf("Pick which reports to list: open, closed or all.")
	}
	var out []players.Report
	err := a.Players.Read(id, func(b *players.Book) { out = b.ListReports(open, closed) })
	return out, err
}

// ClaimReport takes a report on, also from someone else who had it, and tells its player.
func (a *App) ClaimReport(id string, by Actor, reportID string) (players.Report, error) {
	changed := false
	r, sv, err := a.changeReport(id, func(b *players.Book) (r players.Report, err error) {
		r, changed, err = b.ClaimReport(reportID, by.User, time.Now().UTC())
		if errors.Is(err, players.ErrReportState) {
			err = inputf("This report is closed. Reopen it first.")
		}
		return r, err
	})
	if err != nil || !changed {
		return r, err
	}
	a.logReport(sv, by, "report.claim", r)
	a.tellReporter(sv, by, r, "claimed", fill(textsFor(sv.NoticeLang)["reportClaimed"], map[string]string{"by": by.User}))
	return r, nil
}

// CloseReport closes a report, with an optional note for the staff on how it ended. The player is told that it's
// closed, not the note.
func (a *App) CloseReport(id string, by Actor, reportID, outcome string) (players.Report, error) {
	outcome = players.Text(outcome, players.MaxOutcome+1)
	if len([]rune(outcome)) > players.MaxOutcome {
		return players.Report{}, inputf("Keep the outcome under %d characters.", players.MaxOutcome)
	}
	r, sv, err := a.changeReport(id, func(b *players.Book) (players.Report, error) {
		r, err := b.CloseReport(reportID, by.User, outcome, time.Now().UTC())
		if errors.Is(err, players.ErrReportState) {
			err = inputf("This report is closed already.")
		}
		return r, err
	})
	if err != nil {
		return r, err
	}
	a.logReport(sv, by, "report.close", r)
	a.tellReporter(sv, by, r, "closed", textsFor(sv.NoticeLang)["reportClosed"])
	return r, nil
}

// ReopenReport opens a closed report again, claimed by nobody.
func (a *App) ReopenReport(id string, by Actor, reportID string) (players.Report, error) {
	r, sv, err := a.changeReport(id, func(b *players.Book) (players.Report, error) {
		r, err := b.ReopenReport(reportID)
		if errors.Is(err, players.ErrReportState) {
			err = inputf("This report isn't closed.")
		}
		return r, err
	})
	if err != nil {
		return r, err
	}
	a.logReport(sv, by, "report.reopen", r)
	return r, nil
}

func (a *App) changeReport(id string, fn func(b *players.Book) (players.Report, error)) (r players.Report, sv store.Server, err error) {
	if sv, err = a.serverName(id); err != nil {
		return r, sv, err
	}
	err = a.Players.Update(id, func(b *players.Book) error {
		var err error
		r, err = fn(b)
		if errors.Is(err, players.ErrNotFound) {
			return store.ErrNotFound
		}
		return err
	})
	return r, sv, err
}

func (a *App) logReport(sv store.Server, by Actor, action string, r players.Report) {
	a.Players.Log(sv.ID, by.log(players.LogEntry{Action: action, Target: r.Name, TargetID: r.AccountID, Detail: r.ID}))
	a.audit(by, action, sv.Name, map[string]string{"report": r.ID, "player": r.Name, "accountId": r.AccountID})
}

// tellReporter shows the player who wrote a report a chat line, when they're online. ReportID and Event let the
// resource raise its scripting event for what was done in the panel.
func (a *App) tellReporter(sv store.Server, by Actor, r players.Report, event, text string) {
	if _, online := a.OnlinePlayerOf(sv.ID, r.AccountID); !online {
		return
	}
	a.game.pushCommand(sv.ID, Command{ID: newNoticeID(), Type: "tell", AccountID: r.AccountID, Text: text, By: by.User, Source: by.source(), ReportID: r.ID, Event: event})
	a.nudge(sv.ID)
}

// ReportsInfo is whether players can report and how many reports aren't closed.
type ReportsInfo struct {
	On   bool `json:"on"`
	Open int  `json:"open"`
}

// CanReports reports whether a permission set may see and handle reports.
func CanReports(set []string) bool { return perms.Has(set, "players.reports") }
