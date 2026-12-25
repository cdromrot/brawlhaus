// Package rendezvous implements the UDP rendezvous that Brawlback-Dolphin's
// NetPlay client talks to before a managed match (see
// Source/Core/Common/ENet.cpp, RunRendezvous, in Brawlback-Dolphin): peers
// register on the UDP socket that will later carry rollback traffic, receive a
// manifest of every seat's direct endpoint, and punch the mesh themselves with
// mesh_probe / mesh_ack. This server exists purely for discovery — game data
// never passes through it, and the protocol has no relay stage.
//
// Lobby HTTP API (TCP on the same port number as the UDP rendezvous):
//
//	POST /api/v1/matches            create (host's launcher)
//	POST /api/v1/matches/{id}/claim join (guest's launcher; returns seat + roster)
//	GET  /api/v1/matches/{id}       current roster + game metadata
//	GET  /healthz
package rendezvous

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

const manifestType = "manifest"

type SeatPlayer struct {
	PlayerID          string `json:"player_id"`
	Seat              int    `json:"seat"`
	DisplayName       string `json:"display_name"`
	ControllerType    string `json:"controller_type"`
	ControllerTag     string `json:"controller_tag,omitempty"`
	ControllerProfile string `json:"controller_profile,omitempty"`
	DolphinVersion    string `json:"dolphin_version,omitempty"` // --version output; compared by both launchers before launch
	Fingerprint       string `json:"fingerprint,omitempty"`     // guest's own session fingerprint, so the host can verify it
}

type GameMeta struct {
	Game           string `json:"game"`
	GameID         string `json:"game_id"`
	GameRevision   int    `json:"game_revision"`
	GamePlatform   int    `json:"game_platform"`
	FrameBoundary  int    `json:"frame_boundary"`
	ControllerType string `json:"controller_type"`
	InputDelayMode string `json:"input_delay_mode"`
}

type CreateRequest struct {
	MatchID     string     `json:"match_id"`
	Token       string     `json:"token"`
	PlayerCount int        `json:"player_count"`
	Fingerprint string     `json:"session_fingerprint"`
	Host        SeatPlayer `json:"host"`
	Game        GameMeta   `json:"game"`
}

type ClaimRequest struct {
	Token          string `json:"token"`
	DisplayName    string `json:"display_name"`
	Tag            string `json:"tag,omitempty"`
	DolphinVersion string `json:"dolphin_version,omitempty"`
	Fingerprint    string `json:"session_fingerprint,omitempty"`
}

type MatchResponse struct {
	MatchID         string       `json:"match_id"`
	PlayerCount     int          `json:"player_count"`
	Fingerprint     string       `json:"session_fingerprint"`
	Game            GameMeta     `json:"game"`
	Players         []SeatPlayer `json:"players"`
	RegisteredNow   []string     `json:"registered_player_ids"`
	Created         time.Time    `json:"created"`
	ClaimedPlayerID string       `json:"claimed_player_id,omitempty"`
	ClaimedSeat     int          `json:"claimed_seat,omitempty"`
}

type registration struct {
	public string // peer-facing "host:port" to punch (public-ip rewrite applied)
	reply  string // the raw observed socket the server can deliver datagrams to
	local  string // peer-advertised local endpoint; "" when absent
	last   time.Time
}

type match struct {
	id          string
	token       string
	fingerprint string
	game        GameMeta
	expected    int
	players     []SeatPlayer // seat order, grows via claims
	regs        map[string]*registration
	created     time.Time
	active      time.Time
}

type manifestEntry struct {
	PlayerID string `json:"player_id"`
	Seat     int    `json:"seat"`
	Endpoint string `json:"endpoint"`
}

type manifestFrame struct {
	Type    string          `json:"type"`
	MatchID string          `json:"match_id"`
	Players []manifestEntry `json:"players"`
}

type datagram struct {
	Type          string `json:"type"`
	MatchID       string `json:"match_id"`
	PlayerID      string `json:"player_id"`
	Token         string `json:"token"`
	LocalEndpoint string `json:"local_endpoint"`
}

type Store struct {
	mu           sync.Mutex
	matches      map[string]*match
	matchTTL     time.Duration
	addrOverride addrOverride
	log          *log.Logger
}

// addrOverride rewrites LAN-source registers to the NAT's public IP when the
// rendezvous itself sits behind the same router as the host player.
type addrOverride struct {
	net    net.IPNet
	public string
}

func NewStore(logger *log.Logger) *Store {
	if logger == nil {
		logger = log.Default()
	}
	return &Store{matches: map[string]*match{}, matchTTL: 30 * time.Minute, log: logger}
}

// SetMatchTTL configures how long idle matches survive before Purge removes
// them.
func (s *Store) SetMatchTTL(d time.Duration) {
	if d > time.Minute {
		s.matchTTL = d
	}
}

// SetAddressOverride rewrites registrations from privateAddrCIDR to the given
// public IP (port preserved). Use this when the rendezvous itself runs behind
// the same NAT as a host player: the router's SNAT makes their register arrive
// with a private source, which remote peers cannot punch to — substituting the
// NAT's public IP restores a punchable endpoint whose inbound path already
// exists because the player's own outbound register just created it.
func (s *Store) SetAddressOverride(privateAddrCIDR, publicIP string) (net.IPNet, error) {
	_, ipNet, err := net.ParseCIDR(privateAddrCIDR)
	if err != nil {
		return net.IPNet{}, err
	}
	if net.ParseIP(publicIP) == nil {
		return net.IPNet{}, fmt.Errorf("public ip %q is not an IP", publicIP)
	}
	s.addrOverride = addrOverride{net: *ipNet, public: publicIP}
	return *ipNet, nil
}

// observedPublic returns the address peers should punch for a register that
// arrived from addr (the configured public substitute when the source is a
// rewritten private range, else the address unchanged).
func (s *Store) observedPublic(addr *net.UDPAddr) *net.UDPAddr {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.addrOverride.public == "" || !s.addrOverride.net.Contains(addr.IP) {
		return addr
	}
	return &net.UDPAddr{IP: net.ParseIP(s.addrOverride.public), Port: addr.Port}
}

// CreateMatch registers a new match; the match id doubles as the secret in the
// join code, so a collision error must be surfaced to the host to regenerate.
// CleanText strips control characters and caps a user-visible string.
func CleanText(v string, max int) string {
	v = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, v)
	v = strings.TrimSpace(v)
	if len(v) > max {
		v = v[:max]
	}
	return v
}

func validMatchID(id string) bool {
	if id == "" || len(id) > 80 || strings.Contains(id, "..") {
		return false
	}
	for i, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.'
		if !ok || (i == 0 && r == '.') {
			return false
		}
	}
	return true
}

func validToken(tok string) bool {
	if len(tok) < 3 || len(tok) > 128 {
		return false
	}
	for _, r := range tok {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}

func validFingerprint(fp string) bool {
	if len(fp) != 64 {
		return false
	}
	for _, r := range fp {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func (s *Store) CreateMatch(req CreateRequest) (*MatchResponse, error) {
	if req.MatchID == "" || req.Token == "" || req.Fingerprint == "" || req.Game.Game == "" {
		return nil, fmt.Errorf("match_id, token, session_fingerprint and game are all required")
	}
	if !validMatchID(req.MatchID) {
		return nil, fmt.Errorf("match_id is malformed")
	}
	if !validToken(req.Token) {
		return nil, fmt.Errorf("token is malformed")
	}
	req.Host.DisplayName = CleanText(req.Host.DisplayName, 48)
	req.Host.ControllerTag = CleanText(req.Host.ControllerTag, 64)
	req.Host.DolphinVersion = CleanText(req.Host.DolphinVersion, 160)
	req.Game.Game = CleanText(req.Game.Game, 64)
	if req.PlayerCount < 1 || req.PlayerCount > 4 {
		return nil, fmt.Errorf("player_count must be between 1 and 4")
	}
	if req.Host.PlayerID == "" {
		return nil, fmt.Errorf("host.player_id is required")
	}
	h, err := reserveSeat(req.Host)
	if err != nil {
		return nil, err
	}
	fingerprint := strings.ToLower(req.Fingerprint)
	if len(fingerprint) != 64 || !isLowerHex(fingerprint) {
		return nil, fmt.Errorf("session_fingerprint must be 64 lowercase hex characters")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.matches[req.MatchID]; exists {
		return nil, fmt.Errorf("match %q already exists", redact(req.MatchID))
	}
	m := &match{
		id: req.MatchID, token: req.Token, fingerprint: fingerprint,
		game: req.Game, expected: req.PlayerCount,
		players: []SeatPlayer{h}, regs: map[string]*registration{},
		created: time.Now(), active: time.Now(),
	}
	// Defensive: the host's roster entry must be seat 1.
	m.players[0].Seat = 1
	s.matches[req.MatchID] = m
	s.log.Printf("created match %s player_count=%d", redact(req.MatchID), req.PlayerCount)
	return s.responseLocked(m), nil
}

func reserveSeat(p SeatPlayer) (SeatPlayer, error) {
	if p.DisplayName == "" {
		return SeatPlayer{}, fmt.Errorf("display_name is required")
	}
	switch p.ControllerType {
	case "", "gamecube":
		p.ControllerType = "gamecube"
	case "wiimote":
	default:
		return SeatPlayer{}, fmt.Errorf("controller_type must be gamecube or wiimote")
	}
	return p, nil
}

// ClaimSeat assigns the lowest free seat to a new player and returns the
// full match state. Claiming is what a guest's launcher does after decoding a
// join code.
func (s *Store) ClaimSeat(matchID, token, displayName, tag, dolphinVersion, fingerprint string) (
	*MatchResponse, error) {
	if fingerprint == "" || !validFingerprint(fingerprint) {
		return nil, fmt.Errorf("session_fingerprint must be 64 lowercase hex characters")
	}
	p, err := reserveSeat(SeatPlayer{
		DisplayName:    CleanText(displayName, 48),
		ControllerTag:  CleanText(tag, 64),
		DolphinVersion: CleanText(dolphinVersion, 160),
		Fingerprint:    fingerprint,
	})
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.matches[matchID]
	if !ok {
		return nil, fmt.Errorf("invalid or expired match")
	}
	if !ConstEq(m.token, token) {
		return nil, fmt.Errorf("invalid or expired match")
	}
	id, seat, ok := findFreeSeat(m)
	if !ok {
		return nil, fmt.Errorf("match is full (%d players)", m.expected)
	}
	p.PlayerID = id
	p.Seat = seat
	m.players = append(m.players, p)
	m.active = time.Now()
	s.log.Printf("claimed seat %d for match %s (%d/%d)", p.Seat, redact(matchID), len(m.players), m.expected)
	resp := s.responseLocked(m)
	resp.ClaimedPlayerID = p.PlayerID
	resp.ClaimedSeat = p.Seat
	return resp, nil
}

func findFreeSeat(m *match) (string, int, bool) {
	if len(m.players) >= m.expected {
		return "", 0, false
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	return "bblp-" + hex.EncodeToString(raw[:6]), len(m.players) + 1, true
}

// GetMatch returns the current state; registeredNow lists which seats already
// have a live registration so launchers can display readiness.
func (s *Store) GetMatch(matchID, token string) (*MatchResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.matches[matchID]
	if !ok {
		return nil, fmt.Errorf("invalid or expired match")
	}
	if !ConstEq(m.token, token) {
		return nil, fmt.Errorf("invalid or expired match")
	}
	return s.responseLocked(m), nil
}

func (s *Store) responseLocked(m *match) *MatchResponse {
	ids := make([]string, 0, len(m.players))
	for _, p := range m.players {
		if _, ok := m.regs[p.PlayerID]; ok {
			ids = append(ids, p.PlayerID)
		}
	}
	sort.Strings(ids)
	players := append([]SeatPlayer(nil), m.players...)
	sort.Slice(players, func(i, j int) bool { return players[i].Seat < players[j].Seat })
	playersCopy := make([]SeatPlayer, len(players))
	copy(playersCopy, players)
	// Host player id is private to the host's own client; do not leak other
	// hosts' ids inside cross-claim responses beyond what tickets need.
	return &MatchResponse{
		MatchID: m.id, PlayerCount: m.expected, Fingerprint: m.fingerprint,
		Game: m.game, Players: playersCopy, RegisteredNow: ids, Created: m.created,
	}
}

// Purge removes matches that have been quiet for longer than the TTL.
func (s *Store) Purge(now time.Time) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for id, m := range s.matches {
		if now.Sub(m.active) > s.matchTTL {
			ids := make([]string, 0, len(m.regs))
			for pid, r := range m.regs {
				ids = append(ids, redact(pid)+"@"+r.public)
			}
			sort.Strings(ids)
			s.log.Printf("purged stale match %s (ttl %s); ticket regs: [%s]",
				redact(id), s.matchTTL, strings.Join(ids, ", "))
			delete(s.matches, id)
			removed++
		}
	}
	if removed > 0 {
		s.log.Printf("purged %d stale matches", removed)
	}
	return removed
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// ConstEq is a constant-time byte comparison for tokens.
func ConstEq(want, got string) bool {
	if len(want) != len(got) {
		return false
	}
	var d byte
	for i := 0; i < len(want); i++ {
		d |= want[i] ^ got[i]
	}
	return d == 0
}

func randHex(n int) string {
	var raw [16]byte
	_, _ = rand.Read(raw[:])
	if n > len(raw)*2 {
		n = len(raw) * 2
	}
	return hex.EncodeToString(raw[:])[:n]
}

func redact(id string) string {
	if len(id) <= 6 {
		return "<match>"
	}
	return id[:4] + "…" + id[len(id)-4:]
}

// HandleDatagram processes one UDP register from addr. When the match's full
// roster has registered it builds a per-recipient manifest and returns the
// datagrams to send; the network layer performs the sends. Returns nothing for
// malformed frames or unknown matches — clients simply keep retrying.
func (s *Store) HandleDatagram(buf []byte, addr *net.UDPAddr) []Outgoing {
	var d datagram
	if err := json.Unmarshal(trimJSON(buf), &d); err != nil {
		return nil
	}
	if d.Type != "register" || d.MatchID == "" || d.PlayerID == "" || d.LocalEndpoint == "" {
		return nil
	}
	public := s.observedPublic(addr)
	publicStr := net.JoinHostPort(public.IP.String(), fmt.Sprint(public.Port))
	if publicStr != net.JoinHostPort(addr.IP.String(), fmt.Sprint(addr.Port)) {
		s.log.Printf("rewrote private register source %s to %s", addr, publicStr)
	}
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()
	m, ok := s.matches[d.MatchID]
	if !ok {
		s.log.Printf("register for unknown match %s from %s", redact(d.MatchID), publicStr)
		return nil
	}
	if !ConstEq(m.token, d.Token) {
		return nil
	}
	known := false
	for _, p := range m.players {
		if p.PlayerID == d.PlayerID {
			known = true
			break
		}
	}
	if !known {
		s.log.Printf("register from unknown player for match %s (player=%s)",
			redact(d.MatchID), redact(d.PlayerID))
		return nil
	}
	m.regs[d.PlayerID] = &registration{public: publicStr, reply: net.JoinHostPort(addr.IP.String(), fmt.Sprint(addr.Port)), local: d.LocalEndpoint, last: now}
	m.active = now
	s.log.Printf("ticket register %d/%d for match %s from %s (local %s)",
		len(m.regs), m.expected, redact(d.MatchID), publicStr, d.LocalEndpoint)
	if len(m.players) != m.expected {
		// The roster itself must be complete first: a lone host without its
		// guest must not satisfy the manifest gate.
		return nil
	}
	for _, p := range m.players {
		if _, ok := m.regs[p.PlayerID]; !ok {
			return nil
		}
	}

	var out []Outgoing
	sent := map[string]bool{}
	for _, p := range m.players {
		r, ok := m.regs[p.PlayerID]
		if !ok {
			continue
		}
		if sent[r.public] {
			continue
		}
		sent[r.public] = true
		frame := manifestFor(m, r.public)
		if raw, err := json.Marshal(&frame); err == nil {
			// Deliver to the exact observed socket (conntrack routes our reply
			// back through NAT correctly); peers get the punch address.
			out = append(out, Outgoing{Addr: r.reply, Data: raw})
		}
	}
	s.log.Printf("manifest x%d for match %s (%d/%d registered)", len(out), redact(d.MatchID), len(m.regs), len(m.players))
	return out
}

type Outgoing struct {
	Addr string // "host:port" of a registered peer's socket
	Data []byte
}

// SendUDP resolves and delivers one outgoing datagram.
func SendUDP(conn *net.UDPConn, o Outgoing) error {
	host, port, err := net.SplitHostPort(o.Addr)
	if err != nil {
		return err
	}
	var p int
	_, _ = fmt.Sscanf(port, "%d", &p)
	if p <= 0 || p > 65535 {
		return fmt.Errorf("bad port in %q", o.Addr)
	}
	ips, err := net.LookupIP(host)
	if err != nil || len(ips) == 0 {
		return fmt.Errorf("resolve %q: %w", host, err)
	}
	_, err = conn.WriteToUDP(o.Data, &net.UDPAddr{IP: ips[0], Port: p})
	return err
}

// manifestFor builds the manifest one recipient should receive: each other
// seat is routed via its advertised local endpoint when the recipient is
// behind the same public address (same NAT / one machine), otherwise via the
// server-observed public endpoint of that seat's register socket.
func manifestFor(m *match, recipient string) manifestFrame {
	f := manifestFrame{Type: manifestType, MatchID: m.id}
	for _, p := range m.players {
		r, ok := m.regs[p.PlayerID]
		if !ok {
			continue
		}
		route := r.public
		if sameHost(r.public, recipient) && r.local != "" {
			route = r.local
		}
		f.Players = append(f.Players, manifestEntry{PlayerID: p.PlayerID, Seat: p.Seat, Endpoint: route})
	}
	return f
}

func sameHost(a, b string) bool {
	ha, _, e1 := net.SplitHostPort(a)
	hb, _, e2 := net.SplitHostPort(b)
	if e1 != nil || e2 != nil {
		return a == b
	}
	return strings.EqualFold(ha, hb)
}

func trimJSON(buf []byte) []byte {
	i, j := 0, len(buf)
	for i < j && isSpace(buf[i]) {
		i++
	}
	for j > i && isSpace(buf[j-1]) {
		j--
	}
	return buf[i:j]
}

func isSpace(b byte) bool {
	return b == ' ' || b == '\n' || b == '\r' || b == '\t'
}
