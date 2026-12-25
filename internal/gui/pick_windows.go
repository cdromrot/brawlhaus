//go:build windows

package gui

import (
	"os/exec"
	"strings"
	"syscall"
)

// pickNative opens the real Windows picker (Explorer's Open dialog, or the
// standard folder browser) through WinForms in STA mode — no cgo needed.
func pickNative(folder bool, title, start string) (string, bool) {
	ps := buildPickScript(folder, title, start)
	cmd := exec.Command("powershell.exe", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ps)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		// PowerShell itself failed to run → no native picker; if it ran and
		// the user cancelled, the script exits 0 with empty stdout.
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}
