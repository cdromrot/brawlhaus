package launcher

// detect.go implements "Auto-detect my setup": find the Brawlback-Dolphin
// install, nearby game configs (GameConfigs/*/game.json), the launcher .dol,
// SD card images, and the base Brawl disc by scanning common locations —
// reading disc headers so the right ISO is identified regardless of filename.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type FileSystemEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size,omitempty"`
}

// ListPath returns one directory listing for the in-app file browser,
// directories first, then files. `path` may be empty for the home directory.
func ListPath(path string, showHidden bool) ([]FileSystemEntry, error) {
	if strings.TrimSpace(path) == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		path = home
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("not a directory: %s", path)
	}
	dirEntries, err := os.ReadDir(path)
	if err != nil {
		return nil, err
	}
	out := make([]FileSystemEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		if !showHidden && strings.HasPrefix(de.Name(), ".") {
			continue
		}
		entry := FileSystemEntry{Name: de.Name(), IsDir: de.IsDir()}
		if de.IsDir() {
			entry.Path = filepath.Join(path, de.Name())
		} else {
			full := filepath.Join(path, de.Name())
			entry.Path = full
			if fi, err := de.Info(); err == nil {
				entry.Size = fi.Size()
			}
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

// ---- detection -------------------------------------------------------------

type DolphinCandidate struct {
	Path      string `json:"path"`       // the executable to spawn
	ClientDir string `json:"client_dir"` // folder that holds Dolphin/ + GameConfigs/
	Source    string `json:"source"`     // where it was found
}

type GameConfigCandidate struct {
	Dir           string   `json:"dir"`
	Name          string   `json:"name"`    // display name from game.json
	GameID        string   `json:"game_id"` // launcher-settings INI id
	Revision      int      `json:"revision"`
	FrameBoundary int      `json:"frame_boundary"`
	LauncherPath  string   `json:"launcher_path"` // resolved .dol/.elf
	SDCandidates  []string `json:"sd_candidates"`
	SDUserFile    string   `json:"sd_user_file,omitempty"` // "the player supplies this file" configs (Project+)
	GeckoPath     string   `json:"gecko_path"`
	NandPath      string   `json:"nand_path"`
	Missing       []string `json:"missing"` // files the config wants that we could not find
}

type DiscCandidate struct {
	Path string `json:"path"`
	ID   string `json:"id"`
	Size int64  `json:"size"`
	How  string `json:"how"` // how it was identified
}

type DetectionResult struct {
	Dolphin    []DolphinCandidate    `json:"dolphin"`
	Configs    []GameConfigCandidate `json:"configs"`
	Discs      []DiscCandidate       `json:"discs"`
	Notes      []string              `json:"notes"`
	ClientDirs []string              `json:"client_dirs"`
	ScopedRoot string                `json:"scoped_root,omitempty"` // set by detectUnder
}

var brawlBaseDiscIDs = map[string]bool{
	"RSBE": true, "RSBP": true, "RSBJ": true, "RSBK": true,
}

// frameBoundaryByName maps the names used by game.json in Brawlback-Dolphin.
var frameBoundaryByName = map[string]int{
	"brawl_hook": 0, "vi_begin_field": 1, "vi_end_field": 2,
	"vi_new_field": 3, "vi_pre_new_field": 4, "vi_pre_si_poll": 5,
}

// Detect runs the whole auto-configuration search.
func Detect() DetectionResult {
	res := DetectionResult{}
	home, _ := os.UserHomeDir()
	clientDirs := findClientDirs(home)
	res.ClientDirs = clientDirs

	for _, dir := range clientDirs {
		if exe := findDolphinExecutable(dir); exe != "" {
			res.Dolphin = append(res.Dolphin, DolphinCandidate{
				Path: exe, ClientDir: dir, Source: dir,
			})
		}
	}
	if len(res.Dolphin) == 0 {
		// Fall back to a bare Dolphin without an adjacent GameConfigs folder.
		for _, dir := range []string{workingDir(), home} {
			if exe := findDolphinExecutable(dir); exe != "" {
				res.Dolphin = append(res.Dolphin, DolphinCandidate{
					Path: exe, ClientDir: dir, Source: dir,
				})
			}
		}
	}

	seenConfig := map[string]bool{}
	for _, dir := range clientDirs {
		gameDirs, _ := filepath.Glob(filepath.Join(dir, "GameConfigs", "*", "game.json"))
		for _, gj := range gameDirs {
			cfgDir := filepath.Dir(gj)
			if seenConfig[cfgDir] {
				continue
			}
			seenConfig[cfgDir] = true
			if c := parseGameConfig(cfgDir, dir); c != nil {
				res.Configs = append(res.Configs, *c)
			}
		}
	}

	// Base disc: Dolphin.ini game list first, then common filesystem roots.
	for _, dir := range clientDirs {
		userCfg := filepath.Join(dir, "Dolphin", "User", "Config", "Dolphin.ini")
		for _, isoRoot := range isoPathsFromDolphinIni(userCfg) {
			scanDiscs(isoRoot, &res, "dolphin game list")
		}
	}
	for _, root := range []string{
		home, home + "/Downloads", home + "/Desktop", home + "/Documents",
		home + "/Games", home + "/Emulation",
	} {
		scanDiscs(root, &res, "home folders")
	}
	if runtime.GOOS == "linux" {
		for _, base := range []string{"/mnt", "/media", "/run/media"} {
			sub, _ := os.ReadDir(base)
			for _, s := range sub {
				if s.IsDir() {
					mounted := scanDiscs(filepath.Join(base, s.Name()), &res, "mounted drives")
					if mounted == 0 {
						// Possibly an automount placeholder: poke it, wait a
						// beat, then retry once. First-time access to an idle
						// systemd automount can return an empty listing.
						touchDir(filepath.Join(base, s.Name()))
						time.Sleep(500 * time.Millisecond)
						scanDiscs(filepath.Join(base, s.Name()), &res, "mounted drives")
					}
				}
			}
		}
	}
	res.Discs = dedupeDiscs(res.Discs)
	if len(res.Discs) == 0 {
		res.Notes = append(res.Notes,
			"No Brawl disc found automatically — browse for your Super Smash Bros. Brawl ISO/RVZ (any US/EU/JP/KR region works).")
	}
	return res
}

// findClientDirs looks for Brawlback client folders worth searching.
func findClientDirs(home string) []string {
	candidates := []string{}
	add := func(dir string) {
		info, err := os.Stat(dir)
		if err == nil && info.IsDir() {
			for _, existing := range candidates {
				if existing == dir {
					return
				}
			}
			candidates = append(candidates, dir)
		}
	}
	// Named client folders near the usual places.
	roots := []string{workingDir(), home, home + "/Downloads", home + "/Desktop",
		home + "/Documents"}
	for _, root := range roots {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := strings.ToLower(e.Name())
			if strings.Contains(name, "brawlback") || strings.Contains(name, "brawl") {
				add(filepath.Join(root, e.Name()))
			}
		}
	}
	// Any root that itself contains GameConfigs/ + a Dolphin folder is a
	// client even without a telling name (renamed installs).
	for _, root := range append(roots, "C:/Program Files", "C:/Program Files (x86)",
		home+"/AppData/Local/Programs") {
		if dirHasClientLayout(root) {
			add(root)
		}
		for _, child := range readDirNames(root, 40) {
			if dirHasClientLayout(child) {
				add(child)
			}
		}
	}
	return candidates
}

func dirHasClientLayout(dir string) bool {
	gameConfigs, err := os.Stat(filepath.Join(dir, "GameConfigs"))
	if err != nil || !gameConfigs.IsDir() {
		return false
	}
	dolphin, err := os.Stat(filepath.Join(dir, "Dolphin"))
	return err == nil && dolphin.IsDir()
}

// findDolphinExecutable locates the Dolphin the client ships inside `dir`.
func findDolphinExecutable(dir string) string {
	dolphinDir := filepath.Join(dir, "Dolphin")
	names := []string{
		"Dolphin.AppImage", "dolphin-emu.AppImage", "dolphin-emu-linux-x64.AppImage",
		"dolphin-emu", "Dolphin.exe", "dolphin.exe", "dolphin-emu.exe",
	}
	// One level deep too (Windows client layouts sometimes nest further).
	for _, root := range []string{dolphinDir, dir} {
		for _, name := range names {
			candidate := filepath.Join(root, name)
			if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
				return candidate
			}
		}
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			n := strings.ToLower(e.Name())
			if e.IsDir() || !strings.HasSuffix(n, ".appimage") && !strings.HasSuffix(n, ".exe") {
				continue
			}
			if strings.Contains(n, "dolphin") {
				return filepath.Join(root, e.Name())
			}
		}
	}
	return ""
}

// parseGameConfig reads GameConfigs/<key>/game.json and resolves every asset.
func parseGameConfig(cfgDir, clientDir string) *GameConfigCandidate {
	raw, err := os.ReadFile(filepath.Join(cfgDir, "game.json"))
	if err != nil {
		return nil
	}
	var gj struct {
		Name     string `json:"name"`
		Key      string `json:"key"`
		GameID   string `json:"game_id"`
		Revision int    `json:"revision"`
		Launcher struct {
			Bundled string `json:"bundled"`
		} `json:"launcher"`
		BaseDisc []string        `json:"base_disc"`
		SDCard   json.RawMessage `json:"sd_card"`
		Save     struct {
			Type string `json:"type"`
			Path string `json:"path"`
		} `json:"save"`
	}
	if json.Unmarshal(raw, &gj) != nil || gj.Name == "" {
		return nil
	}

	// sd_card is either a filename string ("vBrawl_V4.raw") or a
	// {"user_file": …} marker for player-supplied images (Project+).
	sdName := ""
	sdUserFile := ""
	if len(gj.SDCard) > 0 {
		var asString string
		if json.Unmarshal(gj.SDCard, &asString) == nil {
			sdName = asString
		} else {
			var asObject struct {
				UserFile string `json:"user_file"`
			}
			if json.Unmarshal(gj.SDCard, &asObject) == nil {
				sdUserFile = asObject.UserFile
			}
		}
	}

	c := &GameConfigCandidate{
		Dir: cfgDir, Name: gj.Name, GameID: gj.GameID, Revision: gj.Revision,
		FrameBoundary: 5, // client default when the config does not ask
		GeckoPath:     firstExisting(filepath.Join(cfgDir, "codes.ini")),
	}
	if gj.Save.Type == "wii_nand" && gj.Save.Path != "" {
		if n := firstExisting(filepath.Join(cfgDir, gj.Save.Path)); n != "" {
			c.NandPath = n
		} else {
			c.NandPath = filepath.Join(cfgDir, gj.Save.Path)
			c.Missing = append(c.Missing, "nand folder does not exist yet: "+c.NandPath)
		}
	}
	if fb, ok := frameBoundaryNameLookup(raw); ok {
		c.FrameBoundary = fb
	}

	// Launcher .dol/.elf: as shipped inside the config folder, or in the
	// client's Dolphin/User/Launcher folder (portable clients ship it there).
	if gj.Launcher.Bundled != "" {
		if p := firstExisting(filepath.Join(cfgDir, gj.Launcher.Bundled)); p != "" {
			c.LauncherPath = p
		} else if p := firstExisting(filepath.Join(clientDir, "Dolphin", "User", "Launcher", gj.Launcher.Bundled)); p != "" {
			c.LauncherPath = p
		} else {
			c.Missing = append(c.Missing, "launcher "+gj.Launcher.Bundled+" not found")
		}
	}

	// SD image: exact name from the config, then any .raw near the client.
	if sdName != "" {
		roots := []string{cfgDir, clientDir, filepath.Join(clientDir, "clean sd"),
			filepath.Join(clientDir, "Dolphin", "User")}
		seen := map[string]bool{}
		for _, root := range roots {
			_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
				if err != nil || info.IsDir() {
					return nil
				}
				lower := strings.ToLower(info.Name())
				if seen[path] || !strings.HasSuffix(lower, ".raw") {
					return nil
				}
				seen[path] = true
				if info.Size() > 512<<10 { // ignore token files
					c.SDCandidates = append(c.SDCandidates, path)
				}
				return nil
			})
		}
		c.SDCandidates = prependExactNamed(c.SDCandidates, sdName)
		sortSDsByNamePreference(c.SDCandidates, strings.ToLower(sdName))
		if len(c.SDCandidates) == 0 {
			c.Missing = append(c.Missing, "SD image ("+sdName+") not found — browse for it")
		}
	} else if sdUserFile != "" {
		c.SDUserFile = sdUserFile
		c.Missing = append(c.Missing,
			"your Project+ SD image — download the netplay-ready Project+ SD from projectplusgame.com (or copy one from a friend), then Browse to it")
	}
	return c
}

// prependExactNamed moves any candidate whose basename matches `name`
// case-insensitively to the front.
func prependExactNamed(list []string, name string) []string {
	name = strings.ToLower(name)
	for i, p := range list {
		if strings.EqualFold(filepath.Base(p), name) {
			out := []string{p}
			out = append(out, list[:i]...)
			out = append(out, list[i+1:]...)
			return out
		}
	}
	return list
}

func frameBoundaryNameLookup(raw []byte) (int, bool) {
	var gj struct {
		FrameBoundary string `json:"frame_boundary"`
	}
	if json.Unmarshal(raw, &gj) != nil {
		return 0, false
	}
	if fb, ok := frameBoundaryByName[strings.ToLower(strings.TrimSpace(gj.FrameBoundary))]; ok {
		return fb, true
	}
	return 0, false
}

func sortSDsByNamePreference(list []string, preferLower string) {
	sort.Slice(list, func(i, j int) bool {
		mi, mj := containsBase(list[i], preferLower), containsBase(list[j], preferLower)
		if mi != mj {
			return mi
		}
		return strings.ToLower(list[i]) < strings.ToLower(list[j])
	})
}

func containsBase(path, preferLower string) bool {
	return strings.Contains(strings.ToLower(filepath.Base(path)), preferLower)
}

// ISOPathsFromDolphinIni reads Dolphin's own game-list directories from its
// config (Dolphin.ini [General] ISOPath0..N).
func isoPathsFromDolphinIni(iniPath string) []string {
	f, err := os.Open(iniPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []string
	inGeneral := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 256*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			inGeneral = strings.EqualFold(line, "[general]")
			continue
		}
		if !inGeneral {
			continue
		}
		if strings.HasPrefix(strings.ToLower(line), "isopaths = ") {
			// "ISOPaths = 3" is only the count; the entries follow as ISOPath0..N
			continue
		}
		lower := strings.ToLower(line)
		if strings.HasPrefix(lower, "isopath") {
			if _, value, ok := strings.Cut(line, "="); ok {
				value = strings.TrimSpace(value)
				if value != "" {
					out = append(out, value)
				}
			}
		}
	}
	return out
}

// scanDiscs walks `root` (bounded to 4 directory levels) and collects files
// that look like a Brawl base disc, identifying ISOs by their header game
// code. Returns the number of disc candidates found.
func scanDiscs(root string, res *DetectionResult, how string) int {
	before := len(res.Discs)
	scanDiscsAt(root, res, how, 4)
	return len(res.Discs) - before
}

func scanDiscsAt(dir string, res *DetectionResult, how string, depth int) {
	if depth < 0 {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		if entry.IsDir() {
			scanDiscsAt(path, res, how, depth-1)
			continue
		}
		lower := strings.ToLower(entry.Name())
		var kind string
		switch {
		case strings.HasSuffix(lower, ".iso"):
			kind = "iso"
		case strings.HasSuffix(lower, ".rvz"):
			kind = "rvz"
		case strings.HasSuffix(lower, ".wbfs"):
			kind = "wbfs"
		default:
			continue
		}
		info, err := entry.Info()
		if err != nil || info.Size() < 512<<10 { // real discs are gigabytes
			continue
		}
		if id := brawlDiscID(path, kind); id != "" {
			res.Discs = append(res.Discs, DiscCandidate{
				Path: path, ID: id, Size: info.Size(), How: how,
			})
		}
	}
}

// touchDir opens and closes a directory so idle systemd automount units
// trigger their mount.
func touchDir(path string) {
	f, err := os.Open(path)
	if err == nil {
		f.Close()
	}
}

// brawlDiscID identifies a Wii disc image: plain ISOs carry the game code at
// offset 0, RVZ/WBFS files are only matched by filename.
func brawlDiscID(path, ext string) string {
	if ext == "iso" {
		f, err := os.Open(path)
		if err != nil {
			return ""
		}
		defer f.Close()
		head := make([]byte, 8)
		if _, err := f.Read(head); err != nil {
			return ""
		}
		code := strings.ToUpper(string(head[:4]))
		if brawlBaseDiscIDs[code] {
			return code + "01"
		}
		return ""
	}
	// RVZ / WBFS: header magic is container-specific; fall back to names.
	base := strings.ToLower(filepath.Base(path))
	if strings.Contains(base, "brawl") || strings.Contains(base, "rsbe") ||
		strings.Contains(base, "rsbp") {
		return "filename"
	}
	return ""
}

func dedupeDiscs(in []DiscCandidate) []DiscCandidate {
	seen := map[string]bool{}
	out := make([]DiscCandidate, 0, len(in))
	for _, d := range in {
		if !seen[d.Path] {
			seen[d.Path] = true
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out
}

func firstExisting(paths ...string) string {
	for _, p := range paths {
		if info, err := os.Stat(p); err == nil && (info.Mode().IsRegular() || info.IsDir()) {
			return p
		}
	}
	return ""
}

func readDirNames(dir string, limit int) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []string{}
	for _, e := range entries {
		if len(out) >= limit {
			break
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	return out
}

// workingDir is this binary's directory (portable installs live next to it).
func workingDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Dir(exe)
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}
