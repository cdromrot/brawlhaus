//go:build !linux && !windows

package gui

import (
	"os/exec"
	"runtime"
	"strings"
)

// pickNative uses osascript on macOS; everywhere else we fall back to Fyne.
func pickNative(folder bool, title, start string) (string, bool) {
	if runtime.GOOS != "darwin" {
		return "", false
	}
	script := "POSIX path of (choose file with prompt \"" + title + "\")"
	if folder {
		script = "POSIX path of (choose folder with prompt \"" + title + "\")"
	}
	if _, lookErr := exec.LookPath("osascript"); lookErr != nil {
		return "", false
	}
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		// osascript cancel (error -128) still counts as handled.
		return "", true
	}
	return strings.TrimSpace(string(out)), true
}
