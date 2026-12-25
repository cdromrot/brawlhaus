package launcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildFakeClient lays out a miniature Brawlback client tree in dir and
// returns it, for folder-scoped detection tests.
func buildFakeClient(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "Brawlback Client")
	dolphin := filepath.Join(root, "Dolphin")
	user := filepath.Join(dolphin, "User")
	cfg := filepath.Join(root, "GameConfigs", "project-plus")
	sd := filepath.Join(root, "clean sd")
	for _, d := range []string{filepath.Join(user, "Config"), cfg, sd} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write := func(p string, data []byte, mode os.FileMode) {
		if err := os.WriteFile(p, data, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dolphin, "Dolphin.AppImage"), []byte("#!/bin/sh\n"), 0o755)
	write(filepath.Join(user, "Config", "Dolphin.ini"), []byte("[General]\n"), 0o644)
	write(filepath.Join(cfg, "game.json"), []byte(`{"name":"Project+","key":"project-plus","game_id":"RSBE01","revision":2,"sd_card":{"user_file":"project-plus"}}`), 0o644)
	write(filepath.Join(cfg, "codes.ini"), []byte("[Gecko]\n"), 0o644)
	big := filepath.Join(sd, "sd.raw")
	f, err := os.Create(big)
	if err != nil {
		t.Fatal(err)
	}
	f.Truncate(65 << 20)
	f.Close()
	return root
}

func TestDetectUnderFindsClientTree(t *testing.T) {
	root := buildFakeClient(t)
	res := detectUnder(root)
	if len(res.Dolphin) == 0 || !strings.HasSuffix(res.Dolphin[0].Path, "Dolphin.AppImage") {
		t.Fatalf("dolphin not found under root: %+v", res.Dolphin)
	}
	if len(res.Configs) == 0 || res.Configs[0].GameID != "RSBE01" {
		t.Fatalf("game config not parsed: %+v", res.Configs)
	}
	if got := findUserSDImageIn([]string{root}); !strings.HasSuffix(got, filepath.Join("clean sd", "sd.raw")) {
		t.Fatalf("sd image not found: %q", got)
	}
	// scoping: detection on an unrelated sibling finds nothing
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "notes.txt"), []byte("hi"), 0o644)
	r2 := detectUnder(other)
	if len(r2.Dolphin) != 0 || len(r2.Configs) != 0 {
		t.Fatalf("unrelated folder should be empty, got %+v", r2)
	}
}

func TestDetectUnderGameConfigsDirItself(t *testing.T) {
	root := buildFakeClient(t)
	gcDir := filepath.Join(root, "GameConfigs")
	res := detectUnder(gcDir)
	if len(res.Configs) == 0 || res.Configs[0].GameID != "RSBE01" {
		t.Fatalf("picking GameConfigs itself must yield its configs: %+v", res.Configs)
	}
}
