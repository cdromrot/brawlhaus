package gui

import "testing"

func TestFailReasonParsing(t *testing.T) {
	line := `{"errorCode":"managed_session_failed","matchId":"bbm-1","reason":"Brawlback rendezvous failed: Timed out waiting for every matched player to open Dolphin","schemaVersion":1}`
	got := failReason(line)
	want := "Brawlback rendezvous failed: Timed out waiting for every matched player to open Dolphin"
	if got != want {
		t.Fatalf("failReason = %q, want %q", got, want)
	}
	if r := failReason("no json here"); r != "" {
		t.Fatalf("failReason on plain text = %q, want empty", r)
	}
}

func TestErrorGuide(t *testing.T) {
	cases := []struct {
		raw  string
		want bool // has guidance
	}{
		{"The server and client's NetPlay versions are incompatible.", true},
		{"Brawlback rendezvous failed: Timed out waiting for every matched player to open Dolphin", true},
		{"Brawlback rendezvous failed: Direct connectivity to every matched player could not be established", true},
		{"Post http://1.2.3.4:7331/api/v1/matches: dial tcp: connect: connection refused", true},
		{"some brand new unknown error", false},
	}
	for _, c := range cases {
		if got := errorGuide(c.raw) != ""; got != c.want {
			t.Errorf("errorGuide(%q) guidance=%v, want %v", c.raw, got, c.want)
		}
	}
	if explainError("some brand new unknown error") != "some brand new unknown error" {
		t.Error("unknown errors must pass through untouched")
	}
}
