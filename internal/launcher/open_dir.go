package launcher

// open_dir.go opens a folder in the system file manager and exposes the two
// log locations the Debug tab points at.

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// OpenLogsFolder opens the Dolphin Logs folder ("dolphin") or the launcher's
// own runtime folder ("runtime", holds rendezvous.log, per-match status
// files and the extracted-Dolphin logs) in the system file manager.
func (l *Launcher) OpenLogsFolder(kind string) error {
	var dir string
	switch kind {
	case "dolphin":
		cfg := l.Config()
		if cfg.DolphinUserDir == "" {
			return fmt.Errorf("set the Dolphin user folder first")
		}
		dir = filepath.Join(cfg.DolphinUserDir, "Logs")
	default:
		dir = l.runtimeDir
	}
	if dir == "" {
		return fmt.Errorf("no logs folder available yet")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return openDir(dir)
}

func openDir(dir string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("explorer.exe", dir)
		hideWindow(cmd)
	case "darwin":
		cmd = exec.Command("open", dir)
	default:
		cmd = exec.Command("xdg-open", dir)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
