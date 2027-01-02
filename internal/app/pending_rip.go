package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/asset"
	"github.com/Miro-san/musiclib/internal/branches/tidy"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

// PendingRipItem describes an active physical collection item that has not yet
// been linked to any playable primary digital file set.
type PendingRipItem struct {
	ItemID             string                   `json:"item_id"`
	ReleaseID          string                   `json:"release_id"`
	ArtistDisplay      string                   `json:"artist_display"`
	Title              string                   `json:"title"`
	ReleaseYear        *int                     `json:"release_year"`
	Label              string                   `json:"label"`
	Format             string                   `json:"format"`
	Barcode            string                   `json:"barcode"`
	CatalogNumber      string                   `json:"catalog_number"`
	ShelfLocation      string                   `json:"shelf_location"`
	DigitizationStatus asset.DigitizationStatus `json:"digitization_status"`
	CreatedAt          string                   `json:"created_at"`
	AttachCommand      string                   `json:"attach_command"`
}

// PendingRipResponse is the JSON output envelope for `musiclib collection pending-rip --json`.
type PendingRipResponse struct {
	Items []PendingRipItem `json:"items"`
	Total int              `json:"total"`
}

type pendingRipCandidate struct {
	item        PendingRipItem
	artistNames []string
}

func openExistingReadOnlyLedgerDB(ctx context.Context, dbPath string) (*sql.DB, error) {
	p := strings.TrimSpace(dbPath)
	if p == "" {
		return nil, fmt.Errorf("%w: --db is required", core.ErrInvalidInput)
	}
	info, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("database %q does not exist; run `musiclib init --db %s` first", p, p)
		}
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: --db %q is a directory", core.ErrInvalidInput, p)
	}
	return storage.OpenQueryOnly(ctx, p)
}

func normalizePendingRipText(s string) string {
	return strings.ToLower(strings.TrimSpace(localfs.NormalizeNFC(s)))
}

func pendingRipMatchKey(artist, title string) string {
	return normalizePendingRipText(artist) + "\x00" + normalizePendingRipText(title)
}

func loadPendingRipItems(ctx context.Context, ledger *LedgerService, assets *AssetService, query string) ([]pendingRipCandidate, error) {
	batch, err := ledger.LoadActiveCollectionBatch(ctx)
	if err != nil {
		return nil, err
	}
	physical := make([]core.CollectionItem, 0, len(batch.Items))
	for _, it := range batch.Items {
		if it.Status == core.ItemActive && it.Kind == core.KindPhysical {
			physical = append(physical, it)
		}
	}
	if len(physical) == 0 {
		return []pendingRipCandidate{}, nil
	}

	statusByID := make(map[string]asset.ItemAssetStatus, len(physical))
	if assets != nil {
		statuses, _, serr := assets.ComputeListStatusesFromBatch(ctx, physical, batch.Releases)
		if serr != nil {
			return nil, serr
		}
		for _, st := range statuses {
			statusByID[st.ItemID] = st
		}
	}

	normQuery := normalizePendingRipText(query)
	candidates := make([]pendingRipCandidate, 0, len(physical))
	for _, it := range physical {
		st := statusByID[it.ID]
		if st.Playable {
			continue
		}
		rel := batch.Releases[it.ReleaseID]
		artistDisplay := releaseArtistDisplayFromMap(rel.Artists, batch.Artists)

		nameSet := make(map[string]bool)
		var artistNames []string
		addArtistName := func(raw string) {
			t := strings.TrimSpace(raw)
			if t == "" {
				return
			}
			k := normalizePendingRipText(t)
			if k == "" || nameSet[k] {
				return
			}
			nameSet[k] = true
			artistNames = append(artistNames, t)
		}
		addArtistName(artistDisplay)
		for _, ra := range rel.Artists {
			addArtistName(ra.CreditedName)
			if a, ok := batch.Artists[ra.ArtistID]; ok {
				addArtistName(a.CanonicalName)
				addArtistName(a.DisplayName)
			}
		}

		digStatus := st.DigitizationStatus
		if digStatus == "" {
			digStatus = asset.DigitizationNotRecorded
		}
		item := PendingRipItem{
			ItemID:             it.ID,
			ReleaseID:          it.ReleaseID,
			ArtistDisplay:      artistDisplay,
			Title:              rel.Title,
			ReleaseYear:        rel.ReleaseYear,
			Label:              rel.Label,
			Format:             rel.Format,
			Barcode:            rel.Barcode,
			CatalogNumber:      rel.CatalogNumber,
			ShelfLocation:      it.ShelfLocation,
			DigitizationStatus: digStatus,
			CreatedAt:          it.CreatedAt,
			AttachCommand:      fmt.Sprintf("musiclib tidy plan --dir <XLD输出目录> --attach-item %s --out <plan.json>", it.ID),
		}

		if normQuery != "" && !matchesPendingRipQuery(item, artistNames, normQuery) {
			continue
		}
		candidates = append(candidates, pendingRipCandidate{
			item:        item,
			artistNames: artistNames,
		})
	}

	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i].item, candidates[j].item
		if a.CreatedAt != b.CreatedAt {
			return a.CreatedAt < b.CreatedAt
		}
		at, bt := normalizePendingRipText(a.Title), normalizePendingRipText(b.Title)
		if at != bt {
			return at < bt
		}
		if a.Title != b.Title {
			return a.Title < b.Title
		}
		return a.ItemID < b.ItemID
	})
	return candidates, nil
}

func matchesPendingRipQuery(item PendingRipItem, artistNames []string, normQuery string) bool {
	fields := []string{
		item.Title,
		item.ArtistDisplay,
		item.Label,
		item.CatalogNumber,
		item.Barcode,
		item.ShelfLocation,
		item.ItemID,
		item.Format,
	}
	for _, f := range fields {
		if f != "" && strings.Contains(normalizePendingRipText(f), normQuery) {
			return true
		}
	}
	for _, name := range artistNames {
		if strings.Contains(normalizePendingRipText(name), normQuery) {
			return true
		}
	}
	return false
}

func formatPendingRipMeta(it PendingRipItem) string {
	var parts []string
	if it.ReleaseYear != nil {
		parts = append(parts, strconv.Itoa(*it.ReleaseYear))
	}
	labelCat := strings.TrimSpace(strings.Join(nonEmptyStrings(it.Label, it.CatalogNumber), " "))
	if labelCat != "" {
		parts = append(parts, labelCat)
	}
	if strings.TrimSpace(it.Barcode) != "" {
		parts = append(parts, strings.TrimSpace(it.Barcode))
	}
	return strings.Join(parts, " / ")
}

func nonEmptyStrings(vals ...string) []string {
	var out []string
	for _, v := range vals {
		if t := strings.TrimSpace(v); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// attachPendingRipHints performs a strictly read-only lookup of unripped
// physical collection items and attaches 1..3 matching hints per candidate album
// in plan. It never mutates plan.Status, CollectionIntent, or RequestHash, and
// silently returns when the database does not exist or cannot be opened.
func attachPendingRipHints(ctx context.Context, dbPath string, plan *tidy.TidyPlan) {
	if plan == nil || len(plan.Albums) == 0 {
		return
	}
	if plan.CollectionIntent.Claim || strings.TrimSpace(plan.CollectionIntent.AttachItemID) != "" {
		return
	}
	p := strings.TrimSpace(dbPath)
	if p == "" {
		return
	}
	info, err := os.Stat(p)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	db, err := storage.OpenQueryOnly(ctx, p)
	if err != nil {
		return
	}
	defer db.Close()

	candidates, err := loadPendingRipItems(ctx, NewLedgerService(db), NewAssetService(db), "")
	if err != nil || len(candidates) == 0 {
		return
	}

	byKey := make(map[string][]PendingRipItem, len(candidates))
	seenInBucket := make(map[string]map[string]bool, len(candidates))
	for _, c := range candidates {
		titleNorm := normalizePendingRipText(c.item.Title)
		if titleNorm == "" {
			continue
		}
		for _, artist := range c.artistNames {
			artistNorm := normalizePendingRipText(artist)
			if artistNorm == "" {
				continue
			}
			key := artistNorm + "\x00" + titleNorm
			if seenInBucket[key] == nil {
				seenInBucket[key] = make(map[string]bool)
			}
			if seenInBucket[key][c.item.ItemID] {
				continue
			}
			seenInBucket[key][c.item.ItemID] = true
			byKey[key] = append(byKey[key], c.item)
		}
	}

	for i := range plan.Albums {
		ap := &plan.Albums[i]
		if ap.Status == tidy.AlbumStatusAlreadyProcessed {
			continue
		}
		if strings.TrimSpace(ap.AlbumArtist) == "" || strings.TrimSpace(ap.AlbumTitle) == "" {
			continue
		}
		var matches []PendingRipItem
		seen := make(map[string]bool)
		collect := func(artist, title string) {
			if strings.TrimSpace(artist) == "" || strings.TrimSpace(title) == "" {
				return
			}
			key := pendingRipMatchKey(artist, title)
			for _, m := range byKey[key] {
				if seen[m.ItemID] {
					continue
				}
				seen[m.ItemID] = true
				matches = append(matches, m)
			}
		}
		collect(ap.AlbumArtist, ap.AlbumTitle)
		if ap.RawAlbumTitle != "" && ap.RawAlbumTitle != ap.AlbumTitle {
			collect(ap.AlbumArtist, ap.RawAlbumTitle)
		}
		if len(matches) >= 1 && len(matches) <= 3 {
			hints := make([]tidy.PendingRipHint, 0, len(matches))
			for _, m := range matches {
				hints = append(hints, tidy.PendingRipHint{
					ItemID:        m.ItemID,
					ReleaseID:     m.ReleaseID,
					ArtistDisplay: m.ArtistDisplay,
					Title:         m.Title,
					Format:        m.Format,
				})
			}
			ap.PendingRipHints = hints
		}
	}
}
