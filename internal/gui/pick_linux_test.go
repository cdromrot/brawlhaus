//go:build linux

package gui

import (
	"os"
	"path/filepath"
	"testing"
)

func writeStub(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// With a stub "zenity" that selects a path, pickNativePath returns it and
// reports handled.
func TestPickNativeSelect(t *testing.T) {
	bin := t.TempDir()
	writeStub(t, bin, "zenity", "echo /tmp/selected.raw\nexit 0\n")
	t.Setenv("PATH", bin)
	p, handled := pickNativePath(false, "t", "")
	if !handled || p != "/tmp/selected.raw" {
		t.Fatalf("got (%q,%v), want (/tmp/selected.raw,true)", p, handled)
	}
}

// Cancel (non-zero exit, no output) must be handled=true with an empty path:
// the caller then shows no fallback dialog.
func TestPickNativeCancelIsHandled(t *testing.T) {
	bin := t.TempDir()
	writeStub(t, bin, "zenity", "exit 1\n")
	t.Setenv("PATH", bin)
	p, handled := pickNativePath(false, "t", "")
	if p != "" || !handled {
		t.Fatalf("cancel must be handled with empty path, got (%q,%v)", p, handled)
	}
}

// No native tools at all -> handled=false so the Fyne fallback may appear.
func TestPickNativeUnavailable(t *testing.T) {
	bin := t.TempDir() // empty PATH dir
	t.Setenv("PATH", bin)
	p, handled := pickNativePath(true, "t", "")
	if p != "" || handled {
		t.Fatalf("no tools must yield unhandled, got (%q,%v)", p, handled)
	}
}
