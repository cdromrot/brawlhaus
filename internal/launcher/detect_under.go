package launcher

// detect_under.go implements folder-scoped detection: the same candidates as
// Detect(), but restricted to a folder the user picked.

import (
	"os"
	"path/filepath"
	"strings"
)

// detectUnder searches only inside root. It recognises the same layouts:
// a Brawlback client folder (Dolphin/ + GameConfigs/), loose Dolphin
// executables, GameConfigs/<key>/game.json configs (also when the user picks
// the GameConfigs dir itself), SD card images, gecko codes.ini files, and
// Brawl disc images identified by header.
func detectUnder(root string) DetectionResult {
	res := DetectionResult{ScopedRoot: root}

	// Candidate client dirs: root, its children, and grandchildren with a
	// telling name or a client layout. Bounded: 2 levels under root.
	var candDirs []string
	seenDir := map[string]bool{}
	addCand := func(dir string) {
		dir = filepath.Clean(dir)
		if seenDir[dir] {
			return
		}
		seenDir[dir] = true
		candDirs = append(candDirs, dir)
	}
	addCand(root)
	for _, child := range readDirNames(root, 200) {
		if fi, err := os.Stat(child); err != nil || !fi.IsDir() {
			continue
		}
		addCand(child)
		for _, gc := range readDirNames(child, 200) {
			if fi, err := os.Stat(gc); err != nil || !fi.IsDir() {
				continue
			}
			name := strings.ToLower(filepath.Base(gc))
			if strings.Contains(name, "brawl") || dirHasClientLayout(gc) {
				addCand(gc)
			}
		}
	}

	// Client dirs: full layout, or partial (GameConfigs/ or Dolphin/ present).
	seenClient := map[string]bool{}
	addClient := func(dir string) {
		dir = filepath.Clean(dir)
		if seenClient[dir] {
			return
		}
		seenClient[dir] = true
		res.ClientDirs = append(res.ClientDirs, dir)
	}
	for _, dir := range candDirs {
		if dirHasClientLayout(dir) || dirHasClientPartials(dir) {
			addClient(dir)
		}
	}
	// The user picked the GameConfigs folder itself.
	if strings.EqualFold(filepath.Base(filepath.Clean(root)), "GameConfigs") {
		addClient(filepath.Dir(filepath.Clean(root)))
	}
	if len(res.ClientDirs) == 0 {
		res.ClientDirs = []string{filepath.Clean(root)}
	}

	// Dolphin executables: standard spots inside client dirs, then a bounded
	// loose scan for dolphin-ish executables under the root.
	for _, dir := range res.ClientDirs {
		if exe := findDolphinExecutable(dir); exe != "" {
			res.Dolphin = append(res.Dolphin, DolphinCandidate{Path: exe, ClientDir: dir, Source: dir})
		} else {
			for _, root2 := range []string{filepath.Join(dir, "Dolphin"), dir} {
				entries, _ := os.ReadDir(root2)
				for _, e := range entries {
					if e.IsDir() {
						continue
					}
					n := strings.ToLower(e.Name())
					if strings.Contains(n, "dolphin") &&
						(strings.HasSuffix(n, ".appimage") || strings.HasSuffix(n, ".exe") || strings.Contains(n, "brawlback-dolphin")) {
						res.Dolphin = append(res.Dolphin, DolphinCandidate{
							Path: filepath.Join(root2, e.Name()), ClientDir: dir, Source: root2,
						})
					}
				}
			}
		}
	}

	// Game configs: GameConfigs/*/game.json under every client dir (and the
	// root itself when it is the GameConfigs dir).
	seenCfg := map[string]bool{}
	cfgRoots := append([]string{}, res.ClientDirs...)
	for _, dir := range cfgRoots {
		patterns := []string{
			filepath.Join(dir, "GameConfigs", "*", "game.json"),
			filepath.Join(dir, "*", "game.json"), // dir IS GameConfigs
		}
		for _, pat := range patterns {
			matches, _ := filepath.Glob(pat)
			for _, gj := range matches {
				cfgDir := filepath.Dir(gj)
				if seenCfg[cfgDir] {
					continue
				}
				seenCfg[cfgDir] = true
				if c := parseGameConfig(cfgDir, dir); c != nil {
					res.Configs = append(res.Configs, *c)
				}
			}
		}
	}

	// Loose gecko fallback: a codes.ini reached directly under the root (depth
	// bounded) becomes a synthetic config if no game config referenced it.
	if len(res.Configs) == 0 || res.Configs[0].GeckoPath == "" {
		_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			if strings.EqualFold(info.Name(), "codes.ini") {
				if dir := filepath.Dir(path); !seenCfg[dir] {
					seenCfg[dir] = true
					res.Configs = append(res.Configs, GameConfigCandidate{Dir: dir, Name: filepath.Base(dir), GeckoPath: path})
				}
			}
			return nil
		})
	}

	// Brawl discs: header-checked scan of the root (bounded to 4 levels).
	scanDiscsAt(root, &res, "chosen folder", 4)
	res.Discs = dedupeDiscs(res.Discs)
	return res
}

func dirHasClientPartials(dir string) bool {
	for _, sub := range []string{"GameConfigs", "Dolphin"} {
		if fi, err := os.Stat(filepath.Join(dir, sub)); err == nil && fi.IsDir() {
			return true
		}
	}
	return false
}
