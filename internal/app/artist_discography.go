package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

const defaultArtistDiscographyRefreshTTL = 7 * 24 * time.Hour

// ArtistDiscographySyncOptions configures SyncArtistStudioDiscography.
type ArtistDiscographySyncOptions struct {
	ArtistID        string
	HintReleaseMBID string
	HintArtistMBID  string
	Force           bool
	RefreshTTL      time.Duration
	Now             func() time.Time
}

// ArtistDiscographySyncResult describes the outcome of attempting to discover
// and cache an artist's studio discography via B4 MusicBrainz.
type ArtistDiscographySyncResult struct {
	ArtistID        string `json:"artist_id"`
	ArtistMBID      string `json:"artist_mbid,omitempty"`
	MBIDSource      string `json:"mbid_source,omitempty"`
	AlbumCount      int    `json:"album_count"`
	UpdatedOverride bool   `json:"updated_override"`
	SkippedReason   string `json:"skipped_reason,omitempty"`
	FromCache       bool   `json:"from_cache"`
}

// SyncArtistStudioDiscography resolves an artist's MusicBrainz ID conservatively,
// fetches studio albums via the B4 MusicBrainzClient (respecting rate limit and
// 7-day file cache), and persists gallery_artist_profiles discography cache
// columns without overwriting manual overrides or writing Core external_identities.
func SyncArtistStudioDiscography(
	ctx context.Context,
	readLedger *LedgerService,
	readGallery *storage.GalleryStore,
	writeGallery *storage.GalleryStore,
	mbClient *lookup.MusicBrainzClient,
	opts ArtistDiscographySyncOptions,
) (ArtistDiscographySyncResult, error) {
	artistID := strings.TrimSpace(opts.ArtistID)
	res := ArtistDiscographySyncResult{ArtistID: artistID}
	if artistID == "" {
		return res, fmt.Errorf("%w: artist_id is required", core.ErrInvalidInput)
	}
	if mbClient == nil {
		res.SkippedReason = "client_unavailable"
		return res, nil
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	ttl := opts.RefreshTTL
	if ttl <= 0 {
		ttl = defaultArtistDiscographyRefreshTTL
	}

	art, err := readLedger.GetArtist(ctx, artistID)
	if err != nil {
		return res, err
	}
	prof, profErr := readGallery.GetArtistProfile(ctx, artistID)
	if profErr != nil && !errors.Is(profErr, core.ErrNotFound) {
		return res, profErr
	}

	if !opts.Force && strings.TrimSpace(prof.DiscographySyncedAt) != "" && strings.TrimSpace(prof.StudioDiscographyJSON) != "" {
		if syncedAt, perr := time.Parse(time.RFC3339Nano, strings.TrimSpace(prof.DiscographySyncedAt)); perr == nil {
			age := nowFn().Sub(syncedAt)
			if age >= 0 && age < ttl {
				res.ArtistMBID = strings.TrimSpace(prof.MusicBrainzArtistID)
				res.SkippedReason = "fresh_cache"
				res.FromCache = true
				return res, nil
			}
		}
	}

	aliases, _ := readGallery.ListArtistAliases(ctx, artistID)
	localNames := make([]string, 0, 2+len(aliases))
	if n := strings.TrimSpace(art.CanonicalName); n != "" {
		localNames = append(localNames, n)
	}
	if n := strings.TrimSpace(art.DisplayName); n != "" {
		localNames = append(localNames, n)
	}
	localNames = append(localNames, aliases...)

	artistMBID, mbidSource, resolveErr := resolveArtistMBID(ctx, readGallery, mbClient, artistID, prof.MusicBrainzArtistID, opts.HintArtistMBID, opts.HintReleaseMBID, localNames)
	if resolveErr != nil {
		if errors.Is(resolveErr, lookup.ErrOfflineOrUnavailable) {
			return res, resolveErr
		}
		return res, resolveErr
	}
	if artistMBID == "" {
		res.SkippedReason = "artist_mbid_not_found"
		return res, nil
	}
	res.ArtistMBID = artistMBID
	res.MBIDSource = mbidSource

	discog, err := mbClient.GetArtistStudioDiscography(ctx, artistMBID)
	if err != nil {
		return res, err
	}
	if len(discog.Evidence) > 0 {
		allFromCache := true
		for _, ev := range discog.Evidence {
			if !ev.FromCache {
				allFromCache = false
				break
			}
		}
		res.FromCache = allFromCache
	}

	normalized := gallery.NormalizeStudioDiscography(discog)
	rawJSON, err := json.Marshal(normalized)
	if err != nil {
		return res, fmt.Errorf("marshal studio discography json: %w", err)
	}
	var studioTotal *int
	if len(normalized) > 0 {
		n := len(normalized)
		studioTotal = &n
	}
	_, updatedOverride, err := writeGallery.UpsertArtistDiscographyCache(ctx, storage.GalleryArtistDiscographyPatch{
		ArtistID:              artistID,
		MusicBrainzArtistID:   artistMBID,
		StudioTotal:           studioTotal,
		StudioDiscographyJSON: string(rawJSON),
		SyncedAt:              nowFn().UTC().Format(time.RFC3339),
	})
	if err != nil {
		return res, err
	}
	res.AlbumCount = len(normalized)
	res.UpdatedOverride = updatedOverride
	return res, nil
}

func resolveArtistMBID(
	ctx context.Context,
	readGallery *storage.GalleryStore,
	mbClient *lookup.MusicBrainzClient,
	artistID, cachedMBID, hintArtistMBID, hintReleaseMBID string,
	localNames []string,
) (mbid, source string, err error) {
	if extID, eerr := readGallery.GetArtistExternalMusicBrainzID(ctx, artistID); eerr != nil {
		return "", "", eerr
	} else if extID != "" {
		return extID, "external_identity", nil
	}
	if id := strings.TrimSpace(cachedMBID); id != "" {
		return id, "profile_cache", nil
	}
	if id := strings.TrimSpace(hintArtistMBID); id != "" {
		return id, "hint", nil
	}

	if relMBID := strings.TrimSpace(hintReleaseMBID); relMBID != "" {
		graph, gerr := mbClient.GetReleaseGraph(ctx, relMBID)
		if gerr != nil {
			if errors.Is(gerr, lookup.ErrOfflineOrUnavailable) {
				return "", "", gerr
			}
		} else if resolved := gallery.SelectUniqueArtistMBIDFromReleaseCredits(localNames, graph.Artists); resolved != "" {
			return resolved, "release_graph", nil
		}
	}

	relMBIDs, lerr := readGallery.ListArtistReleaseMusicBrainzIDs(ctx, artistID)
	if lerr != nil {
		return "", "", lerr
	}
	for _, relMBID := range relMBIDs {
		if strings.EqualFold(relMBID, strings.TrimSpace(hintReleaseMBID)) {
			continue
		}
		graph, gerr := mbClient.GetReleaseGraph(ctx, relMBID)
		if gerr != nil {
			if errors.Is(gerr, lookup.ErrOfflineOrUnavailable) {
				return "", "", gerr
			}
			continue
		}
		if resolved := gallery.SelectUniqueArtistMBIDFromReleaseCredits(localNames, graph.Artists); resolved != "" {
			return resolved, "release_graph", nil
		}
		break
	}

	if len(localNames) > 0 {
		cands, _, serr := mbClient.SearchArtists(ctx, localNames[0])
		if serr != nil {
			return "", "", serr
		}
		if resolved, ok := gallery.SelectUniqueArtistMatch(localNames, cands); ok {
			return resolved, "artist_search", nil
		}
	}
	return "", "", nil
}
