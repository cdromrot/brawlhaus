package launcher

import (
	"os"
	"path/filepath"
	"testing"

	"brawlhaus/internal/rendezvous"
)

func TestNormalizeBackend(t *testing.T) {
	cases := map[string]string{
		"Vulkan": "Vulkan", "vulkan": "Vulkan", "": "Vulkan", "bogus": "Vulkan",
		"OpenGL": "OGL", "ogl": "OGL",
		"Direct3D 11": "D3D", "d3d": "D3D", "Direct3D": "D3D",
		"Direct3D 12": "D3D12", "d3d12": "D3D12",
	}
	for in, want := range cases {
		if got := NormalizeBackend(in); got != want {
			t.Errorf("NormalizeBackend(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateClaimResponse(t *testing.T) {
	fp := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	good := rendezvous.MatchResponse{
		ClaimedSeat: 2, ClaimedPlayerID: "bblp-guest", Fingerprint: fp, PlayerCount: 2,
		Players: []rendezvous.SeatPlayer{{PlayerID: "h", Seat: 1}, {PlayerID: "g", Seat: 2}},
	}
	if err := validateClaimResponse(&good); err != nil {
		t.Fatalf("well-formed claim rejected: %v", err)
	}
	bad := []func(c *rendezvous.MatchResponse){
		func(c *rendezvous.MatchResponse) { c.ClaimedSeat = 1 },
		func(c *rendezvous.MatchResponse) { c.ClaimedSeat = 9 },
		func(c *rendezvous.MatchResponse) { c.ClaimedPlayerID = "" },
		func(c *rendezvous.MatchResponse) { c.Fingerprint = "short" },
		func(c *rendezvous.MatchResponse) { c.Fingerprint = "ZZZ" + fp[3:] },
		func(c *rendezvous.MatchResponse) { c.Players = make([]rendezvous.SeatPlayer, 5) },
		func(c *rendezvous.MatchResponse) { c.PlayerCount = 0 },
		func(c *rendezvous.MatchResponse) { c.PlayerCount = 5 },
		func(c *rendezvous.MatchResponse) { c.PlayerCount = 1 },
		func(c *rendezvous.MatchResponse) { c.ClaimedSeat = 3 }, // exceeds player count 2
	}
	for i, mutate := range bad {
		c := good
		c.Players = append([]rendezvous.SeatPlayer(nil), good.Players...)
		mutate(&c)
		if err := validateClaimResponse(&c); err == nil {
			t.Errorf("case %d: malformed claim response accepted", i)
		}
	}
}

func TestSafePathElem(t *testing.T) {
	if got := safePathElem("../../etc/passwd"); got != ".._.._etc_passwd" && got == "../../etc/passwd" {
		t.Fatalf("traversal survived: %q", got)
	}
	if got := safePathElem("bbm-abc123"); got != "bbm-abc123" {
		t.Fatalf("normal id changed: %q", got)
	}
	if got := safePathElem(".."); got != "match" {
		t.Fatalf("dot-dot not neutralised: %q", got)
	}
}

func TestHealGamePath(t *testing.T) {
	root := t.TempDir()
	launcherDir := filepath.Join(root, "User", "Launcher")
	os.MkdirAll(launcherDir, 0o755)
	dol := filepath.Join(launcherDir, "Project+ Netplay Launcher.dol")
	os.WriteFile(dol, []byte("x"), 0o644)
	cfg := &Config{DolphinUserDir: filepath.Join(root, "User")}
	p := &Preset{GamePath: "/old/place/Launcher/Project+ Netplay Launcher.dol"}
	healGamePath(cfg, p)
	if p.GamePath != dol {
		t.Fatalf("healGamePath: got %q, want %q", p.GamePath, dol)
	}
}
