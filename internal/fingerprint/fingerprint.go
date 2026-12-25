// Package fingerprint computes a short, cheap, deterministic fingerprint of a
// match's game configuration that every peer can recompute locally from its
// own files. It feeds the ticket's `session_fingerprint`; the Dolphin fork
// requires peers to agree on it (NetPlayServer.cpp), so two players with
// genuinely different game assets get different fingerprints and the launch is
// refused with a clear message instead of desyncing in-game.
//
// This is an independent implementation (the upstream derivation lives in the
// unlicensed Brawlback client), so what matters is only that both peers run
// the same builder — which this package guarantees.
package fingerprint

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const chunkSize = 64 << 10 // 64 KiB
const chunks = 8

// Fingerprint hashes the match metadata (game id/revision/platform + render
// name) plus, for every configured file that exists: its basename, size, and
// `chunks` evenly spaced 64 KiB samples (head + tail included). Files that are
// configured but missing hash as that fact, so half-configured hosts do not
// accidentally match.
//
// Sampling keeps cost under ~1 MiB regardless of disc size while still
// catching the overwhelming majority of real mismatches. Treat it as a
// fast sanity gate, not a cryptographic guarantee.
func Fingerprint(game, gameID string, gameRevision, gamePlatform int, settings string, files []string) (string, error) {
	h := sha256.New()
	// v2: `settings` carries the session-relevant knobs (frame boundary,
	// input delay, rollback overrides) so peers running different timing
	// can never fingerprint as equal.
	fmt.Fprintf(h, "bbl-fp-v2\x00%s\x00%s\x00%d\x00%d\x00%s\x00", game, gameID, gameRevision, gamePlatform, settings)
	for _, path := range files {
		if path == "" {
			fmt.Fprint(h, "absent\x00")
			continue
		}
		info, err := os.Stat(path)
		switch {
		case err != nil:
			return "", fmt.Errorf("fingerprint %s: %w", filepath.Base(path), err)
		case info.IsDir():
			fmt.Fprintf(h, "path\x00%s\x00dir\x00", filepath.Base(path))
		default:
			fmt.Fprintf(h, "path\x00%s\x00size\x00%d\x00", filepath.Base(path), info.Size())
			f, err := os.Open(path)
			if err != nil {
				return "", fmt.Errorf("fingerprint %s: %w", filepath.Base(path), err)
			}
			if err := sample(f, h, info.Size()); err != nil {
				f.Close()
				return "", fmt.Errorf("fingerprint %s: %w", filepath.Base(path), err)
			}
			f.Close()
		}
		fmt.Fprint(h, "\x00")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func sample(f io.ReadSeeker, h io.Writer, size int64) error {
	if size == 0 {
		return nil
	}
	if size <= chunkSize {
		_, err := io.CopyN(h, f, size)
		return err
	}
	step := size / int64(chunks)
	for i := 0; i < chunks; i++ {
		off := int64(i) * step
		if i == chunks-1 {
			off = size - chunkSize // always include the tail
		}
		if _, err := f.Seek(off, io.SeekStart); err != nil {
			return err
		}
		if _, err := io.CopyN(h, f, chunkSize); err != nil {
			return err
		}
	}
	return nil
}
