package launcher

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// processLister scans /proc for processes whose EXECUTABLE basename matches a
// needle (exact, case-insensitive). Matching on the image keeps shell wrapper
// processes (whose command lines merely mention the binary) out of the kill
// list — a cleanup run must not take out its own ancestry.
func processLister(needles []string) []processEntry {
	var found []processEntry
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	self := strconv.Itoa(os.Getpid())
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || e.Name() == self {
			continue
		}
		exeLink, err := os.Readlink("/proc/" + e.Name() + "/exe")
		if err != nil {
			continue // kernel threads and processes we cannot see
		}
		base := strings.ToLower(filepath.Base(exeLink))
		cmdline := ""
		if raw, rerr := os.ReadFile("/proc/" + e.Name() + "/cmdline"); rerr == nil {
			cmdline = strings.ReplaceAll(string(raw), "\x00", " ")
		}
		for _, needle := range needles {
			if base == strings.ToLower(needle) ||
				strings.HasPrefix(base, strings.ToLower(needle)+".") {
				found = append(found, processEntry{pid: pid, exe: filepath.Base(exeLink), args: cmdline})
				break
			}
		}
	}
	return found
}

// signalProcess force-terminates one pid.
func signalProcess(entry processEntry) error {
	p, err := os.FindProcess(entry.pid)
	if err != nil {
		return err
	}
	return p.Kill()
}
