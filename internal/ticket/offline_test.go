package ticket

import (
	"strings"
	"testing"
)

func sampleOffline(t *testing.T) map[string]any {
	t.Helper()
	m, err := BuildOffline(OfflineInput{
		MatchID: "offline-1", Game: "Project+",
		GamePath: "/x/Launcher/Project+ Offline Launcher.dol", GameID: "ID-Project+ Offline Launcher",
		BrawlISOPath: "/x/brawl.iso", SDPath: "/x/sd.raw", UserSDPath: true,
		GeckoCodes: "/x/codes.ini", ReplayName: "Project+", StatusPath: "/x/status.txt",
		Backend: "Vulkan", AspectRatio: 5, InternalResolution: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestBuildOfflineValidates(t *testing.T) {
	if err := ValidateOffline(sampleOffline(t)); err != nil {
		t.Fatalf("BuildOffline output must validate: %v", err)
	}
}

func TestValidateOfflineRejectsMutations(t *testing.T) {
	mutations := map[string]func(m map[string]any){
		"unknown field":     func(m map[string]any) { m["surprise"] = true },
		"bad mode":          func(m map[string]any) { m["mode"] = "netplay" },
		"bad schema":        func(m map[string]any) { m["schema_version"] = 2 },
		"save_replays true": func(m map[string]any) { m["save_replays"] = true },
		"nand set":          func(m map[string]any) { m["wii_nand_path"] = "/nand" },
		"bad backend":       func(m map[string]any) { m["video_backend"] = "OpenGL" },
		"bad controller":    func(m map[string]any) { m["controller_type"] = "keyboard" },
		"delay nonzero":     func(m map[string]any) { m["input_delay_override"] = 3 },
		"missing game_path": func(m map[string]any) { delete(m, "game_path") },
	}
	for name, mutate := range mutations {
		m := sampleOffline(t)
		mutate(m)
		err := ValidateOffline(m)
		if err == nil {
			t.Errorf("mutation %q must be rejected", name)
			continue
		}
		if name == "unknown field" && !strings.Contains(err.Error(), "unknown") {
			t.Errorf("unknown-field error should say so, got %v", err)
		}
	}
}
