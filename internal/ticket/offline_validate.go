package ticket

import "fmt"

// offlineFields lists every field upstream's ManagedLaunchSchema "offline"
// branch accepts — the validator rejects unknown fields, so mirrors must stay
// in lockstep with BuildOffline.
var offlineFields = []string{
	"schema_version", "mode", "match_id", "game", "game_path", "game_id",
	"game_revision", "brawl_iso_path", "project_plus_sd_path", "sd_card_path",
	"base_disc_path", "gecko_codes_path", "wii_save_data_bin_path",
	"replay_game_name", "controller_tag", "controller_profile", "status_path",
	"aspect_ratio", "video_backend", "internal_resolution", "controller_type",
	"input_delay_override", "disable_project_plus_music", "start_fullscreen",
	"gamecube_memory_card_path", "wii_nand_path", "save_replays",
}

// ValidateOffline checks an offline ticket map against the fork's offline
// schema branch (mirrors ManagedLaunchSchema.cpp mode=="offline").
func ValidateOffline(t map[string]any) error {
	allowed := make(map[string]bool, len(offlineFields))
	for _, f := range offlineFields {
		allowed[f] = true
	}
	for k := range t {
		if !allowed[k] {
			return fmt.Errorf("unknown offline ticket field %q", k)
		}
	}
	for _, f := range offlineFields {
		if _, ok := t[f]; !ok {
			return fmt.Errorf("offline ticket is missing %q", f)
		}
	}
	if v, ok := t["schema_version"].(int); !ok || v != 1 {
		return fmt.Errorf("offline ticket schema_version must be 1")
	}
	if t["mode"] != "offline" {
		return fmt.Errorf("offline ticket mode must be offline")
	}
	if s, ok := t["match_id"].(string); !ok || s == "" {
		return fmt.Errorf("offline ticket match_id is missing")
	}
	if s, ok := t["status_path"].(string); !ok || s == "" {
		return fmt.Errorf("offline ticket status_path is missing")
	}
	if s, ok := t["game_path"].(string); !ok || s == "" {
		return fmt.Errorf("offline ticket game_path is missing")
	}
	ct, _ := t["controller_type"].(string)
	if ct != "gamecube" && ct != "wiimote" {
		return fmt.Errorf("offline ticket controller_type is invalid")
	}
	if vb, _ := t["video_backend"].(string); !isManagedVideoBackend(vb) {
		return fmt.Errorf("offline ticket video_backend is invalid")
	}
	if sr, _ := t["save_replays"].(bool); sr {
		return fmt.Errorf("offline play keeps the player's own saves (save_replays must be false)")
	}
	for _, f := range []string{"gamecube_memory_card_path", "wii_nand_path", "wii_save_data_bin_path"} {
		if s, _ := t[f].(string); s != "" {
			return fmt.Errorf("offline play keeps the player's own saves (%s must be empty)", f)
		}
	}
	if v, _ := t["input_delay_override"].(int); v != 0 {
		return fmt.Errorf("offline input_delay_override must be 0")
	}
	return nil
}
