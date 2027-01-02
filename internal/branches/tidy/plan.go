package tidy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/hygiene"
)

// CueSplitSource holds parsed CUE and resolved source image metadata prepared
// by the CLI read-only scanner when --split-cue is enabled.
type CueSplitSource struct {
	CueRelPath    string
	CueSHA256     string
	Sheet         CUESheet
	SourceFiles   []CueSourceAudio
	ResolvedFiles map[string]CueSourceAudio // declared CUE FILE name -> resolved audio metadata
	Slices        []CUETrackSlice
	ParseError    string
}

// AlbumSource bundles the read-only doctor input and report for one album.
type AlbumSource struct {
	AbsDir         string
	Input          hygiene.AlbumInput
	Report         hygiene.AlbumReport
	CueSplit       *CueSplitSource
	SubdirFiles    []hygiene.EntryInput // populated when --orphan-policy booklet
	SubdirSymlinks []string             // symlinks or unsafe paths discovered under subdirs
}

// BuildOptions supplies environment, overrides and ledger intent to BuildPlan.
type BuildOptions struct {
	ArchiveRootID      string
	ArchiveRootDir     string
	StagingRootDir     string
	Config             hygiene.Config
	ToolVersions       map[string]string
	Overrides          DecisionOverrides
	CollectionIntent   CollectionIntent
	ProcessedSet       map[string]bool
	ProcessedRecords   map[string][]ProcessedRecord
	ExistingTargetDirs map[string]bool // keyed by canonical TargetRelDir under ArchiveRootDir
	GeneratedAt        string
}

// IdempotencyKeyFor returns the deterministic ledger/asset idempotency key for
// one tidy step (docs/FILE-STANDARD.md §7).
func IdempotencyKeyFor(requestHash string, albumIdx int, step string) string {
	return fmt.Sprintf("tidy:%s:%d:%s", strings.TrimSpace(requestHash), albumIdx, strings.TrimSpace(step))
}

// ComputeRequestHash deterministically hashes the reviewable content of a
// TidyPlan (including config_hash, tool_versions, archive_root_id, albums and
// collection_intent). Informational PendingRipHints are excluded so read-only
// attach suggestions never alter approval hashes.
func ComputeRequestHash(p TidyPlan) (string, error) {
	copyPlan := p
	copyPlan.RequestHash = ""
	if len(p.Albums) > 0 {
		albums := make([]AlbumPlan, len(p.Albums))
		copy(albums, p.Albums)
		for i := range albums {
			albums[i].PendingRipHints = nil
		}
		copyPlan.Albums = albums
	}
	b, err := json.Marshal(copyPlan)
	if err != nil {
		return "", fmt.Errorf("tidy: marshal plan for hash: %w", err)
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// VerifyPlanHash validates schema version and verifies RequestHash integrity.
func VerifyPlanHash(p TidyPlan) error {
	if p.SchemaVersion != PlanSchemaVersion {
		return fmt.Errorf("tidy: unsupported plan schema_version %q (want %q)", p.SchemaVersion, PlanSchemaVersion)
	}
	if strings.TrimSpace(p.RequestHash) == "" {
		return fmt.Errorf("tidy: plan request_hash is empty")
	}
	want, err := ComputeRequestHash(p)
	if err != nil {
		return err
	}
	if !strings.EqualFold(want, p.RequestHash) {
		return fmt.Errorf("tidy: plan request_hash mismatch (recorded %s, computed %s)", p.RequestHash, want)
	}
	return nil
}

// BuildPlan builds a deterministic tidy_plan/v1 from read-only album snapshots.
func BuildPlan(sources []AlbumSource, opts BuildOptions) (TidyPlan, error) {
	cfg := opts.Config
	def := hygiene.DefaultConfig()
	if cfg.Profile == "" {
		cfg.Profile = def.Profile
	}
	if cfg.MaxEmbeddedCoverPx <= 0 {
		cfg.MaxEmbeddedCoverPx = def.MaxEmbeddedCoverPx
	}
	if cfg.MaxSegmentBytes <= 0 {
		cfg.MaxSegmentBytes = def.MaxSegmentBytes
	}

	tv := make(map[string]string, len(opts.ToolVersions))
	for k, v := range opts.ToolVersions {
		tv[k] = v
	}

	allowSet := map[string]bool{}
	for _, r := range opts.Overrides.AllowWarn {
		r = strings.ToUpper(strings.TrimSpace(r))
		if r != "" {
			allowSet[r] = true
		}
	}

	sortedSrc := append([]AlbumSource(nil), sources...)
	sort.SliceStable(sortedSrc, func(i, j int) bool {
		return sortedSrc[i].Input.AlbumRef.RelPath < sortedSrc[j].Input.AlbumRef.RelPath
	})

	plan := TidyPlan{
		SchemaVersion:    PlanSchemaVersion,
		GeneratedAt:      opts.GeneratedAt,
		ConfigHash:       hygiene.ConfigHash(cfg),
		MaxEmbedCoverPx:  cfg.MaxEmbeddedCoverPx,
		MaxSegmentBytes:  cfg.MaxSegmentBytes,
		ToolVersions:     tv,
		ArchiveRootID:    opts.ArchiveRootID,
		ArchiveRootDir:   opts.ArchiveRootDir,
		StagingRootDir:   opts.StagingRootDir,
		Overrides:        opts.Overrides,
		CollectionIntent: opts.CollectionIntent,
		Albums:           make([]AlbumPlan, 0, len(sortedSrc)),
	}

	for idx, src := range sortedSrc {
		ap := buildAlbumPlan(idx, src, cfg, opts)
		plan.Albums = append(plan.Albums, ap)
	}

	MarkTargetConflicts(&plan)

	readyCount := 0
	blockedCount := 0
	for _, ap := range plan.Albums {
		switch ap.Status {
		case AlbumStatusReady:
			readyCount++
		case AlbumStatusBlocked, AlbumStatusNeedsDecision:
			blockedCount++
		}
	}
	switch {
	case blockedCount > 0:
		plan.Status = PlanStatusBlocked
	case readyCount == 0:
		plan.Status = PlanStatusNoOp
	default:
		plan.Status = PlanStatusReady
	}

	h, err := ComputeRequestHash(plan)
	if err != nil {
		return TidyPlan{}, err
	}
	plan.RequestHash = h
	return plan, nil
}

func buildAlbumPlan(idx int, src AlbumSource, cfg hygiene.Config, opts BuildOptions) AlbumPlan {
	ov := opts.Overrides
	allowWarn := map[string]bool{}
	for _, r := range ov.AllowWarn {
		r = strings.ToUpper(strings.TrimSpace(r))
		if r != "" {
			allowWarn[r] = true
		}
	}
	ap := AlbumPlan{
		Index:            idx,
		SourceAbsDir:     src.AbsDir,
		SourceRootID:     src.Input.AlbumRef.RootID,
		SourceRelPath:    src.Input.AlbumRef.RelPath,
		AlbumFingerprint: src.Report.AlbumFingerprint,
		Profile:          cfg.Profile,
		Status:           AlbumStatusReady,
	}

	wantsLedger := opts.CollectionIntent.Claim || opts.CollectionIntent.AttachItemID != ""
	if len(opts.ProcessedRecords) > 0 {
		var matched *ProcessedRecord
		ledgerDone := false
		for i := range opts.ProcessedRecords[src.Report.AlbumFingerprint] {
			rec := &opts.ProcessedRecords[src.Report.AlbumFingerprint][i]
			if !sameArchiveRoot(rec, opts.ArchiveRootID, opts.ArchiveRootDir) {
				continue
			}
			if opts.ExistingTargetDirs != nil {
				key := localfs.CanonicalTargetPath(localfs.NormalizeNFC(rec.TargetRelDir))
				if !opts.ExistingTargetDirs[key] {
					continue
				}
			}
			if matched == nil {
				matched = rec
			}
			if rec.LedgerCompleted {
				ledgerDone = true
			}
		}
		if matched != nil {
			ap.TargetAlbumRelDir = matched.TargetRelDir
			if !wantsLedger || ledgerDone {
				ap.Status = AlbumStatusAlreadyProcessed
				return ap
			}
			// Archived files already exist at the same root, only ledger + B2 registration remains.
			ap.RegisterOnly = true
			ap.Status = AlbumStatusReady
			return ap
		}
	} else if opts.ProcessedSet != nil && opts.ProcessedSet[src.Report.AlbumFingerprint] {
		ap.Status = AlbumStatusAlreadyProcessed
		return ap
	}

	tracks := append([]hygiene.TrackInput(nil), src.Input.Tracks...)
	sort.SliceStable(tracks, func(i, j int) bool {
		return strings.ToLower(tracks[i].FileName) < strings.ToLower(tracks[j].FileName)
	})

	// Gather album-level values and counts.
	useCueSplit := ov.SplitCUE && src.CueSplit != nil
	cueOK := useCueSplit && src.CueSplit.ParseError == "" && len(src.CueSplit.Slices) > 0
	if useCueSplit && src.CueSplit.ParseError != "" {
		ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] CUE 整轨解析失败: %s", hygiene.RuleSingleFileImage, src.CueSplit.ParseError))
	}

	artistSet := map[string]bool{}
	albumArtist := ""
	albumTitle := ""
	year := 0
	anyComp := false
	discCounts := map[int]int{}
	maxDisc := 1
	maxClaimedDiscTotal := 0

	if cueOK {
		if v := strings.TrimSpace(src.CueSplit.Sheet.Performer); v != "" {
			albumArtist = v
		}
		if v := strings.TrimSpace(src.CueSplit.Sheet.Title); v != "" {
			albumTitle = v
		}
		if y := extractYear(src.CueSplit.Sheet.Date); y > 0 {
			year = y
		}
		for _, sl := range src.CueSplit.Slices {
			if v := strings.TrimSpace(sl.Performer); v != "" {
				artistSet[v] = true
			}
		}
		discCounts[1] = len(src.CueSplit.Slices)
	}

	for _, tr := range tracks {
		if v := strings.TrimSpace(tr.Tags.Artist); v != "" {
			artistSet[v] = true
		}
		if albumArtist == "" && strings.TrimSpace(tr.Tags.AlbumArtist) != "" {
			albumArtist = strings.TrimSpace(tr.Tags.AlbumArtist)
		}
		if albumTitle == "" && strings.TrimSpace(tr.Tags.Album) != "" {
			albumTitle = strings.TrimSpace(tr.Tags.Album)
		}
		if year == 0 {
			year = extractYear(tr.Tags.Date)
		}
		if tr.Compilation {
			anyComp = true
		}
		if !cueOK {
			d, dt := effectiveDisc(tr)
			if d <= 0 {
				d = 1
			}
			discCounts[d]++
			if d > maxDisc {
				maxDisc = d
			}
			if dt > maxClaimedDiscTotal {
				maxClaimedDiscTotal = dt
			}
		}
	}

	// Explicit overrides & lookup adoption (K3/K5: only when user explicitly passes flags).
	explicitAlbumOverride := strings.TrimSpace(ov.Album) != ""
	if explicitAlbumOverride {
		albumTitle = strings.TrimSpace(ov.Album)
	}
	if strings.TrimSpace(ov.AlbumArtist) != "" {
		albumArtist = strings.TrimSpace(ov.AlbumArtist)
	}
	if ov.Year > 0 {
		year = ov.Year
	}
	if ov.AcceptLookup && src.Input.Lookup != nil && src.Input.Lookup.Status == "unique" {
		if albumArtist == "" && src.Input.Lookup.ArtistName != "" {
			albumArtist = src.Input.Lookup.ArtistName
		}
		if year == 0 && src.Input.Lookup.ReleaseYear > 0 && !ov.YearUnknown {
			year = src.Input.Lookup.ReleaseYear
		}
	}

	// Fallback order for album_artist (FILE-STANDARD.md §1.1).
	explicitAlbumArtist := strings.TrimSpace(albumArtist)
	albumArtistConfirmed := explicitAlbumArtist != ""
	explicitNonVA := explicitAlbumArtist != "" && !strings.EqualFold(explicitAlbumArtist, "Various Artists")

	if !albumArtistConfirmed {
		switch {
		case len(artistSet) == 1 && !anyComp:
			for a := range artistSet {
				albumArtist = a
			}
			albumArtistConfirmed = true
		case len(artistSet) > 1 || anyComp:
			albumArtist = "Various Artists"
		default:
			albumArtist = "Unknown Artist"
		}
	}
	isCompilation := strings.EqualFold(albumArtist, "Various Artists") || (!explicitNonVA && anyComp)
	if albumTitle == "" {
		albumTitle = path.Base(src.Input.AlbumRef.RelPath)
		if albumTitle == "" || albumTitle == "." {
			albumTitle = "Unknown Album"
		}
	}
	// Strip pure trailing audio-spec brackets (e.g. (24/48), [FLAC]) unless
	// the owner explicitly supplied --album.
	if !explicitAlbumOverride {
		if cleaned := hygiene.CleanAlbumTitleSpecSuffix(albumTitle); cleaned != "" && cleaned != albumTitle {
			ap.RawAlbumTitle = albumTitle
			albumTitle = cleaned
		}
	}
	yearUnknown := false
	if year == 0 && ov.YearUnknown {
		yearUnknown = true
	}

	ap.AlbumArtist = albumArtist
	ap.AlbumTitle = albumTitle
	ap.Year = year
	ap.YearUnknown = yearUnknown
	ap.IsCompilation = isCompilation
	ap.IsMultiDisc = len(discCounts) > 1 || maxDisc >= 2 || maxClaimedDiscTotal > 1

	// Build safe NFC album directory path.
	dirArtist := sanitizeSegmentNFC(albumArtist, "Unknown Artist", cfg.MaxSegmentBytes)
	dirAlbumRaw := albumTitle
	if year > 0 {
		dirAlbumRaw = fmt.Sprintf("%d - %s", year, albumTitle)
	}
	dirAlbum := sanitizeSegmentNFC(dirAlbumRaw, "Unknown Album", cfg.MaxSegmentBytes)
	ap.TargetAlbumRelDir = dirArtist + "/" + dirAlbum

	// Check doctor findings for blockers and unresolved warnings.
	orphanPolicy := strings.ToLower(strings.TrimSpace(ov.OrphanPolicy))
	if orphanPolicy == "booklet" && len(src.SubdirSymlinks) > 0 {
		for _, sym := range src.SubdirSymlinks {
			ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] 子目录包含符号链接或越界路径（安全阻断，不跟随）: %s", hygiene.RuleUnsafeOrCollide, sym))
		}
	}
	approvedSet := map[string]bool{}
	for _, f := range src.Report.Findings {
		if f.Severity == hygiene.SeverityError {
			ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] %s", f.RuleID, f.MessageUser))
			continue
		}
		if f.Severity != hygiene.SeverityWarn || f.AutoFix {
			continue
		}
		// Check whether an explicit override resolved this warning.
		if cueOK && f.RuleID == hygiene.RuleSingleFileImage {
			continue
		}
		if cueOK && f.RuleID == hygiene.RuleMissingMetadata && (albumArtistConfirmed && albumTitle != "" && (year > 0 || yearUnknown)) {
			continue
		}
		if f.RuleID == hygiene.RuleMissingMetadata && isAlbumMissingMetadataResolved(f, albumArtistConfirmed, year, yearUnknown) {
			continue
		}
		if f.RuleID == hygiene.RuleUnknownFile && (orphanPolicy == "booklet" || orphanPolicy == "skip") {
			continue
		}
		if f.RuleID == hygiene.RulePrivacyMetadata && ov.StripPrivacy {
			continue
		}
		if allowWarn[f.RuleID] {
			approvedSet[f.RuleID] = true
			continue
		}
		ap.PendingDecisions = append(ap.PendingDecisions, fmt.Sprintf("[%s] %s", f.RuleID, f.MessageUser))
	}
	for r := range approvedSet {
		ap.ApprovedWarnings = append(ap.ApprovedWarnings, r)
	}
	sort.Strings(ap.ApprovedWarnings)

	// Per-disc track totals (only safe to auto-fill when contiguous).
	discSeqOK := len(discCounts) == maxDisc
	for i := 1; i <= maxDisc; i++ {
		if discCounts[i] == 0 {
			discSeqOK = false
		}
	}
	discTotals := map[int]int{}
	for d, count := range discCounts {
		seen := map[int]bool{}
		ok := true
		for _, tr := range tracks {
			td, _ := effectiveDisc(tr)
			if td <= 0 {
				td = 1
			}
			if td != d {
				continue
			}
			tn, _ := effectiveTrack(tr)
			if tn <= 0 || tn > count || seen[tn] {
				ok = false
				break
			}
			seen[tn] = true
		}
		if ok && len(seen) == count {
			discTotals[d] = count
		}
	}

	// Cover plan (H-004 / H-005) computed before tracks so coverless tracks
	// know whether an external cover.jpg is available to embed.
	ap.Cover = buildCoverPlan(src.Input.Covers, tracks)

	// Build TrackPlan entries and detect target path collisions.
	targetTrackSeen := map[string]string{}
	trackStemBySrc := map[string]string{} // lowercase src stem -> sanitized target relpath (without ext)
	if cueOK {
		ap.CueSplit = &CueSplitPlan{
			CueRelPath:          src.CueSplit.CueRelPath,
			CueSHA256:           src.CueSplit.CueSHA256,
			SourceFiles:         src.CueSplit.SourceFiles,
			IncludeTrack1Pregap: true,
		}
		for _, sl := range src.CueSplit.Slices {
			resolved, ok := src.CueSplit.ResolvedFiles[sl.FileName]
			if !ok {
				ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] 未找到 CUE 指向的音频文件: %s", hygiene.RuleSingleFileImage, sl.FileName))
				continue
			}
			title := strings.TrimSpace(sl.Title)
			if title == "" {
				title = fmt.Sprintf("Track %02d", sl.TrackNumber)
			}
			artist := strings.TrimSpace(sl.Performer)
			if artist == "" {
				artist = albumArtist
			}
			var rawBase string
			if isCompilation {
				rawBase = fmt.Sprintf("%02d - %s - %s.flac", sl.TrackNumber, artist, title)
			} else {
				rawBase = fmt.Sprintf("%02d - %s.flac", sl.TrackNumber, title)
			}
			nfcBase := localfs.NormalizeNFC(rawBase)
			sanBase, _, _ := archive.SanitizeFileName(nfcBase, cfg.MaxSegmentBytes)
			sanBase = localfs.NormalizeNFC(sanBase)

			canon := strings.ToLower(sanBase)
			if prev, dup := targetTrackSeen[canon]; dup {
				ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] 目标路径冲突: %s 与 %s -> %s", hygiene.RuleUnsafeOrCollide, prev, title, sanBase))
			}
			targetTrackSeen[canon] = title

			tVal := title
			aVal := artist
			aaVal := albumArtist
			albVal := albumTitle
			tnVal := sl.TrackNumber
			ttVal := sl.TrackTotal
			dnVal := 1
			dtVal := 1
			patch := TagChanges{
				Title:       &tVal,
				Artist:      &aVal,
				AlbumArtist: &aaVal,
				Album:       &albVal,
				TrackNumber: &tnVal,
				TrackTotal:  &ttVal,
				DiscNumber:  &dnVal,
				DiscTotal:   &dtVal,
			}
			diffs := []string{
				fmt.Sprintf("CUE 分轨 [%d..%d)", sl.StartSample, sl.EndSample),
				fmt.Sprintf("TITLE: %s", title),
				fmt.Sprintf("TRACK: %d/%d", tnVal, ttVal),
			}
			if year > 0 {
				yStr := strconv.Itoa(year)
				patch.Date = &yStr
				diffs = append(diffs, fmt.Sprintf("DATE: %s", yStr))
			}
			if isCompilation {
				b := true
				patch.Compilation = &b
			}
			embedExternal := !ov.NoEmbedCover && ap.Cover.Action == "copy_best"
			ap.Tracks = append(ap.Tracks, TrackPlan{
				SourceFileName:     path.Base(resolved.RelPath),
				SourceRelPath:      resolved.RelPath,
				SourceSizeBytes:    resolved.SizeBytes,
				SourceSHA256:       resolved.SHA256,
				TargetRelPath:      sanBase,
				TargetFullRelPath:  ap.TargetAlbumRelDir + "/" + sanBase,
				DiscNumber:         1,
				TrackNumber:        sl.TrackNumber,
				TrackTitle:         title,
				TagPatch:           patch,
				EmbedExternalCover: embedExternal,
				StartSample:        sl.StartSample,
				EndSample:          sl.EndSample,
				TagDiff:            diffs,
			})
		}
	} else {
		for _, tr := range tracks {
			d, dt := effectiveDisc(tr)
			if d <= 0 {
				d = 1
			}
			tn, tt := effectiveTrack(tr)
			title := strings.TrimSpace(tr.Tags.Title)
			if title == "" {
				title = stemOnly(tr.FileName)
			}
			artist := strings.TrimSpace(tr.Tags.Artist)
			if artist == "" {
				artist = albumArtist
			}

			// File naming template (FILE-STANDARD.md §1.1).
			var rawBase string
			if isCompilation {
				if tn > 0 {
					rawBase = fmt.Sprintf("%02d - %s - %s%s", tn, artist, title, tr.Ext)
				} else {
					rawBase = fmt.Sprintf("%s - %s%s", artist, title, tr.Ext)
				}
			} else {
				if tn > 0 {
					rawBase = fmt.Sprintf("%02d - %s%s", tn, title, tr.Ext)
				} else {
					rawBase = title + tr.Ext
				}
			}
			nfcBase := localfs.NormalizeNFC(rawBase)
			sanBase, _, _ := archive.SanitizeFileName(nfcBase, cfg.MaxSegmentBytes)
			sanBase = localfs.NormalizeNFC(sanBase)

			relInAlbum := sanBase
			if ap.IsMultiDisc {
				relInAlbum = fmt.Sprintf("Disc %02d/%s", d, sanBase)
			}
			canon := strings.ToLower(relInAlbum)
			if prev, dup := targetTrackSeen[canon]; dup {
				ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] 目标路径冲突: %s 与 %s -> %s", hygiene.RuleUnsafeOrCollide, prev, tr.FileName, relInAlbum))
			}
			targetTrackSeen[canon] = tr.FileName

			relStem := strings.TrimSuffix(relInAlbum, path.Ext(relInAlbum))
			trackStemBySrc[strings.ToLower(stemOnly(tr.FileName))] = relStem
			if tr.RelPath != "" {
				trackStemBySrc[strings.ToLower(stemOnly(tr.RelPath))] = relStem
			}

			// Build minimal whitelisted TagChanges patch (never blank existing values).
			var patch TagChanges
			var diffs []string
			if strings.TrimSpace(tr.Tags.AlbumArtist) == "" && albumArtist != "" {
				v := albumArtist
				patch.AlbumArtist = &v
				diffs = append(diffs, fmt.Sprintf("ALBUMARTIST: (空) -> %s", v))
			} else if strings.TrimSpace(ov.AlbumArtist) != "" && strings.TrimSpace(tr.Tags.AlbumArtist) != albumArtist {
				v := albumArtist
				patch.AlbumArtist = &v
				diffs = append(diffs, fmt.Sprintf("ALBUMARTIST: %s -> %s", tr.Tags.AlbumArtist, v))
			}
			if (strings.TrimSpace(ov.Album) != "" || ap.RawAlbumTitle != "") && strings.TrimSpace(tr.Tags.Album) != albumTitle {
				v := albumTitle
				patch.Album = &v
				diffs = append(diffs, fmt.Sprintf("ALBUM: %s -> %s", tr.Tags.Album, v))
			}
			if extractYear(tr.Tags.Date) == 0 && year > 0 {
				v := strconv.Itoa(year)
				patch.Date = &v
				diffs = append(diffs, fmt.Sprintf("DATE: (空) -> %s", v))
			} else if ov.Year > 0 && extractYear(tr.Tags.Date) != ov.Year {
				v := strconv.Itoa(ov.Year)
				patch.Date = &v
				diffs = append(diffs, fmt.Sprintf("DATE: %s -> %s", tr.Tags.Date, v))
			}
			if tt == 0 && discTotals[d] > 0 {
				tot := discTotals[d]
				patch.TrackTotal = &tot
				if tn > 0 {
					n := tn
					patch.TrackNumber = &n
				}
				diffs = append(diffs, fmt.Sprintf("TRACKTOTAL: (空) -> %d", tot))
			}
			hasDisc := tr.HasRawDisc || strings.TrimSpace(tr.Tags.Disc) != ""
			if dt == 0 && discSeqOK && (ap.IsMultiDisc || maxClaimedDiscTotal > 0 || hasDisc) {
				mt := maxDisc
				patch.DiscTotal = &mt
				dn := d
				patch.DiscNumber = &dn
				diffs = append(diffs, fmt.Sprintf("DISCTOTAL: (空) -> %d", mt))
			}
			if isCompilation && strings.EqualFold(albumArtist, "Various Artists") && !tr.Compilation {
				b := true
				patch.Compilation = &b
				diffs = append(diffs, "COMPILATION: 0 -> 1")
			}
			// H-011: deterministic Tier-2 metadata junk cleanup.
			if jms := hygiene.ClassifyJunkTags(tr.RawTags); len(jms) > 0 {
				seen := map[string]bool{}
				for _, jm := range jms {
					lk := strings.ToLower(strings.TrimSpace(jm.RawKey))
					if lk == "" || seen[lk] {
						continue
					}
					seen[lk] = true
					patch.DeleteKeys = append(patch.DeleteKeys, jm.RawKey)
				}
				sort.Strings(patch.DeleteKeys)
				diffs = append(diffs, "清理垃圾标签: "+strings.Join(patch.DeleteKeys, ", "))
			}
			// H-109: opt-in MP4 buyer-PII atom removal (names only).
			if ov.StripPrivacy && len(tr.PrivacyAtoms) > 0 {
				seen := map[string]bool{}
				for _, atom := range tr.PrivacyAtoms {
					if atom == "" || seen[atom] {
						continue
					}
					seen[atom] = true
					patch.DeletePrivacyAtoms = append(patch.DeletePrivacyAtoms, atom)
				}
				sort.Strings(patch.DeletePrivacyAtoms)
				diffs = append(diffs, "清理隐私原子: "+strings.Join(patch.DeletePrivacyAtoms, ", "))
			}

			resizeEmbed := false
			embedExternal := false
			if len(tr.EmbeddedCovers) > 0 {
				c := tr.EmbeddedCovers[0] // doctor projects the selected display cover
				resizeEmbed = max(c.Width, c.Height) > cfg.MaxEmbeddedCoverPx || c.Progressive
			} else if !ov.NoEmbedCover && ap.Cover.Action == "copy_best" {
				switch strings.ToLower(path.Ext(tr.FileName)) {
				case ".flac", ".m4a", ".mp4", ".alac", ".mp3":
					embedExternal = true
				}
			}
			ap.Tracks = append(ap.Tracks, TrackPlan{
				SourceFileName:      tr.FileName,
				SourceRelPath:       firstNonEmpty(tr.RelPath, tr.FileName),
				SourceSizeBytes:     tr.SizeBytes,
				SourceSHA256:        tr.SHA256,
				SourceStreamInfoMD5: tr.StreamInfoMD5,
				TargetRelPath:       relInAlbum,
				TargetFullRelPath:   ap.TargetAlbumRelDir + "/" + relInAlbum,
				DiscNumber:          d,
				TrackNumber:         tn,
				TrackTitle:          title,
				TagPatch:            patch,
				StripFLACTrailing:   tr.FLACTrailingData != "" || tr.FLACLeadingTag != "",
				ResizeEmbedCover:    resizeEmbed,
				EmbedExternalCover:  embedExternal,
				TagDiff:             diffs,
			})
		}
	}

	// Sidecars plan (H-001 / H-008 / H-009 / orphan policy).
	entries := append([]hygiene.EntryInput(nil), src.Input.Entries...)
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].FileName) < strings.ToLower(entries[j].FileName)
	})
	for _, e := range entries {
		srcRel := firstNonEmpty(e.RelPath, e.FileName)
		if hygiene.IsSystemJunk(e.FileName) {
			ap.Sidecars = append(ap.Sidecars, SidecarPlan{
				SourceFileName: e.FileName,
				SourceRelPath:  srcRel,
				Action:         "ignore",
				Reason:         "system_junk",
			})
			continue
		}
		if e.IsSymlink || e.IsDir || strings.EqualFold(e.FileName, "tidy-manifest.json") {
			continue
		}
		ext := strings.ToLower(path.Ext(e.FileName))
		switch ext {
		case ".lrc":
			stemKey := strings.ToLower(stemOnly(srcRel))
			targetStem, ok := trackStemBySrc[stemKey]
			if !ok {
				targetStem, ok = trackStemBySrc[strings.ToLower(stemOnly(e.FileName))]
			}
			if ok {
				ap.Sidecars = append(ap.Sidecars, SidecarPlan{
					SourceFileName:  e.FileName,
					SourceRelPath:   srcRel,
					SourceSizeBytes: e.SizeBytes,
					SourceSHA256:    e.SHA256,
					Action:          "same_dir_lrc",
					TargetRelPath:   targetStem + ".lrc",
				})
			} else if orphanPolicy == "booklet" {
				san, _, _ := archive.SanitizeFileName(localfs.NormalizeNFC(e.FileName), cfg.MaxSegmentBytes)
				ap.Sidecars = append(ap.Sidecars, SidecarPlan{
					SourceFileName:  e.FileName,
					SourceRelPath:   srcRel,
					SourceSizeBytes: e.SizeBytes,
					SourceSHA256:    e.SHA256,
					Action:          "booklet",
					TargetRelPath:   "Booklet/" + localfs.NormalizeNFC(san),
					Reason:          "orphan_lrc_booklet_override",
				})
			} else {
				ap.Sidecars = append(ap.Sidecars, SidecarPlan{
					SourceFileName:  e.FileName,
					SourceRelPath:   srcRel,
					SourceSizeBytes: e.SizeBytes,
					SourceSHA256:    e.SHA256,
					Action:          "skip",
					Reason:          "orphan_lrc",
				})
			}
		case ".pdf", ".log", ".zip", ".jpg", ".jpeg", ".png", ".webp", ".tiff", ".bmp", ".cue":
			san, _, _ := archive.SanitizeFileName(localfs.NormalizeNFC(e.FileName), cfg.MaxSegmentBytes)
			ap.Sidecars = append(ap.Sidecars, SidecarPlan{
				SourceFileName:  e.FileName,
				SourceRelPath:   srcRel,
				SourceSizeBytes: e.SizeBytes,
				SourceSHA256:    e.SHA256,
				Action:          "booklet",
				TargetRelPath:   "Booklet/" + localfs.NormalizeNFC(san),
			})
		default:
			if orphanPolicy == "booklet" {
				san, _, _ := archive.SanitizeFileName(localfs.NormalizeNFC(e.FileName), cfg.MaxSegmentBytes)
				ap.Sidecars = append(ap.Sidecars, SidecarPlan{
					SourceFileName:  e.FileName,
					SourceRelPath:   srcRel,
					SourceSizeBytes: e.SizeBytes,
					SourceSHA256:    e.SHA256,
					Action:          "booklet",
					TargetRelPath:   "Booklet/" + localfs.NormalizeNFC(san),
					Reason:          "unknown_booklet_override",
				})
			} else {
				ap.Sidecars = append(ap.Sidecars, SidecarPlan{
					SourceFileName:  e.FileName,
					SourceRelPath:   srcRel,
					SourceSizeBytes: e.SizeBytes,
					SourceSHA256:    e.SHA256,
					Action:          "skip",
					Reason:          "unknown_file",
				})
			}
		}
	}

	if orphanPolicy == "booklet" && len(src.SubdirFiles) > 0 {
		subs := append([]hygiene.EntryInput(nil), src.SubdirFiles...)
		sort.SliceStable(subs, func(i, j int) bool {
			return strings.ToLower(subs[i].RelPath) < strings.ToLower(subs[j].RelPath)
		})
		for _, sf := range subs {
			if hygiene.IsSystemJunk(sf.FileName) || sf.IsSymlink || sf.IsDir {
				continue
			}
			sanRel, ok := sanitizeRelativeBookletPath(sf.RelPath, cfg.MaxSegmentBytes)
			if !ok {
				ap.Blockers = append(ap.Blockers, fmt.Sprintf("[%s] 子目录附件路径不安全: %s", hygiene.RuleUnsafeOrCollide, sf.RelPath))
				continue
			}
			ap.Sidecars = append(ap.Sidecars, SidecarPlan{
				SourceFileName:  sf.FileName,
				SourceRelPath:   sf.RelPath,
				SourceSizeBytes: sf.SizeBytes,
				SourceSHA256:    sf.SHA256,
				Action:          "booklet",
				TargetRelPath:   "Booklet/" + sanRel,
				Reason:          "subdir_booklet_override",
			})
		}
	}

	switch {
	case len(ap.Blockers) > 0:
		ap.Status = AlbumStatusBlocked
	case len(ap.PendingDecisions) > 0:
		ap.Status = AlbumStatusNeedsDecision
	default:
		ap.Status = AlbumStatusReady
	}
	return ap
}

func sanitizeRelativeBookletPath(rel string, maxSegBytes int) (string, bool) {
	slash := strings.ReplaceAll(strings.TrimSpace(rel), "\\", "/")
	if slash == "" || strings.HasPrefix(slash, "/") {
		return "", false
	}
	parts := strings.Split(slash, "/")
	out := make([]string, 0, len(parts))
	for _, seg := range parts {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return "", false
		}
		san, _, _ := archive.SanitizeFileName(localfs.NormalizeNFC(seg), maxSegBytes)
		san = localfs.NormalizeNFC(san)
		if san == "" || san == "." || san == ".." {
			return "", false
		}
		out = append(out, san)
	}
	if len(out) == 0 {
		return "", false
	}
	return strings.Join(out, "/"), true
}

func isAlbumMissingMetadataResolved(f hygiene.Finding, albumArtistConfirmed bool, year int, yearUnknown bool) bool {
	if !strings.HasPrefix(f.DetailTech, "missing_album_fields=") {
		return false
	}
	fields := strings.Split(strings.TrimPrefix(f.DetailTech, "missing_album_fields="), ",")
	for _, field := range fields {
		switch strings.TrimSpace(field) {
		case "年份":
			if year == 0 && !yearUnknown {
				return false
			}
		case "专辑艺人":
			if !albumArtistConfirmed {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func buildCoverPlan(covers []hygiene.CoverFileInput, tracks []hygiene.TrackInput) CoverPlan {
	if len(covers) > 0 {
		sorted := append([]hygiene.CoverFileInput(nil), covers...)
		sort.SliceStable(sorted, func(i, j int) bool {
			pi := sorted[i].Info.Width * sorted[i].Info.Height
			pj := sorted[j].Info.Width * sorted[j].Info.Height
			if pi != pj {
				return pi > pj
			}
			if sorted[i].Info.SizeBytes != sorted[j].Info.SizeBytes {
				return sorted[i].Info.SizeBytes > sorted[j].Info.SizeBytes
			}
			return strings.ToLower(sorted[i].FileName) < strings.ToLower(sorted[j].FileName)
		})
		best := sorted[0]
		var dropped []string
		for _, c := range sorted[1:] {
			dropped = append(dropped, c.FileName)
		}
		return CoverPlan{
			Action:          "copy_best",
			SourceFileName:  best.FileName,
			SourceRelPath:   firstNonEmpty(best.RelPath, best.FileName),
			SourceSizeBytes: best.Info.SizeBytes,
			SourceSHA256:    best.SHA256,
			TargetRelPath:   "cover.jpg",
			DroppedCovers:   dropped,
		}
	}
	for _, tr := range tracks {
		if len(tr.EmbeddedCovers) > 0 {
			return CoverPlan{
				Action:          "extract_embedded",
				SourceTrackName: firstNonEmpty(tr.RelPath, tr.FileName),
				TargetRelPath:   "cover.jpg",
			}
		}
	}
	return CoverPlan{Action: "none"}
}

func sanitizeSegmentNFC(raw, fallback string, maxBytes int) string {
	s := localfs.NormalizeNFC(strings.TrimSpace(raw))
	s = archive.SanitizeSegment(s, fallback)
	s = localfs.NormalizeNFC(s)
	// Reuse SanitizeFileName with empty-extension semantics for 255-byte truncation.
	if len(s) > maxBytes {
		trunc, _, _ := archive.SanitizeFileName(s, maxBytes)
		s = trunc
	}
	return s
}

func effectiveDisc(tr hygiene.TrackInput) (int, int) {
	d, dt := 0, 0
	if tr.HasRawDisc {
		d = tr.RawDiscNum
		dt = tr.RawDiscTotal
	}
	if d == 0 {
		d, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.Disc))
	}
	if dt == 0 {
		dt, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.DiscTotal))
	}
	return d, dt
}

func effectiveTrack(tr hygiene.TrackInput) (int, int) {
	n, tot := 0, 0
	if tr.HasRawTrack {
		n = tr.RawTrackNum
		tot = tr.RawTrackTotal
	}
	if n == 0 {
		n, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.Track))
	}
	if tot == 0 {
		tot, _ = strconv.Atoi(strings.TrimSpace(tr.Tags.TrackTotal))
	}
	return n, tot
}

func extractYear(date string) int {
	s := strings.TrimSpace(date)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1000 || y > 2100 {
		return 0
	}
	return y
}

func stemOnly(p string) string {
	dot := strings.LastIndexByte(p, '.')
	slash := strings.LastIndexByte(p, '/')
	if dot <= slash || dot <= 0 {
		return p
	}
	return p[:dot]
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func sameArchiveRoot(rec *ProcessedRecord, rootID, rootDir string) bool {
	if rec.ArchiveRootID != rootID {
		return false
	}
	if rec.ArchiveRootDir != "" && rootDir != "" {
		return strings.TrimRight(rec.ArchiveRootDir, "/") == strings.TrimRight(rootDir, "/")
	}
	return true
}

// MarkTargetConflicts blocks a whole batch before publishing its first album.
// Use the same canonical form for older saved plans and freshly built plans.
func MarkTargetConflicts(plan *TidyPlan) {
	groups := make(map[string][]int)
	for i, ap := range plan.Albums {
		if ap.Status == AlbumStatusReady && !ap.RegisterOnly {
			key := localfs.CanonicalTargetPath(localfs.NormalizeNFC(ap.TargetAlbumRelDir))
			groups[key] = append(groups[key], i)
		}
	}
	for _, indexes := range groups {
		if len(indexes) < 2 {
			continue
		}
		plan.Status = PlanStatusBlocked
		for _, i := range indexes {
			ap := &plan.Albums[i]
			ap.Status = AlbumStatusBlocked
			ap.Blockers = append(ap.Blockers, fmt.Sprintf("批内 %d 张专辑指向同一归档目录 %s，请先区分版次和目标目录", len(indexes), ap.TargetAlbumRelDir))
		}
	}
}
