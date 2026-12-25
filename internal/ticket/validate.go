package ticket

// validate.go is a transcription of the netplay ticket rules enforced by
// Source/Core/Core/ManagedLaunch/ManagedLaunchSchema.cpp (GPL-2.0-or-later) in
// Brawlback-Dolphin. It is deliberately conservative: anything this rejects,
// the stock binary's --validate-brawlback-ticket would reject too.

import (
	"fmt"
	"math"
)

var videoBackends = []string{"D3D", "D3D12", "Vulkan", "OGL"}

// toFloat coerces the numeric encodings a decoded ticket can carry
// (json.Unmarshal yields float64; direct Go maps may hold ints).
func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case float32:
		return float64(n), true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

var stringFields = map[string]bool{
	"brawl_iso_path": true, "project_plus_sd_path": true, "sd_card_path": true,
	"game_path": true, "game_id": true, "status_path": true,
	"replay_output_path": true, "replay_input_path": true, "replay_path": true,
	"gecko_codes_path": true, "wii_save_data_bin_path": true, "video_backend": true,
	"gamecube_memory_card_path": true, "wii_nand_path": true,
	"session_fingerprint": true, "base_disc_path": true, "replay_game_name": true,
	"controller_tag": true, "controller_profile": true, "controller_type": true,
	"match_id": true, "player_id": true, "rendezvous_addr": true,
	"rendezvous_token": true, "expires_at": true, "game": true,
	"input_delay_mode": true, "mode": true,
}

var boolFields = map[string]bool{
	"stress_test": true, "simulate_remote_p2": true, "enable_random_inputs": true,
	"disable_project_plus_music": true, "native_stress": true,
	"full_scan_benchmark": true, "full_scan_keep_tracking": true,
	"parallel_dirty_compare": true, "tracked_bitmap_clear": true,
	"compare_confirmed_ram": true, "realtime_desync_check": true,
	"remote_ram_match": true, "compare_confirmed_video": true,
	"stop_ram_compare_on_mismatch": true, "enable_deep_logging": true,
	"enable_netplay_replays": true, "coarse_fifo_timing": true,
	"late_vi_guard": true, "unthrottled_test": true, "save_replays": true,
	"start_fullscreen": true,
}

var allowedFields = func() map[string]bool {
	names := []string{
		"schema_version", "mode", "match_id", "player_id", "seat", "players",
		"rendezvous_addr", "rendezvous_token", "expires_at", "test_solo", "game",
		"input_delay_mode", "input_delay_override", "rollback_window_override",
		"enable_deep_logging", "enable_netplay_replays", "enable_random_inputs",
		"remote_ram_match", "aspect_ratio", "video_backend", "internal_resolution",
		"frame_boundary", "gecko_codes_path", "wii_save_data_bin_path",
		"disable_project_plus_music", "brawl_iso_path", "project_plus_sd_path",
		"sd_card_path", "game_path", "game_id", "game_revision", "game_platform",
		"status_path", "replay_output_path", "replay_input_path", "replay_path",
		"stress_test", "simulate_remote_p2", "native_stress", "stress_interval",
		"full_scan_benchmark", "full_scan_keep_tracking", "parallel_dirty_compare",
		"tracked_bitmap_clear", "compare_confirmed_ram", "realtime_desync_check",
		"compare_confirmed_video", "stop_ram_compare_on_mismatch",
		"coarse_fifo_timing", "late_vi_guard", "unthrottled_test", "save_replays",
		"start_fullscreen", "gamecube_memory_card_path", "wii_nand_path",
		"session_fingerprint", "base_disc_path", "replay_game_name",
		"controller_tag", "controller_profile", "controller_type",
	}
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}()

func hasString(t map[string]any, name string, allowEmpty ...bool) bool {
	allow := len(allowEmpty) > 0 && allowEmpty[0]
	v, ok := t[name]
	if !ok {
		return false
	}
	s, ok := v.(string)
	return ok && (allow || s != "")
}

func hasInteger(t map[string]any, name string, min, max float64) bool {
	v, ok := t[name]
	if !ok {
		return false
	}
	f, ok := toFloat(v)
	return ok && isInteger(f, min, max)
}

func isInteger(f, min, max float64) bool {
	return !math.IsInf(f, 0) && !math.IsNaN(f) && math.Floor(f) == f && f >= min && f <= max
}

func hasBool(t map[string]any, name string) bool {
	_, ok := t[name].(bool)
	return ok
}

// Validate mirrors ValidateTicket for mode == "netplay". Returns nil when valid.
func Validate(t map[string]any) error {
	for name := range t {
		if !allowedFields[name] {
			return fmt.Errorf("unknown managed launch field %q", name)
		}
		if stringFields[name] {
			if _, ok := t[name].(string); !ok {
				return fmt.Errorf("field %q must be a string", name)
			}
		}
		if boolFields[name] {
			if _, ok := t[name].(bool); !ok {
				return fmt.Errorf("field %q must be a boolean", name)
			}
		}
	}
	fv, ok := toFloat(t["schema_version"])
	if !ok || fv != 1 {
		return fmt.Errorf("schema_version must be 1")
	}

	mode, _ := t["mode"].(string)
	if mode == "" {
		return fmt.Errorf("mode is missing")
	}
	if mode != ModeNetplay {
		return fmt.Errorf("unsupported managed launch mode %q (this builder only emits netplay)", mode)
	}

	for _, name := range []string{"match_id", "game", "status_path", "player_id",
		"rendezvous_addr", "rendezvous_token", "expires_at"} {
		if !hasString(t, name) {
			return fmt.Errorf("field %q is missing or malformed", name)
		}
	}
	if !hasInteger(t, "seat", 1, 4) || !hasBool(t, "test_solo") {
		return fmt.Errorf("seat or test_solo is missing or malformed")
	}
	if !hasString(t, "input_delay_mode") {
		return fmt.Errorf("input_delay_mode is missing")
	}
	for _, name := range []string{"enable_deep_logging", "enable_netplay_replays",
		"enable_random_inputs", "remote_ram_match", "disable_project_plus_music",
		"save_replays", "start_fullscreen"} {
		if !hasBool(t, name) {
			return fmt.Errorf("field %q is missing or malformed", name)
		}
	}
	if !hasInteger(t, "aspect_ratio", 0, 5) || !hasString(t, "video_backend") ||
		!hasInteger(t, "internal_resolution", 1, 12) || !hasInteger(t, "frame_boundary", 0, 5) {
		return fmt.Errorf("render fields are missing or malformed")
	}
	// Key must be present and a string; the value may be empty.
	for _, name := range []string{"gecko_codes_path", "wii_save_data_bin_path",
		"brawl_iso_path", "project_plus_sd_path", "sd_card_path", "game_path",
		"game_id", "replay_output_path", "gamecube_memory_card_path", "wii_nand_path"} {
		v, present := t[name]
		if !present {
			return fmt.Errorf("field %q is required", name)
		}
		if _, ok := v.(string); !ok {
			return fmt.Errorf("field %q must be a string", name)
		}
	}
	if !hasInteger(t, "game_revision", 0, 65535) || !hasInteger(t, "game_platform", 0, 255) {
		return fmt.Errorf("game identity fields are missing or malformed")
	}

	fp, _ := t["session_fingerprint"].(string)
	if fp == "" {
		return fmt.Errorf("the managed session fingerprint is missing")
	}
	if len(fp) != 64 || !isLowerHex(fp) {
		return fmt.Errorf("the managed session fingerprint is malformed")
	}
	switch t["input_delay_mode"].(string) {
	case "safe", "normal", "aggressive":
	default:
		return fmt.Errorf("the input delay mode is invalid")
	}
	if !isManagedVideoBackend(t["video_backend"].(string)) {
		return fmt.Errorf("the video backend is invalid")
	}

	playersRaw, ok := t["players"].([]any)
	if !ok {
		// Tickets built directly through the Go builder carry typed maps.
		typed, typedOK := t["players"].([]map[string]any)
		if !typedOK {
			return fmt.Errorf("the player roster is missing")
		}
		playersRaw = make([]any, 0, len(typed))
		for _, entry := range typed {
			playersRaw = append(playersRaw, entry)
		}
	}
	seatF, _ := toFloat(t["seat"])
	seat := int(seatF)
	playerCount := len(playersRaw)
	if err := validatePlayers(playersRaw, seat); err != nil {
		return err
	}
	testSolo, _ := t["test_solo"].(bool)
	if testSolo != (playerCount == 1) {
		return fmt.Errorf("the solo-session flag does not match the player roster")
	}

	memcard, _ := t["gamecube_memory_card_path"].(string)
	nand, _ := t["wii_nand_path"].(string)
	if memcard != "" && nand != "" {
		return fmt.Errorf("gamecube memory-card and wii nand overrides are mutually exclusive")
	}

	stress, _ := t["stress_test"].(bool)
	nativeStress, _ := t["native_stress"].(bool)
	simulatedPeer, _ := t["simulate_remote_p2"].(bool)
	if (nativeStress || simulatedPeer) && (playerCount != 1 || seat != 1) {
		return fmt.Errorf("solo rollback diagnostics require a one-player seat-one roster")
	}
	if nativeStress && (!stress || simulatedPeer) {
		return fmt.Errorf("native rollback stress settings are inconsistent")
	}
	if stress && !presentOr(t, "rollback_window_override") {
		return fmt.Errorf("rollback stress requires an explicit rollback window")
	}

	for _, c := range []struct {
		name string
		min  float64
		max  float64
	}{
		{"input_delay_override", 0, 60}, {"rollback_window_override", 1, 10},
		{"frame_boundary", 0, 5}, {"aspect_ratio", 0, 5},
		{"internal_resolution", 1, 12}, {"game_revision", 0, 65535},
		{"game_platform", 0, 255}, {"stress_interval", 1, 600},
	} {
		if v, present := t[c.name]; present {
			f, ok := toFloat(v)
			if !ok || !isInteger(f, c.min, c.max) {
				return fmt.Errorf("field %q is not a valid integer", c.name)
			}
		}
	}
	return nil
}

func presentOr(t map[string]any, name string) bool {
	_, ok := t[name]
	return ok
}

func validatePlayers(players []any, localSeat int) error {
	if len(players) == 0 || len(players) > 4 || localSeat < 1 || localSeat > len(players) {
		return fmt.Errorf("the player roster size or local seat is invalid")
	}
	seats := map[int]bool{}
	ids := map[string]bool{}
	for i, raw := range players {
		p, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("every player entry must be an object")
		}
		allowed := map[string]bool{"player_id": true, "display_name": true, "seat": true,
			"controller_type": true, "controller_tag": true, "controller_profile": true}
		for name := range p {
			if !allowed[name] {
				return fmt.Errorf("unknown player field %q", name)
			}
		}
		for _, name := range []string{"player_id", "display_name", "controller_type"} {
			if !hasString(p, name) {
				return fmt.Errorf("player %d: field %q is missing", i, name)
			}
		}
		for _, name := range []string{"controller_tag", "controller_profile"} {
			if !hasString(p, name, true) {
				return fmt.Errorf("player %d: field %q is missing or malformed", i, name)
			}
		}
		if !hasInteger(p, "seat", 1, 4) {
			return fmt.Errorf("player %d: seat is missing or malformed", i)
		}
		seatF, _ := toFloat(p["seat"])
		seat := int(seatF)
		playerID := p["player_id"].(string)
		controller := p["controller_type"].(string)
		if seats[seat] || ids[playerID] {
			return fmt.Errorf("player seats and ids must be unique")
		}
		seats[seat] = true
		ids[playerID] = true
		if controller != "gamecube" && controller != "wiimote" {
			return fmt.Errorf("player %d has an unsupported controller type", i)
		}
	}
	for s := 1; s <= len(players); s++ {
		if !seats[s] {
			return fmt.Errorf("player seats must be contiguous starting at one")
		}
	}
	return nil
}

func isManagedVideoBackend(backend string) bool {
	for _, b := range videoBackends {
		if b == backend {
			return true
		}
	}
	return false
}

func isLowerHex(s string) bool {
	for _, r := range []byte(s) {
		if !(r >= '0' && r <= '9') && !(r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}
