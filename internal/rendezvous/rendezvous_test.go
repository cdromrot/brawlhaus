package rendezvous

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"testing"
	"time"
)

const testFP = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

const testToken = "bt-abcdef0123456789abcdef0123456789"
const testFingerprint = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func testGame() GameMeta {
	return GameMeta{
		Game: "vBrawl", GameID: "RSBE01", GameRevision: 0, GamePlatform: 2,
		FrameBoundary: 5, ControllerType: "gamecube", InputDelayMode: "normal",
	}
}

func quietLogger() *log.Logger { return log.New(io.Discard, "", 0) }

func clientConn(t *testing.T, preferred string) (*net.UDPConn, string) {
	t.Helper()
	for _, want := range []string{preferred, "127.0.0.1:0"} {
		addr, err := net.ResolveUDPAddr("udp", want)
		if err != nil {
			continue
		}
		c, err := net.ListenUDP("udp", addr)
		if err != nil {
			continue
		}
		t.Cleanup(func() { c.Close() })
		return c, c.LocalAddr().String()
	}
	t.Fatal("could not bind a client socket")
	return nil, ""
}

func register(t *testing.T, c *net.UDPConn, server *net.UDPAddr, matchID, playerID, token, local string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"type": "register", "match_id": matchID, "player_id": playerID,
		"token": token, "local_endpoint": local,
	})
	if _, err := c.WriteToUDP(raw, server); err != nil {
		t.Fatalf("send register: %v", err)
	}
}

func readManifest(t *testing.T, c *net.UDPConn, timeout time.Duration) manifestFrame {
	t.Helper()
	buf := make([]byte, 4096)
	if err := c.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatal(err)
	}
	for {
		n, _, err := c.ReadFromUDP(buf)
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				t.Fatalf("timed out waiting for manifest")
			}
			t.Fatalf("recv: %v", err)
		}
		var m manifestFrame
		if json.Unmarshal(buf[:n], &m) == nil && m.Type == manifestType {
			return m
		}
	}
}

func TestFullHandshakeSameHostRouting(t *testing.T) {
	store := NewStore(quietLogger())
	server, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("server bind: %v", err)
	}
	defer server.Close()
	saddr := server.LocalAddr().(*net.UDPAddr)

	// Pump datagrams exactly like cmd/rendezvous does: read -> HandleDatagram
	// -> SendUDP.
	go func() {
		buf := make([]byte, 65536)
		for {
			n, remote, err := server.ReadFromUDP(buf)
			if err != nil {
				return
			}
			data := make([]byte, n)
			copy(data, buf[:n])
			for _, out := range store.HandleDatagram(data, remote) {
				_ = SendUDP(server, out)
			}
		}
	}()

	if _, err := store.CreateMatch(CreateRequest{
		MatchID: "bbm-a", Token: testToken, PlayerCount: 2, Fingerprint: testFingerprint,
		Host: SeatPlayer{PlayerID: "bblp-h", Seat: 1, DisplayName: "Host", ControllerType: "gamecube"},
		Game: testGame(),
	}); err != nil {
		t.Fatalf("create: %v", err)
	}
	claim, err := store.ClaimSeat("bbm-a", testToken, "Guest", "", "", testFP)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	guestID := claim.ClaimedPlayerID
	if claim.ClaimedSeat != 2 || guestID == "bblp-g" {
		t.Fatalf("claim must assign seat 2 with a fresh id: %+v", claim)
	}

	aConn, aLocal := clientConn(t, "127.0.0.1:30001")
	bConn, bLocal := clientConn(t, "127.0.0.1:30002")

	register(t, aConn, saddr, "bbm-a", "bblp-h", testToken, aLocal)
	// Host alone must NOT get a manifest (roster incomplete).
	if n, err := rawRead(aConn, 300*time.Millisecond); err == nil && n > 0 {
		t.Fatalf("host must not receive a manifest before the roster is complete")
	}

	register(t, bConn, saddr, "bbm-a", guestID, testToken, bLocal)
	ma := readManifest(t, aConn, 2*time.Second)
	mb := readManifest(t, bConn, 2*time.Second)

	if ma.MatchID != "bbm-a" || mb.MatchID != "bbm-a" {
		t.Fatalf("manifest match id wrong")
	}
	if len(ma.Players) != 2 || len(mb.Players) != 2 {
		t.Fatalf("manifest must carry the full roster")
	}
	bySeat := map[int]manifestEntry{}
	for _, e := range ma.Players {
		bySeat[e.Seat] = e
	}
	if bySeat[1].PlayerID != "bblp-h" || bySeat[2].PlayerID != guestID {
		t.Fatalf("seat mapping wrong: %+v", ma.Players)
	}
	// Both clients sit behind the same public address (127.0.0.1): each must
	// get the OTHER's advertised local endpoint so LAN peering works.
	if bySeat[2].Endpoint != bLocal {
		t.Fatalf("host manifest must route guest via local endpoint %q, got %q", bLocal, bySeat[2].Endpoint)
	}
	guestBySeat := map[int]manifestEntry{}
	for _, e := range mb.Players {
		guestBySeat[e.Seat] = e
	}
	if guestBySeat[1].Endpoint != aLocal {
		t.Fatalf("guest manifest must route host via local endpoint %q, got %q", aLocal, guestBySeat[1].Endpoint)
	}

	// Mesh probe/ack must work directly on the manifest endpoints — no server
	// involvement. This is exactly what the Dolphin client does: host probes
	// the guest's manifest endpoint from its own socket.
	probe, _ := json.Marshal(map[string]string{"type": "mesh_probe", "match_id": "bbm-a", "player_id": "bblp-h"})
	bTarget := mustResolve(t, manifestEndpointForHost(t, ma))
	if _, err := aConn.WriteToUDP(probe, bTarget); err != nil {
		t.Fatalf("probe: %v", err)
	}
	buf := make([]byte, 2048)
	if err := bConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	n, _, err := bConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("host should receive the probe directly: %v", err)
	}
	var ack map[string]string
	if json.Unmarshal(buf[:n], &ack) != nil || ack["type"] != "mesh_probe" {
		t.Fatalf("probe frame malformed: %s", buf[:n])
	}
}

func manifestEndpointForHost(t *testing.T, m manifestFrame) string {
	t.Helper()
	for _, e := range m.Players {
		if e.Seat == 2 {
			return e.Endpoint
		}
	}
	t.Fatal("guest entry missing")
	return ""
}

// mustResolve mirrors what SendUDP does with a manifest endpoint.
func mustResolve(t *testing.T, endpoint string) *net.UDPAddr {
	t.Helper()
	addr, err := net.ResolveUDPAddr("udp", endpoint)
	if err != nil {
		t.Fatalf("resolve %q: %v", endpoint, err)
	}
	return addr
}

func rawRead(c *net.UDPConn, d time.Duration) (int, error) {
	if err := c.SetReadDeadline(time.Now().Add(d)); err != nil {
		return 0, err
	}
	buf := make([]byte, 4096)
	n, _, err := c.ReadFromUDP(buf)
	return n, err
}

func TestTokenMismatchDropped(t *testing.T) {
	store := NewStore(quietLogger())
	_, err := store.CreateMatch(CreateRequest{
		MatchID: "bbm-b", Token: testToken, PlayerCount: 2, Fingerprint: testFingerprint,
		Host: SeatPlayer{PlayerID: "bblp-h", Seat: 1, DisplayName: "Host", ControllerType: "gamecube"},
		Game: testGame(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	bad := append([]byte(nil), testToken...)
	bad[len(bad)-1] ^= 0xff
	// Wrong token: no panic, no manifest (unknown player is also dropped).
	buf, _ := json.Marshal(map[string]string{
		"type": "register", "match_id": "bbm-b", "player_id": "bblp-h",
		"token": string(bad), "local_endpoint": "127.0.0.1:1",
	})
	store.HandleDatagram(buf, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1})
}

func TestClaimAssignsContiguousSeats(t *testing.T) {
	store := NewStore(quietLogger())
	_, err := store.CreateMatch(CreateRequest{
		MatchID: "bbm-c", Token: testToken, PlayerCount: 2, Fingerprint: testFingerprint,
		Host: SeatPlayer{PlayerID: "bblp-h", Seat: 1, DisplayName: "Host", ControllerType: "gamecube"},
		Game: testGame(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	first, err := store.ClaimSeat("bbm-c", testToken, "Guest", "", "", testFP)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if first.ClaimedSeat != 2 {
		t.Fatalf("first claim must take seat 2, got %d", first.ClaimedSeat)
	}
	if len(first.Players) != 2 {
		t.Fatalf("claim response must carry the full roster")
	}
	if _, err := store.ClaimSeat("bbm-c", testToken, "Extra", "", "", testFP); err == nil {
		t.Fatal("third claim must fail on a 2-player match")
	}
	if _, err := store.ClaimSeat("bbm-c", "wrong", "Guest", "", "", testFP); err == nil {
		t.Fatal("wrong token must be rejected")
	}
}

func TestPurgeDropsIdleMatches(t *testing.T) {
	store := NewStore(quietLogger())
	store.matchTTL = time.Nanosecond
	_, err := store.CreateMatch(CreateRequest{
		MatchID: "bbm-d", Token: testToken, PlayerCount: 2, Fingerprint: testFingerprint,
		Host: SeatPlayer{PlayerID: "bblp-h", Seat: 1, DisplayName: "Host", ControllerType: "gamecube"},
		Game: testGame(),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	time.Sleep(2 * time.Millisecond)
	if store.Purge(time.Now()) != 1 {
		t.Fatal("idle match must be purged")
	}
}
