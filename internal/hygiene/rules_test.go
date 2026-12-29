package hygiene

import (
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

func hasRule(fs []Finding, ruleID string) (Finding, bool) {
	for _, f := range fs {
		if f.RuleID == ruleID {
			return f, true
		}
	}
	return Finding{}, false
}

func TestEvaluateAllRuleIDs(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "TestAlbum"},
		Covers: []CoverFileInput{
			{FileName: "folder.jpg", Info: CoverInfo{Width: 600, Height: 600, SizeBytes: 1000}},
			{FileName: "cover.jpg", Info: CoverInfo{Width: 3000, Height: 3000, SizeBytes: 5000}},
		},
		Tracks: []TrackInput{
			{
				FileName: "01:bad.flac", Ext: ".flac", SizeBytes: 100, SHA256: strings.Repeat("a", 64),
				Tags:        core.Tags{Title: "A", Artist: "Singer", Album: "Alb1", Track: "1"},
				HasRawTrack: true, RawTrackNum: 1, RawTrackTotal: 0,
				EmbeddedCovers: []CoverInfo{{Width: 1200, Height: 1200, Progressive: true, PixelFormat: "yuvj444p"}},
			},
			{
				FileName: "02.flac", Ext: ".flac", SizeBytes: 100, SHA256: strings.Repeat("b", 64),
				Tags:        core.Tags{Title: "B", Artist: "Singer", Album: "Alb2", Track: "2", TrackTotal: "2"},
				HasRawTrack: true, RawTrackNum: 2, RawTrackTotal: 2,
				DecodeError: "corrupt frame",
			},
		},
		Entries: []EntryInput{
			{FileName: ".DS_Store", IsRegular: true},
			{FileName: "01:bad.lrc", IsRegular: true},
			{FileName: "orphan.lrc", IsRegular: true},
			{FileName: "lyrics.zip", IsRegular: true},
			{FileName: "album.cue", IsRegular: true},
			{FileName: "link.flac", IsSymlink: true},
		},
	}

	cfg := DefaultConfig()
	cfg.SanitizeFileName = func(name string, maxBytes int) (string, bool, []string) {
		if strings.Contains(name, ":") {
			return strings.ReplaceAll(name, ":", "_"), true, []string{"illegal_chars"}
		}
		return name, false, nil
	}

	rep := Evaluate(LogicalRef{RootID: "inbox"}, []string{".DS_Store"}, nil, []AlbumInput{alb}, cfg, map[string]string{"rawmeta": "builtin/v1"}, "2026-12-27T00:00:00Z")
	if rep.SchemaVersion != SchemaVersion {
		t.Fatalf("schema_version = %q", rep.SchemaVersion)
	}
	fs := rep.Albums[0].Findings
	for _, want := range []string{
		RuleSystemJunk, RuleFileNameSanitize, RuleFillTotals, RuleDedupCovers,
		RuleResizeCover, RuleYUVJ444PInfo, RuleSidecarLRC, RuleBookletAttach,
		RuleAudioCorrupt, RuleMissingMetadata, RuleTagConflict, RuleUnknownFile, RuleUnsafeOrCollide,
	} {
		if _, ok := hasRule(fs, want); !ok {
			t.Errorf("missing expected rule %s in findings: %+v", want, fs)
		}
	}
	// Verify .lrc goes beside track, NOT Booklet/.
	if f, ok := hasRule(fs, RuleSidecarLRC); !ok || f.SuggestedFix["destination"] != "same_dir_as_track" {
		t.Fatalf("H-008 finding wrong: %+v", f)
	}
	// Verify Booklet/ attachment is lyrics.zip.
	if f, ok := hasRule(fs, RuleBookletAttach); !ok || !strings.HasPrefix(f.SuggestedFix["destination"], "Booklet/") {
		t.Fatalf("H-009 finding wrong: %+v", f)
	}
}

func TestExtractCoverAndSingleFileImageAndGap(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "APEAlbum"},
		Tracks: []TrackInput{
			{
				FileName: "full.ape", Ext: ".ape", SizeBytes: 500, SHA256: strings.Repeat("c", 64),
				Tags:           core.Tags{Title: "Full", Artist: "A", Album: "B", Date: "2020", AlbumArtist: "A", Track: "1", TrackTotal: "10"},
				EmbeddedCovers: []CoverInfo{{Width: 500, Height: 500}},
			},
		},
		Entries: []EntryInput{
			{FileName: "full.cue", IsRegular: true},
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{alb}, DefaultConfig(), nil, "2026-12-27T00:00:00Z")
	fs := rep.Albums[0].Findings
	for _, want := range []string{RuleExtractCover, RuleSingleFileImage, RuleTrackSequenceGap} {
		if _, ok := hasRule(fs, want); !ok {
			t.Errorf("missing expected rule %s in %+v", want, fs)
		}
	}
}

func TestFLACTrailingDataRule(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "TrailingAlbum"},
		Tracks: []TrackInput{
			{
				FileName: "01.flac", Ext: ".flac", SizeBytes: 500, SHA256: strings.Repeat("d", 64),
				Tags:        core.Tags{Title: "T", Artist: "A", Album: "B", Date: "2020", AlbumArtist: "A", Track: "1", TrackTotal: "1"},
				HasRawTrack: true, RawTrackNum: 1, RawTrackTotal: 1,
				FLACTrailingData:   "QMCI/APETAGEX",
				FLACTrailingDetail: "invalid sync code at EOF",
			},
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{alb}, DefaultConfig(), nil, "2026-12-27T00:00:00Z")
	fs := rep.Albums[0].Findings
	f, ok := hasRule(fs, RuleFLACTrailingData)
	if !ok {
		t.Fatalf("missing H-010 finding: %+v", fs)
	}
	if f.Severity != SeverityWarn || !f.AutoFix {
		t.Fatalf("H-010 severity/autofix = (%s, %v), want (warn, true)", f.Severity, f.AutoFix)
	}
	if !strings.Contains(f.DetailTech, "raw_err=invalid sync code at EOF") {
		t.Fatalf("H-010 missing raw_err detail: %q", f.DetailTech)
	}
	if _, hasErr := hasRule(fs, RuleAudioCorrupt); hasErr {
		t.Fatalf("unexpected H-101 when H-010 verified bit-perfect: %+v", fs)
	}
}

func TestSuspectQualityRuleH108(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "FakeLossless"},
		Tracks: []TrackInput{
			{
				FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "a",
				Tags:                 core.Tags{Title: "T1", Artist: "A", Album: "B", Date: "2020", AlbumArtist: "A", Track: "1", TrackTotal: "3"},
				QualitySuspectReason: "spectral_cutoff", QualityCutoffHz: 18000, QualityDropDB: 58.2,
			},
			{
				FileName: "02.flac", Ext: ".flac", SizeBytes: 100, SHA256: "b",
				Tags:                 core.Tags{Title: "T2", Artist: "A", Album: "B", Date: "2020", AlbumArtist: "A", Track: "2", TrackTotal: "3"},
				QualitySuspectReason: "upsampled_hires", QualityCutoffHz: 22050, QualityDropDB: 40.0,
			},
			{
				FileName: "03.flac", Ext: ".flac", SizeBytes: 100, SHA256: "c",
				Tags:                 core.Tags{Title: "T3", Artist: "A", Album: "B", Date: "2020", AlbumArtist: "A", Track: "3", TrackTotal: "3"},
				QualitySuspectReason: "zero_padded_24bit",
			},
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{alb}, DefaultConfig(), nil, "2026-12-27T00:00:00Z")
	count := 0
	for _, f := range rep.Albums[0].Findings {
		if f.RuleID == RuleSuspectQuality {
			if f.Severity != SeverityWarn || f.AutoFix {
				t.Fatalf("H-108 wrong severity/autofix: %+v", f)
			}
			count++
		}
	}
	if count != 3 {
		t.Fatalf("H-108 count = %d, want 3: %+v", count, rep.Albums[0].Findings)
	}
	for _, f := range rep.Albums[0].Findings {
		if f.RuleID == RuleSuspectQuality && f.FileRelPath == "02.flac" {
			if strings.Contains(f.MessageUser, "伪 Hi-Res") || !strings.Contains(f.MessageUser, "原始录音高频本就有限") {
				t.Fatalf("upsampled_hires message should be restrained: %q", f.MessageUser)
			}
		}
	}
}

func TestLookupSuggestionEnrichesH103AndH102(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "SheSays"},
		Tracks: []TrackInput{
			{
				FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "a",
				Tags: core.Tags{Title: "她说", Artist: "林俊杰", Album: "她说", Track: "1", TrackTotal: "1"},
			},
		},
		Lookup: &LookupSuggestion{
			Provider: "apple", Status: "unique", ArtistName: "林俊杰", AlbumName: "她说 概念自选辑",
			ReleaseYear: 2010, TrackCount: 14, CollectionID: 42,
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{alb}, DefaultConfig(), nil, "2026-12-28T00:00:00Z")
	fs := rep.Albums[0].Findings
	f103, ok := hasRule(fs, RuleMissingMetadata)
	if !ok || !strings.Contains(f103.MessageUser, "建议值：专辑艺人=林俊杰  年份=2010") || f103.SuggestedFix["year"] != "2010" {
		t.Fatalf("H-103 not enriched with lookup suggestion: %+v", f103)
	}
	f102, ok := hasRule(fs, RuleTrackSequenceGap)
	if !ok || !strings.Contains(f102.MessageUser, "本地 1 首 vs Apple 参考 14 首") {
		t.Fatalf("H-102 official track count mismatch missing: %+v", fs)
	}
}

func TestAlbumFingerprintSensitiveToChanges(t *testing.T) {
	base := []TrackInput{
		{FileName: "01.flac", RelPath: "01.flac", SizeBytes: 100, SHA256: "aaa"},
		{FileName: "02.flac", RelPath: "02.flac", SizeBytes: 200, SHA256: "bbb"},
	}
	reordered := []TrackInput{base[1], base[0]}
	if ComputeAlbumFingerprint(base) != ComputeAlbumFingerprint(reordered) {
		t.Fatal("fingerprint must be order-independent")
	}
	modified := []TrackInput{
		{FileName: "01.flac", RelPath: "01.flac", SizeBytes: 100, SHA256: "ccc"},
		base[1],
	}
	if ComputeAlbumFingerprint(base) == ComputeAlbumFingerprint(modified) {
		t.Fatal("fingerprint did not change when file SHA-256 changed")
	}
	renamed := []TrackInput{
		{FileName: "01_new.flac", RelPath: "01_new.flac", SizeBytes: 100, SHA256: "aaa"},
		base[1],
	}
	if ComputeAlbumFingerprint(base) == ComputeAlbumFingerprint(renamed) {
		t.Fatal("fingerprint did not change when file name changed")
	}
}

func TestMetadataJunkThreeTierH011AndPrivacyH109(t *testing.T) {
	alb := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "JunkTest"},
		Tracks: []TrackInput{
			{
				FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "a",
				Tags:        core.Tags{Title: "www.com", Artist: "Singer", Album: "Alb", Date: "0000", AlbumArtist: "Singer", Track: "1", TrackTotal: "2"},
				HasRawTrack: true, RawTrackNum: 1, RawTrackTotal: 2,
				FLACLeadingTag: "ID3v2",
				RawTags: map[string]string{
					"TITLE":                 "www.com",
					"ARTIST":                "Singer",
					"ISRC":                  "TWA219913801",
					"UPC":                   "190295574086",
					"ITUNESALBUMID":         "1416149926",
					"LABEL":                 "Gold Typhoon",
					"COPYRIGHT":             "℗ 1997 Gold Typhoon Music Co. Ltd.",
					"iTunSMPB":              "00000000 00000840 00000338",
					"iTunNORM":              "0000041C",
					"REPLAYGAIN_TRACK_GAIN": "-6.2 dB",
					"DATE":                  "0000",
					"C":                     "This Hi-res. music track is downloaded from Sony Select, and sales in mainland China only.",
					"QBZ:TID":               "179901764",
					"COMMENT":               "163 key(Don't modify):L64FU3W4YxX3ZFTmbZ+8",
					"DESCRIPTION":           "关注微信公众号免费下载无损音乐",
					"CUSTOM_NOTE":           "kept-tier3",
				},
			},
			{
				FileName: "02.m4a", Ext: ".m4a", SizeBytes: 100, SHA256: "b",
				Tags:        core.Tags{Title: "別", Artist: "宋冬野", Album: "再想想", Date: "2026-06-29", AlbumArtist: "宋冬野", Track: "2", TrackTotal: "2"},
				HasRawTrack: true, RawTrackNum: 2, RawTrackTotal: 2,
				PrivacyAtoms: []string{"apID", "ownr"},
				RawTags: map[string]string{
					"title":     "別",
					"comment":   "AM JP Kick",
					"copyright": "QQ音乐",
					"BAD_EMPTY": "   ",
					"BAD_NUL":   "abc\x00def",
				},
			},
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{alb}, DefaultConfig(), nil, "2026-12-28T00:00:00Z")
	fs := rep.Albums[0].Findings

	f10, ok := hasRule(fs, RuleFLACTrailingData)
	if !ok || !strings.Contains(f10.MessageUser, "ID3v2") {
		t.Fatalf("H-010 should report leading ID3v2: %+v", f10)
	}
	f11, ok := hasRule(fs, RuleMetadataJunk)
	if !ok || f11.Severity != SeverityWarn || !f11.AutoFix {
		t.Fatalf("missing or wrong H-011 finding: %+v", fs)
	}
	del := f11.SuggestedFix["delete_tags"]
	for _, want := range []string{"c", "qbz:tid", "comment", "description", "copyright", "date", "bad_empty", "bad_nul"} {
		if !strings.Contains(","+del+",", ","+want+",") {
			t.Errorf("H-011 delete_tags missing %q: %q", want, del)
		}
	}
	for _, protect := range []string{"title", "artist", "isrc", "upc", "itunesalbumid", "label", "itunsmpb", "itunnorm", "replaygain_track_gain", "custom_note"} {
		if strings.Contains(","+del+",", ","+protect+",") {
			t.Errorf("H-011 falsely flagged protected/tier-3 tag %q: %q", protect, del)
		}
	}

	f109, ok := hasRule(fs, RulePrivacyMetadata)
	if !ok || f109.Severity != SeverityWarn || f109.AutoFix {
		t.Fatalf("missing or wrong H-109 finding: %+v", fs)
	}
	if !strings.Contains(f109.MessageUser, "apID, ownr") {
		t.Fatalf("H-109 message missing atom names: %q", f109.MessageUser)
	}

	cleanMatches := ClassifyJunkTags(map[string]string{
		"TITLE":     "www.com",
		"COMMENT":   "Live in Tokyo 1998",
		"COPYRIGHT": "℗ 1997 Gold Typhoon Music Co. Ltd.",
		"ISRC":      "TWC219701001",
	})
	if len(cleanMatches) != 0 {
		t.Fatalf("unexpected false positives: %+v", cleanMatches)
	}
}

func TestH103DominantArtistHint(t *testing.T) {
	soloCollab := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "shesays"},
		Tracks: []TrackInput{
			{FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "1", Tags: core.Tags{Title: "T1", Artist: "林俊杰", Album: "她说", Date: "2010", Track: "1", TrackTotal: "4"}},
			{FileName: "02.flac", Ext: ".flac", SizeBytes: 100, SHA256: "2", Tags: core.Tags{Title: "T2", Artist: "林俊杰", Album: "她说", Date: "2010", Track: "2", TrackTotal: "4"}},
			{FileName: "03.flac", Ext: ".flac", SizeBytes: 100, SHA256: "3", Tags: core.Tags{Title: "T3", Artist: "林俊杰", Album: "她说", Date: "2010", Track: "3", TrackTotal: "4"}},
			{FileName: "04.flac", Ext: ".flac", SizeBytes: 100, SHA256: "4", Tags: core.Tags{Title: "T4", Artist: "林俊杰,张韶涵", Album: "她说", Date: "2010", Track: "4", TrackTotal: "4"}},
		},
	}
	rep := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{soloCollab}, DefaultConfig(), nil, "2026-12-29T00:00:00Z")
	f103, ok := hasRule(rep.Albums[0].Findings, RuleMissingMetadata)
	if !ok || !strings.Contains(f103.MessageUser, "主歌手疑似 林俊杰") || !strings.Contains(f103.MessageUser, "林俊杰,张韶涵") {
		t.Fatalf("expected dominant artist hint for collab album, got: %+v", f103)
	}

	comp := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "va"},
		Tracks: []TrackInput{
			{FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "1", Tags: core.Tags{Title: "T1", Artist: "Alice", Album: "VA", Date: "2020", Track: "1", TrackTotal: "3"}},
			{FileName: "02.flac", Ext: ".flac", SizeBytes: 100, SHA256: "2", Tags: core.Tags{Title: "T2", Artist: "Bob", Album: "VA", Date: "2020", Track: "2", TrackTotal: "3"}},
			{FileName: "03.flac", Ext: ".flac", SizeBytes: 100, SHA256: "3", Tags: core.Tags{Title: "T3", Artist: "Carol", Album: "VA", Date: "2020", Track: "3", TrackTotal: "3"}},
		},
	}
	repComp := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{comp}, DefaultConfig(), nil, "2026-12-29T00:00:00Z")
	fc, ok := hasRule(repComp.Albums[0].Findings, RuleMissingMetadata)
	if !ok || !strings.Contains(fc.MessageUser, "可能是合辑 Various Artists") || !strings.Contains(fc.MessageUser, "--album-artist") {
		t.Fatalf("expected Various Artists confirmation hint, got: %+v", fc)
	}

	duet := AlbumInput{
		AlbumRef: LogicalRef{RootID: "inbox", RelPath: "duet"},
		Tracks: []TrackInput{
			{FileName: "01.flac", Ext: ".flac", SizeBytes: 100, SHA256: "1", Tags: core.Tags{Title: "T1", Artist: "Simon & Garfunkel", Album: "D", Date: "1970", Track: "1", TrackTotal: "2"}},
			{FileName: "02.flac", Ext: ".flac", SizeBytes: 100, SHA256: "2", Tags: core.Tags{Title: "T2", Artist: "Simon & Garfunkel feat. Guest", Album: "D", Date: "1970", Track: "2", TrackTotal: "2"}},
		},
	}
	repDuet := Evaluate(LogicalRef{RootID: "inbox"}, nil, nil, []AlbumInput{duet}, DefaultConfig(), nil, "2026-12-29T00:00:00Z")
	fd, ok := hasRule(repDuet.Albums[0].Findings, RuleMissingMetadata)
	if !ok || strings.Contains(fd.MessageUser, "主歌手疑似 Simon") {
		t.Fatalf("duet tie must not falsely suggest one member: %+v", fd)
	}
}
