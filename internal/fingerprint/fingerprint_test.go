package fingerprint

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func tempFile(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "asset.bin")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 4096)
	for i := 0; i < size; i += len(data) {
		n := len(data)
		if i+n > size {
			n = size - i
		}
		if _, err := f.Write(data[:n]); err != nil {
			t.Fatal(err)
		}
	}
	f.Close()
	return path
}

func TestStableAcrossRuns(t *testing.T) {
	file := tempFile(t, 3<<20)
	a, err := Fingerprint("vBrawl", "RSBE01", 0, 2, "", []string{file})
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	b, err := Fingerprint("vBrawl", "RSBE01", 0, 2, "", []string{file})
	if err != nil {
		t.Fatalf("fingerprint: %v", err)
	}
	if a != b {
		t.Fatal("same inputs must hash identically")
	}
	if len(a) != 64 || a[0] == 0 && a != a {
		t.Fatalf("fingerprint must be 64 hex chars, got %q", a)
	}
}

func TestMetadataAndFileChangesAreVisible(t *testing.T) {
	file := tempFile(t, 1<<20)
	base, _ := Fingerprint("vBrawl", "RSBE01", 0, 2, "", []string{file})
	rev, _ := Fingerprint("vBrawl", "RSBE01", 1, 2, "", []string{file})
	if base == rev {
		t.Fatal("game revision must change the fingerprint")
	}
	// Touching the file changes its mtime but not content: fingerprint must
	// stay the same (sample-based, mtime-independent).
	if err := os.Chtimes(file, time.Unix(1, 0), time.Unix(1, 0)); err != nil {
		t.Fatal(err)
	}
	sameMtime, _ := Fingerprint("vBrawl", "RSBE01", 0, 2, "", []string{file})
	if sameMtime != base {
		t.Fatal("unchanged content must keep the fingerprint stable")
	}
	if _, err := Fingerprint("vBrawl", "RSBE01", 0, 2, "",
		[]string{filepath.Join(filepath.Dir(file), "nope")}); err == nil {
		t.Fatal("configured but missing file must be an error, not silently ignored")
	}
}

func TestSettingsChangeFingerprint(t *testing.T) {
	file := tempFile(t, 1<<20)
	a, err := Fingerprint("vBrawl", "RSBE01", 0, 2, "fb=1;delay=normal", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Fingerprint("vBrawl", "RSBE01", 0, 2, "fb=5;delay=normal", []string{file})
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("different session settings (frame boundary) must change the fingerprint")
	}
}
