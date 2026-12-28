package app

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/hygiene"
)

// Tidy job state machine values (FILE-STANDARD.md §7 / v4 §3.6).
const (
	TidyStatePlanned          = "PLANNED"
	TidyStateStaging          = "STAGING"
	TidyStateVerified         = "VERIFIED"
	TidyStateFileCommitting   = "FILE_COMMITTING"
	TidyStateFileCommitted    = "FILE_COMMITTED"
	TidyStateLedgerCommitting = "LEDGER_COMMITTING"
	TidyStateCompleted        = "COMPLETED"
	TidyStateFailed           = "FAILED"
	TidyStateAborted          = "ABORTED"
)

// Claim status values recorded in tidy-manifest.json.
const (
	ClaimCollectedDigital = "collected_digital"
	ClaimRipOf            = "rip_of"
	ClaimPending          = "pending"
)

// TidyManifestSchema identifies the persisted album manifest schema.
const TidyManifestSchema = "tidy-manifest/v1"

// ProcessedSchema identifies the processed-albums registry schema.
const ProcessedSchema = "processed-albums/v1"

// TidyWALEvent is one line in the append-only two-phase tidy-audit.jsonl WAL.
// Every step writes phase="intent" (fsync) before acting and phase="done" or
// phase="failed" (fsync) afterwards.
type TidyWALEvent struct {
	At             string              `json:"at"`
	JobID          string              `json:"job_id"`
	RequestHash    string              `json:"request_hash"`
	AlbumIdx       int                 `json:"album_idx"`
	Step           string              `json:"step"`
	Phase          string              `json:"phase"` // intent | done | failed
	State          string              `json:"state,omitempty"`
	IdempotencyKey string              `json:"idempotency_key,omitempty"`
	SourceRef      *hygiene.LogicalRef `json:"source_ref,omitempty"`
	DestRef        *hygiene.LogicalRef `json:"dest_ref,omitempty"`
	Detail         string              `json:"detail,omitempty"`
	Error          string              `json:"error,omitempty"`
}

// TidyManifestFile records one verified output file inside the album folder.
type TidyManifestFile struct {
	Kind    string             `json:"kind"` // audio | lrc | cover | booklet
	Ref     hygiene.LogicalRef `json:"ref"`
	Size    int64              `json:"size_bytes"`
	SHA256  string             `json:"sha256"`
	PCM     string             `json:"pcm_sha256,omitempty"`
	FLACMD5 string             `json:"stream_info_md5,omitempty"`
}

// TidyCleanedTag records one deterministic Tier-2 junk tag removed from a
// staged copy (H-011) so every deletion is fully auditable.
type TidyCleanedTag struct {
	File          string `json:"file"`
	Key           string `json:"key"`
	Category      string `json:"category"`
	OriginalValue string `json:"original_value"`
}

// TidyManifest is written into the staged album directory before atomic publish
// so crash recovery in FILE_COMMITTING can verify exact job ownership.
type TidyManifest struct {
	SchemaVersion    string             `json:"schema_version"`
	JobID            string             `json:"job_id"`
	RequestHash      string             `json:"request_hash"`
	ConfigHash       string             `json:"config_hash"`
	ToolVersions     map[string]string  `json:"tool_versions"`
	SourceRef        hygiene.LogicalRef `json:"source_ref"`
	DestRef          hygiene.LogicalRef `json:"dest_ref"`
	AlbumFingerprint string             `json:"album_fingerprint"`
	ClaimStatus      string             `json:"claim_status"` // collected_digital | rip_of | pending
	RipOfItemID      string             `json:"rip_of,omitempty"`
	YearUnknown      bool               `json:"year_unknown,omitempty"`
	ApprovedWarnings []string           `json:"approved_warnings,omitempty"`
	DroppedCovers    []string           `json:"dropped_covers,omitempty"`
	CleanedTags      []TidyCleanedTag   `json:"cleaned_tags,omitempty"`
	ConfirmApple     bool               `json:"confirm_apple,omitempty"`
	StripPrivacy     bool               `json:"strip_privacy,omitempty"`
	Provider         string             `json:"provider,omitempty"`
	AppleEvidence    string             `json:"apple_evidence,omitempty"`
	ArtistName       string             `json:"artist_name"`
	AlbumTitle       string             `json:"album_title"`
	Year             int                `json:"year,omitempty"`
	Files            []TidyManifestFile `json:"files"`
	CreatedAt        string             `json:"created_at"`
}

// TidyJobPlan is the persisted immutable plan snapshot used by --confirm-hash
// and crash recovery across restarts.
type TidyJobPlan struct {
	SchemaVersion string            `json:"schema_version"`
	JobID         string            `json:"job_id"`
	RequestHash   string            `json:"request_hash"`
	ConfigHash    string            `json:"config_hash"`
	ToolVersions  map[string]string `json:"tool_versions"`
	CreatedAt     string            `json:"created_at"`
	Albums        []TidyAlbumPlan   `json:"albums"`
}

// TidyAlbumPlan describes the exact approved actions for one album.
type TidyAlbumPlan struct {
	Index            int                `json:"index"`
	SourceDir        string             `json:"source_dir"`
	SourceRef        hygiene.LogicalRef `json:"source_ref"`
	DestDirRel       string             `json:"dest_dir_rel"`
	DestRef          hygiene.LogicalRef `json:"dest_ref"`
	AlbumFingerprint string             `json:"album_fingerprint"`
	ArtistName       string             `json:"artist_name"`
	AlbumTitle       string             `json:"album_title"`
	Year             string             `json:"year,omitempty"`
	YearUnknown      bool               `json:"year_unknown,omitempty"`
	Compilation      bool               `json:"compilation,omitempty"`
	ClaimStatus      string             `json:"claim_status"`
	RipOfItemID      string             `json:"rip_of,omitempty"`
	ConfirmApple     bool               `json:"confirm_apple,omitempty"`
	StripPrivacy     bool               `json:"strip_privacy,omitempty"`
	Provider         string             `json:"provider,omitempty"`
	AppleEvidence    string             `json:"apple_evidence,omitempty"`
	ApprovedWarnings []string           `json:"approved_warnings,omitempty"`
	TrackCount       int                `json:"track_count"`
	FileHashes       map[string]string  `json:"file_hashes"` // source filename -> sha256
}

// ProcessedRecord records one COMPLETED album fingerprint so future tidy runs
// automatically skip unchanged folders without modifying source files (K9).
type ProcessedRecord struct {
	AlbumFingerprint string             `json:"album_fingerprint"`
	SourceRef        hygiene.LogicalRef `json:"source_ref"`
	DestRef          hygiene.LogicalRef `json:"dest_ref"`
	JobID            string             `json:"job_id"`
	ClaimStatus      string             `json:"claim_status"`
	CompletedAt      string             `json:"completed_at"`
}

type processedRegistry struct {
	SchemaVersion string                     `json:"schema_version"`
	ByFingerprint map[string]ProcessedRecord `json:"by_fingerprint"`
}

// ComputeTidyRequestHash binds config_hash, tool_versions, source fingerprints,
// target paths, decisions and approved warnings into one deterministic SHA-256.
func ComputeTidyRequestHash(plan TidyJobPlan) string {
	clone := plan
	clone.RequestHash = ""
	clone.JobID = ""
	clone.CreatedAt = ""
	// Sort tool version keys deterministically (encoding/json sorts map keys).
	b, _ := json.Marshal(clone)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func appendWALEvent(walPath string, ev TidyWALEvent) error {
	if ev.At == "" {
		ev.At = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if err := os.MkdirAll(filepath.Dir(walPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(walPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	b, err := json.Marshal(ev)
	if err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// loadWALAlbumStates replays tidy-audit.jsonl to recover each album's latest state.
func loadWALAlbumStates(walPath string) (map[int]string, error) {
	states := map[int]string{}
	f, err := os.Open(walPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return states, nil
		}
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev TidyWALEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue // ignore truncated trailing line from mid-write crash
		}
		if ev.State != "" {
			states[ev.AlbumIdx] = ev.State
		}
	}
	return states, sc.Err()
}

func loadProcessedRegistry(regPath string) (processedRegistry, error) {
	reg := processedRegistry{SchemaVersion: ProcessedSchema, ByFingerprint: map[string]ProcessedRecord{}}
	b, err := os.ReadFile(regPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return reg, nil
		}
		return reg, err
	}
	if err := json.Unmarshal(b, &reg); err != nil {
		return processedRegistry{SchemaVersion: ProcessedSchema, ByFingerprint: map[string]ProcessedRecord{}}, err
	}
	if reg.ByFingerprint == nil {
		reg.ByFingerprint = map[string]ProcessedRecord{}
	}
	reg.SchemaVersion = ProcessedSchema
	return reg, nil
}

func saveProcessedRegistry(regPath string, reg processedRegistry) error {
	if err := os.MkdirAll(filepath.Dir(regPath), 0o700); err != nil {
		return err
	}
	reg.SchemaVersion = ProcessedSchema
	b, err := json.MarshalIndent(reg, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomicReplace(regPath, append(b, '\n'))
}

func writeFileAtomicReplace(target string, data []byte) error {
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".musiclib-*.tmp")
	if err != nil {
		return err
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
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func tidyIdemKey(requestHash string, albumIdx int, step string) string {
	return fmt.Sprintf("tidy:%s:%d:%s", requestHash, albumIdx, step)
}

func sortedMapKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
