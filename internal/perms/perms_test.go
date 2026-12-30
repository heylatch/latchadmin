package perms

import (
	"slices"
	"testing"
)

func TestNewGroups(t *testing.T) {
	for _, p := range []string{"players.view", "players.whitelist", "players.kick", "players.ban", "ingame.self", "ingame.players", "ingame.world"} {
		if !Valid(p) {
			t.Errorf("%s isn't valid", p)
		}
	}
	got := Clean([]string{"players.ban", "nope", "ingame.world", "players.ban"})
	if !slices.Equal(got, []string{"players.ban", "ingame.world"}) {
		t.Fatalf("Clean = %v", got)
	}
	ids := []string{}
	for _, g := range Groups {
		ids = append(ids, g.ID)
	}
	if !slices.Contains(ids, "players") || !slices.Contains(ids, "ingame") {
		t.Fatalf("groups = %v", ids)
	}
}

func TestInGameOf(t *testing.T) {
	cases := []struct {
		set  []string
		want []string
	}{
		{nil, []string{}},
		{[]string{"server.control", "console.view"}, []string{}},
		{[]string{"ingame.players"}, []string{"ingame.self", "ingame.players"}}, // implied
		{[]string{"ingame.self"}, []string{"ingame.self"}},
		{[]string{"console.write", "players.kick"}, []string{"players.kick", "console.write"}},
		{[]string{All}, InGame},
	}
	for _, c := range cases {
		if got := InGameOf(c.set); !slices.Equal(got, c.want) {
			t.Errorf("InGameOf(%v) = %v, want %v", c.set, got, c.want)
		}
	}
	if Has([]string{"ingame.self"}, "ingame.players") {
		t.Error("ingame.self must not grant ingame.players")
	}
}

func TestReportsPermission(t *testing.T) {
	if !Has([]string{All}, "players.reports") {
		t.Error("all doesn't include it")
	}
	// Nobody else gets it on their own.
	for _, g := range Groups {
		for _, p := range g.Perms {
			if p != "players.reports" && Has([]string{p}, "players.reports") {
				t.Errorf("%s implies it", p)
			}
		}
	}
	if i := slices.Index(InGame, "players.reports"); i < 1 || InGame[i-1] != "players.ban" {
		t.Errorf("InGame = %v", InGame)
	}
}
