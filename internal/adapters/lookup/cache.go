package lookup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	cacheSchemaVersion = "lookup-cache/v1"
	defaultCacheTTL    = 7 * 24 * time.Hour
)

type cacheEntry struct {
	SchemaVersion string    `json:"schema_version"`
	Provider      string    `json:"provider"`
	FetchedAt     time.Time `json:"fetched_at"`
	PayloadSHA256 string    `json:"payload_sha256"`
	RawBody       []byte    `json:"raw_body"`
}

// defaultCacheDir resolves the standalone cache directory (never inside SQLite).
func defaultCacheDir() (string, error) {
	if env := strings.TrimSpace(os.Getenv(EnvCacheDir)); env != "" {
		return env, nil
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("lookup: resolve user cache dir: %w", err)
	}
	return filepath.Join(base, "musiclib", "lookup"), nil
}

type fileCache struct {
	dir string
	ttl time.Duration
	now func() time.Time
}

func (c *fileCache) entryPath(provider, key string) string {
	sum := sha256.Sum256([]byte(provider + "\x00" + key))
	return filepath.Join(c.dir, provider, hex.EncodeToString(sum[:])+".json")
}

// get returns the cached entry only when it exists, is valid and is NOT expired.
// Expired or missing entries return (entry, false, nil) so the caller must hit
// the network (fail-closed if offline; never serving stale data).
func (c *fileCache) get(provider, key string) (cacheEntry, bool) {
	if c == nil || c.dir == "" {
		return cacheEntry{}, false
	}
	p := c.entryPath(provider, key)
	b, err := os.ReadFile(p)
	if err != nil {
		return cacheEntry{}, false
	}
	var e cacheEntry
	if err := json.Unmarshal(b, &e); err != nil || e.SchemaVersion != cacheSchemaVersion {
		return cacheEntry{}, false
	}
	ttl := c.ttl
	if ttl <= 0 {
		ttl = defaultCacheTTL
	}
	now := time.Now
	if c.now != nil {
		now = c.now
	}
	age := now().Sub(e.FetchedAt)
	sum := sha256.Sum256(e.RawBody)
	if e.Provider != provider || e.PayloadSHA256 != hex.EncodeToString(sum[:]) ||
		e.FetchedAt.IsZero() || age < 0 || age >= ttl {
		return cacheEntry{}, false
	}
	return e, true
}

func (c *fileCache) put(provider, key string, raw []byte, fetchedAt time.Time) (string, error) {
	sum := sha256.Sum256(raw)
	payloadHash := hex.EncodeToString(sum[:])
	if c == nil || c.dir == "" {
		return payloadHash, nil
	}
	target := c.entryPath(provider, key)
	subDir := filepath.Dir(target)
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		return payloadHash, fmt.Errorf("lookup: create cache dir: %w", err)
	}
	e := cacheEntry{
		SchemaVersion: cacheSchemaVersion,
		Provider:      provider,
		FetchedAt:     fetchedAt.UTC(),
		PayloadSHA256: payloadHash,
		RawBody:       raw,
	}
	data, err := json.Marshal(e)
	if err != nil {
		return payloadHash, err
	}
	tmp, err := os.CreateTemp(subDir, ".lookup-*.tmp")
	if err != nil {
		return payloadHash, err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return payloadHash, err
	}
	if err := tmp.Close(); err != nil {
		return payloadHash, err
	}
	if err := os.Rename(tmpName, target); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return payloadHash, err
		}
		return payloadHash, err
	}
	cleanup = false
	return payloadHash, nil
}
