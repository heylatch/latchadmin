package app

import (
	"fmt"
	"strings"

	"github.com/heylatch/latchadmin/internal/players"
	"github.com/heylatch/latchadmin/internal/store"
)

// maxPresetLabel is the longest preset label.
const maxPresetLabel = 40

// Presets returns the ready-made reasons, in the order they were saved.
func (a *App) Presets() []store.Preset {
	out := []store.Preset{}
	a.Store.Read(func(st *store.State) { out = append(out, st.Settings.Presets...) })
	return out
}

// SavePresets replaces the ready-made reasons. A preset without an id (or with one used twice) gets a new one.
func (a *App) SavePresets(user string, in []store.Preset) ([]store.Preset, error) {
	if len(in) > store.MaxPresets {
		return nil, inputf("At most %d presets.", store.MaxPresets)
	}
	out := make([]store.Preset, 0, len(in))
	seen := map[string]bool{}
	for i, p := range in {
		label := players.Text(p.Label, maxPresetLabel+1)
		if label == "" || len([]rune(label)) > maxPresetLabel {
			return nil, inputf("Preset %d: the label must be 1 to %d characters.", i+1, maxPresetLabel)
		}
		why, err := reason(p.Reason)
		if err != nil {
			return nil, inputf("%s: %s", label, err)
		}
		hours := p.Hours
		switch p.Action {
		case "warn", "kick":
			hours = 0
		case "ban":
			if hours < 0 || hours > players.MaxHours {
				return nil, inputf("%s: a ban lasts 1 to %d hours, or 0 for a permanent ban.", label, players.MaxHours)
			}
		default:
			return nil, inputf("%s: pick what the preset is for: warn, kick or ban.", label)
		}
		id := strings.TrimSpace(p.ID)
		if !presetID(id) || seen[id] {
			id = players.NewID("p")
		}
		seen[id] = true
		out = append(out, store.Preset{ID: id, Label: label, Reason: why, Action: p.Action, Hours: hours})
	}
	if err := a.Store.Update(func(st *store.State) error { st.Settings.Presets = out; return nil }); err != nil {
		return nil, err
	}
	a.Store.Audit(user, "presets.save", "", map[string]string{"count": fmt.Sprint(len(out))})
	a.nudgeAll()
	return a.Presets(), nil
}

// presetID reports whether s looks like an id this panel gave a preset ("p" and 10 hex characters).
func presetID(s string) bool {
	if len(s) != 11 || s[0] != 'p' {
		return false
	}
	return strings.Trim(s[1:], "0123456789abcdef") == ""
}
