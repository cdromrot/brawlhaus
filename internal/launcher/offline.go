package launcher

// offline.go: "Launch offline" — boots the active game in the stock
// Brawlback-Dolphin through a managed OFFLINE ticket (mode "offline"), the
// same path the official client uses. No rendezvous, no lobby, own saves.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"brawlhaus/internal/ticket"
)

// dolphinVerCache memoises `dolphin --version` per executable path+mtime.
var dolphinVerCache sync.Map

// LaunchOffline starts the active preset in single-player mode.
func (l *Launcher) LaunchOffline() error {
	cfg := l.Config()
	if err := l.setupError(&cfg); err != nil {
		return err
	}
	p, err := cfg.preset()
	if err != nil {
		return err
	}
	if m := l.Match(); m.Phase == PhaseRunning || m.Phase == PhaseFinished {
		if m.DolphinPID != 0 {
			return fmt.Errorf("a match is already running — close it first")
		}
	}
	if l.offlineRunning() {
		return fmt.Errorf("offline Dolphin is already running — close it first")
	}

	// Offline launcher .dol: prefer the game config's own offline_launcher
	// entry, falling back to the netplay launcher's Offline sibling.
	offlineName := ""
	userSD := false
	replayName := ""
	if gj := readGameJSONFor(p); gj != nil {
		offlineName = gj.OfflineBundled
		userSD = gj.SDIsUserFile
		replayName = gj.ReplayFolder
	}
	launcherDir := filepath.Join(cfg.DolphinUserDir, "Launcher")
	offlineDol := ""
	if offlineName != "" {
		if cand := filepath.Join(launcherDir, offlineName); fileExists(cand) {
			offlineDol = cand
		}
	}
	if offlineDol == "" && p.GamePath != "" {
		if swapped := swapNetplayForOffline(p.GamePath); swapped != p.GamePath && fileExists(swapped) {
			offlineDol = swapped
		} else if fileExists(p.GamePath) {
			offlineDol = p.GamePath
		}
	}
	if offlineDol == "" {
		if offlineName == "" {
			offlineName = "the offline launcher .dol"
		}
		return fmt.Errorf("offline launcher not found (%s in %s) — check the Dolphin user folder in Settings", offlineName, launcherDir)
	}

	runDir := filepath.Join(l.runtimeDir, "offline-"+time.Now().Format("20060102-150405"))
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	ticketPath := filepath.Join(runDir, "ticket.json")
	statusPath := filepath.Join(runDir, "status.txt")
	if err := os.WriteFile(statusPath, nil, 0o644); err != nil {
		return err
	}

	fields, err := ticket.BuildOffline(ticket.OfflineInput{
		MatchID:             "offline-" + time.Now().UTC().Format("20060102T150405Z"),
		Game:                p.Game,
		GamePath:            offlineDol,
		GameID:              launcherGameID(offlineDol),
		GameRevision:        0,
		BrawlISOPath:        p.BrawlISOPath,
		SDPath:              p.SDPath,
		UserSDPath:          userSD,
		GeckoCodes:          p.GeckoCodesPath,
		ReplayName:          replayName,
		StatusPath:          statusPath,
		Backend:             cfg.Backend,
		AspectRatio:         cfg.AspectRatio,
		InternalResolution:  cfg.InternalResolution,
		Fullscreen:          cfg.StartFullscreen,
		DisableProjectMusic: cfg.DisableProjectPlusMusic,
	})
	if err != nil {
		return fmt.Errorf("offline ticket: %w", err)
	}
	if err := ticket.ValidateOffline(fields); err != nil {
		return fmt.Errorf("offline ticket rejected: %w", err)
	}
	raw, _ := json.MarshalIndent(fields, "", "  ")
	if err := os.WriteFile(ticketPath, raw, 0o600); err != nil {
		return err
	}

	exe := strings.TrimSpace(cfg.DolphinPath)
	if filepath.Ext(exe) == ".AppImage" {
		if inner, xerr := extractAppImage(exe); xerr == nil {
			exe = inner
		} else {
			l.logf("AppImage fallback to direct spawn: %v", xerr)
		}
	}
	args := []string{"--batch", "--brawlback-ticket", ticketPath}
	if cfg.DolphinUserDir != "" {
		args = append(args, "--user", cfg.DolphinUserDir)
	}
	logPath := filepath.Join(runDir, "offline.log")
	logFile, _ := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	cmd := exec.Command(exe, args...)
	cmd.Dir = runDir
	if logFile != nil {
		cmd.Stdout, cmd.Stderr = logFile, logFile
	}
	if runtime.GOOS == "windows" {
		hideWindow(cmd)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("could not launch Dolphin: %w", err)
	}
	pid := cmd.Process.Pid

	// Watch the first moments: a bad offline ticket makes Dolphin exit fast.
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	select {
	case werr := <-waitCh:
		detail := tailText(statusPath, 6)
		if lg, lerr := os.ReadFile(logPath); lerr == nil && len(lg) > 0 {
			detail += " " + tailString(string(lg), 6)
		}
		msg := strings.TrimSpace(detail)
		if msg == "" {
			msg = "Dolphin exited immediately"
			if werr != nil {
				msg += " (" + werr.Error() + ")"
			}
		}
		return fmt.Errorf("%s", msg)
	case <-time.After(1800 * time.Millisecond):
		// still running: the post-start goroutine handles the eventual exit
	}
	done := make(chan struct{})
	l.mu.Lock()
	l.offlinePID = pid
	l.offlineDone = done
	l.mu.Unlock()
	go func() {
		<-waitCh
		close(done)
		l.mu.Lock()
		if l.offlineDone == done {
			l.offlinePID, l.offlineDone = 0, nil
		}
		l.mu.Unlock()
	}()
	return nil
}

// offlineRunning reports whether the offline Dolphin child is still alive
// (portable: tracked via the reaper channel, no PID probing).
func (l *Launcher) offlineRunning() bool {
	l.mu.Lock()
	done := l.offlineDone
	l.mu.Unlock()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// gameJSONInfo is the slice of a game.json the offline launch needs.
type gameJSONInfo struct {
	OfflineBundled string
	SDIsUserFile   bool
	ReplayFolder   string
}

func readGameJSONFor(p *Preset) *gameJSONInfo {
	if p.GeckoCodesPath == "" {
		return nil
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(p.GeckoCodesPath), "game.json"))
	if err != nil {
		return nil
	}
	var gj struct {
		OfflineLauncher struct {
			Bundled string `json:"bundled"`
		} `json:"offline_launcher"`
		SDCard       json.RawMessage `json:"sd_card"`
		ReplayFolder string          `json:"replay_folder"`
	}
	if json.Unmarshal(raw, &gj) != nil {
		return nil
	}
	info := &gameJSONInfo{OfflineBundled: gj.OfflineLauncher.Bundled, ReplayFolder: gj.ReplayFolder}
	if len(gj.SDCard) > 0 && gj.SDCard[0] == '{' {
		info.SDIsUserFile = true
	}
	return info
}

// swapNetplayForOffline turns ".../Project+ Netplay Launcher.dol" into
// ".../Project+ Offline Launcher.dol" (returns the input unchanged otherwise).
func swapNetplayForOffline(p string) string {
	base := filepath.Base(p)
	if !strings.Contains(base, "Netplay Launcher") {
		return p
	}
	return filepath.Join(filepath.Dir(p), strings.Replace(base, "Netplay Launcher", "Offline Launcher", 1))
}

// launcherGameID mirrors the official client: "ID-" + file name minus its last
// extension.
func launcherGameID(path string) string {
	base := filepath.Base(path)
	if i := strings.LastIndex(base, "."); i > 0 {
		base = base[:i]
	}
	return "ID-" + base
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

// tailText returns the last n non-empty lines of a file.
func tailText(path string, n int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return tailString(string(raw), n)
}

func tailString(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " ")
}

// dolphinBuildString runs `dolphin --version` (bounded, cached) and returns
// the first meaningful output line — identical across two installs of the
// same official build, which is exactly what the netplay handshake compares.
func (l *Launcher) dolphinBuildString() string {
	cfg := l.Config()
	exe := strings.TrimSpace(cfg.DolphinPath)
	if exe == "" || !fileExists(exe) {
		return ""
	}
	fi, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	key := exe + "|" + fi.ModTime().String()
	if v, ok := dolphinVerCache.Load(key); ok {
		return v.(string)
	}
	runExe := exe
	if filepath.Ext(exe) == ".AppImage" {
		if inner, xerr := extractAppImage(exe); xerr == nil {
			runExe = inner
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, runExe, "--version")
	cmd.Dir = l.runtimeDir
	out, _ := cmd.CombinedOutput()
	v := firstMeaningfulLine(string(out))
	dolphinVerCache.Store(key, v)
	return v
}

func firstMeaningfulLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "qtpaths") || strings.Contains(line, "xdg-mime") {
			continue
		}
		if len(line) > 160 {
			line = line[:160]
		}
		return line
	}
	return ""
}
