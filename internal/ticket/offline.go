package ticket

// offline.go builds a managed OFFLINE launch ticket for the stock
// Brawlback-Dolphin binary (mode "offline"): boots the mod's offline launcher
// .dol with the configured SD/gecko assets and the player's own saves.
// Field set mirrors upstream's ManagedOfflineLaunchTicketV1 and the fork's
// ManagedLaunchSchema "offline" branch.

import (
	"fmt"
	"path/filepath"
)

// OfflineInput carries everything the offline ticket needs.
type OfflineInput struct {
	MatchID      string
	Game         string // display name, e.g. "Project+"
	GamePath     string // absolute path to the offline launcher .dol
	GameID       string // "ID-<launcher file name without extension>"
	GameRevision int
	BrawlISOPath string
	SDPath       string
	UserSDPath   bool // true when the game config marks the SD as user-supplied (Project+)
	GeckoCodes   string
	ReplayName   string
	StatusPath   string

	Backend             string
	AspectRatio         int
	InternalResolution  int
	Fullscreen          bool
	DisableProjectMusic bool
}

// BuildOffline assembles the offline ticket map. Call Validate() on it too —
// the schema is shared, and upstream is strict about unknown fields.
func BuildOffline(in OfflineInput) (map[string]any, error) {
	if in.MatchID == "" || in.Game == "" {
		return nil, fmt.Errorf("offline ticket needs match_id and game")
	}
	if in.StatusPath == "" {
		return nil, fmt.Errorf("status_path is required")
	}
	if in.GamePath == "" || !filepath.IsAbs(in.GamePath) {
		return nil, fmt.Errorf("game_path must be an absolute path")
	}
	for name, v := range map[string]string{
		"brawl_iso_path":   in.BrawlISOPath,
		"sd_card_path":     in.SDPath,
		"gecko_codes_path": in.GeckoCodes,
	} {
		if v != "" && !filepath.IsAbs(v) {
			return nil, fmt.Errorf("%s must be an absolute path, got %q", name, v)
		}
	}
	ppSD := ""
	if in.UserSDPath {
		ppSD = in.SDPath
	}
	t := map[string]any{
		"schema_version":             1,
		"mode":                       "offline",
		"match_id":                   in.MatchID,
		"game":                       in.Game,
		"game_path":                  in.GamePath,
		"game_id":                    in.GameID,
		"game_revision":              in.GameRevision,
		"brawl_iso_path":             in.BrawlISOPath,
		"project_plus_sd_path":       ppSD,
		"sd_card_path":               in.SDPath,
		"base_disc_path":             in.BrawlISOPath,
		"gecko_codes_path":           in.GeckoCodes,
		"wii_save_data_bin_path":     "",
		"replay_game_name":           in.ReplayName,
		"controller_tag":             "",
		"controller_profile":         "",
		"status_path":                in.StatusPath,
		"aspect_ratio":               in.AspectRatio,
		"video_backend":              in.Backend,
		"internal_resolution":        in.InternalResolution,
		"controller_type":            "gamecube",
		"input_delay_override":       0,
		"disable_project_plus_music": in.DisableProjectMusic,
		"start_fullscreen":           in.Fullscreen,
		// Offline play keeps the player's own saves.
		"gamecube_memory_card_path": "",
		"wii_nand_path":             "",
		"save_replays":              false,
	}
	return t, nil
}
