package launcher

import (
	"fmt"
	"os"
	"strings"
)

// processEntry is one candidate process found on the system.
type processEntry struct {
	pid  int
	exe  string
	args string
}

// CleanupInstances terminates stray Brawlback processes: extra launcher
// copies, orphaned Dolphin children, and standalone rendezvous servers. The
// calling process never targets itself. Returns "name (pid)" strings.
func (l *Launcher) CleanupInstances() []string {
	needles := []string{"brawlhaus", "brawlback-lite", "brawlback-lite-server", "BrawlbackLite", "brawlback-dolphin", "rendezvous-server"}
	selfPID := os.Getpid()
	ancestors := map[int]bool{}
	for _, pid := range selfAncestors() {
		ancestors[pid] = true
	}
	// Never kill our own live match/offline children or the managed
	// rendezvous server: those are the ones "stop stray" is NOT for.
	protected := map[int]bool{}
	if mm := l.Match(); mm.DolphinPID != 0 {
		protected[mm.DolphinPID] = true
	}
	l.mu.Lock()
	if l.offlinePID != 0 {
		protected[l.offlinePID] = true
	}
	if l.rvCmd != nil && l.rvCmd.Process != nil {
		protected[l.rvCmd.Process.Pid] = true
	}
	l.mu.Unlock()
	var killed []string
	for _, e := range processLister(needles) {
		if e.pid == selfPID || ancestors[e.pid] || protected[e.pid] {
			continue
		}
		if !matchesTargets(e.args, needles) {
			continue
		}
		if err := signalProcess(e); err == nil {
			killed = append(killed, fmt.Sprintf("%s (%d)", firstToken(e.args), e.pid))
		}
	}
	return killed
}

// selfAncestors returns the pid chain from this process up to init.
func selfAncestors() []int {
	var out []int
	child := os.Getpid()
	for i := 0; i < 24; i++ {
		ppid := parentPid(child)
		if ppid <= 1 {
			break
		}
		out = append(out, ppid)
		child = ppid
	}
	return out
}

func matchesTargets(cmdline string, needles []string) bool {
	low := strings.ToLower(strings.ReplaceAll(cmdline, "\x00", " "))
	for _, n := range needles {
		if strings.Contains(low, n) {
			return true
		}
	}
	return false
}

func firstToken(cmdline string) string {
	fields := strings.Fields(strings.ReplaceAll(cmdline, "\x00", " "))
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}
