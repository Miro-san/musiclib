package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/branches/intake"
	"github.com/Miro-san/musiclib/internal/storage"
)

const defaultCoverCalibrateTimeout = 25 * time.Second

// CoverCalibrateOptions configures iTunes 1200x1200 cover calibration for one release.
type CoverCalibrateOptions struct {
	ReleaseID       string
	CoverDir        string
	CoverSourceHint string
	Countries       []string
	Force           bool
	DryRun          bool
	Offline         bool
	CacheDir        string
	AppleBaseURL    string
	HTTPClient      *http.Client
	CoverFetcher    *lookup.CoverFetcher
	MinInterval     time.Duration
	RetryBase       time.Duration
	Now             func() time.Time
}

// CoverCalibrateResult summarizes the outcome of CalibrateReleaseCover.
type CoverCalibrateResult struct {
	ReleaseID      string `json:"release_id"`
	Artist         string `json:"artist"`
	Title          string `json:"title"`
	Status         string `json:"status"` // calibrated | would_calibrate | skipped | not_found
	Reason         string `json:"reason"`
	DryRun         bool   `json:"dry_run,omitempty"`
	Storefront     string `json:"storefront,omitempty"`
	MatchedArtist  string `json:"matched_artist,omitempty"`
	MatchedAlbum   string `json:"matched_album,omitempty"`
	ArtworkURL     string `json:"artwork_url,omitempty"`
	OldCoverID     string `json:"old_cover_id,omitempty"`
	OldDimensions  string `json:"old_dimensions,omitempty"`
	OldDominantRGB string `json:"old_dominant_rgb,omitempty"`
	NewCoverID     string `json:"new_cover_id,omitempty"`
	NewDimensions  string `json:"new_dimensions,omitempty"`
	NewDominantRGB string `json:"new_dominant_rgb,omitempty"`
	RelPath        string `json:"rel_path,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
}

func normalizeStorefrontList(raw []string) []string {
	if len(raw) == 0 {
		return lookup.DefaultCoverStorefronts
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		for _, part := range strings.Split(s, ",") {
			ct := strings.ToLower(strings.TrimSpace(part))
			if ct == "" {
				continue
			}
			if _, dup := seen[ct]; dup {
				continue
			}
			seen[ct] = struct{}{}
			out = append(out, ct)
		}
	}
	if len(out) == 0 {
		return lookup.DefaultCoverStorefronts
	}
	return out
}

func collectReleaseArtistNames(ctx context.Context, readLedger *LedgerService, readGallery *storage.GalleryStore, releaseArtists []struct {
	ArtistID     string
	CreditedName string
}) (primary string, all []string) {
	seen := make(map[string]struct{})
	add := func(s string) {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		all = append(all, trimmed)
	}
	for _, ra := range releaseArtists {
		if primary == "" && strings.TrimSpace(ra.CreditedName) != "" {
			primary = strings.TrimSpace(ra.CreditedName)
		}
		add(ra.CreditedName)
		if ra.ArtistID == "" {
			continue
		}
		if art, err := readLedger.GetArtist(ctx, ra.ArtistID); err == nil {
			if primary == "" {
				if strings.TrimSpace(art.DisplayName) != "" {
					primary = strings.TrimSpace(art.DisplayName)
				} else if strings.TrimSpace(art.CanonicalName) != "" {
					primary = strings.TrimSpace(art.CanonicalName)
				}
			}
			add(art.DisplayName)
			add(art.CanonicalName)
		}
		if aliases, err := readGallery.ListArtistAliases(ctx, ra.ArtistID); err == nil {
			for _, al := range aliases {
				add(al)
			}
		}
	}
	return primary, all
}

// CalibrateReleaseCover checks whether a release needs cover calibration,
// searches Apple iTunes across storefronts with strict artist+title matching,
// downloads 1200x1200 artwork via CoverFetcher, recomputes dominant_rgb using
// V5.4's ExtractDominantRGB, writes atomically to CoverDir, and replaces the
// release cover row atomically (busting ID/SHA-keyed thumbnail caches).
func CalibrateReleaseCover(
	ctx context.Context,
	readLedger *LedgerService,
	readGallery *storage.GalleryStore,
	writeGallery *storage.GalleryStore,
	opts CoverCalibrateOptions,
) (CoverCalibrateResult, error) {
	releaseID := strings.TrimSpace(opts.ReleaseID)
	coverDir := strings.TrimSpace(opts.CoverDir)
	res := CoverCalibrateResult{
		ReleaseID: releaseID,
		DryRun:    opts.DryRun,
	}
	if releaseID == "" {
		return res, fmt.Errorf("cover-calibrate: release_id is required")
	}
	if !opts.DryRun && (coverDir == "" || writeGallery == nil) {
		return res, fmt.Errorf("cover-calibrate: cover_dir and writable gallery store are required")
	}

	rel, err := readLedger.GetRelease(ctx, releaseID)
	if err != nil {
		return res, err
	}
	res.Title = rel.Title

	artistPairs := make([]struct {
		ArtistID     string
		CreditedName string
	}, 0, len(rel.Artists))
	for _, ra := range rel.Artists {
		artistPairs = append(artistPairs, struct {
			ArtistID     string
			CreditedName string
		}{ArtistID: ra.ArtistID, CreditedName: ra.CreditedName})
	}
	primaryArtist, artistNames := collectReleaseArtistNames(ctx, readLedger, readGallery, artistPairs)
	res.Artist = primaryArtist

	// Inspect current primary release cover.
	var (
		hasOldCover bool
		oldCov      storage.GalleryCoverRow
		oldW, oldH  int
	)
	covers, err := readGallery.ListCoversByRelease(ctx, releaseID)
	if err != nil {
		return res, err
	}
	if len(covers) > 0 {
		hasOldCover = true
		oldCov = covers[0]
		res.OldCoverID = oldCov.ID
		res.OldDominantRGB = oldCov.DominantRGB
		if oldCov.Width != nil {
			oldW = *oldCov.Width
		}
		if oldCov.Height != nil {
			oldH = *oldCov.Height
		}
		// Decode dimensions from disk if missing in DB.
		if (oldW <= 0 || oldH <= 0) && coverDir != "" && strings.TrimSpace(oldCov.RelPath) != "" {
			if fullPath, status, _ := resolveSafeCoverPath(coverDir, oldCov.RelPath); status == 0 {
				if raw, rerr := readFileWithLimit(fullPath, maxCoverFileBytes); rerr == nil {
					if meta, merr := gallery.AnalyzeCoverImage(raw); merr == nil {
						oldW, oldH = meta.Width, meta.Height
					}
				}
			}
		}
		if oldW > 0 && oldH > 0 {
			res.OldDimensions = fmt.Sprintf("%dx%d", oldW, oldH)
		}
	}

	need, triggerReason := gallery.NeedsCoverCalibration(gallery.CoverCalibrationCheck{
		HasCover:    hasOldCover,
		CoverSource: opts.CoverSourceHint,
		Width:       oldW,
		Height:      oldH,
	})
	if !opts.Force && !need {
		res.Status = "skipped"
		res.Reason = triggerReason
		return res, nil
	}
	res.Reason = triggerReason
	if opts.Force && !need {
		res.Reason = "forced"
	}

	appleClient, err := lookup.NewAppleClient(lookup.Options{
		BaseURL:     opts.AppleBaseURL,
		CacheDir:    strings.TrimSpace(opts.CacheDir),
		HTTPClient:  opts.HTTPClient,
		MinInterval: opts.MinInterval,
		Offline:     opts.Offline,
		RetryBase:   opts.RetryBase,
		Now:         opts.Now,
	})
	if err != nil {
		return res, err
	}

	storefronts := normalizeStorefrontList(opts.Countries)
	var (
		matched    lookup.AlbumCandidate
		matchedSF  string
		foundMatch bool
	)
	for _, sf := range storefronts {
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		cands, _, serr := appleClient.SearchAlbumStorefront(ctx, rel.Title, primaryArtist, sf)
		if serr != nil {
			return res, serr
		}
		if cand, ok := gallery.SelectCalibratedCoverCandidate(artistNames, rel.Title, cands); ok {
			matched = cand
			matchedSF = sf
			foundMatch = true
			break
		}
	}
	if !foundMatch {
		res.Status = "not_found"
		res.Reason = "no_strict_itunes_match"
		return res, nil
	}

	upgradedURL, changed := intake.UpgradeITunesArtworkURL(matched.ArtworkURL)
	fetchURLs := []string{upgradedURL}
	if changed && strings.TrimSpace(matched.ArtworkURL) != "" && matched.ArtworkURL != upgradedURL {
		fetchURLs = append(fetchURLs, matched.ArtworkURL)
	}

	res.Storefront = matchedSF
	res.MatchedArtist = matched.ArtistName
	res.MatchedAlbum = matched.CollectionName
	res.ArtworkURL = fetchURLs[0]

	if opts.DryRun {
		res.Status = "would_calibrate"
		return res, nil
	}

	fetcher := opts.CoverFetcher
	if fetcher == nil {
		fetcher = lookup.NewCoverFetcher(lookup.CoverFetchOptions{
			HTTPClient: opts.HTTPClient,
			Offline:    opts.Offline,
		})
	}

	var (
		rawBytes []byte
		usedURL  string
		lastErr  error
	)
	for _, u := range fetchURLs {
		fetched, ferr := fetcher.Fetch(ctx, u)
		if ferr == nil {
			rawBytes = fetched.Data
			usedURL = u
			break
		}
		lastErr = ferr
	}
	if len(rawBytes) == 0 {
		return res, lastErr
	}
	res.ArtworkURL = usedURL

	meta, err := gallery.AnalyzeCoverImage(rawBytes)
	if err != nil {
		return res, err
	}
	res.NewDimensions = fmt.Sprintf("%dx%d", meta.Width, meta.Height)
	res.NewDominantRGB = meta.DominantRGB
	res.SHA256 = meta.SHA256

	if hasOldCover && !opts.Force && !gallery.IsCalibratedCoverQuality(meta.Width, meta.Height) {
		res.Status = "skipped"
		res.Reason = "fetched_cover_below_quality"
		return res, nil
	}
	if hasOldCover && strings.EqualFold(oldCov.SHA256, meta.SHA256) && oldCov.DominantRGB == meta.DominantRGB {
		res.Status = "skipped"
		res.Reason = "identical_cover"
		res.NewCoverID = oldCov.ID
		res.RelPath = oldCov.RelPath
		return res, nil
	}

	relPath, err := gallery.CoverCacheRelPath(meta.SHA256, meta.MimeType)
	if err != nil {
		return res, err
	}
	if _, err := writeCoverCacheAtomic(coverDir, relPath, rawBytes, meta.SHA256); err != nil {
		return res, err
	}
	w, h := meta.Width, meta.Height
	saved, err := writeGallery.ReplaceReleaseCover(ctx, storage.GalleryCoverRow{
		ReleaseID:   releaseID,
		RelPath:     relPath,
		MimeType:    meta.MimeType,
		Width:       &w,
		Height:      &h,
		DominantRGB: meta.DominantRGB,
		SHA256:      meta.SHA256,
	})
	if err != nil {
		return res, err
	}
	res.Status = "calibrated"
	res.NewCoverID = saved.ID
	res.RelPath = saved.RelPath
	return res, nil
}
