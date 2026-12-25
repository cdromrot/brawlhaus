package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"brawlhaus/internal/rendezvous"
)

func roster(n int) []rendezvous.SeatPlayer {
	out := make([]rendezvous.SeatPlayer, n)
	for i := range out {
		out[i] = rendezvous.SeatPlayer{PlayerID: "p" + itoaTest(i+1), Seat: i + 1}
	}
	return out
}

func itoaTest(n int) string { return string(rune('0' + n)) }

func TestRosterCompleteRoomSizes(t *testing.T) {
	mk := func(expected, joined, seat int) *Launcher {
		l := &Launcher{cfg: DefaultConfig()}
		l.match = &Match{Phase: PhaseLobby, Seat: seat, PlayerCount: expected, Players: roster(joined)}
		return l
	}
	cases := []struct {
		expected, joined int
		want             bool
	}{
		{2, 1, false}, {2, 2, true}, {2, 3, true},
		{3, 2, false}, {3, 3, true},
		{4, 3, false}, {4, 4, true},
		{0, 2, true}, // legacy/unknown count treated as 2
		{9, 2, true}, // out-of-range count treated as 2
	}
	for _, c := range cases {
		if got := mk(c.expected, c.joined, 1).RosterComplete(); got != c.want {
			t.Errorf("expected=%d joined=%d: RosterComplete = %v, want %v", c.expected, c.joined, got, c.want)
		}
	}
}

func TestConfigRoomSizeSanitize(t *testing.T) {
	for in, want := range map[int]int{0: 2, 1: 2, 2: 2, 3: 3, 4: 4, 5: 2, -1: 2} {
		c := DefaultConfig()
		c.RoomSize = in
		c.sanitize()
		if c.RoomSize != want {
			t.Errorf("RoomSize %d -> %d, want %d", in, c.RoomSize, want)
		}
	}
}

func TestMigrateLegacyConfigDir(t *testing.T) {
	base := t.TempDir()
	old := filepath.Join(base, "BrawlbackLite")
	if err := os.MkdirAll(filepath.Join(old, "runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "config.json"), []byte(`{"player_name":"P"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(old, "runtime", "ticket.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := MigrateLegacyConfigDir(base)
	want := filepath.Join(base, "Brawlhaus")
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(want, "config.json")); err != nil || string(b) != `{"player_name":"P"}` {
		t.Fatalf("config not migrated: %v %q", err, b)
	}
	if _, err := os.Stat(filepath.Join(want, "runtime", "ticket.json")); err != nil {
		t.Fatalf("runtime file not migrated: %v", err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("legacy dir still present: %v", err)
	}

	// Existing new dir wins; legacy folder untouched.
	base2 := t.TempDir()
	os.MkdirAll(filepath.Join(base2, "Brawlhaus"), 0o700)
	os.MkdirAll(filepath.Join(base2, "BrawlbackLite"), 0o700)
	os.WriteFile(filepath.Join(base2, "BrawlbackLite", "keep.txt"), []byte("x"), 0o600)
	if got := MigrateLegacyConfigDir(base2); got != filepath.Join(base2, "Brawlhaus") {
		t.Fatalf("existing new dir not preferred: %q", got)
	}
	if _, err := os.Stat(filepath.Join(base2, "BrawlbackLite", "keep.txt")); err != nil {
		t.Fatalf("legacy dir modified when new dir exists: %v", err)
	}

	// Neither exists: returns new path without creating it.
	base3 := t.TempDir()
	if got := MigrateLegacyConfigDir(base3); got != filepath.Join(base3, "Brawlhaus") {
		t.Fatalf("fresh base: got %q", got)
	}
	if _, err := os.Stat(filepath.Join(base3, "Brawlhaus")); !os.IsNotExist(err) {
		t.Fatalf("must not create the dir eagerly")
	}
}
