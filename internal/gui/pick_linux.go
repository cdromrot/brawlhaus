//go:build linux

package gui

import (
	"os/exec"
	"strings"
)

// pickNative tries the desktop's own file dialogs: kdialog (KDE), then zenity
// (GNOME/GTK, most other desktops). Returns ok=false when neither exists.
func pickNative(folder bool, title, start string) (string, bool) {
	for _, tool := range []string{"kdialog", "zenity"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		args := nativePickArgs(tool, folder, title, start)
		if args == nil {
			continue
		}
		cmd := exec.Command(path, args...)
		out, err := cmd.Output()
		if err != nil {
			// Cancelled dialogs exit non-zero: the picker RAN and the user
			// said no — handled=true, empty path, no fallback dialog.
			return "", true
		}
		return strings.TrimSpace(string(out)), true
	}
	return "", false
}
