package launcher

// autodetect.go maps the settings fields to what Detect() found: the
// Brawlback-Dolphin executable, its user folder, the active game's SD image,
// the Brawl base disc, and the game's gecko codes.ini.

import (
	"os"
	"path/filepath"
	"strings"
)

// DetectedSetup holds the settings values detection was able to fill.
type DetectedSetup struct {
	DolphinPath    string   `json:"dolphin_path,omitempty"`
	DolphinUserDir string   `json:"dolphin_user_dir,omitempty"`
	GamePath       string   `json:"game_path,omitempty"` // boot launcher .dol for the active preset
	SDPath         string   `json:"sd_path,omitempty"`
	BrawlISOPath   string   `json:"brawl_iso_path,omitempty"`
	GeckoCodesPath string   `json:"gecko_codes_path,omitempty"`
	Notes          []string `json:"notes,omitempty"`
}

// AutoDetect scans this computer for the five settings fields.
func (l *Launcher) AutoDetect() DetectedSetup {
	return l.setupFrom(Detect())
}

// AutoDetectIn runs the same detection but only inside the chosen folder.
func (l *Launcher) AutoDetectIn(root string) DetectedSetup {
	root = strings.TrimSpace(root)
	if root == "" {
		return DetectedSetup{Notes: []string{"no folder given"}}
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		return DetectedSetup{Notes: []string{"not a folder: " + root}}
	}
	res := detectUnder(root)
	return l.setupFrom(res)
}

// setupFrom assembles the five settings fields from a DetectionResult.
func (l *Launcher) setupFrom(res DetectionResult) DetectedSetup {
	cfg := l.Config()
	var out DetectedSetup

	// 1) Dolphin executable + its client folder.
	var clientDir string
	for _, d := range res.Dolphin {
		if info, err := os.Stat(d.Path); err == nil && info.Mode().IsRegular() {
			out.DolphinPath = d.Path
			clientDir = d.ClientDir
			break
		}
	}
	if out.DolphinPath == "" {
		out.Notes = append(out.Notes, "Dolphin executable not found — browse to your Brawlback Client's Dolphin AppImage or Dolphin.exe")
	}

	// 2) Dolphin user folder: User/ beside the executable, or the client's.
	if out.DolphinPath != "" {
		out.DolphinUserDir = findDolphinUserDir(out.DolphinPath, clientDir)
		if out.DolphinUserDir == "" {
			out.Notes = append(out.Notes, "Dolphin user folder not found (expected a 'User' folder next to Dolphin)")
		}
	}

	// 3) Gecko codes: the active preset's own GameConfigs/<key>/codes.ini,
	//    falling back to the first config that ships one.
	key := cfg.ActivePreset
	if key != "" {
		for _, cd := range res.ClientDirs {
			for _, cand := range []string{key, slugifyKey(key)} {
				if p := firstExisting(filepath.Join(cd, "GameConfigs", cand, "codes.ini")); p != "" {
					out.GeckoCodesPath = p
					break
				}
			}
			if out.GeckoCodesPath != "" {
				break
			}
		}
	}
	if out.GeckoCodesPath == "" {
		for _, gc := range res.Configs {
			if gc.GeckoPath != "" {
				out.GeckoCodesPath = gc.GeckoPath
				break
			}
		}
	}

	// 4) SD image: the active preset's game config decides. Configs that ship
	//    a named sd_card get their exact file; player-supplied configs
	//    (Project+) prefer the standard netplay sd.raw.
	sdSearch := findUserSDImage
	if res.ScopedRoot != "" {
		root := res.ScopedRoot
		sdSearch = func([]string) string { return findUserSDImageIn([]string{root}) }
	}
	var activeGC *GameConfigCandidate
	for i := range res.Configs {
		gc := &res.Configs[i]
		base := strings.ToLower(filepath.Base(gc.Dir))
		if key != "" && (base == strings.ToLower(key) || base == slugifyKey(strings.ToLower(key))) {
			activeGC = gc
			break
		}
	}
	if activeGC != nil && activeGC.LauncherPath != "" {
		out.GamePath = activeGC.LauncherPath
	}
	if out.GamePath == "" {
		for _, gc := range res.Configs {
			if gc.LauncherPath != "" {
				out.GamePath = gc.LauncherPath
				break
			}
		}
	}
	if activeGC != nil {
		if len(activeGC.SDCandidates) > 0 {
			out.SDPath = activeGC.SDCandidates[0]
		} else if activeGC.SDUserFile != "" {
			out.SDPath = sdSearch(res.ClientDirs)
		}
	}
	if out.SDPath == "" {
		for _, gc := range res.Configs {
			if len(gc.SDCandidates) > 0 {
				out.SDPath = gc.SDCandidates[0]
				break
			}
		}
	}
	if out.SDPath == "" {
		out.SDPath = sdSearch(res.ClientDirs)
	}
	if out.SDPath == "" {
		out.Notes = append(out.Notes, "SD image not found — browse to your game's sd.raw / SD card image")
	}

	// 5) Brawl base disc: prefer discs identified by their header (real
	//    Brawl IDs), USA first, then anything.
	out.BrawlISOPath = pickBrawlDisc(res.Discs)
	if out.BrawlISOPath == "" {
		out.Notes = append(out.Notes, "Brawl base ISO not found — browse to your Super Smash Bros. Brawl disc image")
	}
	return out
}

// findDolphinUserDir checks the usual spots for Dolphin's User folder:
// <exe dir>/User (client layout), the client root's Dolphin/User, or a
// portable.txt-style layout beside the executable.
func findDolphinUserDir(dolphinExe, clientDir string) string {
	exeDir := filepath.Dir(dolphinExe)
	cands := []string{
		filepath.Join(exeDir, "User"),
		filepath.Join(clientDir, "Dolphin", "User"),
		filepath.Join(clientDir, "User"),
		filepath.Join(exeDir, "user"),
	}
	for _, c := range cands {
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			// A real user dir has at least one of these markers.
			for _, marker := range []string{"Config/Dolphin.ini", "Config", "Logs", "Sys", "Wii", "GC"} {
				if _, err := os.Stat(filepath.Join(c, marker)); err == nil {
					return c
				}
			}
			return c
		}
	}
	return ""
}

// findUserSDImage searches client folders (plus Downloads) for a
// player-supplied Wii SD card image (sd.raw), ranking the canonical name first.
func findUserSDImage(clientDirs []string) string {
	roots := append([]string{}, clientDirs...)
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Downloads"))
	}
	return findUserSDImageIn(roots)
}

// findUserSDImageIn is the scoped version: it only walks the given roots.
func findUserSDImageIn(roots []string) string {
	var cands []string
	seen := map[string]bool{}
	for _, root := range roots {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				// don't wander deep into the client's nested SquashFS trees
				if info.Name() == "squashfs-root" || info.Name() == "node_modules" || strings.HasPrefix(info.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			lower := strings.ToLower(info.Name())
			if !strings.HasSuffix(lower, ".raw") && !strings.HasSuffix(lower, ".bin") {
				return nil
			}
			if info.Size() < 64<<20 { // real SD images are hundreds of MB+
				return nil
			}
			if seen[path] {
				return nil
			}
			seen[path] = true
			cands = append(cands, path)
			return nil
		})
	}
	if len(cands) == 0 {
		return ""
	}
	rank := func(p string) int {
		base := strings.ToLower(filepath.Base(p))
		switch {
		case base == "sd.raw":
			return 0
		case strings.Contains(base, "clean"):
			return 1
		default:
			return 2
		}
	}
	best := cands[0]
	bestRank := rank(best)
	for _, c := range cands[1:] {
		if r := rank(c); r < bestRank {
			best, bestRank = c, r
		}
	}
	return best
}

// pickBrawlDisc chooses the best base-disc candidate: header-identified
// discs beat filename guesses; USA (RSBE) wins ties.
func pickBrawlDisc(discs []DiscCandidate) string {
	score := func(d DiscCandidate) int {
		s := 0
		if d.ID != "filename" && d.ID != "" {
			s += 4
		}
		if strings.HasPrefix(d.ID, "RSBE") {
			s += 2
		}
		return s
	}
	best, bestScore := "", -1
	for _, d := range discs {
		if s := score(d); s > bestScore {
			best, bestScore = d.Path, s
		}
	}
	return best
}

// slugifyKey lowercases and collapses anything non-alphanumeric to '-'.
func slugifyKey(s string) string {
	var b strings.Builder
	lastDash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}
