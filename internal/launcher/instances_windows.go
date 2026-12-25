package launcher

import (
	"os/exec"
	"strconv"
	"strings"
)

// processLister for Windows scans tasklist for running image names.
func processLister(needles []string) []processEntry {
	var found []processEntry
	for _, needle := range needles {
		out, err := exec.Command("tasklist", "/FI", "IMAGENAME eq "+needle+".exe", "/FO", "CSV", "/NH").Output()
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(out), "\n") {
			fields := strings.Split(strings.TrimSpace(line), "\",\"")
			if len(fields) < 2 || !strings.Contains(strings.ToLower(fields[0]), strings.ToLower(needle)) {
				continue
			}
			pid, err := strconv.Atoi(strings.Trim(fields[1], "\" "))
			if err != nil {
				continue
			}
			found = append(found, processEntry{pid: pid, exe: needle + ".exe", args: strings.Join(fields, " ")})
		}
	}
	return found
}

// signalProcess force-terminates a process by PID (tree kill).
func signalProcess(entry processEntry) error {
	return exec.Command("taskkill", "/F", "/PID", strconv.Itoa(entry.pid), "/T").Run()
}
