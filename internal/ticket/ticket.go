// Package ticket builds managed launch tickets for Brawlback-Dolphin's
// `--brawlback-ticket` loader. The field set and validation rules here mirror
// Source/Core/Core/ManagedLaunch/ManagedLaunchSchema.cpp in the Dolphin fork
// (GPL-2.0-or-later), transcribed independently; validate.go is the enforcement
// copy used by tests and by the launcher as a pre-flight check.
package ticket

import (
	"fmt"
	"path/filepath"
)

const (
	ModeNetplay = "netplay"

	AspectStretch    = 5 // aspect_ratio 5 = stretch, matches the client's default
	FrameVIPreSIPoll = 5
)

// Player is one roster entry. Seats are contiguous from 1.
type Player struct {
	PlayerID          string
	DisplayName       string
	Seat              int
	ControllerType    string // "gamecube" or "wiimote"
	ControllerTag     string
	ControllerProfile string
}

// GamePreset carries the per-machine game asset configuration. Paths must be
// absolute by the time they reach the ticket because different players sit on
// different machines.
type GamePreset struct {
	Game         string `json:"game"`    // display/rollback name, e.g. "vBrawl", "Project+"
	GameID       string `json:"game_id"` // e.g. "ID-Project+ Netplay Launcher"
	GameRevision int    `json:"game_revision"`
	GamePlatform int    `json:"game_platform"` // 2 = Wii

	GamePath       string `json:"game_path"`               // file Dolphin boots (ISO/RVZ/launcher .dol)
	BrawlISOPath   string `json:"brawl_iso_path"`          // base Brawl disc for launcher-based mods ("" when unused)
	SDPath         string `json:"sd_path"`                 // the game's netplay SD image (single user-facing field)
	GeckoCodesPath string `json:"gecko_codes_path"`        // codes.ini for launcher-based mods ("" when unused)
	WiiNandPath    string `json:"wii_nand_path,omitempty"` // per-match NAND dir (mutually exclusive with the memory card)

	// Legacy SD keys from config schema v1 (per-game split). Migrated into
	// SDPath on load; SaveConfig writes them back empty.
	SDCardPath        string `json:"sd_card_path,omitempty"`
	ProjectPlusSDPath string `json:"project_plus_sd_path,omitempty"`

	// FrameBoundary is the rollback frame-boundary mode (0=BrawlHook …
	// 5=VIPreSIPoll). nil keeps the client default (5). The bundled vBrawl
	// game.json asks for 1 (vi_begin_field).
	FrameBoundary *int `json:"frame_boundary,omitempty"`
}

// Render describes the Dolphin render configuration baked into the ticket.
type Render struct {
	Backend            string // D3D | D3D12 | Vulkan | OGL (| Metal on macOS)
	AspectRatio        int
	InternalResolution int
	Fullscreen         bool
}

// Input describes the latency configuration baked into the ticket.
type Input struct {
	DelayMode string // safe | normal | aggressive

	// Optional hard overrides (upstream fields 0..60 delay, 1..10 window).
	// When set the client skips its automatic latency negotiation entirely —
	// this mirrors the official client's "latencyOverride" profiles.
	DelayOverride          *int
	RollbackWindowOverride *int
}

// BuildInput is everything needed to produce one client's netplay ticket.
type BuildInput struct {
	MatchID     string
	Token       string
	Rendezvous  string
	PlayerID    string
	Seat        int
	Players     []Player // full roster, contiguous seats from 1
	Fingerprint string   // 64 lowercase hex chars
	Expires     string   // RFC3339

	Game       GamePreset
	Render     Render
	Input      Input
	StatusPath string
	ReplayDir  string

	FrameBoundary int // 0..5; launcher resolves the preset (default VIPreSIPoll)

	WiiNandPath    string
	WiiSaveBinPath string

	SaveReplays             bool
	DisableProjectPlusMusic bool
}

// Build returns the ticket as an ordered field map ready for JSON encoding.
func Build(in BuildInput) (map[string]any, error) {
	if err := checkPaths(in.Game); err != nil {
		return nil, err
	}
	if in.StatusPath == "" {
		return nil, fmt.Errorf("status_path is required")
	}
	testSolo := len(in.Players) == 1

	t := map[string]any{
		"schema_version":   1,
		"mode":             ModeNetplay,
		"match_id":         in.MatchID,
		"player_id":        in.PlayerID,
		"seat":             in.Seat,
		"players":          rosterJSON(in.Players),
		"rendezvous_addr":  in.Rendezvous,
		"rendezvous_token": in.Token,
		"expires_at":       in.Expires,
		"test_solo":        testSolo,
		"game":             in.Game.Game,
		"input_delay_mode": in.Input.DelayMode,
		// Diagnostics stays off in live sessions; the upstream validator rejects
		// stress flags on any roster larger than one player seat anyway.
		"enable_deep_logging":        false,
		"enable_netplay_replays":     false,
		"enable_random_inputs":       false,
		"remote_ram_match":           false,
		"aspect_ratio":               in.Render.AspectRatio,
		"video_backend":              in.Render.Backend,
		"internal_resolution":        in.Render.InternalResolution,
		"frame_boundary":             in.FrameBoundary,
		"gecko_codes_path":           in.Game.GeckoCodesPath,
		"disable_project_plus_music": in.DisableProjectPlusMusic,
		"brawl_iso_path":             in.Game.BrawlISOPath,
		// Upstream's config-driven branch mounts the SD from `sd_card_path`,
		// while the Project+ parse validation demands `project_plus_sd_path`
		// — the preset's single SDPath feeds both so users never see the split.
		"sd_card_path":         in.Game.SDPath,
		"project_plus_sd_path": in.Game.SDPath,
		"game_path":            in.Game.GamePath,
		"game_id":              in.Game.GameID,
		"game_revision":        in.Game.GameRevision,
		"game_platform":        in.Game.GamePlatform,
		"status_path":          in.StatusPath,
		"replay_output_path":   in.ReplayDir,
		"save_replays":         in.SaveReplays,
		"start_fullscreen":     in.Render.Fullscreen,
		// Wii save overrides: at most one of the memory card / NAND pair, and
		// both empty means players keep their own synced saves.
		"gamecube_memory_card_path": "",
		"wii_nand_path":             in.WiiNandPath,
		"wii_save_data_bin_path":    in.WiiSaveBinPath,
		"session_fingerprint":       in.Fingerprint,
	}
	// `base_disc_path` gives the launcher .dol the base Brawl disc as its
	// default ISO (game_path itself is already in the literal above).
	if in.Game.BrawlISOPath != "" {
		t["base_disc_path"] = in.Game.BrawlISOPath
	}
	if in.Input.DelayOverride != nil {
		t["input_delay_override"] = *in.Input.DelayOverride
	}
	if in.Input.RollbackWindowOverride != nil {
		t["rollback_window_override"] = *in.Input.RollbackWindowOverride
	}
	return t, nil
}

func rosterJSON(players []Player) []map[string]any {
	out := make([]map[string]any, 0, len(players))
	for _, p := range players {
		out = append(out, map[string]any{
			"player_id":          p.PlayerID,
			"display_name":       p.DisplayName,
			"seat":               p.Seat,
			"controller_type":    p.ControllerType,
			"controller_tag":     p.ControllerTag,
			"controller_profile": p.ControllerProfile,
		})
	}
	return out
}

func checkPaths(g GamePreset) error {
	fields := map[string]string{
		"game_path":        g.GamePath,
		"brawl_iso_path":   g.BrawlISOPath,
		"sd_card_path":     g.SDPath,
		"gecko_codes_path": g.GeckoCodesPath,
	}
	for name, value := range fields {
		if value == "" {
			continue
		}
		if !filepath.IsAbs(value) {
			return fmt.Errorf("%s must be an absolute path, got %q", name, value)
		}
	}
	return nil
}
