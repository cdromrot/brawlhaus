package launcher

import (
	"os"
	"os/exec"
	"path/filepath"
)

// appModeBrowsers lists Chromium-family browsers that support --app windows,
// probed in preference order. Edge ships with every Windows install.
var appModeBrowsers = []string{
	"chromium", "chromium-browser", "google-chrome-stable", "google-chrome",
	"microsoft-edge", "microsoft-edge-stable", "brave-browser", "vivaldi", "opera",
}

// OpenURLAppWindow launches url in a standalone app window (no tabs/URL bar)
// when an app-capable browser is present; returns ok=false to fall back to
// the default browser.
func OpenURLAppWindow(url, profileDir string) (bool, error) {
	var bin string
	for _, candidate := range appModeBrowsers {
		if _, err := exec.LookPath(candidate); err == nil {
			bin = candidate
			break
		}
	}
	if bin == "" {
		return false, nil
	}
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return false, nil
	}
	cmd := exec.Command(bin,
		"--app="+url,
		"--window-size=980,780",
		"--class=brawlback-lite",
		"--user-data-dir="+filepath.Clean(profileDir),
	)
	cmd.Env = append(os.Environ(), "BRAWLBACK_LITE_APP_WINDOW=1")
	return true, cmd.Start()
}

func browserProfileDir(cfgDir string) string {
	return filepath.Join(cfgDir, "browser-profile")
}
