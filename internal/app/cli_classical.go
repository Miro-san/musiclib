package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

const maxClassicalSeedFileBytes = 16 << 20 // 16 MiB

// RunClassical dispatches `musiclib classical seed ...`.
func RunClassical(args []string, stdout, stderr io.Writer) int {
	stdout, stderr = nonNil(stdout), nonNil(stderr)
	if len(args) == 0 {
		return writeCLIError(stderr, false, "USAGE_ERROR", "missing classical subcommand",
			"用法: musiclib classical seed --db <db> --file <path> [--apply] [--json]", ExitUsage)
	}
	switch args[0] {
	case "seed":
		return runClassicalSeed(args[1:], stdout, stderr)
	default:
		return writeCLIError(stderr, false, "USAGE_ERROR", fmt.Sprintf("unknown classical subcommand %q", args[0]),
			"可用子命令: seed", ExitUsage)
	}
}

type classicalSeedCounts struct {
	Create int `json:"create"`
	Update int `json:"update"`
}

type classicalSeedActionSummary struct {
	Composers       classicalSeedCounts `json:"composers"`
	Works           classicalSeedCounts `json:"works"`
	Recordings      classicalSeedCounts `json:"recordings"`
	ReleaseProfiles classicalSeedCounts `json:"release_profiles"`
	ReleaseContents classicalSeedCounts `json:"release_contents"`
}

type classicalSeedReport struct {
	Applied  bool                       `json:"applied"`
	File     string                     `json:"file"`
	Summary  classicalSeedActionSummary `json:"summary"`
	Warnings []string                   `json:"warnings"`
}

type classicalSeedPlan struct {
	ApplyInput storage.ClassicalSeedApplyInput
	Summary    classicalSeedActionSummary
	Warnings   []string
}

func runClassicalSeed(args []string, stdout, stderr io.Writer) int {
	fsFlags := newFlagSet("classical seed", stderr)
	var dataDir, dbPath, filePath string
	var applyChanges, confirmReclassify, asJSON bool
	fsFlags.StringVar(&dataDir, "data-dir", "", "standalone runtime data directory (defaults to MUSICLIB_DATA_DIR)")
	fsFlags.StringVar(&dbPath, "db", "", "ledger SQLite database path (defaults to <data-dir>/ledger.db)")
	fsFlags.StringVar(&filePath, "file", "", "path to Classical Hall seed YAML file")
	fsFlags.BoolVar(&applyChanges, "apply", false, "write changes to gallery_* tables (default is read-only dry-run)")
	fsFlags.BoolVar(&confirmReclassify, "confirm-reclassify", false, "explicitly allow reclassifying existing pop releases to classical and detaching old pop album links")
	fsFlags.BoolVar(&asJSON, "json", false, "output JSON")
	const usage = "用法: musiclib classical seed [--data-dir <dir>] [--db <db>] --file <path> [--apply] [--confirm-reclassify] [--json]"
	if isHelp, err := parseFlags(fsFlags, args); err != nil {
		if isHelp {
			return ExitOK
		}
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", err.Error(), usage, ExitUsage)
	}

	resolvedDB, _, _, err := resolveDBPath(dbPath, dataDir)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), usage, ExitUsage)
	}
	dbPath = resolvedDB
	filePath = strings.TrimSpace(filePath)
	if dbPath == "" || filePath == "" {
		return writeCLIError(stderr, asJSON, "USAGE_ERROR", "--db (or --data-dir) and --file are required", usage, ExitUsage)
	}

	data, err := readFileWithLimit(filePath, maxClassicalSeedFileBytes)
	if err != nil {
		return writeCLIError(stderr, asJSON, "READ_FAILED", err.Error(), "确认 YAML 文件存在且可读", ExitRuntime)
	}
	seed, err := gallery.ParseClassicalSeedYAML(data)
	if err != nil {
		return writeCLIError(stderr, asJSON, "INVALID_INPUT", err.Error(), "检查 seed YAML 字段与取值约束", ExitValidation)
	}

	ctx := context.Background()
	var db *sql.DB
	if applyChanges {
		db, err = storage.OpenGalleryWriter(ctx, dbPath)
	} else {
		db, err = storage.OpenQueryOnly(ctx, dbPath)
	}
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}
	defer db.Close()

	store := storage.NewGalleryStore(db)
	state, err := store.InspectClassicalSeedState(ctx)
	if err != nil {
		return mapLedgerError(stderr, asJSON, err)
	}

	plan, err := buildClassicalSeedPlan(seed, state, confirmReclassify)
	if err != nil {
		code := "VALIDATION_FAILED"
		if errors.Is(err, core.ErrNotFound) {
			code = "NOT_FOUND"
		}
		return writeCLIError(stderr, asJSON, code, err.Error(),
			"seed 仅写入 gallery_* 表，不会自动创建 Core artists / releases / collection_items", ExitValidation)
	}

	if applyChanges {
		if err := store.ApplyClassicalSeed(ctx, plan.ApplyInput); err != nil {
			return mapLedgerError(stderr, asJSON, err)
		}
	}

	report := classicalSeedReport{
		Applied:  applyChanges,
		File:     filePath,
		Summary:  plan.Summary,
		Warnings: plan.Warnings,
	}
	if asJSON {
		_ = writeJSON(stdout, report)
		return ExitOK
	}

	mode := "预演 (dry-run，未写入数据库)"
	if report.Applied {
		mode = "已写入 (apply)"
	}
	fmt.Fprintf(stdout, "古典馆种子导入 %s\n", mode)
	fmt.Fprintf(stdout, "  文件: %s\n", report.File)
	fmt.Fprintf(stdout, "  composers:        create=%d update=%d\n", report.Summary.Composers.Create, report.Summary.Composers.Update)
	fmt.Fprintf(stdout, "  works:            create=%d update=%d\n", report.Summary.Works.Create, report.Summary.Works.Update)
	fmt.Fprintf(stdout, "  recordings:       create=%d update=%d\n", report.Summary.Recordings.Create, report.Summary.Recordings.Update)
	fmt.Fprintf(stdout, "  release_profiles: create=%d update=%d\n", report.Summary.ReleaseProfiles.Create, report.Summary.ReleaseProfiles.Update)
	fmt.Fprintf(stdout, "  release_contents: create=%d update=%d\n", report.Summary.ReleaseContents.Create, report.Summary.ReleaseContents.Update)
	if len(plan.ApplyInput.ReclassifyReleaseIDs) > 0 {
		fmt.Fprintf(stdout, "  reclassified:     %d（已确认从 pop 迁入 classical 并解绑旧流行 album 链）\n", len(plan.ApplyInput.ReclassifyReleaseIDs))
	}
	for _, warn := range report.Warnings {
		fmt.Fprintf(stdout, "  warning: %s\n", warn)
	}
	return ExitOK
}

func buildClassicalSeedPlan(seed gallery.ClassicalSeedFile, state storage.ClassicalSeedState, confirmReclassify bool) (classicalSeedPlan, error) {
	missingArtists := make(map[string]bool)
	missingReleases := make(map[string]bool)
	checkArtist := func(id string) {
		if id != "" && !state.CoreArtists[id] {
			missingArtists[id] = true
		}
	}
	checkRelease := func(id string) {
		if id != "" && !state.CoreReleases[id] {
			missingReleases[id] = true
		}
	}

	for _, c := range seed.Composers {
		checkArtist(c.ArtistID)
	}
	for _, w := range seed.Works {
		checkArtist(w.ComposerArtistID)
	}
	for _, r := range seed.Recordings {
		for _, p := range r.Performers {
			if p.ArtistID != nil {
				checkArtist(*p.ArtistID)
			}
		}
	}
	for _, rp := range seed.ReleaseProfiles {
		checkRelease(rp.ReleaseID)
	}
	for _, rc := range seed.ReleaseContents {
		checkRelease(rc.ReleaseID)
	}

	if len(missingArtists) > 0 {
		return classicalSeedPlan{}, fmt.Errorf("%w: referenced artist_id not found in Core artists table: %s",
			core.ErrNotFound, strings.Join(sortedKeys(missingArtists), ", "))
	}
	if len(missingReleases) > 0 {
		return classicalSeedPlan{}, fmt.Errorf("%w: referenced release_id not found in Core releases table: %s",
			core.ErrNotFound, strings.Join(sortedKeys(missingReleases), ", "))
	}

	yamlWorks := make(map[string]bool, len(seed.Works))
	for _, w := range seed.Works {
		yamlWorks[w.ID] = true
		if existingKind, exists := state.ExistingWorks[w.ID]; exists && existingKind != string(gallery.WorkKindComposition) {
			return classicalSeedPlan{}, fmt.Errorf("%w: work %q already exists with kind %q (refusing to overwrite non-composition)",
				core.ErrInvalidInput, w.ID, existingKind)
		}
	}
	for _, r := range seed.Recordings {
		if yamlWorks[r.WorkID] {
			continue
		}
		existingKind, exists := state.ExistingWorks[r.WorkID]
		if !exists {
			return classicalSeedPlan{}, fmt.Errorf("%w: recording %q references missing work_id %q",
				core.ErrNotFound, r.ID, r.WorkID)
		}
		if existingKind != string(gallery.WorkKindComposition) {
			return classicalSeedPlan{}, fmt.Errorf("%w: recording %q references work_id %q with non-composition kind %q",
				core.ErrInvalidInput, r.ID, r.WorkID, existingKind)
		}
	}

	// Pre-detect releases that would be reclassified from pop -> classical so
	// slot-collision checks ignore old album-kind contents slated for atomic cleanup.
	reclassifyRelIDs := make(map[string]bool)
	for _, rp := range seed.ReleaseProfiles {
		if existingRep, exists := state.ExistingRelProfiles[rp.ReleaseID]; exists && existingRep != string(gallery.RepertoireClassical) {
			if !confirmReclassify {
				return classicalSeedPlan{}, fmt.Errorf("%w: release %q already has repertoire %q; refusing implicit reclassification via seed (pass --confirm-reclassify to upgrade pop -> classical)",
					core.ErrInvalidInput, rp.ReleaseID, existingRep)
			}
			reclassifyRelIDs[rp.ReleaseID] = true
		}
	}
	for _, rc := range seed.ReleaseContents {
		if existingRep, exists := state.ExistingRelProfiles[rc.ReleaseID]; exists && existingRep != string(gallery.RepertoireClassical) {
			if !confirmReclassify {
				return classicalSeedPlan{}, fmt.Errorf("%w: release %q has repertoire %q; refusing to link classical content without classical release profile (pass --confirm-reclassify to upgrade pop -> classical)",
					core.ErrInvalidInput, rc.ReleaseID, existingRep)
			}
			reclassifyRelIDs[rc.ReleaseID] = true
		}
	}

	yamlRecs := make(map[string]bool, len(seed.Recordings))
	for _, r := range seed.Recordings {
		yamlRecs[r.ID] = true
	}
	for _, rc := range seed.ReleaseContents {
		if !yamlRecs[rc.RecordingID] && !state.ExistingRecordings[rc.RecordingID] {
			return classicalSeedPlan{}, fmt.Errorf("%w: release_content %q references missing recording_id %q",
				core.ErrNotFound, rc.ID, rc.RecordingID)
		}
		slotKey := fmt.Sprintf("%s\x1f%d", rc.ReleaseID, rc.Position)
		if existingID, taken := state.ExistingContentBySlot[slotKey]; taken && existingID != rc.ID {
			if reclassifyRelIDs[rc.ReleaseID] && state.ExistingContentWorkKind[existingID] == string(gallery.WorkKindAlbum) {
				continue
			}
			return classicalSeedPlan{}, fmt.Errorf("%w: release_content %q conflicts with existing slot (release_id=%q, position=%d) owned by %q",
				core.ErrConflict, rc.ID, rc.ReleaseID, rc.Position, existingID)
		}
	}

	var plan classicalSeedPlan
	plan.Warnings = []string{}

	// Composers.
	for _, c := range seed.Composers {
		plan.ApplyInput.ArtistProfiles = append(plan.ApplyInput.ArtistProfiles, storage.GalleryArtistClassicalPatch{
			ArtistID:         c.ArtistID,
			Era:              c.Era,
			BirthYear:        c.BirthYear,
			DeathYear:        c.DeathYear,
			HeroImageRelPath: c.HeroImageRelPath,
			BioShort:         c.BioShort,
		})
		if state.ExistingArtistProf[c.ArtistID] {
			plan.Summary.Composers.Update++
		} else {
			plan.Summary.Composers.Create++
		}
	}

	// Works.
	for _, w := range seed.Works {
		aliasesJSON := "[]"
		if len(w.TitleAliases) > 0 {
			b, _ := json.Marshal(w.TitleAliases)
			aliasesJSON = string(b)
		}
		plan.ApplyInput.Works = append(plan.ApplyInput.Works, storage.GalleryWorkRow{
			ID:                  w.ID,
			Kind:                string(gallery.WorkKindComposition),
			Title:               w.Title,
			TitleAliasesJSON:    aliasesJSON,
			PrimaryArtistID:     w.ComposerArtistID,
			VinylAvailable:      false,
			CatalogueSystem:     derefStr(w.CatalogueSystem),
			CatalogueNumber:     derefStr(w.CatalogueNumber),
			WorkForm:            derefStr(w.WorkForm),
			KeySignature:        derefStr(w.KeySignature),
			OriginalTitle:       derefStr(w.OriginalTitle),
			Nickname:            derefStr(w.Nickname),
			CompositionYearText: derefStr(w.CompositionYearText),
		})
		if _, exists := state.ExistingWorks[w.ID]; exists {
			plan.Summary.Works.Update++
		} else {
			plan.Summary.Works.Create++
		}
	}

	// Recordings.
	for _, r := range seed.Recordings {
		perfBytes, err := json.Marshal(r.Performers)
		if err != nil {
			return classicalSeedPlan{}, fmt.Errorf("marshal performers for recording %q: %w", r.ID, err)
		}
		plan.ApplyInput.Recordings = append(plan.ApplyInput.Recordings, storage.GalleryRecordingRow{
			ID:                 r.ID,
			WorkID:             r.WorkID,
			PerformersJSON:     string(perfBytes),
			RecordingYearStart: r.RecordingYearStart,
			RecordingYearEnd:   r.RecordingYearEnd,
			RecordingDateText:  derefStr(r.RecordingDateText),
			RecordingVenue:     derefStr(r.RecordingVenue),
			AudioChannel:       r.AudioChannel,
			IsLive:             r.IsLive,
			IsExcerpt:          r.IsExcerpt,
			ExcerptNote:        derefStr(r.ExcerptNote),
			PersonalNote:       derefStr(r.PersonalNote),
			SungLanguage:       derefStr(r.SungLanguage),
		})
		if state.ExistingRecordings[r.ID] {
			plan.Summary.Recordings.Update++
		} else {
			plan.Summary.Recordings.Create++
		}
	}

	// Release profiles (explicit + implicit classical creation/reclassification for releases in release_contents).
	explicitRelProf := make(map[string]bool, len(seed.ReleaseProfiles))
	referencedRelIDs := make(map[string]bool)
	for _, rp := range seed.ReleaseProfiles {
		explicitRelProf[rp.ReleaseID] = true
		referencedRelIDs[rp.ReleaseID] = true
		badgesJSON := ""
		if len(rp.ReviewBadges) > 0 {
			b, _ := json.Marshal(rp.ReviewBadges)
			badgesJSON = string(b)
		}
		plan.ApplyInput.ReleaseProfiles = append(plan.ApplyInput.ReleaseProfiles, storage.GalleryReleaseProfileRow{
			ReleaseID:        rp.ReleaseID,
			Repertoire:       rp.Repertoire,
			IsBoxSet:         rp.IsBoxSet,
			DiscCount:        rp.DiscCount,
			EditionNote:      derefStr(rp.EditionNote),
			ReviewBadgesJSON: badgesJSON,
		})
		if _, exists := state.ExistingRelProfiles[rp.ReleaseID]; exists {
			plan.Summary.ReleaseProfiles.Update++
		} else {
			plan.Summary.ReleaseProfiles.Create++
		}
	}
	implicitRelIDs := make(map[string]bool)
	for _, rc := range seed.ReleaseContents {
		referencedRelIDs[rc.ReleaseID] = true
		if explicitRelProf[rc.ReleaseID] {
			continue
		}
		if _, exists := state.ExistingRelProfiles[rc.ReleaseID]; exists {
			if reclassifyRelIDs[rc.ReleaseID] {
				implicitRelIDs[rc.ReleaseID] = true
			}
			continue
		}
		implicitRelIDs[rc.ReleaseID] = true
	}
	for _, relID := range sortedKeys(implicitRelIDs) {
		plan.ApplyInput.ReleaseProfiles = append(plan.ApplyInput.ReleaseProfiles, storage.GalleryReleaseProfileRow{
			ReleaseID:  relID,
			Repertoire: string(gallery.RepertoireClassical),
			IsBoxSet:   false,
		})
		if _, exists := state.ExistingRelProfiles[relID]; exists {
			plan.Summary.ReleaseProfiles.Update++
		} else {
			plan.Summary.ReleaseProfiles.Create++
		}
	}
	if len(reclassifyRelIDs) > 0 {
		plan.ApplyInput.ReclassifyReleaseIDs = sortedKeys(reclassifyRelIDs)
	}

	// Release contents.
	for _, rc := range seed.ReleaseContents {
		plan.ApplyInput.ReleaseContents = append(plan.ApplyInput.ReleaseContents, storage.GalleryReleaseContentRow{
			ID:          rc.ID,
			ReleaseID:   rc.ReleaseID,
			RecordingID: rc.RecordingID,
			Position:    rc.Position,
			DiscStart:   rc.DiscStart,
			TrackStart:  rc.TrackStart,
			DiscEnd:     rc.DiscEnd,
			TrackEnd:    rc.TrackEnd,
		})
		if state.ExistingContentByID[rc.ID] {
			plan.Summary.ReleaseContents.Update++
		} else {
			plan.Summary.ReleaseContents.Create++
		}
	}

	// Non-fatal warnings for referenced releases without active collection_items.
	for _, relID := range sortedKeys(referencedRelIDs) {
		if state.ActiveItemsByRelease[relID] == 0 {
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("release %q has 0 active collection_items (will not appear in P1-P3 until collected)", relID))
		}
	}

	return plan, nil
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
