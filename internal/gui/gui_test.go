package gui

import (
	"image/color"
	"testing"

	"brawlhaus/internal/launcher"
	"fyne.io/fyne/v2/test"
)

func TestMaskValue(t *testing.T) {
	if got := maskValue(""); got != "" {
		t.Fatalf("empty secret must stay empty (placeholder shows), got %q", got)
	}
	if got := maskValue("203.0.113.10"); got != maskText {
		t.Fatalf("secret must render as the fixed bullet mask, got %q", got)
	}
	if len(maskValue("a")) != len(maskValue("a-much-longer-secret-value")) {
		t.Fatal("mask length must not leak secret length")
	}
}

func TestSecretFieldValueSurvivesToggle(t *testing.T) {
	test.NewApp() // widget construction needs an app context; test app is headless
	s := newSecretField("ph")
	s.Set("example.org")
	if s.Value() != "example.org" {
		t.Fatalf("Value() = %q, want real value", s.Value())
	}
	if s.entry.Text != maskText {
		t.Fatalf("hidden field shows %q, want mask", s.entry.Text)
	}
	// typing while hidden must snap back to the mask and not change the real value
	s.entry.SetText("typed-by-hand")
	if s.Value() != "example.org" {
		t.Fatalf("value corrupted by hidden-state edit: %q", s.Value())
	}
	if s.entry.Text != maskText {
		t.Fatalf("hidden field shows %q after edit attempt, want mask", s.entry.Text)
	}
	// reveal -> shows real value, edits are accepted
	s.toggle()
	if s.entry.Text != "example.org" {
		t.Fatalf("revealed field shows %q", s.entry.Text)
	}
	s.entry.SetText("new.example.org")
	if s.Value() != "new.example.org" {
		t.Fatalf("revealed edit not captured: %q", s.Value())
	}
	// hide again -> masked, value kept
	s.toggle()
	if s.entry.Text != maskText || s.Value() != "new.example.org" {
		t.Fatalf("hide: text=%q value=%q", s.entry.Text, s.Value())
	}
}

func TestPhaseInfoColors(t *testing.T) {
	cases := []struct {
		view  launcher.MatchView
		state string
		col   color.NRGBA
	}{
		{launcher.MatchView{Match: launcher.Match{Phase: "idle"}}, "idle", colIdle},
		{launcher.MatchView{Match: launcher.Match{Phase: "lobby", Role: "host"}}, "lobby", colAccent},
		{launcher.MatchView{Match: launcher.Match{Phase: "lobby"}, StatusLines: `{"state":"started"}`}, "live", colGood},
		{launcher.MatchView{Match: launcher.Match{Phase: "starting"}, StatusLines: "synchronizing saves"}, "synchronizing", colWarn},
		{launcher.MatchView{Match: launcher.Match{Phase: "failed"}, StatusLines: `{"state":"failed"}`}, "failed", colBad},
	}
	for _, c := range cases {
		state, col, _ := phaseInfo(c.view)
		if state != c.state {
			t.Errorf("phase %+v -> state %q, want %q", c.view, state, c.state)
		}
		if col != c.col {
			t.Errorf("phase %+v -> color %v, want %v", c.view, col, c.col)
		}
	}
}
