package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/intake"
)

const (
	// EnvIntakeQueueURL configures the EdgeOne CrateScout cloud intake queue base URL.
	EnvIntakeQueueURL = "MUSICLIB_INTAKE_QUEUE_URL"
	// EnvIntakeQueueToken configures the shared X-Scout-Token for the cloud intake queue.
	EnvIntakeQueueToken = "MUSICLIB_INTAKE_QUEUE_TOKEN"
)

// IntakeQueueConfig holds resolved cloud intake queue credentials.
type IntakeQueueConfig struct {
	URL   string
	Token string
}

func (c IntakeQueueConfig) Configured() bool {
	return strings.TrimSpace(c.URL) != "" && strings.TrimSpace(c.Token) != ""
}

// resolveIntakeQueueConfig resolves explicit flags over environment variables.
func resolveIntakeQueueConfig(flagURL, flagToken string) IntakeQueueConfig {
	u := strings.TrimSpace(flagURL)
	if u == "" {
		u = strings.TrimSpace(getenvDataDir(EnvIntakeQueueURL))
	}
	tok := strings.TrimSpace(flagToken)
	if tok == "" {
		tok = strings.TrimSpace(getenvDataDir(EnvIntakeQueueToken))
	}
	return IntakeQueueConfig{URL: u, Token: tok}
}

// IntakeBatchPreviewItem describes one item in a batch preview summary.
type IntakeBatchPreviewItem struct {
	Index          int                  `json:"index"`
	IdempotencyKey string               `json:"idempotency_key,omitempty"`
	Artist         string               `json:"artist,omitempty"`
	Title          string               `json:"title,omitempty"`
	Format         string               `json:"format,omitempty"`
	ReleaseYear    *int                 `json:"release_year,omitempty"`
	Label          string               `json:"label,omitempty"`
	CatalogNo      string               `json:"catalog_no,omitempty"`
	Status         string               `json:"status"` // ready | needs_decision | replayed | error
	Replayed       bool                 `json:"replayed,omitempty"`
	Preview        *IntakePreviewResult `json:"preview,omitempty"`
	Error          *CLIError            `json:"error,omitempty"`
}

// IntakeBatchPreviewResult summarizes a read-only batch preview run.
type IntakeBatchPreviewResult struct {
	Total              int                      `json:"total"`
	WillAdd            int                      `json:"will_add"`
	Ready              int                      `json:"ready"`
	Replayed           int                      `json:"replayed"`
	NeedsDecision      int                      `json:"needs_decision"`
	Blocked            int                      `json:"blocked"`
	Failed             int                      `json:"failed"`
	LinkedExistingWork int                      `json:"linked_existing_work"`
	Items              []IntakeBatchPreviewItem `json:"items"`
}

// IntakeBatchCommitItem describes one item outcome in a batch commit run.
type IntakeBatchCommitItem struct {
	Index          int                  `json:"index"`
	IdempotencyKey string               `json:"idempotency_key,omitempty"`
	Artist         string               `json:"artist,omitempty"`
	Title          string               `json:"title,omitempty"`
	Status         string               `json:"status"` // committed | replayed | blocked | error
	Result         *IntakeCommitResult  `json:"result,omitempty"`
	Preview        *IntakePreviewResult `json:"preview,omitempty"`
	Error          *CLIError            `json:"error,omitempty"`
}

// IntakeBatchCommitResult summarizes a batch commit run. AckableKeys contains
// only deduplicated idempotency_key values whose status is committed or replayed.
type IntakeBatchCommitResult struct {
	Total       int                     `json:"total"`
	Committed   int                     `json:"committed"`
	Replayed    int                     `json:"replayed"`
	Blocked     int                     `json:"blocked"`
	Failed      int                     `json:"failed"`
	AckableKeys []string                `json:"-"`
	Results     []IntakeBatchCommitItem `json:"results"`
}

// PreviewBatch evaluates a slice of IntakeItem entries strictly read-only.
func (s *IntakeService) PreviewBatch(ctx context.Context, items []intake.IntakeItem) IntakeBatchPreviewResult {
	res := IntakeBatchPreviewResult{
		Total: len(items),
		Items: make([]IntakeBatchPreviewItem, 0, len(items)),
	}
	for i, it := range items {
		res.appendPreviewEntry(ctx, s, i, it)
	}
	return res
}

func (r *IntakeBatchPreviewResult) appendPreviewEntry(ctx context.Context, s *IntakeService, idx int, it intake.IntakeItem) {
	entry := IntakeBatchPreviewItem{
		Index:          idx,
		IdempotencyKey: strings.TrimSpace(it.IdempotencyKey),
		Artist:         strings.TrimSpace(it.Artist),
		Title:          strings.TrimSpace(it.Title),
		Format:         strings.TrimSpace(it.Format),
		ReleaseYear:    it.ReleaseYear,
		Label:          strings.TrimSpace(it.Label),
		CatalogNo:      strings.TrimSpace(it.CatalogNo),
	}
	pv, err := s.Preview(ctx, it)
	if err != nil {
		_, errCode := intakeHTTPErrorStatus(err)
		entry.Status = "error"
		entry.Error = &CLIError{Code: errCode, Message: err.Error()}
		r.Failed++
		r.Items = append(r.Items, entry)
		return
	}
	cp := pv
	entry.Preview = &cp
	if entry.Artist == "" {
		entry.Artist = pv.Item.Artist
	}
	if entry.Title == "" {
		entry.Title = pv.Item.Title
	}
	if pv.Replayed {
		entry.Status = "replayed"
		entry.Replayed = true
		r.Replayed++
		r.Items = append(r.Items, entry)
		return
	}
	entry.Status = string(pv.Status)
	if pv.Status == intake.StatusNeedsDecision {
		r.NeedsDecision++
		if pv.ConflictKind == intake.ConflictExistingWorkMatch {
			r.WillAdd++
			r.LinkedExistingWork++
		} else {
			r.Blocked++
		}
	} else {
		r.Ready++
		r.WillAdd++
		if pv.ConflictKind == intake.ConflictExistingWorkMatch {
			r.LinkedExistingWork++
		}
	}
	r.Items = append(r.Items, entry)
}

// CommitBatch commits each IntakeItem idempotently and collects AckableKeys
// strictly for committed or replayed items. Blocked/error items are never acked.
func (s *IntakeService) CommitBatch(ctx context.Context, items []intake.IntakeItem) IntakeBatchCommitResult {
	res := IntakeBatchCommitResult{
		Total:       len(items),
		AckableKeys: []string{},
		Results:     make([]IntakeBatchCommitItem, 0, len(items)),
	}
	seenAck := make(map[string]struct{}, len(items))
	for i, it := range items {
		res.appendCommitEntry(ctx, s, i, it, seenAck)
	}
	return res
}

func (r *IntakeBatchCommitResult) appendCommitEntry(ctx context.Context, s *IntakeService, idx int, it intake.IntakeItem, seenAck map[string]struct{}) {
	key := strings.TrimSpace(it.IdempotencyKey)
	entry := IntakeBatchCommitItem{
		Index:          idx,
		IdempotencyKey: key,
		Artist:         strings.TrimSpace(it.Artist),
		Title:          strings.TrimSpace(it.Title),
	}
	out, err := s.Commit(ctx, it)
	if err != nil {
		var blk *IntakeBlockedError
		if errors.As(err, &blk) {
			pv := blk.Preview
			entry.Status = "blocked"
			entry.Preview = &pv
			entry.Error = &CLIError{Code: blk.Code, Message: blk.Message}
			r.Blocked++
		} else {
			_, errCode := intakeHTTPErrorStatus(err)
			entry.Status = "error"
			entry.Error = &CLIError{Code: errCode, Message: err.Error()}
			r.Failed++
		}
		r.Results = append(r.Results, entry)
		return
	}
	cp := out
	entry.Result = &cp
	if out.Replayed {
		entry.Status = "replayed"
		r.Replayed++
	} else {
		entry.Status = "committed"
		r.Committed++
	}
	if key != "" {
		if _, exists := seenAck[key]; !exists {
			seenAck[key] = struct{}{}
			r.AckableKeys = append(r.AckableKeys, key)
		}
	}
	r.Results = append(r.Results, entry)
}

func decodeRawIntakeItem(raw json.RawMessage) (intake.IntakeItem, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return intake.IntakeItem{}, fmt.Errorf("%w: empty queue item", intake.ErrInvalidIntakeInput)
	}
	var it intake.IntakeItem
	if err := json.Unmarshal(trimmed, &it); err != nil {
		return intake.IntakeItem{}, fmt.Errorf("%w: decode queue item: %v", intake.ErrInvalidIntakeInput, err)
	}
	return it, nil
}

// previewPendingRawItems runs Preview over raw queue items so a single malformed
// item is reported as status="error" without aborting other items.
func previewPendingRawItems(ctx context.Context, svc *IntakeService, rawItems []json.RawMessage) IntakeBatchPreviewResult {
	res := IntakeBatchPreviewResult{
		Total: len(rawItems),
		Items: make([]IntakeBatchPreviewItem, 0, len(rawItems)),
	}
	for i, raw := range rawItems {
		it, err := decodeRawIntakeItem(raw)
		if err != nil {
			res.Failed++
			res.Items = append(res.Items, IntakeBatchPreviewItem{
				Index:  i,
				Status: "error",
				Error:  &CLIError{Code: "INVALID_INPUT", Message: err.Error()},
			})
			continue
		}
		res.appendPreviewEntry(ctx, svc, i, it)
	}
	return res
}

// commitPendingRawItems runs Commit over raw queue items so a single malformed
// item is reported as status="error" (never acked) without aborting other items.
func commitPendingRawItems(ctx context.Context, svc *IntakeService, rawItems []json.RawMessage, forceEnrich bool) IntakeBatchCommitResult {
	res := IntakeBatchCommitResult{
		Total:       len(rawItems),
		AckableKeys: []string{},
		Results:     make([]IntakeBatchCommitItem, 0, len(rawItems)),
	}
	seenAck := make(map[string]struct{}, len(rawItems))
	for i, raw := range rawItems {
		it, err := decodeRawIntakeItem(raw)
		if err != nil {
			res.Failed++
			res.Results = append(res.Results, IntakeBatchCommitItem{
				Index:  i,
				Status: "error",
				Error:  &CLIError{Code: "INVALID_INPUT", Message: err.Error()},
			})
			continue
		}
		if forceEnrich {
			it.Enrich = true
		}
		res.appendCommitEntry(ctx, svc, i, it, seenAck)
	}
	return res
}
