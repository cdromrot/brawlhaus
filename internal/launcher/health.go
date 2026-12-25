package launcher

// health.go: per-setting configuration checks surfaced on the Play tab.
// Hosting and launching are gated on all five passing.

import (
	"fmt"
	"os"
	"strings"
)

// ConfigCheck is one settings-field validation result.
type ConfigCheck struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// SettingsHealth validates the asset/setup fields against the disk. A stale
// preset game_path is healed in the copy first, mirroring launch behaviour.
func (l *Launcher) SettingsHealth() []ConfigCheck {
	cfg := l.Config()
	if p, err := cfg.preset(); err == nil {
		healGamePath(&cfg, p)
	}
	return settingsHealthFor(&cfg)
}

func settingsHealthFor(cfg *Config) []ConfigCheck {
	path := func(key, label, p string, wantDir bool) ConfigCheck {
		c := ConfigCheck{Key: key, Label: label}
		p = strings.TrimSpace(p)
		if p == "" {
			c.Detail = "not set"
			return c
		}
		fi, err := os.Stat(p)
		if err != nil {
			c.Detail = "file not found"
			return c
		}
		if wantDir && !fi.IsDir() {
			c.Detail = "not a folder"
			return c
		}
		if !wantDir && fi.IsDir() {
			c.Detail = "is a folder"
			return c
		}
		c.OK = true
		return c
	}
	checks := []ConfigCheck{
		path("dolphin", "Dolphin executable", cfg.DolphinPath, false),
		path("user_dir", "Dolphin user folder", cfg.DolphinUserDir, true),
	}
	p, perr := cfg.preset()
	if p == nil || perr != nil {
		for _, key := range []string{"game", "sd", "iso", "gecko"} {
			checks = append(checks, ConfigCheck{Key: key, Label: presetLabels[key], Detail: "no active game preset"})
		}
		return checks
	}
	checks = append(checks,
		path("game", "Game launcher (.dol)", p.GamePath, false),
		path("sd", "SD image", p.SDPath, false),
		path("iso", "Brawl base ISO", p.BrawlISOPath, false),
		path("gecko", "Gecko codes ini", p.GeckoCodesPath, false),
	)
	return checks
}

var presetLabels = map[string]string{"game": "Game launcher (.dol)", "sd": "SD image", "iso": "Brawl base ISO", "gecko": "Gecko codes ini"}

// setupError returns a user-facing error when any check fails, else nil.
func (l *Launcher) setupError(cfg *Config) error {
	var bad []string
	for _, c := range settingsHealthFor(cfg) {
		if !c.OK {
			bad = append(bad, fmt.Sprintf("%s (%s)", c.Label, c.Detail))
		}
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("setup incomplete — fix in Settings: %s", strings.Join(bad, ", "))
}
