package gui

import (
	"os"
	"strings"
)

func isDir(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}

func parentDir(path string) string {
	i := strings.LastIndexAny(path, "/\\")
	if i <= 0 {
		return path
	}
	return path[:i]
}
