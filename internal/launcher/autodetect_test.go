package launcher

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPickBrawlDisc(t *testing.T) {
	discs := []DiscCandidate{
		{Path: "/x/Smash Brawl backup.iso", ID: "filename", Size: 4 << 30}, // name guess only
		{Path: "/y/brawl-eu.iso", ID: "RSBP01", Size: 7 << 30},             // real header, EU
		{Path: "/z/brawl-usa.iso", ID: "RSBE01", Size: 7 << 30},            // real header, USA
	}
	if got := pickBrawlDisc(discs); got != "/z/brawl-usa.iso" {
		t.Fatalf("pickBrawlDisc = %q, want the header-identified USA disc", got)
	}
	if got := pickBrawlDisc(nil); got != "" {
		t.Fatalf("pickBrawlDisc(nil) = %q, want empty", got)
	}
	// header beats filename even when the filename candidate comes first
	if got := pickBrawlDisc([]DiscCandidate{
		{Path: "/a/brawl copy.iso", ID: "filename"},
		{Path: "/b/disc.iso", ID: "RSBP01"},
	}); got != "/b/disc.iso" {
		t.Fatalf("header match must beat filename guess, got %q", got)
	}
}

func TestFindDolphinUserDir(t *testing.T) {
	root := t.TempDir()
	dolphinDir := filepath.Join(root, "Dolphin")
	clientRoot := root
	exe := filepath.Join(dolphinDir, "Dolphin.AppImage")
	os.MkdirAll(filepath.Join(dolphinDir, "User", "Config"), 0o755)
	os.WriteFile(filepath.Join(dolphinDir, "User", "Config", "Dolphin.ini"), []byte("[General]\n"), 0o644)
	os.WriteFile(exe, []byte("x"), 0o755)
	got := findDolphinUserDir(exe, clientRoot)
	want := filepath.Join(dolphinDir, "User")
	if got != want {
		t.Fatalf("findDolphinUserDir = %q, want %q", got, want)
	}
}

func TestFindUserSDImage(t *testing.T) {
	root := t.TempDir()
	client := filepath.Join(root, "Brawlback Client")
	os.MkdirAll(filepath.Join(client, "clean sd"), 0o755)
	small := filepath.Join(client, "clean sd", "tiny.raw")
	os.WriteFile(small, make([]byte, 1024), 0o644) // below the size floor
	sdB := filepath.Join(client, "clean sd", "vBrawl_V4.raw")
	sdA := filepath.Join(client, "clean sd", "sd.raw")
	// create sparse-ish big files
	for _, p := range []string{sdA, sdB} {
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		f.Truncate(65 << 20)
		f.Close()
	}
	got := findUserSDImage([]string{client})
	if got != sdA {
		t.Fatalf("findUserSDImage = %q, want canonical sd.raw %q", got, sdA)
	}
}

func TestSlugifyKey(t *testing.T) {
	cases := map[string]string{
		"project-plus":  "project-plus",
		"Project Plus!": "project-plus",
		"  vbrawl ":     "vbrawl",
	}
	for in, want := range cases {
		if got := slugifyKey(in); got != want {
			t.Errorf("slugifyKey(%q) = %q, want %q", in, got, want)
		}
	}
}
