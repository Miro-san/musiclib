package hygiene

import (
	"fmt"
	"path"
	"sort"
	"strconv"
	"strings"
)

// IsSystemJunk reports whether a file or directory name is OS/NAS clutter.
func IsSystemJunk(name string) bool {
	lower := strings.ToLower(name)
	switch lower {
	case ".ds_store", "thumbs.db", "desktop.ini", "@eadir", "__macosx":
		return true
	}
	return strings.HasPrefix(name, "._")
}

// Evaluate applies all H-001..H-009 and H-101..H-107 rules deterministically
// to root metadata and albums, returning a doctor/v1 report.
func Evaluate(rootRef LogicalRef, rootJunk []string, rootErrors []Finding, albums []AlbumInput, cfg Config, toolVersions map[string]string, generatedAt string) Report {
	def := DefaultConfig()
	if cfg.Profile == "" {
		cfg.Profile = def.Profile
	}
	if cfg.MaxEmbeddedCoverPx <= 0 {
		cfg.MaxEmbeddedCoverPx = def.MaxEmbeddedCoverPx
	}
	if cfg.MaxSegmentBytes <= 0 {
		cfg.MaxSegmentBytes = def.MaxSegmentBytes
	}

	tvCopy := make(map[string]string, len(toolVersions))
	for k, v := range toolVersions {
		tvCopy[k] = v
	}

	rep := Report{
		SchemaVersion: SchemaVersion,
		GeneratedAt:   generatedAt,
		ConfigHash:    ConfigHash(cfg),
		ToolVersions:  tvCopy,
		RootRef:       rootRef,
		Albums:        make([]AlbumReport, 0, len(albums)),
	}

	sortedJunk := append([]string(nil), rootJunk...)
	sort.Strings(sortedJunk)
	for _, name := range sortedJunk {
		rep.RootFindings = append(rep.RootFindings, Finding{
			RuleID:      RuleSystemJunk,
			Severity:    SeverityInfo,
			AutoFix:     true,
			FileRelPath: name,
			MessageUser: fmt.Sprintf("已忽略系统垃圾文件: %s", name),
			DetailTech:  "system junk ignored at root",
		})
	}
	rep.RootFindings = append(rep.RootFindings, rootErrors...)
	sortFindings(rep.RootFindings)

	sortedAlbums := append([]AlbumInput(nil), albums...)
	sort.SliceStable(sortedAlbums, func(i, j int) bool {
		return sortedAlbums[i].AlbumRef.RelPath < sortedAlbums[j].AlbumRef.RelPath
	})

	for _, alb := range sortedAlbums {
		ar := evaluateAlbum(alb, cfg)
		rep.Albums = append(rep.Albums, ar)
		rep.Summary.Albums++
		rep.Summary.Tracks += ar.TrackCount
	}

	tallyFindings(&rep.Summary, rep.RootFindings)
	for _, ar := range rep.Albums {
		tallyFindings(&rep.Summary, ar.Findings)
	}
	return rep
}

func tallyFindings(s *ReportSummary, fs []Finding) {
	for _, f := range fs {
		switch f.Severity {
		case SeverityError:
			s.Errors++
		case SeverityWarn:
			s.Warnings++
		case SeverityInfo:
			s.Info++
		}
		if f.AutoFix && f.Severity == SeverityWarn {
			s.AutoFixable++
		} else if !f.AutoFix && f.Severity == SeverityWarn {
			s.NeedsDecision++
		}
	}
}

func evaluateAlbum(alb AlbumInput, cfg Config) AlbumReport {
	tracks := append([]TrackInput(nil), alb.Tracks...)
	sort.SliceStable(tracks, func(i, j int) bool {
		return strings.ToLower(tracks[i].FileName) < strings.ToLower(tracks[j].FileName)
	})
	covers := append([]CoverFileInput(nil), alb.Covers...)
	sort.SliceStable(covers, func(i, j int) bool {
		return strings.ToLower(covers[i].FileName) < strings.ToLower(covers[j].FileName)
	})
	entries := append([]EntryInput(nil), alb.Entries...)
	sort.SliceStable(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].FileName) < strings.ToLower(entries[j].FileName)
	})

	var findings []Finding
	trackStems := map[string]string{}
	sanitizedNames := map[string][]string{}

	hasEmbeddedCover := false
	var oversizeCovers []string
	var progressiveCovers []string
	maxCoverPx := 0
	var yuvj444pCovers []string
	var containerFLACs []string
	containerMarkers := map[string]bool{}
	containerDetails := map[string]bool{}
	junkTrackCount := 0
	junkDeleteKeys := map[string]bool{}
	junkDescMap := map[string]bool{}
	junkTechMap := map[string]bool{}
	privacyTrackCount := 0
	privacyAtomSet := map[string]bool{}

	// Per-track checks: H-101, H-002, H-006/H-007 collection.
	for _, tr := range tracks {
		rel := tr.RelPath
		if rel == "" {
			rel = tr.FileName
		}
		trackStems[strings.ToLower(stemOf(rel))] = tr.FileName
		trackStems[strings.ToLower(stemOf(tr.FileName))] = tr.FileName

		// H-101: audio corrupt / probe error / magic mismatch / decode failure.
		switch {
		case tr.FormatMismatchError != "":
			findings = append(findings, Finding{
				RuleID:      RuleAudioCorrupt,
				Severity:    SeverityError,
				AutoFix:     false,
				FileRelPath: tr.FileName,
				MessageUser: fmt.Sprintf("文件头与扩展名不符（疑似假后缀）: %s", tr.FileName),
				DetailTech:  tr.FormatMismatchError,
			})
		case tr.DecodeError != "":
			findings = append(findings, Finding{
				RuleID:      RuleAudioCorrupt,
				Severity:    SeverityError,
				AutoFix:     false,
				FileRelPath: tr.FileName,
				MessageUser: fmt.Sprintf("音频解码失败（文件可能已损坏）: %s", tr.FileName),
				DetailTech:  tr.DecodeError,
			})
		case tr.FLACCheckError != "":
			findings = append(findings, Finding{
				RuleID:      RuleAudioCorrupt,
				Severity:    SeverityError,
				AutoFix:     false,
				FileRelPath: tr.FileName,
				MessageUser: fmt.Sprintf("FLAC 完整性校验失败: %s", tr.FileName),
				DetailTech:  tr.FLACCheckError,
			})
		case tr.ProbeError != "":
			findings = append(findings, Finding{
				RuleID:      RuleAudioCorrupt,
				Severity:    SeverityError,
				AutoFix:     false,
				FileRelPath: tr.FileName,
				MessageUser: fmt.Sprintf("无法读取音频信息: %s", tr.FileName),
				DetailTech:  tr.ProbeError,
			})
		}

		if tr.FLACLeadingTag != "" || tr.FLACTrailingData != "" {
			containerFLACs = append(containerFLACs, tr.FileName)
			if tr.FLACLeadingTag != "" {
				containerMarkers[tr.FLACLeadingTag] = true
			}
			if tr.FLACTrailingData != "" {
				containerMarkers[tr.FLACTrailingData] = true
			}
			if tr.FLACTrailingDetail != "" {
				containerDetails[tr.FLACTrailingDetail] = true
			}
		}

		// H-011: deterministic Tier-2 metadata junk tags.
		if jms := ClassifyJunkTags(tr.RawTags); len(jms) > 0 {
			junkTrackCount++
			for _, jm := range jms {
				lk := strings.ToLower(strings.TrimSpace(jm.RawKey))
				junkDeleteKeys[lk] = true
				junkDescMap[jm.RawKey+": "+jm.Reason] = true
				junkTechMap[jm.RawKey+":"+jm.Category] = true
			}
		}

		// H-109: MP4 buyer-PII privacy atoms (names only, values never inspected or printed).
		if len(tr.PrivacyAtoms) > 0 {
			privacyTrackCount++
			for _, a := range tr.PrivacyAtoms {
				privacyAtomSet[a] = true
			}
		}

		// H-108: suspect fake lossless / upsampled Hi-Res / zero-padded 24-bit.
		if tr.QualitySuspectReason != "" {
			var msg string
			switch tr.QualitySuspectReason {
			case "spectral_cutoff":
				msg = fmt.Sprintf("疑似假无损（频谱在约 %.1f kHz 处一刀切，落差 %.1f dB）: %s", float64(tr.QualityCutoffHz)/1000.0, tr.QualityDropDB, tr.FileName)
			case "upsampled_hires":
				msg = fmt.Sprintf("22 kHz 以上无有效高频，落差 %.1f dB（可能是升频，或原始录音高频本就有限）: %s", tr.QualityDropDB, tr.FileName)
			case "zero_padded_24bit":
				msg = fmt.Sprintf("疑似伪 24-bit（采样低 8 位全为 0，实际仅 16-bit 精度）: %s", tr.FileName)
			default:
				msg = fmt.Sprintf("音质疑似异常（%s）: %s", tr.QualitySuspectReason, tr.FileName)
			}
			findings = append(findings, Finding{
				RuleID:      RuleSuspectQuality,
				Severity:    SeverityWarn,
				AutoFix:     false,
				FileRelPath: tr.FileName,
				MessageUser: msg,
				DetailTech:  tr.QualityDetailTech,
			})
		}

		// H-002: filename sanitization via injected archive.SanitizeFileName.
		if cfg.SanitizeFileName != nil {
			san, changed, reasons := cfg.SanitizeFileName(tr.FileName, cfg.MaxSegmentBytes)
			key := strings.ToLower(san)
			sanitizedNames[key] = append(sanitizedNames[key], tr.FileName)
			if changed {
				findings = append(findings, Finding{
					RuleID:       RuleFileNameSanitize,
					Severity:     SeverityWarn,
					AutoFix:      true,
					FileRelPath:  tr.FileName,
					MessageUser:  fmt.Sprintf("文件名将自动净化: %s → %s", tr.FileName, san),
					DetailTech:   "reasons=" + strings.Join(reasons, ","),
					SuggestedFix: map[string]string{"sanitized_name": san},
				})
			}
		}

		// Embedded covers summary.
		if len(tr.EmbeddedCovers) > 0 {
			hasEmbeddedCover = true
			trackOversize := false
			trackProg := false
			track444 := false
			for _, cov := range tr.EmbeddedCovers {
				dim := cov.Width
				if cov.Height > dim {
					dim = cov.Height
				}
				if dim > maxCoverPx {
					maxCoverPx = dim
				}
				if dim > cfg.MaxEmbeddedCoverPx {
					trackOversize = true
				}
				if cov.Progressive {
					trackProg = true
				}
				if cov.PixelFormat == "yuvj444p" {
					track444 = true
				}
			}
			if trackOversize {
				oversizeCovers = append(oversizeCovers, tr.FileName)
			}
			if trackProg {
				progressiveCovers = append(progressiveCovers, tr.FileName)
			}
			if track444 {
				yuvj444pCovers = append(yuvj444pCovers, tr.FileName)
			}
		}
	}

	// H-107: sanitized filename collision within the album.
	for sanKey, origs := range sanitizedNames {
		if len(origs) <= 1 {
			continue
		}
		sort.Strings(origs)
		findings = append(findings, Finding{
			RuleID:      RuleUnsafeOrCollide,
			Severity:    SeverityError,
			AutoFix:     false,
			FileRelPath: origs[0],
			MessageUser: fmt.Sprintf("文件名净化后发生冲突（%d 个文件）: %s", len(origs), strings.Join(origs, " / ")),
			DetailTech:  "collision_key=" + sanKey,
		})
	}

	// H-004: multiple external covers -> keep highest-res as cover.jpg.
	if len(covers) > 1 {
		best := pickBestCover(covers)
		var dropped []string
		for _, c := range covers {
			if c.FileName != best.FileName {
				dropped = append(dropped, c.FileName)
			}
		}
		findings = append(findings, Finding{
			RuleID:       RuleDedupCovers,
			Severity:     SeverityWarn,
			AutoFix:      true,
			FileRelPath:  best.FileName,
			MessageUser:  fmt.Sprintf("发现 %d 张外置封面，将保留最高清 %s 作为 cover.jpg（舍弃 %s）", len(covers), best.FileName, strings.Join(dropped, ", ")),
			DetailTech:   fmt.Sprintf("kept=%s(%dx%d,%dB) dropped=%s", best.FileName, best.Info.Width, best.Info.Height, best.Info.SizeBytes, strings.Join(dropped, ",")),
			SuggestedFix: map[string]string{"keep": best.FileName, "target": "cover.jpg"},
		})
	}

	// H-005: no external cover, but embedded artwork present.
	if len(covers) == 0 && hasEmbeddedCover {
		findings = append(findings, Finding{
			RuleID:       RuleExtractCover,
			Severity:     SeverityWarn,
			AutoFix:      true,
			MessageUser:  "缺少外置封面，将从音频内嵌封面自动提取为 cover.jpg",
			DetailTech:   "external covers=0, embedded covers present",
			SuggestedFix: map[string]string{"extract_to": "cover.jpg"},
		})
	}

	// H-006: embedded cover exceeds max px or is progressive JPEG (summarized per album).
	if len(oversizeCovers) > 0 || len(progressiveCovers) > 0 {
		var parts []string
		if len(oversizeCovers) > 0 {
			parts = append(parts, fmt.Sprintf("%d 首超过 %dpx（最大 %dpx）", len(oversizeCovers), cfg.MaxEmbeddedCoverPx, maxCoverPx))
		}
		if len(progressiveCovers) > 0 {
			parts = append(parts, fmt.Sprintf("%d 首为渐进式 JPEG", len(progressiveCovers)))
		}
		findings = append(findings, Finding{
			RuleID:      RuleResizeCover,
			Severity:    SeverityWarn,
			AutoFix:     true,
			MessageUser: "内嵌封面超出建议规格（" + strings.Join(parts, "；") + "），整理副本时将自动瘦身，外置保留高清",
			DetailTech:  fmt.Sprintf("oversize=%d max_px=%d progressive=%d limit_px=%d", len(oversizeCovers), maxCoverPx, len(progressiveCovers), cfg.MaxEmbeddedCoverPx),
		})
	}

	// H-007: yuvj444p chroma format info only.
	if len(yuvj444pCovers) > 0 {
		findings = append(findings, Finding{
			RuleID:      RuleYUVJ444PInfo,
			Severity:    SeverityInfo,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("提示：%d 首音频的内嵌封面为 yuvj444p 格式（数播实测前仅提示，不阻断）", len(yuvj444pCovers)),
			DetailTech:  "pixel_format=yuvj444p count=" + strconv.Itoa(len(yuvj444pCovers)),
		})
	}

	// H-010: FLAC non-standard leading/trailing container data verified bit-perfect via STREAMINFO MD5.
	if len(containerFLACs) > 0 {
		tags := sortedKeys(containerMarkers)
		tagDesc := strings.Join(tags, ", ")
		detail := fmt.Sprintf("count=%d markers=%s streaminfo_md5_verified=true", len(containerFLACs), tagDesc)
		if len(containerDetails) > 0 {
			rawSample := sortedKeys(containerDetails)[0]
			if len(rawSample) > 240 {
				rawSample = rawSample[:240] + "…"
			}
			detail += " raw_err=" + rawSample
		}
		findings = append(findings, Finding{
			RuleID:      RuleFLACTrailingData,
			Severity:    SeverityWarn,
			AutoFix:     true,
			MessageUser: fmt.Sprintf("%d 首 FLAC 含非标准容器附加数据（%s），音频无损 MD5 校验完全完好，整理副本时将自动清理", len(containerFLACs), tagDesc),
			DetailTech:  detail,
		})
	}

	// H-011: aggregated Tier-2 metadata junk cleanup (explicit audit record in manifest).
	if junkTrackCount > 0 {
		descs := sortedKeys(junkDescMap)
		techs := sortedKeys(junkTechMap)
		delKeys := sortedKeys(junkDeleteKeys)
		findings = append(findings, Finding{
			RuleID:       RuleMetadataJunk,
			Severity:     SeverityWarn,
			AutoFix:      true,
			MessageUser:  fmt.Sprintf("%d 首含平台/抓取垃圾标签（%s），整理副本时将自动清理并写入审计清单", junkTrackCount, strings.Join(descs, "；")),
			DetailTech:   "tracks=" + strconv.Itoa(junkTrackCount) + " tags=" + strings.Join(techs, ","),
			SuggestedFix: map[string]string{"delete_tags": strings.Join(delKeys, ",")},
		})
	}

	// H-109: MP4 buyer-PII privacy warning (never displays values).
	if privacyTrackCount > 0 {
		atoms := sortedKeys(privacyAtomSet)
		findings = append(findings, Finding{
			RuleID:      RulePrivacyMetadata,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("%d 首音频含购买账号隐私标签（%s，未展示内容），建议确认是否清理", privacyTrackCount, strings.Join(atoms, ", ")),
			DetailTech:  "privacy_atoms=" + strings.Join(atoms, ","),
		})
	}

	// Track sequence, totals (H-003, H-102) and metadata checks (H-103, H-104).
	if len(tracks) > 0 {
		findings = append(findings, evaluateTrackSequence(tracks)...)
		findings = append(findings, evaluateMetadata(tracks, alb.Lookup)...)
	}

	// External official track count comparison (H-102, read-only suggestion).
	if alb.Lookup != nil && alb.Lookup.Status == "unique" && alb.Lookup.TrackCount > 0 && alb.Lookup.TrackCount != len(tracks) {
		pLabel := lookupProviderLabel(alb.Lookup.Provider)
		findings = append(findings, Finding{
			RuleID:      RuleTrackSequenceGap,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("疑似曲目数不符：本地 %d 首 vs %s 参考 %d 首（%s），请核对是否缺歌或版次不同", len(tracks), pLabel, alb.Lookup.TrackCount, alb.Lookup.AlbumName),
			DetailTech:  fmt.Sprintf("provider=%s collection_id=%d local=%d official=%d", alb.Lookup.Provider, alb.Lookup.CollectionID, len(tracks), alb.Lookup.TrackCount),
		})
	}

	// Non-audio, non-cover entries: H-001, H-008, H-009, H-105, H-106, H-107.
	findings = append(findings, evaluateEntries(entries, tracks, trackStems)...)

	sortFindings(findings)
	return AlbumReport{
		AlbumRef:         alb.AlbumRef,
		AlbumFingerprint: ComputeAlbumFingerprint(tracks),
		TrackCount:       len(tracks),
		Lookup:           alb.Lookup,
		Findings:         findings,
	}
}

func evaluateTrackSequence(tracks []TrackInput) []Finding {
	type discTrack struct {
		tr        TrackInput
		disc      int
		discTot   int
		track     int
		trackTot  int
		hasDisc   bool
		hasTrack  bool
		rawDetail string
	}
	byDisc := map[int][]discTrack{}
	maxDisc := 1
	anyHasDiscTotal := false
	for _, tr := range tracks {
		d, dt, t, tt := effectiveNumbers(tr)
		if d <= 0 {
			d = 1
		}
		if d > maxDisc {
			maxDisc = d
		}
		if dt > 0 {
			anyHasDiscTotal = true
		}
		byDisc[d] = append(byDisc[d], discTrack{
			tr:        tr,
			disc:      d,
			discTot:   dt,
			track:     t,
			trackTot:  tt,
			hasDisc:   tr.HasRawDisc || tr.Tags.Disc != "",
			hasTrack:  tr.HasRawTrack || tr.Tags.Track != "",
			rawDetail: tr.RawDetail,
		})
	}

	var findings []Finding
	discs := make([]int, 0, len(byDisc))
	for d := range byDisc {
		discs = append(discs, d)
	}
	sort.Ints(discs)

	// Check disc sequence continuity if multi-disc.
	discSeqOK := len(discs) == maxDisc
	for i, d := range discs {
		if d != i+1 {
			discSeqOK = false
		}
	}
	if len(discs) > 1 && !discSeqOK {
		findings = append(findings, Finding{
			RuleID:      RuleTrackSequenceGap,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("碟片编号不连续（检测到碟片 %v），请人工核对", discs),
			DetailTech:  fmt.Sprintf("discs=%v", discs),
		})
	}

	for _, d := range discs {
		list := byDisc[d]
		seen := map[int]string{}
		var nums []int
		maxClaimedTotal := 0
		missingNums := 0
		dupFound := false
		for _, dt := range list {
			if dt.track <= 0 {
				missingNums++
				continue
			}
			if prev, dup := seen[dt.track]; dup {
				dupFound = true
				findings = append(findings, Finding{
					RuleID:      RuleTrackSequenceGap,
					Severity:    SeverityWarn,
					AutoFix:     false,
					FileRelPath: dt.tr.FileName,
					MessageUser: fmt.Sprintf("碟 %d 存在重复曲目号 %d（%s 与 %s）", d, dt.track, prev, dt.tr.FileName),
					DetailTech:  fmt.Sprintf("disc=%d duplicate_track=%d", d, dt.track),
				})
			} else {
				seen[dt.track] = dt.tr.FileName
				nums = append(nums, dt.track)
			}
			if dt.trackTot > maxClaimedTotal {
				maxClaimedTotal = dt.trackTot
			}
		}
		sort.Ints(nums)
		seqOK := missingNums == 0 && !dupFound && len(nums) == len(list)
		for i, n := range nums {
			if n != i+1 {
				seqOK = false
			}
		}

		expectedTotal := len(list)
		if maxClaimedTotal > expectedTotal {
			expectedTotal = maxClaimedTotal
		}
		if maxClaimedTotal > len(list) {
			findings = append(findings, Finding{
				RuleID:      RuleTrackSequenceGap,
				Severity:    SeverityWarn,
				AutoFix:     false,
				MessageUser: fmt.Sprintf("碟 %d 疑似缺歌：本地 %d 首，但标签标明共 %d 首", d, len(list), maxClaimedTotal),
				DetailTech:  fmt.Sprintf("disc=%d local=%d claimed_total=%d", d, len(list), maxClaimedTotal),
			})
		} else if !seqOK && missingNums == 0 && !dupFound && len(nums) > 0 {
			findings = append(findings, Finding{
				RuleID:      RuleTrackSequenceGap,
				Severity:    SeverityWarn,
				AutoFix:     false,
				MessageUser: fmt.Sprintf("碟 %d 曲目号不连续（实际 %v，共 %d 首），疑似缺轨或跳号", d, nums, len(list)),
				DetailTech:  fmt.Sprintf("disc=%d sequence=%v", d, nums),
			})
		}

		// H-003: auto-fill missing tracktotal/disctotal when sequence is contiguous and unambiguous.
		if seqOK && (maxClaimedTotal == 0 || maxClaimedTotal == len(list)) {
			for _, dt := range list {
				fix := map[string]string{}
				var msgs []string
				if dt.trackTot == 0 {
					fix["tracktotal"] = strconv.Itoa(len(list))
					msgs = append(msgs, fmt.Sprintf("曲目总数补为 %d/%d", dt.track, len(list)))
				}
				if dt.discTot == 0 && discSeqOK && (anyHasDiscTotal || len(discs) > 1 || dt.hasDisc) {
					fix["disctotal"] = strconv.Itoa(maxDisc)
					msgs = append(msgs, fmt.Sprintf("碟片总数补为 %d/%d", dt.disc, maxDisc))
				}
				if len(fix) > 0 {
					tech := dt.rawDetail
					if tech == "" {
						tech = fmt.Sprintf("track=%d/%d disc=%d/%d", dt.track, dt.trackTot, dt.disc, dt.discTot)
					}
					findings = append(findings, Finding{
						RuleID:       RuleFillTotals,
						Severity:     SeverityWarn,
						AutoFix:      true,
						FileRelPath:  dt.tr.FileName,
						MessageUser:  fmt.Sprintf("%s 缺少总数标签，将自动补齐（%s）", dt.tr.FileName, strings.Join(msgs, "，")),
						DetailTech:   tech,
						SuggestedFix: fix,
					})
				}
			}
		}
	}
	return findings
}

func effectiveNumbers(tr TrackInput) (disc, discTot, track, trackTot int) {
	if tr.HasRawTrack {
		track = tr.RawTrackNum
		trackTot = tr.RawTrackTotal
	}
	if track == 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(tr.Tags.Track)); err == nil && n > 0 {
			track = n
		}
	}
	if trackTot == 0 {
		if t, err := strconv.Atoi(strings.TrimSpace(tr.Tags.TrackTotal)); err == nil && t > 0 {
			trackTot = t
		}
	}
	if tr.HasRawDisc {
		disc = tr.RawDiscNum
		discTot = tr.RawDiscTotal
	}
	if disc == 0 {
		if n, err := strconv.Atoi(strings.TrimSpace(tr.Tags.Disc)); err == nil && n > 0 {
			disc = n
		}
	}
	if discTot == 0 {
		if t, err := strconv.Atoi(strings.TrimSpace(tr.Tags.DiscTotal)); err == nil && t > 0 {
			discTot = t
		}
	}
	return disc, discTot, track, trackTot
}

func detectDominantArtist(tracks []TrackInput) (string, []string, bool) {
	totalWithArtist := 0
	soloCounts := map[string]int{}
	trackCounts := map[string]int{}
	displayName := map[string]string{}
	soloDisplay := map[string]bool{}
	collabSet := map[string]bool{}

	for _, tr := range tracks {
		raw := strings.TrimSpace(tr.Tags.Artist)
		if raw == "" {
			continue
		}
		totalWithArtist++
		rawKey := strings.ToLower(raw)
		soloCounts[rawKey]++
		if !soloDisplay[rawKey] {
			displayName[rawKey] = raw
			soloDisplay[rawKey] = true
		}
		for _, credit := range splitArtistCredits(raw) {
			ck := strings.ToLower(credit)
			trackCounts[ck]++
			if _, ok := displayName[ck]; !ok {
				displayName[ck] = credit
			}
		}
	}
	if totalWithArtist == 0 {
		return "", nil, false
	}

	bestKey := ""
	bestCount := 0
	secondCount := 0
	for k, cnt := range trackCounts {
		if cnt > bestCount {
			secondCount = bestCount
			bestCount = cnt
			bestKey = k
		} else if cnt > secondCount {
			secondCount = cnt
		}
	}
	if bestKey == "" || bestCount*10 < totalWithArtist*7 || bestCount <= secondCount || soloCounts[bestKey] == 0 {
		return "", nil, false
	}
	dom := displayName[bestKey]
	if strings.EqualFold(dom, "Various Artists") {
		return "", nil, false
	}

	for _, tr := range tracks {
		raw := strings.TrimSpace(tr.Tags.Artist)
		if raw != "" && strings.ToLower(raw) != bestKey {
			collabSet[raw] = true
		}
	}
	var collabs []string
	for c := range collabSet {
		collabs = append(collabs, c)
	}
	sort.Strings(collabs)
	if len(collabs) > 3 {
		collabs = append(collabs[:3], "...")
	}
	return dom, collabs, true
}

func splitArtistCredits(raw string) []string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	// Replace common collaboration separators with a uniform delimiter.
	for _, sep := range []string{"，", "、", "／", "；", ",", "/", ";", " & ", " × "} {
		s = strings.ReplaceAll(s, sep, "\x00")
	}
	lower := strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	wordSeps := []string{" featuring ", " feat. ", " feat ", " ft. ", " ft "}
	for i < len(s) {
		matched := 0
		for _, ws := range wordSeps {
			if strings.HasPrefix(lower[i:], ws) {
				matched = len(ws)
				break
			}
		}
		if matched > 0 {
			b.WriteByte('\x00')
			i += matched
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(b.String(), "\x00") {
		tok := strings.TrimSpace(part)
		if tok == "" {
			continue
		}
		lk := strings.ToLower(tok)
		if seen[lk] {
			continue
		}
		seen[lk] = true
		out = append(out, tok)
	}
	return out
}

func evaluateMetadata(tracks []TrackInput, lk *LookupSuggestion) []Finding {
	var findings []Finding
	albumSet := map[string]bool{}
	dateSet := map[string]bool{}
	aaSet := map[string]bool{}
	artistSet := map[string]bool{}
	var missingTitle, missingArtist, missingAlbum, missingTrack []string

	for _, tr := range tracks {
		if strings.TrimSpace(tr.Tags.Album) != "" {
			albumSet[strings.TrimSpace(tr.Tags.Album)] = true
		} else {
			missingAlbum = append(missingAlbum, tr.FileName)
		}
		if strings.TrimSpace(tr.Tags.Date) != "" {
			dateSet[strings.TrimSpace(tr.Tags.Date)] = true
		}
		if strings.TrimSpace(tr.Tags.AlbumArtist) != "" {
			aaSet[strings.TrimSpace(tr.Tags.AlbumArtist)] = true
		}
		if strings.TrimSpace(tr.Tags.Artist) != "" {
			artistSet[strings.TrimSpace(tr.Tags.Artist)] = true
		} else {
			missingArtist = append(missingArtist, tr.FileName)
		}
		if strings.TrimSpace(tr.Tags.Title) == "" {
			missingTitle = append(missingTitle, tr.FileName)
		}
		_, _, tnum, _ := effectiveNumbers(tr)
		if tnum <= 0 {
			missingTrack = append(missingTrack, tr.FileName)
		}
	}

	// H-103: album-level missing date / album_artist.
	var albumMissing []string
	if len(dateSet) == 0 {
		albumMissing = append(albumMissing, "年份")
	}
	if len(aaSet) == 0 {
		albumMissing = append(albumMissing, "专辑艺人")
	}
	if len(albumMissing) > 0 {
		var hint string
		var suggested map[string]string
		switch {
		case lk != nil && lk.Status == "unique":
			var parts []string
			suggested = map[string]string{"source": lk.Provider}
			if len(aaSet) == 0 && lk.ArtistName != "" {
				parts = append(parts, "专辑艺人="+lk.ArtistName)
				suggested["album_artist"] = lk.ArtistName
			}
			if len(dateSet) == 0 && lk.ReleaseYear > 0 {
				y := strconv.Itoa(lk.ReleaseYear)
				parts = append(parts, "年份="+y)
				suggested["year"] = y
			}
			if len(parts) > 0 {
				hint = fmt.Sprintf(" → 建议值：%s（来源：%s，待确认版次）", strings.Join(parts, "  "), lookupProviderLabel(lk.Provider))
			}
		case lk != nil && lk.Status == "ambiguous":
			hint = fmt.Sprintf("（%s 命中 %d 个候选版本，需人工确认）", lookupProviderLabel(lk.Provider), lk.CandidateCount)
		case len(aaSet) == 0 && len(artistSet) == 1:
			for a := range artistSet {
				hint = fmt.Sprintf("（可参考单曲歌手: %s）", a)
			}
		case len(aaSet) == 0 && len(artistSet) > 1:
			if dom, collabs, ok := detectDominantArtist(tracks); ok {
				hint = fmt.Sprintf("（主歌手疑似 %s，含合作曲目: %s；请用 --album-artist 确认）", dom, strings.Join(collabs, " / "))
			} else {
				hint = "（存在多位歌手，可能是合辑 Various Artists；请用 --album-artist 确认）"
			}
		}
		findings = append(findings, Finding{
			RuleID:       RuleMissingMetadata,
			Severity:     SeverityWarn,
			AutoFix:      false,
			MessageUser:  fmt.Sprintf("缺少%s%s", strings.Join(albumMissing, "和"), hint),
			DetailTech:   "missing_album_fields=" + strings.Join(albumMissing, ","),
			SuggestedFix: suggested,
		})
	}
	if len(missingTitle) > 0 {
		findings = append(findings, Finding{
			RuleID:      RuleMissingMetadata,
			Severity:    SeverityWarn,
			AutoFix:     false,
			FileRelPath: missingTitle[0],
			MessageUser: fmt.Sprintf("%d 首曲目缺少曲名标签", len(missingTitle)),
			DetailTech:  "missing_title=" + strings.Join(missingTitle, ","),
		})
	}
	if len(missingArtist) > 0 {
		findings = append(findings, Finding{
			RuleID:      RuleMissingMetadata,
			Severity:    SeverityWarn,
			AutoFix:     false,
			FileRelPath: missingArtist[0],
			MessageUser: fmt.Sprintf("%d 首曲目缺少歌手标签", len(missingArtist)),
			DetailTech:  "missing_artist=" + strings.Join(missingArtist, ","),
		})
	}
	if len(missingAlbum) > 0 {
		findings = append(findings, Finding{
			RuleID:      RuleMissingMetadata,
			Severity:    SeverityWarn,
			AutoFix:     false,
			FileRelPath: missingAlbum[0],
			MessageUser: fmt.Sprintf("%d 首曲目缺少专辑名标签", len(missingAlbum)),
			DetailTech:  "missing_album=" + strings.Join(missingAlbum, ","),
		})
	}
	if len(missingTrack) > 0 {
		findings = append(findings, Finding{
			RuleID:      RuleMissingMetadata,
			Severity:    SeverityWarn,
			AutoFix:     false,
			FileRelPath: missingTrack[0],
			MessageUser: fmt.Sprintf("%d 首曲目缺少曲目号标签", len(missingTrack)),
			DetailTech:  "missing_track=" + strings.Join(missingTrack, ","),
		})
	}

	// H-104: conflicting album-level tags across tracks.
	if len(albumSet) > 1 {
		vals := sortedKeys(albumSet)
		findings = append(findings, Finding{
			RuleID:      RuleTagConflict,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("曲目间专辑名不一致: %s", strings.Join(vals, " / ")),
			DetailTech:  "distinct_albums=" + strings.Join(vals, "|"),
		})
	}
	if len(dateSet) > 1 {
		vals := sortedKeys(dateSet)
		findings = append(findings, Finding{
			RuleID:      RuleTagConflict,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("曲目间发行日期不一致: %s", strings.Join(vals, " / ")),
			DetailTech:  "distinct_dates=" + strings.Join(vals, "|"),
		})
	}
	if len(aaSet) > 1 {
		vals := sortedKeys(aaSet)
		findings = append(findings, Finding{
			RuleID:      RuleTagConflict,
			Severity:    SeverityWarn,
			AutoFix:     false,
			MessageUser: fmt.Sprintf("曲目间专辑艺人不一致: %s", strings.Join(vals, " / ")),
			DetailTech:  "distinct_album_artists=" + strings.Join(vals, "|"),
		})
	}
	return findings
}

func evaluateEntries(entries []EntryInput, tracks []TrackInput, trackStems map[string]string) []Finding {
	hasCue := false
	hasAPE := false
	for _, e := range entries {
		if strings.ToLower(path.Ext(e.FileName)) == ".cue" {
			hasCue = true
		}
	}
	for _, tr := range tracks {
		if strings.ToLower(tr.Ext) == ".ape" {
			hasAPE = true
		}
	}
	singleTrackImage := hasCue && (hasAPE || len(tracks) == 1)

	var findings []Finding
	for _, e := range entries {
		if IsSystemJunk(e.FileName) {
			findings = append(findings, Finding{
				RuleID:      RuleSystemJunk,
				Severity:    SeverityInfo,
				AutoFix:     true,
				FileRelPath: e.FileName,
				MessageUser: fmt.Sprintf("已忽略系统垃圾文件: %s", e.FileName),
				DetailTech:  "system junk ignored",
			})
			continue
		}
		if e.IsSymlink {
			findings = append(findings, Finding{
				RuleID:      RuleUnsafeOrCollide,
				Severity:    SeverityError,
				AutoFix:     false,
				FileRelPath: e.FileName,
				MessageUser: fmt.Sprintf("检测到符号链接（安全阻断，不跟随）: %s", e.FileName),
				DetailTech:  "symlink rejected",
			})
			continue
		}
		if e.IsDir {
			if strings.EqualFold(e.FileName, "Booklet") {
				// Legitimate archive booklet attachment directory.
				continue
			}
			findings = append(findings, Finding{
				RuleID:      RuleUnknownFile,
				Severity:    SeverityWarn,
				AutoFix:     false,
				FileRelPath: e.FileName,
				MessageUser: fmt.Sprintf("发现子目录（需确认是否归入附件或跳过）: %s", e.FileName),
				DetailTech:  "nested directory (scan is non-recursive)",
			})
			continue
		}
		if strings.EqualFold(e.FileName, "tidy-manifest.json") {
			// MusicLib's own archive manifest metadata file.
			continue
		}
		ext := strings.ToLower(path.Ext(e.FileName))
		switch ext {
		case ".lrc":
			lrcRel := e.RelPath
			if lrcRel == "" {
				lrcRel = e.FileName
			}
			match, ok := trackStems[strings.ToLower(stemOf(lrcRel))]
			if !ok {
				match, ok = trackStems[strings.ToLower(stemOf(e.FileName))]
			}
			if ok {
				findings = append(findings, Finding{
					RuleID:       RuleSidecarLRC,
					Severity:     SeverityInfo,
					AutoFix:      true,
					FileRelPath:  lrcRel,
					MessageUser:  fmt.Sprintf("同步歌词 %s 将与对应曲目 %s 同目录、同基名放置（不进 Booklet/）", lrcRel, match),
					DetailTech:   "matched_track=" + match,
					SuggestedFix: map[string]string{"destination": "same_dir_as_track", "track": match},
				})
			} else {
				findings = append(findings, Finding{
					RuleID:      RuleUnknownFile,
					Severity:    SeverityWarn,
					AutoFix:     false,
					FileRelPath: lrcRel,
					MessageUser: fmt.Sprintf("孤立歌词文件（未匹配到同基名曲目）: %s，请决定归入 Booklet/ 或跳过", lrcRel),
					DetailTech:  "orphan .lrc",
				})
			}
		case ".cue":
			if singleTrackImage {
				findings = append(findings, Finding{
					RuleID:      RuleSingleFileImage,
					Severity:    SeverityWarn,
					AutoFix:     false,
					FileRelPath: e.FileName,
					MessageUser: fmt.Sprintf("检测到整轨镜像（CUE: %s），建议跳过并留给 B5 拆轨", e.FileName),
					DetailTech:  fmt.Sprintf("cue=%s track_count=%d has_ape=%v", e.FileName, len(tracks), hasAPE),
				})
			} else {
				findings = append(findings, Finding{
					RuleID:       RuleBookletAttach,
					Severity:     SeverityInfo,
					AutoFix:      true,
					FileRelPath:  e.FileName,
					MessageUser:  fmt.Sprintf("附件 %s 将归拢至 Booklet/", e.FileName),
					DetailTech:   "booklet attachment (.cue)",
					SuggestedFix: map[string]string{"destination": "Booklet/" + e.FileName},
				})
			}
		case ".pdf", ".log", ".zip", ".jpg", ".jpeg", ".png", ".webp", ".tiff", ".bmp":
			findings = append(findings, Finding{
				RuleID:       RuleBookletAttach,
				Severity:     SeverityInfo,
				AutoFix:      true,
				FileRelPath:  e.FileName,
				MessageUser:  fmt.Sprintf("附件 %s 将归拢至 Booklet/", e.FileName),
				DetailTech:   "booklet attachment (" + ext + ")",
				SuggestedFix: map[string]string{"destination": "Booklet/" + e.FileName},
			})
		default:
			findings = append(findings, Finding{
				RuleID:      RuleUnknownFile,
				Severity:    SeverityWarn,
				AutoFix:     false,
				FileRelPath: e.FileName,
				MessageUser: fmt.Sprintf("未知杂项文件: %s，请决定归入 Booklet/ 或跳过", e.FileName),
				DetailTech:  "unknown extension " + ext,
			})
		}
	}
	return findings
}

func lookupProviderLabel(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "musicbrainz":
		return "MusicBrainz"
	default:
		return "Apple"
	}
}

func pickBestCover(covers []CoverFileInput) CoverFileInput {
	best := covers[0]
	for _, c := range covers[1:] {
		bestPx := best.Info.Width * best.Info.Height
		cPx := c.Info.Width * c.Info.Height
		if cPx > bestPx {
			best = c
			continue
		}
		if cPx == bestPx && c.Info.SizeBytes > best.Info.SizeBytes {
			best = c
			continue
		}
		if cPx == bestPx && c.Info.SizeBytes == best.Info.SizeBytes && strings.ToLower(c.FileName) < strings.ToLower(best.FileName) {
			best = c
		}
	}
	return best
}

func stemOf(name string) string {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return name
	}
	return name[:dot]
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sortFindings(fs []Finding) {
	sevRank := func(s string) int {
		switch s {
		case SeverityError:
			return 0
		case SeverityWarn:
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(fs, func(i, j int) bool {
		if sevRank(fs[i].Severity) != sevRank(fs[j].Severity) {
			return sevRank(fs[i].Severity) < sevRank(fs[j].Severity)
		}
		if fs[i].RuleID != fs[j].RuleID {
			return fs[i].RuleID < fs[j].RuleID
		}
		return fs[i].FileRelPath < fs[j].FileRelPath
	})
}
