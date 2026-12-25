package joincode

import "testing"

func TestEncodeDecodeRoundTrip(t *testing.T) {
	code, err := Encode("rendez.example.com:7331", "bbm-abc123", "bt-tok")
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	server, match, token, err := Decode(code)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if server != "rendez.example.com:7331" || match != "bbm-abc123" || token != "bt-tok" {
		t.Fatalf("round trip mismatch: %q %q %q", server, match, token)
	}
	if len(code) > 200 || len(code) < 40 {
		t.Fatalf("code length unreasonable: %d", len(code))
	}
}

func TestDecodeGarbage(t *testing.T) {
	if _, _, _, err := Decode("not-a-code"); err == nil {
		t.Fatal("garbage must be rejected")
	}
	if _, _, _, err := Decode("bbl1-e30"); err == nil {
		t.Fatal("empty payload must be rejected")
	}
}

func TestServerAddrNormalization(t *testing.T) {
	cases := [][2]string{
		{"box.example.com", "box.example.com:7331"},
		{"box.example.com:8000", "box.example.com:8000"},
		{"udp://box.example.com", "box.example.com:7331"},
	}
	for _, c := range cases {
		if got := ServerAddr(c[0], "7331"); got != c[1] {
			t.Fatalf("ServerAddr(%q) = %q, want %q", c[0], got, c[1])
		}
	}
}

func TestDecodeRejectsUnsafeFields(t *testing.T) {
	mustReject := func(server, match, token, why string) {
		t.Helper()
		code, err := Encode(server, match, token)
		if err != nil {
			t.Fatalf("encode(%s): %v", why, err)
		}
		if _, _, _, err := Decode(code); err == nil {
			t.Errorf("decode must reject %s (server=%q match=%q token=%q)", why, server, match, token)
		}
	}
	mustReject("box.example.com:7331", "../../outside-dir", "bt-tok", "path traversal match id")
	mustReject("box.example.com:7331", "bbm-..", "bt-tok", "dot-dot match id")
	mustReject("box.example.com:7331", "bbm/trick", "bt-tok", "slash match id")
	mustReject("box.example.com:7331", "bbm-abc", "bad token!", "unsafe token char")
	mustReject("no-port", "bbm-abc", "bt-tok", "server without port")
	mustReject("box.example.com:99999", "bbm-abc", "bt-tok", "out-of-range port")
	// still accepts normal shapes
	if _, _, _, err := Decode(mustEncode(t, "1.2.3.4:7331", "bbm-0123456789abcdef", "bt-0123456789abcdef")); err != nil {
		t.Fatalf("normal code rejected: %v", err)
	}
}

func mustEncode(t *testing.T, s, m, tok string) string {
	t.Helper()
	code, err := Encode(s, m, tok)
	if err != nil {
		t.Fatal(err)
	}
	return code
}
