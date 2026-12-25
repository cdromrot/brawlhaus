//go:build !windows

package launcher

import (
	"os"
	"strconv"
	"strings"
)

// parentPid reads the parent pid from /proc/<pid>/stat (Linux). Other unix
// platforms have no /proc and fall back to 0 (no ancestor walk).
func parentPid(child int) int {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(child) + "/stat")
	if err != nil {
		return 0
	}
	// Format: pid (comm) state ppid ... — comm can contain spaces/parens, so
	// take everything after the last ')'.
	s := string(raw)
	i := strings.LastIndexByte(s, ')')
	if i < 0 || i+2 >= len(s) {
		return 0
	}
	fields := strings.Fields(s[i+2:])
	if len(fields) < 2 {
		return 0
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return 0
	}
	return ppid
}
