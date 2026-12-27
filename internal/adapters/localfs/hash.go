package localfs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Miro-san/musiclib/internal/core"
)

// HashFile returns the lowercase hex SHA-256 of path. It opens the file
// read-only and only reads it.
func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("localfs: open %q for hashing: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("localfs: hash %q: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// HashAlbumFiles returns SHA-256 hashes for every cover and audio track in
// cand, keyed by full path (the same keys used by archive.ProposalInput).
// Read-only.
func HashAlbumFiles(cand core.AlbumCandidate) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range cand.Covers {
		p := filepath.Join(cand.Dir, name)
		h, err := HashFile(p)
		if err != nil {
			return nil, err
		}
		out[p] = h
	}
	for _, tr := range cand.Tracks {
		h, err := HashFile(tr.Path)
		if err != nil {
			return nil, err
		}
		out[tr.Path] = h
	}
	return out, nil
}
