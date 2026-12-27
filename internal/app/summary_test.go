package app

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/branches/archive"
	"github.com/Miro-san/musiclib/internal/core"
)

type summaryFakeCatalog struct {
	artists  map[string]core.ArtistLookup
	releases map[string]core.ReleaseLookup
}

func (f *summaryFakeCatalog) LookupArtist(_ context.Context, name string) (core.ArtistLookup, error) {
	if l, ok := f.artists[name]; ok {
		return l, nil
	}
	return core.ArtistLookup{}, nil
}

func (f *summaryFakeCatalog) LookupRelease(_ context.Context, title, artistID string) (core.ReleaseLookup, error) {
	if l, ok := f.releases[title+"\x00"+artistID]; ok {
		return l, nil
	}
	return core.ReleaseLookup{}, nil
}

func summaryMakeTrack(dir, name, ext, title, artist, album, date, trackNo, total string) core.TrackCandidate {
	raw := map[string]string{
		"title": title, "artist": artist, "album": album, "track": trackNo, "date": date,
	}
	if total != "" {
		raw["track"] = trackNo + "/" + total
	}
	if album != "" {
		raw["album_artist"] = album
	}
	raw["disc"] = "1/1"
	tags := core.NormalizeTags(raw)
	return core.TrackCandidate{
		FileName:      name,
		Path:          filepath.Join(dir, name),
		Ext:           ext,
		SizeBytes:     1234,
		Tags:          tags,
		RawTags:       raw,
		MissingFields: core.MissingFirstBatch(tags),
	}
}

func summaryBaseAlbum() core.AlbumCandidate {
	dir := "/albums/zaixiangxiang"
	tracks := []core.TrackCandidate{
		summaryMakeTrack(dir, "01. 雨 (Intro).m4a", ".m4a", "雨 (Intro)", "宋冬野", "再想想", "2026-06-29", "1", "11"),
		summaryMakeTrack(dir, "02. 與我交談.m4a", ".m4a", "與我交談", "宋冬野", "再想想", "2026-06-29", "2", "11"),
	}
	return core.AlbumCandidate{
		Dir:        dir,
		Covers:     []string{"cover.jpg"},
		CoverSizes: map[string]int64{"cover.jpg": 3},
		Tracks:     tracks,
		Skipped: []core.SkippedFile{
			{FileName: "再想想 歌词文件.zip", Reason: "not an audio or cover file"},
		},
	}
}

func summaryBaseInput(album core.AlbumCandidate) archive.ProposalInput {
	hashes := map[string]string{}
	for _, tr := range album.Tracks {
		hashes[tr.Path] = strings.Repeat("a", 64)
	}
	for _, c := range album.Covers {
		hashes[filepath.Join(album.Dir, c)] = strings.Repeat("b", 64)
	}
	return archive.ProposalInput{
		Album:       album,
		FileHashes:  hashes,
		ArchiveRoot: "~/music-samples/archive-out",
		Options:     archive.DefaultNamingOptions(),
	}
}

func TestRenderPlanSummarySectionsAndDeterminism(t *testing.T) {
	p, err := archive.BuildProposal(context.Background(), summaryBaseInput(summaryBaseAlbum()), &summaryFakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	s1 := RenderPlanSummary(p)
	s2 := RenderPlanSummary(p)
	if s1 != s2 {
		t.Fatal("RenderPlanSummary is not deterministic")
	}
	for _, want := range []string{
		"MusicLib 提案 prp_", "可批准（ready_for_approval）",
		"专辑: 再想想", "歌手: 宋冬野", "发行年: 2026", "日期: 2026-06-29",
		"身份识别:", "- 歌手「宋冬野」: 待新建候选（不自动确认）",
		"- 发行物「再想想」: 未查库（Artist 未唯一匹配，发行物身份待定）",
		"汇总: 源文件 3（音频 2 ／ 封面 1）｜ 曲目 2 ｜ 待新建歌手 1 ｜ 待新建发行物 未查库（Artist 未唯一匹配） ｜ 冲突 0 ｜ 待确认问题 0",
		"逐文件审阅（2）:", "[01] 01. 雨 (Intro).m4a → 宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a",
		"源文件: ", "SHA-256: aaaaaaaaaaaa…（完整值见提案 JSON）", "状态: 待新建候选（不自动确认）",
		"拟写标签（仅归档副本；白名单 5 项；原值 → 拟写值）:",
		"Title: 雨 (Intro)（无变化）", "Track: 1/11（无变化）",
		"其他标签原样保留（2 项）: album_artist, disc",
		"冲突（0）:", "待确认事项（0）:",
		"跳过文件（1）:", "再想想 歌词文件.zip：非音频或封面文件（未纳入整理）",
		"musiclib apply --plan <提案文件> --approve --confirm-hash " + p.RequestHash,
	} {
		if !strings.Contains(s1, want) {
			t.Fatalf("summary missing %q:\n%s", want, s1)
		}
	}
	for _, banned := range []string{"local tag artist", "local tags have no", "album-level title+artist", "matched existing release", "manual choice recorded", "首文件", "等待 D10 决策"} {
		if strings.Contains(s1, banned) {
			t.Fatalf("summary contains English/unexpected text %q:\n%s", banned, s1)
		}
	}
	nonZip := summaryBaseAlbum()
	nonZip.Skipped = []core.SkippedFile{{FileName: "notes.txt", Reason: "not an audio or cover file"}}
	pnNonZip, err := archive.BuildProposal(context.Background(), summaryBaseInput(nonZip), &summaryFakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal non-zip: %v", err)
	}
	sNonZip := RenderPlanSummary(pnNonZip)
	if strings.Contains(sNonZip, "歌词压缩包") || !strings.Contains(sNonZip, "notes.txt：非音频或封面文件（未纳入整理）") {
		t.Fatalf("P3-7 non-zip skipped file mislabeled:\n%s", sNonZip)
	}
	dirty := p
	dirty.Tracks = append([]archive.TrackProposal(nil), p.Tracks...)
	dirty.Tracks[0].FileName = "01.\x1b[31m坏\n名.m4a"
	dirty.Tracks[0].TagWrites = append([]archive.TagWrite(nil), p.Tracks[0].TagWrites...)
	dirty.Tracks[0].TagWrites[0].PlannedValue = "A\nB"
	dirtySummary := RenderPlanSummary(dirty)
	if strings.Contains(dirtySummary, "\x1b") || strings.Contains(dirtySummary, "A\nB") {
		t.Fatalf("control characters not sanitized:\n%s", dirtySummary)
	}
	if !strings.Contains(dirtySummary, "01. [31m坏 名.m4a") {
		t.Fatalf("sanitized file name not shown as single line:\n%s", dirtySummary)
	}

	in := summaryBaseInput(summaryBaseAlbum())
	in.Album.Tracks[0].Tags.Album = ""
	in.Album.Tracks[0].RawTags["album"] = ""
	in.Album.Tracks[0].MissingFields = core.MissingFirstBatch(in.Album.Tracks[0].Tags)
	in.Album.Tracks[1].Tags.Title = ""
	in.Album.Tracks[1].RawTags["title"] = ""
	in.Album.Tracks[1].MissingFields = core.MissingFirstBatch(in.Album.Tracks[1].Tags)
	pn, err := archive.BuildProposal(context.Background(), in, &summaryFakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal needs_review: %v", err)
	}
	sn := RenderPlanSummary(pn)
	if !strings.Contains(sn, "需人工确认（needs_review，暂不可 apply）") || !strings.Contains(sn, "当前提案不可 apply") {
		t.Fatalf("needs_review summary missing warnings:\n%s", sn)
	}
	if strings.Contains(sn, "--confirm-hash "+pn.RequestHash) {
		t.Fatalf("needs_review summary must not suggest apply:\n%s", sn)
	}
}
