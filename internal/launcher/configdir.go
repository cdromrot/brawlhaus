package launcher

import (
	"io"
	"os"
	"path/filepath"
)

// MigrateLegacyConfigDir returns the config directory under base, migrating a
// pre-rename "BrawlbackLite" folder to "Brawlhaus" on first use. If the new
// folder already exists it is used as-is; if neither exists the (not yet
// created) new path is returned. On rename/copy failure the legacy folder is
// kept in use rather than losing the user's settings.
func MigrateLegacyConfigDir(base string) string {
	newDir := filepath.Join(base, "Brawlhaus")
	oldDir := filepath.Join(base, "BrawlbackLite")
	if _, err := os.Stat(newDir); err == nil {
		return newDir
	}
	if _, err := os.Stat(oldDir); err != nil {
		return newDir
	}
	if err := os.Rename(oldDir, newDir); err == nil {
		return newDir
	}
	if err := copyTree(oldDir, newDir); err == nil {
		return newDir
	}
	return oldDir
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
		if err != nil {
			return err
		}
		if _, cerr := io.Copy(out, in); cerr != nil {
			out.Close()
			return cerr
		}
		return out.Close()
	})
}
