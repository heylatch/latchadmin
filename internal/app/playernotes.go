package app

import (
	"errors"
	"strings"
	"time"

	"github.com/heylatch/latchadmin/internal/perms"
	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// Staff notes about players. Players never see them, and scripts can't read or write them.

// AddNote writes a note about a player.
func (a *App) AddNote(id string, by Actor, accountID, text string) (players.Note, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Note{}, err
	}
	if accountID, err = account(accountID); err != nil {
		return players.Note{}, err
	}
	text = strings.TrimSpace(clean(text, players.MaxNoteText+1))
	if text == "" {
		return players.Note{}, inputf("Write the note.")
	}
	if len([]rune(text)) > players.MaxNoteText {
		return players.Note{}, inputf("Keep the note under %d characters.", players.MaxNoteText)
	}
	if err := a.guardTarget(id, by, accountID); err != nil {
		return players.Note{}, err
	}
	name := a.nameOf(id, accountID)
	n := players.Note{ID: players.NewID("n"), AccountID: accountID, Text: text, By: by.User, At: time.Now().UTC()}
	err = a.Players.Update(id, func(b *players.Book) error {
		err := b.AddNote(n)
		switch {
		case errors.Is(err, players.ErrPlayerNotes):
			return inputf("This player has %d notes already. Remove one you don't need first.", players.MaxNotesPerPlayer)
		case errors.Is(err, players.ErrNotes):
			return inputf("This server has %d notes already. Remove some you don't need first.", players.MaxNotes)
		}
		return err
	})
	if err != nil {
		return n, err
	}
	a.Players.Log(id, by.log(players.LogEntry{Action: "note.add", Target: name, TargetID: accountID}))
	a.audit(by, "note.add", sv.Name, map[string]string{"player": name, "accountId": accountID})
	return n, nil
}

// ErrNoteOwner refuses removing someone else's note without the permission for it.
var ErrNoteOwner = errors.New("only the user who wrote a note, or someone who can ban players, can remove it")

// RemoveNote deletes a note: your own with players.kick, anyone's with players.ban (then rank protection applies).
// accountID, when set, must be the player the note is about.
func (a *App) RemoveNote(id string, by Actor, set []string, accountID, noteID string) (players.Note, error) {
	sv, err := a.serverName(id)
	if err != nil {
		return players.Note{}, err
	}
	var n players.Note
	canKick, canBan := perms.Has(set, "players.kick"), perms.Has(set, "players.ban")
	if !canKick && !canBan {
		return n, ErrNoteOwner
	}
	found := false
	if err := a.Players.Read(id, func(b *players.Book) { n, found = b.Note(noteID) }); err != nil {
		return n, err
	}
	if !found || (accountID != "" && n.AccountID != accountID) {
		return n, store.ErrNotFound
	}
	if n.By != by.User || !canKick {
		if !canBan {
			return n, ErrNoteOwner
		}
		if err := a.guardTarget(id, by, n.AccountID); err != nil {
			return n, err
		}
	}
	if err := a.Players.Update(id, func(b *players.Book) error {
		if _, ok := b.Note(noteID); !ok {
			return store.ErrNotFound
		}
		b.RemoveNote(noteID)
		return nil
	}); err != nil {
		return n, err
	}
	name := a.nameOf(id, n.AccountID)
	a.Players.Log(id, by.log(players.LogEntry{Action: "note.remove", Target: name, TargetID: n.AccountID}))
	a.audit(by, "note.remove", sv.Name, map[string]string{"player": name, "accountId": n.AccountID, "by": n.By})
	return n, nil
}
