package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsHealthAllOKAndMissing(t *testing.T) {
	root := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(root, name)
		os.WriteFile(p, []byte("x"), 0o644)
		return p
	}
	userDir := filepath.Join(root, "User")
	os.MkdirAll(userDir, 0o755)
	cfg := &Config{
		DolphinPath:    mk("Dolphin.AppImage"),
		DolphinUserDir: userDir,
		ActivePreset:   "project-plus",
		Presets: map[string]*Preset{
			"project-plus": {
				Game: "Project+", GameID: "RSBE01",
				GamePath: mk("launcher.dol"), SDPath: mk("sd.raw"), BrawlISOPath: mk("brawl.iso"), GeckoCodesPath: mk("codes.ini"),
			},
		},
	}
	for _, c := range settingsHealthFor(cfg) {
		if !c.OK {
			t.Fatalf("check %s should pass: %+v", c.Key, c)
		}
	}
	// remove the SD image -> only the sd check fails
	os.Remove(cfg.Presets["project-plus"].SDPath)
	failed := map[string]bool{}
	for _, c := range settingsHealthFor(cfg) {
		if !c.OK {
			failed[c.Key] = true
		}
	}
	if len(failed) != 1 || !failed["sd"] {
		t.Fatalf("expected exactly sd to fail, got %v", failed)
	}
	// user dir that is actually a file must fail
	cfg.DolphinUserDir = cfg.DolphinPath
	for _, c := range settingsHealthFor(cfg) {
		if c.Key == "user_dir" && c.OK {
			t.Fatal("a file used as the user folder must not pass")
		}
	}
}
