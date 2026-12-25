//go:build !windows

package launcher

import "os/exec"

func hideWindow(_ *exec.Cmd) {}

// OpenURL opens the local UI, preferring a standalone app window (no tabs or
// address bar) when a Chromium-family browser is installed, and the default
// browser otherwise.
func OpenURL(url, cfgDir string) error {
	if ok, err := OpenURLAppWindow(url, browserProfileDir(cfgDir)); ok {
		return err
	}
	openers := []string{"xdg-open", "open"}
	for _, exe := range openers {
		if _, err := exec.LookPath(exe); err == nil {
			return exec.Command(exe, url).Start()
		}
	}
	return exec.Command("xdg-open", url).Start()
}
