// Package launcher implements Brawlback Lite's launcher: configuration,
// host/join flows against a rendezvous server, managed-ticket generation for
// the unmodified Brawlback-Dolphin binary, and process supervision.
//
// It deliberately does NOT need an account anywhere: the only "matchmaking" is
// a join code the host shares out of band, redeemed against a rendezvous
// server the host picked (often their own box or a small VPS).
package launcher

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"brawlhaus/internal/fingerprint"
	"brawlhaus/internal/joincode"
	"brawlhaus/internal/rendezvous"
	"brawlhaus/internal/ticket"
)

// joinDebug writes one line to the process log (captured in the guest log
// file) so join behavior can be traced from outside.
func joinDebug(f string, args ...any) {
	log.Printf("[join] "+f, args...)
}

func init() {
	log.SetFlags(log.Ltime | log.Lmicroseconds)
}

type Preset = ticket.GamePreset

type Config struct {
	PlayerName              string             `json:"player_name"`
	ControllerTag           string             `json:"controller_tag"`
	RoomSize                int                `json:"room_size,omitempty"`
	DolphinPath             string             `json:"dolphin_path"`
	DolphinUserDir          string             `json:"dolphin_user_dir,omitempty"`
	RendezvousServer        string             `json:"rendezvous_server"`
	RendezvousPort          string             `json:"rendezvous_port"`
	PublicIP                string             `json:"public_ip,omitempty"`
	Backend                 string             `json:"video_backend"`
	AspectRatio             int                `json:"aspect_ratio"`
	InternalResolution      int                `json:"internal_resolution"`
	InputDelayMode          string             `json:"input_delay_mode"`
	InputDelayOverride      *int               `json:"input_delay_override,omitempty"`
	RollbackWindowOverride  *int               `json:"rollback_window_override,omitempty"`
	SaveReplays             bool               `json:"save_replays"`
	StartFullscreen         bool               `json:"start_fullscreen"`
	DisableProjectPlusMusic bool               `json:"disable_project_plus_music"`
	ActivePreset            string             `json:"active_preset"`
	Presets                 map[string]*Preset `json:"presets"`
}

func DefaultConfig() *Config {
	roomSize := 2
	backend := "Vulkan"
	if runtime.GOOS == "windows" {
		backend = "D3D"
	}
	return &Config{
		PlayerName:         "Player",
		RoomSize:           roomSize,
		RendezvousPort:     "7331",
		Backend:            backend,
		AspectRatio:        ticket.AspectStretch,
		InternalResolution: 1,
		InputDelayMode:     "normal",
		ActivePreset:       "brawl-mod",
		Presets: map[string]*Preset{
			"brawl-mod": {
				Game:         "vBrawl",
				GameID:       "RSBE01",
				GameRevision: 0,
				GamePlatform: 2,
			},
			"other-wii-game": {
				Game:         "Game",
				GameID:       "",
				GameRevision: 0,
				GamePlatform: 2,
			},
		},
	}
}

func (c *Config) preset() (*Preset, error) {
	p, ok := c.Presets[c.ActivePreset]
	if !ok || p == nil {
		return nil, fmt.Errorf("active preset %q is missing", c.ActivePreset)
	}
	return p, nil
}

func (c *Config) sanitize() {
	if c.PlayerName == "" {
		c.PlayerName = "Player"
	}
	c.PlayerName = truncateRunes(c.PlayerName, 24)
	if c.RendezvousPort == "" {
		c.RendezvousPort = "7331"
	}
	c.Backend = NormalizeBackend(c.Backend)
	switch c.InputDelayMode {
	case "safe", "normal", "aggressive":
	default:
		c.InputDelayMode = "normal"
	}
	if c.RoomSize < 2 || c.RoomSize > 4 {
		c.RoomSize = 2
	}
	if c.AspectRatio < 0 || c.AspectRatio > 5 {
		c.AspectRatio = ticket.AspectStretch
	}
	if c.InternalResolution < 1 || c.InternalResolution > 12 {
		c.InternalResolution = 1
	}
	if c.Presets == nil {
		c.Presets = map[string]*Preset{}
	}
	for _, p := range c.Presets {
		if p == nil {
			continue
		}
		// Migrate the old per-game SD splits (sd_card_path / project_plus_sd)
		// into the single user-facing SDPath; the old keys never come back.
		if p.SDPath == "" {
			p.SDPath = p.SDCardPath
		}
		if p.SDPath == "" {
			p.SDPath = p.ProjectPlusSDPath
		}
		p.SDCardPath, p.ProjectPlusSDPath = "", ""
	}
}

// NormalizeBackend maps UI labels and legacy spellings onto the four schema
// codes the ticket validator accepts (Vulkan, OGL, D3D, D3D12).
func NormalizeBackend(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "vulkan":
		return "Vulkan"
	case "ogl", "openGL", "opengl", "opengl es":
		return "OGL"
	case "d3d", "direct3d 11", "direct3d11", "direct3d", "dx11":
		return "D3D"
	case "d3d12", "direct3d 12", "direct3d12", "dx12":
		return "D3D12"
	}
	return "Vulkan"
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

type MatchPhase string

const (
	PhaseIdle      MatchPhase = "idle"
	PhaseLobby     MatchPhase = "lobby"
	PhaseLaunching MatchPhase = "launching"
	PhaseRunning   MatchPhase = "running"
	PhaseFinished  MatchPhase = "finished"
	PhaseFailed    MatchPhase = "failed"
)

type Match struct {
	Phase        MatchPhase              `json:"phase"`
	Role         string                  `json:"role"` // host | join
	JoinCode     string                  `json:"join_code,omitempty"`
	Server       string                  `json:"server,omitempty"`
	MatchID      string                  `json:"-"`
	Token        string                  `json:"-"`
	PlayerID     string                  `json:"player_id,omitempty"`
	Seat         int                     `json:"seat,omitempty"`
	Players      []rendezvous.SeatPlayer `json:"players,omitempty"`
	PlayerCount  int                     `json:"player_count,omitempty"`
	Game         rendezvous.GameMeta     `json:"game,omitempty"`
	Fingerprint  string                  `json:"fingerprint,omitempty"`
	AssetWarning string                  `json:"asset_warning,omitempty"`
	LastError    string                  `json:"last_error,omitempty"`
	TicketPath   string                  `json:"ticket_path,omitempty"`
	DolphinPID   int                     `json:"dolphin_pid,omitempty"`
}

type Launcher struct {
	mu          sync.Mutex
	offlinePID  int
	offlineDone chan struct{}
	cfg         *Config
	cfgPath     string
	runtimeDir  string
	match       *Match
	client      *http.Client

	rvMu       sync.Mutex
	rvCmd      *exec.Cmd
	rvDone     chan struct{} // closed by the reaper when rvCmd exits
	rvPID      int
	rvPort     string
	rvExternal bool
}

// provisionNand returns an empty, per-match Wii NAND for launcher-based mod
// sessions. The managed save-sync compares each guest's local save against the
// host's payload byte-for-byte; persistent per-machine NANDs drift as soon as
// a launcher's in-game save generation leaves non-deterministic residue. A
// fresh NAND for every match has no personal saves to disagree about, so the
// fork falls back to its bundled netplay save store — identical bytes on every
// peer running the same official build. An explicitly configured path always
// wins.
func (l *Launcher) provisionNand(cfg Config, p *Preset) string {
	if p.WiiNandPath != "" {
		return p.WiiNandPath
	}
	if l.runtimeDir == "" {
		return ""
	}
	dir := filepath.Join(l.runtimeDir, "nand")
	if err := os.RemoveAll(dir); err != nil {
		return ""
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return ""
	}
	return dir
}

func New(cfgPath string) (*Launcher, error) {
	l := &Launcher{client: &http.Client{Timeout: 10 * time.Second}}
	cfgDir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(cfgPath)
	switch {
	case errors.Is(err, os.ErrNotExist):
		l.cfg = DefaultConfig()
	case err != nil:
		return nil, err
	default:
		l.cfg = DefaultConfig()
		if len(bytes.TrimSpace(data)) > 0 {
			if err := json.Unmarshal(data, l.cfg); err != nil {
				// Corrupt config: fall back to the last good backup when we
				// have one, otherwise surface the error.
				if bak, berr := os.ReadFile(cfgPath + ".bak"); berr == nil {
					l.cfg = DefaultConfig()
					if uerr := json.Unmarshal(bak, l.cfg); uerr == nil {
						l.cfg.sanitize()
						break
					}
				}
				return nil, fmt.Errorf("config %s: %w", cfgPath, err)
			}
			l.cfg.sanitize()
		}
	}
	l.cfgPath = cfgPath
	l.runtimeDir = filepath.Join(cfgDir, "runtime")
	if err := os.MkdirAll(filepath.Join(l.runtimeDir, "nand"), 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(l.runtimeDir, 0o755); err != nil {
		return nil, err
	}
	// Clean stale tickets from previous sessions (status files are kept for
	// inspection).
	_ = filepath.Walk(l.runtimeDir, func(path string, info os.FileInfo, err error) error {
		if err == nil && info.IsDir() {
			_ = os.RemoveAll(filepath.Join(path, "ticket.json"))
		}
		return nil
	})
	return l, nil
}

// Config returns a deep-enough copy for API reads.
func (l *Launcher) Config() Config {
	l.mu.Lock()
	defer l.mu.Unlock()
	c := *l.cfg
	c.Presets = map[string]*Preset{}
	for k, v := range l.cfg.Presets {
		if v == nil {
			continue
		}
		p := *v
		c.Presets[k] = &p
	}
	return c
}

func (l *Launcher) SaveConfig(input Config) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	presets := map[string]*Preset{}
	for k, v := range input.Presets {
		if v == nil {
			continue
		}
		p := *v
		presets[k] = &p
	}
	input.Presets = presets
	input.sanitize()
	if _, ok := presets[input.ActivePreset]; !ok {
		return fmt.Errorf("active preset %q does not exist", input.ActivePreset)
	}
	raw, err := json.MarshalIndent(&input, "", "  ")
	if err != nil {
		return err
	}
	if err := atomicWrite(l.cfgPath, raw, 0o600); err != nil {
		return err
	}
	l.cfg = &input
	return nil
}

func (l *Launcher) Match() Match {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.match == nil {
		return Match{Phase: PhaseIdle}
	}
	return *l.match
}

func randHex(n int) string {
	var raw [64]byte
	_, _ = rand.Read(raw[:])
	return hex.EncodeToString(raw[:n])
}

// ---- rendezvous client helpers ---------------------------------------------

func (l *Launcher) httpJSON(method, url string, body, out any, token string) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("X-BBL-Token", token)
	}
	resp, err := l.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(raw))
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			msg = e.Error
		}
		return fmt.Errorf("%s %s: %s", method, url, msg)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
}

// Host opens a match on the configured rendezvous server and returns the join
// code for the UI.

// safePathElem makes a single path element for runtime subdirectories:
// identifiers are already validated upstream; this is the second line of
// defence so nothing with separators can ever escape the runtime dir.
func safePathElem(id string) string {
	clean := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			return r
		}
		return '_'
	}, id)
	if clean == "" || clean == "." || clean == ".." {
		return "match"
	}
	return clean
}

// healGamePath repairs a preset whose launcher .dol path went stale (for
// example after moving the Brawlback Client folder): the file is looked up
// by name in the configured Dolphin user folder's Launcher directory.
func healGamePath(cfg *Config, p *Preset) {
	if p == nil || p.GamePath == "" || fileExists(p.GamePath) {
		return
	}
	if cfg.DolphinUserDir == "" {
		return
	}
	if cand := filepath.Join(cfg.DolphinUserDir, "Launcher", filepath.Base(p.GamePath)); fileExists(cand) {
		p.GamePath = cand
	}
}

func (l *Launcher) Host() (string, error) {
	cfg := l.Config()
	p, err := cfg.preset()
	if err != nil {
		return "", err
	}
	healGamePath(&cfg, p)
	if err := l.setupError(&cfg); err != nil {
		return "", err
	}
	if p.GamePath == "" {
		return "", fmt.Errorf("preset %s: pick a game file first (Settings)", cfg.ActivePreset)
	}
	server := joincode.ServerAddr(cfg.RendezvousServer, cfg.RendezvousPort)
	if cfg.RendezvousServer == "" {
		return "", fmt.Errorf("set a rendezvous server host first (Settings)")
	}
	fingerprint, err := l.computeFingerprint(cfg, p)
	if err != nil {
		return "", err
	}
	matchID := "bbm-" + randHex(16)
	token := "bt-" + randHex(24)
	playerID := "bblp-" + randHex(8)
	host := rendezvous.SeatPlayer{
		PlayerID: playerID, Seat: 1, DisplayName: cfg.PlayerName,
		ControllerType: "gamecube", ControllerTag: cfg.ControllerTag,
		DolphinVersion: l.dolphinBuildString(),
		Fingerprint:    fingerprint,
	}
	seats := cfg.RoomSize
	if seats < 2 || seats > 4 {
		seats = 2
	}
	req := rendezvous.CreateRequest{
		MatchID: matchID, Token: token, PlayerCount: seats,
		Fingerprint: fingerprint, Host: host,
		Game: rendezvous.GameMeta{
			Game: p.Game, GameID: p.GameID, GameRevision: p.GameRevision,
			GamePlatform: p.GamePlatform, FrameBoundary: frameBoundaryFor(p),
			ControllerType: "gamecube", InputDelayMode: cfg.InputDelayMode,
		},
	}
	var resp rendezvous.MatchResponse
	base := lobbyBase(server)
	if err := l.httpJSON(http.MethodPost, base+"/api/v1/matches", req, &resp, ""); err != nil {
		return "", err
	}
	code, err := joincode.Encode(server, matchID, token)
	if err != nil {
		return "", err
	}
	l.mu.Lock()
	l.match = &Match{
		Phase: PhaseLobby, Role: "host", JoinCode: code, Server: server,
		MatchID: matchID, Token: token, PlayerID: playerID, Seat: 1,
		Players: []rendezvous.SeatPlayer{host}, PlayerCount: seats,
		Game: req.Game, Fingerprint: fingerprint,
	}
	l.mu.Unlock()
	return code, nil
}

// Join redeems a join code: claims a seat on the rendezvous server, takes the
// host's roster and verifies the local game assets hash to the host's
// fingerprint.
func (l *Launcher) Join(code string) error {
	cfg := l.Config()
	server, matchID, token, err := joincode.Decode(code)
	if err != nil {
		joinDebug("decode failed: %v", err)
		return err
	}
	joinDebug("code ok: server=%s match=%s… token=%d chars", server, short(matchID, 12), len(token))
	p, err := cfg.preset()
	if err != nil {
		return err
	}
	healGamePath(&cfg, p)
	if err := l.setupError(&cfg); err != nil {
		return err
	}
	localFP, ferr := l.computeFingerprint(cfg, p)
	if ferr != nil {
		return ferr
	}
	base := lobbyBase(server)
	var claim rendezvous.MatchResponse
	t0 := time.Now()
	if err := l.httpJSON(http.MethodPost, base+"/api/v1/matches/"+matchID+"/claim",
		rendezvous.ClaimRequest{
			Token: token, DisplayName: cfg.PlayerName, Tag: cfg.ControllerTag,
			DolphinVersion: l.dolphinBuildString(), Fingerprint: localFP,
		},
		&claim, ""); err != nil {
		joinDebug("claim to %s failed after %.2fs: %v", base, time.Since(t0).Seconds(), err)
		return err
	}
	if err := validateClaimResponse(&claim); err != nil {
		joinDebug("claim response rejected: %v", err)
		return err
	}
	joinDebug("claim ok in %.2fs: seat=%d players=%d fp=%s…",
		time.Since(t0).Seconds(), claim.ClaimedSeat, len(claim.Players), short(claim.Fingerprint, 8))

	var warnings []string
	if localFP != claim.Fingerprint {
		warnings = append(warnings, "your configured game assets do not match the host's — fix the preset before launching")
	}
	if claim.Game.FrameBoundary != frameBoundaryFor(p) {
		warnings = append(warnings, "your frame boundary setting differs from the host's")
	}
	if claim.Game.InputDelayMode != "" && cfg.InputDelayMode != "" && claim.Game.InputDelayMode != cfg.InputDelayMode {
		warnings = append(warnings, "your input delay mode differs from the host's")
	}
	warn := strings.Join(warnings, "; ")

	l.mu.Lock()
	l.match = &Match{
		Phase: PhaseLobby, Role: "join", Server: server, MatchID: matchID,
		Token: token, PlayerID: claim.ClaimedPlayerID, Seat: claim.ClaimedSeat,
		Players: claim.Players, PlayerCount: claim.PlayerCount,
		Game: claim.Game, Fingerprint: claim.Fingerprint,
		AssetWarning: warn,
	}
	l.mu.Unlock()
	return nil
}

// validateClaimResponse rejects malformed or hostile lobby responses before
// any of their fields are used (seats, fingerprints, player ids).
func validateClaimResponse(claim *rendezvous.MatchResponse) error {
	if claim.ClaimedSeat < 2 || claim.ClaimedSeat > 4 {
		return fmt.Errorf("unexpected seat %d in claim response", claim.ClaimedSeat)
	}
	if claim.ClaimedPlayerID == "" || len(claim.ClaimedPlayerID) > 80 {
		return fmt.Errorf("claim response has a malformed player id")
	}
	if len(claim.Fingerprint) != 64 {
		return fmt.Errorf("claim response has a malformed session fingerprint")
	}
	for _, r := range claim.Fingerprint {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return fmt.Errorf("claim response has a malformed session fingerprint")
		}
	}
	if claim.PlayerCount < 2 || claim.PlayerCount > 4 {
		return fmt.Errorf("claim response has an invalid player count")
	}
	if claim.ClaimedSeat > claim.PlayerCount {
		return fmt.Errorf("claim response seat %d exceeds player count %d", claim.ClaimedSeat, claim.PlayerCount)
	}
	if len(claim.Players) > claim.PlayerCount {
		return fmt.Errorf("claim response roster is too large")
	}
	for _, pl := range claim.Players {
		if pl.Seat < 1 || pl.Seat > 4 || pl.PlayerID == "" {
			return fmt.Errorf("claim response roster is malformed")
		}
	}
	return nil
}

// short truncates s for log lines without ever panicking.
func short(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// Refresh polls the rendezvous server for the live roster, keeping tickets
// consistent on the host side (guest names arrive via claims). The asset
// fingerprint is deliberately NOT recomputed here: guests already compared it
// once in Join, and every poll would otherwise queue a slow disk read.
func (l *Launcher) Refresh() error {
	var m Match
	l.mu.Lock()
	if l.match == nil {
		l.mu.Unlock()
		return nil
	}
	m = *l.match
	l.mu.Unlock()

	base := lobbyBase(m.Server)
	var resp rendezvous.MatchResponse
	if err := l.httpJSON(http.MethodGet, base+"/api/v1/matches/"+m.MatchID, nil, &resp, m.Token); err != nil {
		if strings.Contains(err.Error(), "invalid or expired match") {
			// The room is gone (server restarted / TTL purged): drop the
			// stale lobby so the UI can't offer a doomed launch.
			l.mu.Lock()
			if l.match != nil && l.match.MatchID == m.MatchID {
				l.match = nil
			}
			l.mu.Unlock()
			return fmt.Errorf("the room expired or the rendezvous server restarted — host or join again")
		}
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.match == nil || l.match.MatchID != m.MatchID {
		return nil
	}
	l.match.Players = resp.Players
	return nil
}

func lobbyBase(server string) string {
	return "http://" + server
}

func (l *Launcher) computeFingerprint(cfg Config, p *Preset) (string, error) {
	healGamePath(&cfg, p)
	files := []string{p.GamePath, p.BrawlISOPath, p.SDPath, p.GeckoCodesPath}
	settings := fingerprintSettings(cfg, p)
	return fingerprint.Fingerprint(p.Game, p.GameID, p.GameRevision, p.GamePlatform, settings, files)
}

// fingerprintSettings serialises the session-relevant knobs so peers running
// different timing cannot fingerprint as equal.
func fingerprintSettings(cfg Config, p *Preset) string {
	do, rw := "", ""
	if cfg.InputDelayOverride != nil {
		do = strconv.Itoa(*cfg.InputDelayOverride)
	}
	if cfg.RollbackWindowOverride != nil {
		rw = strconv.Itoa(*cfg.RollbackWindowOverride)
	}
	return fmt.Sprintf("fb=%d;delay=%s;do=%s;rw=%s", frameBoundaryFor(p), cfg.InputDelayMode, do, rw)
}

// ---- ticket + launch --------------------------------------------------------

// RosterComplete reports whether every seat is claimed. A room without an
// explicit seat count (older configs/hosts) is treated as a 2-seat room.
func (l *Launcher) RosterComplete() bool {
	m := l.Match()
	if m.Players == nil || m.Seat == 0 {
		return false
	}
	expected := m.PlayerCount
	if expected < 2 || expected > 4 {
		expected = 2
	}
	return len(m.Players) >= expected
}

// CanLaunch reports whether the current state allows launching Dolphin.
func (l *Launcher) CanLaunch() (bool, string) {
	cfg := l.Config()
	m := l.Match()
	if m.Phase != PhaseLobby {
		return false, "no lobby is open"
	}
	if err := l.setupError(&cfg); err != nil {
		return false, err.Error()
	}
	if !l.RosterComplete() {
		return false, "waiting for every seat to join"
	}
	if m.AssetWarning != "" {
		return false, m.AssetWarning
	}
	for _, pl := range m.Players {
		if pl.Seat == m.Seat {
			continue
		}
		if pl.Fingerprint != "" && pl.Fingerprint != m.Fingerprint {
			return false, pl.DisplayName + "'s game files do not match yours — one of you has different assets"
		}
	}
	return true, ""
}

// frameBoundaryFor resolves the preset's requested frame boundary, defaulting
// to the client default (VIPreSIPoll) when unset or out of range.
func frameBoundaryFor(p *Preset) int {
	if p.FrameBoundary == nil {
		return ticket.FrameVIPreSIPoll
	}
	fb := *p.FrameBoundary
	if fb < 0 || fb > 5 {
		return ticket.FrameVIPreSIPoll
	}
	return fb
}

// EmitTicket writes a dry-run solo netplay ticket from the current settings
// without talking to any server, so settings can be checked with the stock
// binary: `dolphin --batch --validate-brawlback-ticket <file>`.
func (l *Launcher) EmitTicket(path string) error {
	cfg := l.Config()
	p, err := cfg.preset()
	if err != nil {
		return err
	}
	healGamePath(&cfg, p)
	if p.GamePath == "" {
		return fmt.Errorf("preset %s: set game_path first (Settings)", cfg.ActivePreset)
	}
	fingerprint, err := l.computeFingerprint(cfg, p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	statusPath := filepath.Join(filepath.Dir(path), "status.txt")
	replayDir := filepath.Join(filepath.Dir(path), "replays")
	if err := os.WriteFile(statusPath, nil, 0o644); err != nil {
		return err
	}
	_ = os.MkdirAll(replayDir, 0o755)
	in := ticket.BuildInput{
		MatchID: "bbm-dry-run", Token: "bt-dry-run", Rendezvous: "127.0.0.1:0",
		PlayerID: "bblp-dry", Seat: 1,
		Players: []ticket.Player{{
			PlayerID: "bblp-dry", DisplayName: cfg.PlayerName,
			Seat: 1, ControllerType: "gamecube",
		}},
		Fingerprint: fingerprint,
		Expires:     time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339),
		Game:        *p,
		Render: ticket.Render{
			Backend: cfg.Backend, AspectRatio: cfg.AspectRatio,
			InternalResolution: cfg.InternalResolution, Fullscreen: cfg.StartFullscreen,
		},
		Input:         ticket.Input{DelayMode: cfg.InputDelayMode},
		StatusPath:    statusPath,
		ReplayDir:     replayDir,
		FrameBoundary: frameBoundaryFor(p),
		WiiNandPath:   p.WiiNandPath,
		SaveReplays:   cfg.SaveReplays, DisableProjectPlusMusic: cfg.DisableProjectPlusMusic,
	}
	in.Players[0].ControllerType = "gamecube"
	fields, err := ticket.Build(in)
	if err != nil {
		return fmt.Errorf("ticket build: %w", err)
	}
	if err := ticket.Validate(fields); err != nil {
		return fmt.Errorf("ticket rejected by upstream-compatible validator: %w", err)
	}
	raw, _ := json.MarshalIndent(fields, "", "  ")
	return os.WriteFile(path, raw, 0o644)
}

// Launch writes the ticket and spawns the unmodified Brawlback-Dolphin with
// it: `dolphin --batch --brawlback-ticket <file>`.
func (l *Launcher) Launch() (int, error) {
	l.mu.Lock()
	if l.match == nil || l.match.Phase != PhaseLobby {
		l.mu.Unlock()
		return 0, fmt.Errorf("no lobby is open")
	}
	m := *l.match
	cfg := *l.cfg
	l.mu.Unlock()
	if ok, reason := l.CanLaunch(); !ok {
		return 0, fmt.Errorf("%s", reason)
	}
	p, err := cfg.preset()
	if err != nil {
		return 0, err
	}
	healGamePath(&cfg, p)
	// Re-verify the assets immediately before launch: files edited after
	// the room opened must not sneak into a ticket stamped with the lobby's
	// fingerprint.
	if curFP, ferr := l.computeFingerprint(cfg, p); ferr != nil {
		return 0, fmt.Errorf("re-checking game files: %w", ferr)
	} else if curFP != m.Fingerprint {
		return 0, fmt.Errorf("your game files changed since the room was created — host or join again")
	}

	runDir := filepath.Join(l.runtimeDir, safePathElem(m.MatchID))
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return 0, err
	}
	ticketPath := filepath.Join(runDir, "ticket.json")
	statusPath := filepath.Join(runDir, "status.txt")
	replayDir := filepath.Join(runDir, "replays")
	if err := os.WriteFile(statusPath, nil, 0o644); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(replayDir, 0o755); err != nil {
		return 0, err
	}

	roster := append([]rendezvous.SeatPlayer(nil), m.Players...)
	sort.Slice(roster, func(i, j int) bool { return roster[i].Seat < roster[j].Seat })
	var players []ticket.Player
	for _, sp := range roster {
		players = append(players, ticket.Player{
			PlayerID: sp.PlayerID, DisplayName: sp.DisplayName, Seat: sp.Seat,
			ControllerType: sp.ControllerType, ControllerTag: sp.ControllerTag,
			ControllerProfile: sp.ControllerProfile,
		})
	}
	nandPath := l.provisionNand(cfg, p)
	in := ticket.BuildInput{
		MatchID: m.MatchID, Token: m.Token, Rendezvous: m.Server, PlayerID: m.PlayerID,
		Seat: m.Seat, Players: players, Fingerprint: m.Fingerprint,
		Expires: time.Now().Add(6 * time.Hour).UTC().Format(time.RFC3339),
		Game:    *p,
		Render: ticket.Render{
			Backend: cfg.Backend, AspectRatio: cfg.AspectRatio,
			InternalResolution: cfg.InternalResolution, Fullscreen: cfg.StartFullscreen,
		},
		Input: ticket.Input{
			DelayMode:              cfg.InputDelayMode,
			DelayOverride:          cfg.InputDelayOverride,
			RollbackWindowOverride: cfg.RollbackWindowOverride,
		},
		StatusPath:    statusPath,
		ReplayDir:     replayDir,
		FrameBoundary: frameBoundaryFor(p),
		WiiNandPath:   nandPath,
		SaveReplays:   cfg.SaveReplays, DisableProjectPlusMusic: cfg.DisableProjectPlusMusic,
	}
	fields, err := ticket.Build(in)
	if err != nil {
		return 0, fmt.Errorf("ticket build: %w", err)
	}
	if err := ticket.Validate(fields); err != nil {
		return 0, fmt.Errorf("ticket rejected by upstream-compatible validator: %w", err)
	}
	raw, _ := json.MarshalIndent(fields, "", "  ")
	if err := os.WriteFile(ticketPath, raw, 0o600); err != nil {
		return 0, err
	}

	args := []string{"--batch", "--brawlback-ticket", ticketPath}
	if cfg.DolphinUserDir != "" {
		args = append(args, "--user", cfg.DolphinUserDir)
	}
	executable := cfg.DolphinPath
	// AppImages mount via FUSE at runtime and a stale or wedged mount can hang
	// the sync's first Sys/ read indefinitely; extract the image to a plain
	// folder once and spawn the inner binary directly instead.
	if filepath.Ext(executable) == ".AppImage" {
		if inner, err := extractAppImage(executable); err == nil {
			executable = inner
		} else {
			l.logf("AppImage fallback to direct spawn: %v", err)
		}
	}
	// The bundled official builds predate ticket-driven SD mounting, so the
	// launcher passes the SD image through Dolphin's documented -C overrides.
	// They are harmless no-ops on builds whose parser already mounts it.
	// The NAND root override is equally pre-boot: the save-sync collects from
	// the configured filesystem, so the per-match NAND must be active from
	// process start, not just after ticket parsing applies it for boot.
	if p.SDPath != "" {
		args = append(args,
			"-C", "Dolphin.Core.WiiSDCard=True",
			"-C", "Dolphin.General.WiiSDCardPath="+p.SDPath,
			"-C", "Dolphin.Core.WiiSDCardAllowWrites=True",
		)
	}
	// Per-match NAND override must be effective before sync (it collects from
	// the configured filesystem); reuse the single provisioned path.
	if nandPath != "" {
		args = append(args,
			"-C", "Dolphin.General.NANDRootPath="+nandPath,
		)
	}
	cmd := exec.Command(executable, args...)
	cmd.Dir = runDir
	if runtime.GOOS == "windows" {
		hideWindow(cmd)
	}
	if stderr, err := cmd.StderrPipe(); err == nil {
		go func() { slurp(stderr, statusPath) }()
	}
	if stdout, err := cmd.StdoutPipe(); err == nil {
		go func() { slurp(stdout, statusPath) }()
	}
	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("could not launch Dolphin: %w", err)
	}
	l.mu.Lock()
	l.match.Phase = PhaseRunning
	l.match.TicketPath = ticketPath
	l.match.DolphinPID = cmd.Process.Pid
	l.match.LastError = ""
	l.mu.Unlock()
	pid := cmd.Process.Pid

	go func() {
		err := cmd.Wait()
		phase := PhaseFinished
		msg := ""
		if err != nil {
			phase = PhaseFinished
			msg = "Dolphin exited: " + err.Error()
		}
		tail := readTail(statusPath, 6)
		l.mu.Lock()
		if l.match != nil && l.match.MatchID == m.MatchID {
			l.match.Phase = phase
			l.match.DolphinPID = 0
			l.match.LastError = strings.TrimSpace(msg + "\n" + tail)
		}
		l.mu.Unlock()
	}()

	return pid, nil
}

// MatchView is the API/UI projection of the current match: match state plus
// launch gating.
type MatchView struct {
	Match
	CanLaunch      bool   `json:"can_launch"`
	LaunchBlocker  string `json:"launch_blocker,omitempty"`
	StatusLines    string `json:"status_lines,omitempty"`
	DolphinLogTail string `json:"dolphin_log_tail,omitempty"`
	DolphinBuild   string `json:"dolphin_build,omitempty"`
}

// View renders the current match as a MatchView.
// OpenDolphinConfig launches the user's Brawlback-Dolphin against its
// settings. Builds that support the fork's --brawlback-settings flag open
// the settings window directly (direct=true); older builds open the normal
// Dolphin window (direct=false — use Options -> Configuration there).
// Controller settings use --brawlback-controller-settings, which every
// Brawlback-Dolphin build accepts. AppImages are extracted like Launch does.
func (l *Launcher) OpenDolphinConfig(controller bool) (direct bool, err error) {
	cfg := l.Config()
	exe := strings.TrimSpace(cfg.DolphinPath)
	if exe == "" {
		return false, fmt.Errorf("set the Dolphin executable path first")
	}
	if fi, err := os.Stat(exe); err != nil || fi.IsDir() {
		return false, fmt.Errorf("Dolphin executable not found: %s", exe)
	}
	if filepath.Ext(exe) == ".AppImage" {
		if inner, xerr := extractAppImage(exe); xerr == nil {
			exe = inner
		} else {
			l.logf("AppImage fallback to direct spawn: %v", xerr)
		}
	}
	args := []string{}
	if controller {
		args = append(args, "--brawlback-controller-settings")
		direct = true
	} else if supportsFlag(exe, "--brawlback-settings") {
		args = append(args, "--brawlback-settings")
		direct = true
	}
	if cfg.DolphinUserDir != "" {
		args = append(args, "--user", cfg.DolphinUserDir)
	}
	cmd := exec.Command(exe, args...)
	if l.runtimeDir != "" {
		cmd.Dir = l.runtimeDir
	}
	if lg, lerr := os.OpenFile(filepath.Join(l.runtimeDir, "dolphin-config.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); lerr == nil {
		cmd.Stdout, cmd.Stderr = lg, lg
	}
	if runtime.GOOS == "windows" {
		hideWindow(cmd)
	}
	if err := cmd.Start(); err != nil {
		return false, err
	}
	go cmd.Wait()
	return direct, nil
}

// supportsFlag probes `exe --help` (bounded) for a CLI flag name.
func supportsFlag(exe, flag string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	out, _ := exec.CommandContext(ctx, exe, "--help").CombinedOutput()
	return strings.Contains(string(out), flag)
}

func (l *Launcher) View() MatchView {
	m := l.Match()
	ok, reason := l.CanLaunch()
	if m.Phase != PhaseLobby {
		reason = "" // a live/finished match explains itself in the status pane
		if m.Phase == PhaseRunning || m.Phase == PhaseFinished {
			ok = m.Phase == PhaseRunning
		}
	}
	return MatchView{
		Match:          m,
		CanLaunch:      ok,
		LaunchBlocker:  reason,
		StatusLines:    l.StatusLines(),
		DolphinLogTail: l.dolphinLogTail(),
		DolphinBuild:   l.dolphinBuildString(),
	}
}

// dolphinLogTail returns the tail of Dolphin's own log for the user dir
// currently configured, so launcher users can see (and relay) the exact
// netplay sync messages — including save-transfer rejections — without ever
// opening a terminal.
func (l *Launcher) dolphinLogTail() string {
	dir := l.Config().DolphinUserDir
	if dir == "" {
		return ""
	}
	path := filepath.Join(dir, "Logs", "dolphin.log")
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(string(data), "\n")
	if len(lines) > 24 {
		lines = lines[len(lines)-24:]
	}
	return strings.Join(lines, "\n")
}

// Cancel kills the running Dolphin process for the current match.
// extractAppImage unpacks a Dolphin AppImage once and returns the inner
// dolphin binary path. Idempotent: an existing extraction is reused.
func extractAppImage(appImage string) (string, error) {
	dir := filepath.Dir(appImage)
	inner := filepath.Join(dir, "squashfs-root", "usr", "bin", "brawlback-dolphin")
	if fi, err := os.Stat(inner); err == nil && fi.Mode().IsRegular() && fi.Size() > 1<<20 {
		return inner, nil
	}
	if !strings.Contains(appImage, "Dolphin") && !strings.Contains(appImage, "dolphin") {
		return "", fmt.Errorf("%s is not a Dolphin AppImage; refusing to extract", appImage)
	}
	cmd := exec.Command(appImage, "--appimage-extract")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("--appimage-extract: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	if fi, err := os.Stat(inner); err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("extraction finished but %s is missing", inner)
	}
	return inner, nil
}

func (l *Launcher) logf(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	if statusDir := l.runtimeDir; statusDir != "" {
		statusPath := filepath.Join(statusDir, "launcher.log")
		if f, err := os.OpenFile(statusPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
			fmt.Fprintln(f, time.Now().Format("15:04:05.000"), line)
			f.Close()
		}
	}
}

func (l *Launcher) Cancel() error {
	l.mu.Lock()
	pid := 0
	if l.match != nil {
		pid = l.match.DolphinPID
	}
	l.mu.Unlock()
	if pid == 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

// Reset clears the current match (optionally stopping a running Dolphin).
func (l *Launcher) GameKeys() []string {
	cfg := l.Config()
	keys := make([]string, 0, len(cfg.Presets))
	for k := range cfg.Presets {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (l *Launcher) ActiveGameKey() string {
	return l.Config().ActivePreset
}

func (l *Launcher) Reset() error {
	_ = l.Cancel()
	l.mu.Lock()
	l.match = nil
	l.mu.Unlock()
	return nil
}

func slurp(r io.Reader, statusPath string) {
	raw, err := io.ReadAll(r)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return
	}
	f, err := os.OpenFile(statusPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(raw)
}

// readTail returns up to `n` last non-empty lines of a file.
func readTail(path string, n int) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	keep := make([]string, 0, n)
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			keep = append(keep, line)
		}
	}
	if len(keep) > n {
		keep = keep[len(keep)-n:]
	}
	return strings.Join(keep, "\n")
}

// StatusLines returns recent log/status lines for the UI.
func (l *Launcher) StatusLines() string {
	m := l.Match()
	if m.TicketPath == "" {
		return ""
	}
	return readTail(filepath.Join(filepath.Dir(m.TicketPath), "status.txt"), 24)
}

// IsListening reports whether addr is already served locally.
func IsListening(addr string) bool {
	conn, err := net.DialTimeout("tcp", addr, 250*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// atomicWrite writes data to a temp file in the same directory, fsyncs, then
// renames over path — a crash mid-save can never leave a truncated config.
// The previous file is kept as path+".bak" when it parses as valid JSON.
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && json.Valid(old) {
		_ = os.WriteFile(path+".bak", old, perm)
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
