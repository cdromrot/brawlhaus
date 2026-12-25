// Package joincode encodes the payload a host shares with guests so they can
// join a match: the rendezvous server address, the match secret, and the match
// token. It is intentionally self-contained — a guest needs nothing but the
// code string, in the spirit of a host-code/join-code UI.
package joincode

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"strings"
)

const Prefix = "bbl1-"

type payload struct {
	V      int    `json:"v"`
	Server string `json:"s"`
	Match  string `json:"m"`
	Token  string `json:"t"`
}

// ServerAddr normalizes "host" or "host:port" into "host:port".
func ServerAddr(server, port string) string {
	server = strings.TrimSpace(server)
	server = strings.TrimPrefix(server, "udp://")
	server = strings.TrimPrefix(server, "http://")
	server = strings.TrimPrefix(server, "https://")
	if !strings.Contains(server, ":") {
		server = net.JoinHostPort(server, port)
	}
	return server
}

// Encode produces a shareable join code string.
func Encode(server, matchID, token string) (string, error) {
	if strings.TrimSpace(server) == "" || strings.TrimSpace(matchID) == "" ||
		strings.TrimSpace(token) == "" {
		return "", fmt.Errorf("server, match id and token are all required")
	}
	raw, err := json.Marshal(payload{V: 1, Server: server, Match: matchID, Token: token})
	if err != nil {
		return "", err
	}
	return Prefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

// Decode parses a join code string into its parts.
func Decode(code string) (server, matchID, token string, err error) {
	code = strings.TrimSpace(code)
	code = strings.TrimPrefix(code, Prefix)
	code = strings.TrimPrefix(code, Prefix)
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(code))
	if err != nil {
		return "", "", "", fmt.Errorf("join code is not valid base64: %w", err)
	}
	var p payload
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", "", "", fmt.Errorf("join code payload is malformed: %w", err)
	}
	if p.V != 1 || p.Server == "" || p.Match == "" || p.Token == "" {
		return "", "", "", fmt.Errorf("join code is missing required fields")
	}
	if err := ValidateServer(p.Server); err != nil {
		return "", "", "", err
	}
	if err := ValidateMatchID(p.Match); err != nil {
		return "", "", "", err
	}
	if err := ValidateToken(p.Token); err != nil {
		return "", "", "", err
	}
	return p.Server, p.Match, p.Token, nil
}

// ValidateServer checks that s is a literal host:port with a numeric port.
func ValidateServer(s string) error {
	host, port, err := net.SplitHostPort(s)
	if err != nil || host == "" || strings.ContainsAny(host, " /\\\x00") || len(host) > 253 {
		return fmt.Errorf("join code server address is malformed")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("join code server port is invalid")
	}
	return nil
}

// ValidateMatchID rejects anything that is not a plain identifier: match ids
// become directory names under the launcher runtime, so path separators,
// dots-only names and control characters must never get through.
func ValidateMatchID(id string) error {
	if id == "" || len(id) > 80 || strings.Contains(id, "..") {
		return fmt.Errorf("join code match id is malformed")
	}
	for i, r := range id {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.'
		if !ok || (i == 0 && r == '.') {
			return fmt.Errorf("join code match id is malformed")
		}
	}
	return nil
}

// ValidateToken accepts bearer-token-safe characters only.
func ValidateToken(tok string) error {
	if len(tok) < 3 || len(tok) > 128 {
		return fmt.Errorf("join code token is malformed")
	}
	for _, r := range tok {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_'
		if !ok {
			return fmt.Errorf("join code token is malformed")
		}
	}
	return nil
}
