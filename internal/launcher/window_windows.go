//go:build windows

package launcher

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps a console window from flashing in GUI builds.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}

// OpenURL opens the local UI, preferring a standalone app window via the
// Edge/Chrome that ship on Windows, falling back to the default browser.
func OpenURL(url, cfgDir string) error {
	if ok, err := OpenURLAppWindow(url, browserProfileDir(cfgDir)); ok {
		hideAny := exec.Command("cmd", "/C", "exit", "0")
		hideAny.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		return err
	}
	cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
