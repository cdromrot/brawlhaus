package ticket

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

const fp = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func validPlayer(seat int) Player {
	return Player{
		PlayerID:       "bblp-seat",
		DisplayName:    "Host",
		Seat:           seat,
		ControllerType: "gamecube",
	}
}

func roster(seats ...int) []Player {
	out := make([]Player, 0, len(seats))
	for _, s := range seats {
		p := validPlayer(s)
		p.PlayerID = fmt.Sprintf("bblp-%d", s)
		out = append(out, p)
	}
	return out
}

func baseInput() BuildInput {
	return BuildInput{
		MatchID:     "bbm-0123456789abcdef0123456789abcdef",
		Token:       "bt-tok",
		Rendezvous:  "rendez.example.com:7331",
		PlayerID:    "bblp-a",
		Seat:        1,
		Players:     roster(1, 2),
		Fingerprint: fp,
		Expires:     "2099-01-01T00:00:00Z",
		Game: GamePreset{
			Game:         "vBrawl",
			GameID:       "RSBE01",
			GameRevision: 0,
			GamePlatform: 2,
			GamePath:     "/games/vbrawl/dolphin-elf/launcher.elf",
			BrawlISOPath: "/games/super-smash-bros-brawl.iso",
			SDCardPath:   "/sd/vbrawl.raw",
		},
		Render:     Render{Backend: "Vulkan", AspectRatio: 5, InternalResolution: 1},
		Input:      Input{DelayMode: "normal"},
		StatusPath: "/runtime/m/status.txt",
		ReplayDir:  "/runtime/m/replays",
	}
}

func buildAndValidate(t *testing.T, in BuildInput) map[string]any {
	t.Helper()
	fields, err := Build(in)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if err := Validate(fields); err != nil {
		t.Fatalf("Validate: %v", err)
		// Round-trip through JSON to catch field-name/type drift.
	}
	raw, Err := json.Marshal(fields)
	if Err != nil {
		t.Fatalf("marshal: %v", Err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal roundtrip: %v", err)
	}
	if err := Validate(decoded); err != nil {
		t.Fatalf("Validate after JSON roundtrip: %v", err)
	}
	return fields
}

func TestBuildTwoPlayerTicketValid(t *testing.T) {
	fields := buildAndValidate(t, baseInput())
	if fields["schema_version"] != float64(1) && fields["schema_version"] != 1 {
		t.Fatalf("schema_version = %v", fields["schema_version"])
	}
	if fields["mode"] != "netplay" {
		t.Fatalf("mode = %v", fields["mode"])
	}
	if fields["test_solo"] != false {
		t.Fatalf("test_solo should be false for a two-player roster")
	}
	// Optional fields may be present; only these must stay absent to keep the
	// ticket lean (the upstream validator allows both shapes).
	for _, optional := range []string{"input_delay_override", "rollback_window_override",
		"replay_input_path", "replay_game_name"} {
		if _, present := fields[optional]; present {
			t.Fatalf("%s must be omitted", optional)
		}
	}
	// base_disc_path now carries the base Brawl disc when configured — it must
	// match the preset's brawl_iso_path.
	if fields["base_disc_path"] != "/games/super-smash-bros-brawl.iso" {
		t.Fatalf("base_disc_path = %v", fields["base_disc_path"])
	}
}

func TestBuildSoloTicket(t *testing.T) {
	in := baseInput()
	in.Players = roster(1)
	in.Seat = 1
	fields := buildAndValidate(t, in)
	if fields["test_solo"] != true {
		t.Fatalf("test_solo should be true for a one-player roster")
	}
}

func TestValidatorRejects(t *testing.T) {
	cases := map[string]func(map[string]any){
		"unknown field":   func(f map[string]any) { f["rogue"] = 1 },
		"bad fingerprint": func(f map[string]any) { f["session_fingerprint"] = "xyz" },
		"uppercase fingerprint": func(f map[string]any) {
			f["session_fingerprint"] = strings.Repeat("AB", 32)
		},
		"bad delay mode": func(f map[string]any) { f["input_delay_mode"] = "turbo" },
		"bad backend":    func(f map[string]any) { f["video_backend"] = "Software" },
		"bad aspect":     func(f map[string]any) { f["aspect_ratio"] = 6 },
		"bad resolution": func(f map[string]any) { f["internal_resolution"] = 0 },
		"bad frame edge": func(f map[string]any) { f["frame_boundary"] = 7 },
		"missing status": func(f map[string]any) { delete(f, "status_path") },
		"null test_solo": func(f map[string]any) { f["test_solo"] = nil },
		"roster too big": func(f map[string]any) { f["players"] = []any{1, 2, 3, 4, 5} },
		"solo mismatch":  func(f map[string]any) { f["test_solo"] = true },
		"memcard and nand": func(f map[string]any) {
			f["gamecube_memory_card_path"] = "/x.raw"
			f["wii_nand_path"] = "/nand"
		},
		"bad rollback override": func(f map[string]any) { f["rollback_window_override"] = 11 },
		"seat out of range":     func(f map[string]any) { f["seat"] = 5 },
	}
	for name, mutate := range cases {
		in := baseInput()
		fields, err := Build(in)
		if err != nil {
			t.Fatalf("%s: build: %v", name, err)
		}
		mutate(fields)
		if err := Validate(fields); err == nil {
			t.Fatalf("%s: expected rejection, got none", name)
		}
	}
}

func TestValidateRejectsMissingSchema(t *testing.T) {
	if err := Validate(map[string]any{}); err == nil {
		t.Fatal("empty ticket must be rejected")
	}
}

// Rooms support 2..4 seats: a full 4-player roster must build and validate
// exactly like the 2-player case (upstream schema allows up to 4 seats).
func TestBuildFourPlayers(t *testing.T) {
	for seats := 3; seats <= 4; seats++ {
		in := baseInput()
		in.Seat = seats - 1
		in.PlayerID = fmt.Sprintf("bblp-%d", seats-1)
		in.Players = roster(1, 2, 3, 4)[:seats]
		fields := buildAndValidate(t, in)
		raw, _ := json.Marshal(fields)
		var decoded struct {
			Players []map[string]any `json:"players"`
		}
		if err := json.Unmarshal(raw, &decoded); err != nil {
			t.Fatalf("seats=%d: %v", seats, err)
		}
		if len(decoded.Players) != seats {
			t.Fatalf("seats=%d: players = %d entries", seats, len(decoded.Players))
		}
		for i, pl := range decoded.Players {
			if pl["seat"] != float64(i+1) {
				t.Fatalf("seats=%d: entry %d seat = %v", seats, i, pl["seat"])
			}
		}
	}
}
