package gui

// errorhelp.go: turn known netplay failure text into concrete next steps,
// and compare Dolphin builds across lobby players.

import (
	"regexp"
	"strings"

	"brawlhaus/internal/launcher"
)

var reasonRe = regexp.MustCompile(`"reason"\s*:\s*"((?:[^"\\]|\\.)*)"`)

// failReason extracts the last "reason" string from the ticket status lines.
func failReason(statusLines string) string {
	matches := reasonRe.FindAllStringSubmatch(statusLines, -1)
	if len(matches) == 0 {
		return ""
	}
	r := matches[len(matches)-1][1]
	r = strings.ReplaceAll(r, `\"`, `"`)
	r = strings.ReplaceAll(r, `\\`, `\`)
	return r
}

// errorGuide returns actionable guidance for known failures, or "" when the
// raw text isn't one we recognise.
func errorGuide(raw string) string {
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(raw, "versions are incompatible") || strings.Contains(low, "version mismatch"):
		return "Your Dolphin build differs from your friend's. Both players must run the same official Brawlback-Dolphin build — compare with Configure Dolphin, or reinstall the same Brawlback Client on both sides."
	case strings.Contains(raw, "Timed out waiting for every matched player to open Dolphin"):
		return "Both players must press Launch Dolphin. If your friend already did, ask them to check their window for an error."
	case strings.Contains(raw, "Direct connectivity to every matched player could not be established"):
		return "The direct connection couldn't be established. If you're hosting, check that your router forwards TCP + UDP 7331 to this computer and that Start rendezvous is running."
	case strings.Contains(low, "connection refused") || strings.Contains(low, "no such host") || strings.Contains(low, "i/o timeout"):
		return "The rendezvous server couldn't be reached. If you're hosting, press Start rendezvous on the Rendezvous tab. If joining, the host's server isn't running or their address is wrong."
	case strings.Contains(raw, "no lobby is open"):
		return "Press Host a room or paste a join code first."
	case strings.Contains(raw, "waiting for every seat to join"):
		return "Your friend hasn't joined the room yet — share the join code."
	}
	return ""
}

// explainError appends guidance to raw error text when we recognise it.
func explainError(raw string) string {
	if g := errorGuide(raw); g != "" {
		return raw + "\n\nWhat to do: " + g
	}
	return raw
}

// withParityWarning appends a build-mismatch warning when another lobby
// player's Dolphin build differs from ours.
func withParityWarning(v launcher.MatchView, det string) string {
	if v.Phase != launcher.PhaseLobby || v.DolphinBuild == "" {
		return det
	}
	for _, p := range v.Players {
		if p.Seat == v.Seat || p.DolphinVersion == "" {
			continue
		}
		if p.DolphinVersion != v.DolphinBuild {
			warn := "Dolphin build mismatch: " + p.DisplayName + "'s Dolphin differs from yours. You two must run the same Brawlback-Dolphin release or the match will fail to connect."
			if det != "" {
				return det + "\n" + warn
			}
			return warn
		}
	}
	return det
}
