package app

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/lookup"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func runGalleryArtistProfile(args []string, stdout, stderr io.Writer, deps galleryCLIDeps) int {
	fsFlags := newFlagSet("gallery artist-profile", stderr)
	var dataDir, dbPath, artistID, bio, heroFile, coverDir, mbid, cacheDir string
	var studioTotal int
	var clearStudioTotal, syncDiscog, offline, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path")
	fsFlags.StringVar(&artistID, "artist", "", "target artist ID")
	fsFlags.IntVar(&studioTotal, "studio-total", -1, "manual studio album total override (sets studio_total_source=manual)")
	fsFlags.BoolVar(&clearStudioTotal, "clear-studio-total", false, "clear studio_total_override and studio_total_source")
	fsFlags.StringVar(&bio, "bio", "", "short artist biography text")
	fsFlags.StringVar(&heroFile, "hero-file", "", "artist hero image file inside --cover-dir")
	fsFlags.StringVar(&coverDir, "cover-dir", "", "cover cache directory containing --hero-file")
	fsFlags.StringVar(&mbid, "mbid", "", "optional MusicBrainz artist MBID")
	fsFlags.BoolVar(&syncDiscog, "sync-discography", false, "sync studio discography cache from MusicBrainz (B4)")
	fsFlags.StringVar(&cacheDir, "cache-dir", "", "optional B4 lookup cache directory override")
	fsFlags.BoolVar(&offline, "offline", false, "read cache only; fail closed on cache miss")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib gallery artist-profile [--data-dir <dir>] [--db <db>] --artist <id> [--studio-total <n>|--clear-studio-total] [--bio <text>] [--hero-file <path> --cover-dir <dir>] [--mbid <artist-mbid>] [--sync-discography] [--cache-dir <dir>] [--offline] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	setFlags := make(map[string]bool)
	fsFlags.Visit(func(f *flag.Flag) {
		setFlags[f.Name] = true
	})

	resolvedDB, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	resolvedCacheDir, err := resolveLookupCacheDir(cacheDir, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	cacheDir = resolvedCacheDir
	artistID = strings.TrimSpace(artistID)
	mbid = strings.TrimSpace(mbid)
	heroFile = strings.TrimSpace(heroFile)

	if dbPath == "" || artistID == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --artist are required", usage, ExitUsage)
	}
	if setFlags["studio-total"] && clearStudioTotal {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--studio-total and --clear-studio-total are mutually exclusive", usage, ExitUsage)
	}
	if setFlags["studio-total"] && studioTotal < 0 {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--studio-total must be >= 0", usage, ExitUsage)
	}

	var heroRelPOSIX string
	if setFlags["hero-file"] {
		resolvedCover, _, _, _, cerr := resolveCoverDir(coverDir, dataDir)
		if cerr != nil {
			return writeCLIError(stderr, asJSON, "INVALID_INPUT", cerr.Error(), usage, ExitUsage)
		}
		if resolvedCover == "" {
			return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--cover-dir (or --data-dir) is required with --hero-file", usage, ExitUsage)
		}
		_, rel, rerr := resolveCoverRegisterPath(resolvedCover, heroFile)
		if rerr != nil {
			code := "FORBIDDEN"
			if errors.Is(rerr, core.ErrNotFound) {
				code = "NOT_FOUND"
			} else if errors.Is(rerr, core.ErrInvalidInput) {
				code = "INVALID_INPUT"
			}
			return writeCLIError(stderr, asJSON, code, rerr.Error(), "确保头图文件位于 --cover-dir 目录内且不含符号链接逃逸", ExitValidation)
		}
		heroRelPOSIX = rel
	}

	hasManualEdit := setFlags["studio-total"] || clearStudioTotal || setFlags["bio"] || setFlags["hero-file"] || setFlags["mbid"]
	isWrite := hasManualEdit || syncDiscog

	ctx := context.Background()
	var db *sql.DB
	if isWrite {
		db, err = storage.OpenGalleryWriter(ctx, dbPath)
	} else {
		db, err = storage.OpenQueryOnly(ctx, dbPath)
	}
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	ledger := NewLedgerService(db)
	if _, err := ledger.GetArtist(ctx, artistID); err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	gStore := storage.NewGalleryStore(db)
	if deps.now != nil {
		gStore.SetClock(deps.now)
	}

	if hasManualEdit {
		patch := storage.GalleryArtistProfileManualPatch{
			ArtistID:         artistID,
			ClearStudioTotal: clearStudioTotal,
		}
		if setFlags["studio-total"] {
			v := studioTotal
			patch.StudioTotalOverride = &v
		}
		if setFlags["bio"] {
			v := bio
			patch.BioShort = &v
		}
		if setFlags["hero-file"] {
			v := heroRelPOSIX
			patch.HeroImageRelPath = &v
		}
		if setFlags["mbid"] {
			v := mbid
			patch.MusicBrainzArtistID = &v
		}
		if _, err := gStore.UpsertArtistManualProfile(ctx, patch); err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
		if setFlags["bio"] {
			if _, err := gStore.RebuildSearchIndex(ctx); err != nil {
				return mapLedgerError(stderr, asJSON, err)
			}
		}
	}

	var syncRes *ArtistDiscographySyncResult
	if syncDiscog {
		mbClient, cerr := lookup.NewMusicBrainzClient(lookup.Options{
			BaseURL:     deps.mbBaseURL,
			CacheDir:    cacheDir,
			HTTPClient:  deps.httpClient,
			MinInterval: deps.minInterval,
			RetryBase:   deps.retryBase,
			Offline:     offline,
			Now:         deps.now,
		})
		if cerr != nil {
			return writeCLIError(stderr, asJSON, "LOOKUP_INIT_FAILED", cerr.Error(), "", ExitValidation)
		}
		sr, serr := SyncArtistStudioDiscography(ctx, ledger, gStore, gStore, mbClient, ArtistDiscographySyncOptions{
			ArtistID:       artistID,
			HintArtistMBID: mbid,
			Force:          true,
			Now:            deps.now,
		})
		if serr != nil {
			code := "LOOKUP_FAILED"
			if errors.Is(serr, lookup.ErrOfflineOrUnavailable) {
				code = "LOOKUP_OFFLINE"
			}
			return writeCLIError(stderr, asJSON, code, serr.Error(), "检查网络或缓存后重试；--offline 仅使用未过期本地缓存", ExitRuntime)
		}
		syncRes = &sr
	}

	gallerySvc := NewGalleryServiceWithWriter(db, nil, ledger, NewAssetService(db))
	if deps.now != nil {
		gallerySvc.SetClock(deps.now)
	}
	artistDTO, err := gallerySvc.GetPopArtist(ctx, artistID)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	prof, err := gStore.GetArtistProfile(ctx, artistID)
	if errors.Is(err, core.ErrNotFound) {
		prof = storage.GalleryArtistProfileRow{ArtistID: artistID}
	} else if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	if asJSON {
		out := map[string]any{
			"artist":  artistDTO,
			"profile": prof,
		}
		if syncRes != nil {
			out["discography_sync"] = syncRes
		}
		_ = writeJSON(stdout, out)
		return ExitOK
	}

	fmt.Fprintf(stdout, "艺人档案: %s（id=%s）\n", preferredNameOrCanonical(artistDTO.DisplayName, artistDTO.CanonicalName), artistID)
	if prof.StudioTotalOverride != nil {
		src := prof.StudioTotalSource
		if src == "" {
			src = "legacy/manual"
		}
		fmt.Fprintf(stdout, "  studio_total_override: %d（source=%s）\n", *prof.StudioTotalOverride, src)
	} else {
		fmt.Fprintf(stdout, "  studio_total_override: 未设定\n")
	}
	fmt.Fprintf(stdout, "  badges: studio=%d/%d complete=%v\n", artistDTO.Badges.StudioOwned, artistDTO.Badges.StudioTotal, artistDTO.Badges.StudioComplete)
	if prof.MusicBrainzArtistID != "" {
		fmt.Fprintf(stdout, "  musicbrainz_artist_id: %s\n", prof.MusicBrainzArtistID)
	}
	if syncRes != nil {
		fmt.Fprintf(stdout, "  全集同步: albums=%d updated_override=%v skipped=%s from_cache=%v\n",
			syncRes.AlbumCount, syncRes.UpdatedOverride, syncRes.SkippedReason, syncRes.FromCache)
	}
	fmt.Fprintf(stdout, "  missing_studio_albums: %d\n", len(artistDTO.MissingStudioAlbums))
	return ExitOK
}

func preferredNameOrCanonical(display, canonical string) string {
	if strings.TrimSpace(display) != "" {
		return display
	}
	return canonical
}
