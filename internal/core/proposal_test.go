package core

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

type fakeCatalog struct {
	artists    map[string]ArtistLookup
	releases   map[string]ReleaseLookup
	artistErr  error
	releaseErr error
}

func (f *fakeCatalog) LookupArtist(_ context.Context, name string) (ArtistLookup, error) {
	if f.artistErr != nil {
		return ArtistLookup{}, f.artistErr
	}
	if l, ok := f.artists[name]; ok {
		return l, nil
	}
	return ArtistLookup{}, nil
}

func (f *fakeCatalog) LookupRelease(_ context.Context, title, artistID string) (ReleaseLookup, error) {
	if f.releaseErr != nil {
		return ReleaseLookup{}, f.releaseErr
	}
	if l, ok := f.releases[title+"\x00"+artistID]; ok {
		return l, nil
	}
	return ReleaseLookup{}, nil
}

func mkTrack(dir, name, ext, title, artist, album, date, trackNo, total string) TrackCandidate {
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
	tags := NormalizeTags(raw)
	return TrackCandidate{
		FileName:      name,
		Path:          filepath.Join(dir, name),
		Ext:           ext,
		SizeBytes:     1234,
		Tags:          tags,
		RawTags:       raw,
		MissingFields: MissingFirstBatch(tags),
	}
}

func fakeHash(ch byte) string { return strings.Repeat(string(ch), 64) }

func baseAlbum() AlbumCandidate {
	dir := "/albums/zaixiangxiang"
	tracks := []TrackCandidate{
		mkTrack(dir, "01. 雨 (Intro).m4a", ".m4a", "雨 (Intro)", "宋冬野", "再想想", "2026-06-29", "1", "11"),
		mkTrack(dir, "02. 與我交談.m4a", ".m4a", "與我交談", "宋冬野", "再想想", "2026-06-29", "2", "11"),
	}
	return AlbumCandidate{
		Dir:        dir,
		Covers:     []string{"cover.jpg"},
		CoverSizes: map[string]int64{"cover.jpg": 3},
		Tracks:     tracks,
		Skipped: []SkippedFile{
			{FileName: "再想想 歌词文件.zip", Reason: "not an audio or cover file"},
		},
	}
}

func baseInput(album AlbumCandidate) ProposalInput {
	hashes := map[string]string{}
	for _, tr := range album.Tracks {
		hashes[tr.Path] = fakeHash('a')
	}
	for _, c := range album.Covers {
		hashes[filepath.Join(album.Dir, c)] = fakeHash('b')
	}
	return ProposalInput{
		Album:       album,
		FileHashes:  hashes,
		ArchiveRoot: "~/music-samples/archive-out",
		Options:     DefaultNamingOptions(),
	}
}

func TestBuildProposalNewCandidatesDeterministic(t *testing.T) {
	album := baseAlbum()
	in := baseInput(album)
	cat := &fakeCatalog{artists: map[string]ArtistLookup{}, releases: map[string]ReleaseLookup{}}

	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.SchemaVersion != ProposalSchemaVersion {
		t.Fatalf("schema = %q", p.SchemaVersion)
	}
	if p.Status != ProposalReady {
		t.Fatalf("overall status = %q, want ready_for_approval (no blocking questions)", p.Status)
	}
	if p.Identity.Status != StatusNewCandidate || p.Identity.Artist.Status != StatusNewCandidate || p.Identity.Release.Status != StatusNewCandidate {
		t.Fatalf("identity status = %+v", p.Identity)
	}
	if p.Identity.Year != "2026" || p.Identity.ArtistTag != "宋冬野" || p.Identity.AlbumTag != "再想想" || p.Identity.DateTag != "2026-06-29" {
		t.Fatalf("album identity tags = %+v", p.Identity)
	}
	if len(p.Tracks) != 2 {
		t.Fatalf("tracks = %d, want 2", len(p.Tracks))
	}
	if p.Tracks[0].TargetPath != "宋冬野/2026 - 再想想/01 - 雨 (Intro).m4a" {
		t.Fatalf("track0 target = %q", p.Tracks[0].TargetPath)
	}
	if p.Tracks[1].TargetPath != "宋冬野/2026 - 再想想/02 - 與我交談.m4a" {
		t.Fatalf("track1 target = %q", p.Tracks[1].TargetPath)
	}
	tr0 := p.Tracks[0]
	if tr0.Status != StatusNewCandidate {
		t.Fatalf("track0 status = %q, want new_candidate", tr0.Status)
	}
	if tr0.SourceSHA256 != fakeHash('a') {
		t.Fatalf("track0 sha = %q", tr0.SourceSHA256)
	}
	// Q-C whitelist in fixed order with planned values.
	wantWrites := []TagWrite{
		{Field: "Title", PlannedValue: "雨 (Intro)", Present: true},
		{Field: "Artist", PlannedValue: "宋冬野", Present: true},
		{Field: "Album", PlannedValue: "再想想", Present: true},
		{Field: "Track", PlannedValue: "1/11", Present: true},
		{Field: "Date", PlannedValue: "2026-06-29", Present: true},
	}
	if !reflect.DeepEqual(tr0.TagWrites, wantWrites) {
		t.Fatalf("track0 tag writes = %+v", tr0.TagWrites)
	}
	if !reflect.DeepEqual(tr0.PreservedTagKeys, []string{"album_artist", "disc"}) {
		t.Fatalf("preserved keys = %v", tr0.PreservedTagKeys)
	}
	// Sources: 2 audio then 1 cover, deterministic order.
	if len(p.Sources) != 3 {
		t.Fatalf("sources = %d, want 3", len(p.Sources))
	}
	if p.Sources[0].Kind != "audio" || p.Sources[0].FileName != "01. 雨 (Intro).m4a" ||
		p.Sources[1].FileName != "02. 與我交談.m4a" || p.Sources[2].Kind != "cover" || p.Sources[2].FileName != "cover.jpg" {
		t.Fatalf("sources order = %+v", p.Sources)
	}
	if p.Sources[2].SHA256 != fakeHash('b') {
		t.Fatalf("cover sha = %q", p.Sources[2].SHA256)
	}
	if p.Sources[2].SizeBytes != 3 {
		t.Fatalf("cover size = %d, want 3", p.Sources[2].SizeBytes)
	}
	if len(p.SkippedFiles) != 1 || p.SkippedFiles[0].FileName != "再想想 歌词文件.zip" {
		t.Fatalf("skipped = %v", p.SkippedFiles)
	}

	// Deterministic: a second build yields identical data, hash and ID.
	p2, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("second BuildProposal: %v", err)
	}
	if p.RequestHash == "" || len(p.RequestHash) != 64 || !strings.HasPrefix(p.ProposalID, "prp_") {
		t.Fatalf("hash/id = %q / %q", p.RequestHash, p.ProposalID)
	}
	if p.RequestHash != p2.RequestHash || p.ProposalID != p2.ProposalID {
		t.Fatalf("non-deterministic hash/id: %q vs %q", p.RequestHash, p2.RequestHash)
	}
	j1, _ := json.Marshal(p)
	j2, _ := json.Marshal(p2)
	if string(j1) != string(j2) {
		t.Fatal("proposal JSON not deterministic across identical runs")
	}
}

func TestBuildProposalExistingMatchAndDisplayPreference(t *testing.T) {
	in := baseInput(baseAlbum())
	cat := &fakeCatalog{
		artists: map[string]ArtistLookup{
			"宋冬野": {Matches: []ArtistMatch{{ID: "artist-1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]ReleaseLookup{
			"再想想\x00artist-1": {Matches: []ReleaseMatch{{ID: "rel-1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
		},
	}
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Identity.Status != StatusConfirmed || p.Identity.Artist.Status != StatusConfirmed || p.Identity.Release.Status != StatusConfirmed {
		t.Fatalf("identity = %+v", p.Identity)
	}
	if p.Identity.Artist.MatchedID != "artist-1" || p.Identity.Release.MatchedID != "rel-1" {
		t.Fatalf("matched ids = %q / %q", p.Identity.Artist.MatchedID, p.Identity.Release.MatchedID)
	}
	if !p.Identity.Artist.DisplayNameUsed || p.Identity.Artist.EffectiveName != "宋冬野（民谣）" {
		t.Fatalf("display preference not applied: %+v", p.Identity.Artist)
	}
	// Target path uses the display preference; tag write keeps the source tag.
	if p.Tracks[0].TargetPath != "宋冬野（民谣）/2026 - 再想想/01 - 雨 (Intro).m4a" {
		t.Fatalf("target with display pref = %q", p.Tracks[0].TargetPath)
	}
	if p.Tracks[0].Status != StatusConfirmed {
		t.Fatalf("track status = %q, want confirmed", p.Tracks[0].Status)
	}
	for _, tw := range p.Tracks[0].TagWrites {
		if tw.Field == "Artist" && tw.PlannedValue != "宋冬野" {
			t.Fatalf("Artist tag write = %q, want original tag", tw.PlannedValue)
		}
	}
	if p.Status != ProposalReady {
		t.Fatalf("overall status = %q, want ready_for_approval", p.Status)
	}
}

func TestBuildProposalAmbiguousArtistNeedsReview(t *testing.T) {
	in := baseInput(baseAlbum())
	cat := &fakeCatalog{artists: map[string]ArtistLookup{
		"宋冬野": {Matches: []ArtistMatch{
			{ID: "artist-2", CanonicalName: "宋冬野", MatchedVia: "canonical_name"},
			{ID: "artist-1", CanonicalName: "宋冬野", MatchedVia: "alias"},
		}},
	}}
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Identity.Artist.Status != StatusNeedsReview || p.Status != ProposalNeedsReview {
		t.Fatalf("statuses = %+v / %q", p.Identity.Artist, p.Status)
	}
	if p.Identity.Release.Status != StatusNewCandidate {
		t.Fatalf("release status = %q, want new_candidate (lookup skipped)", p.Identity.Release.Status)
	}
	if len(p.Identity.Artist.Matches) != 2 || p.Identity.Artist.Matches[0].ID != "artist-1" {
		t.Fatalf("matches = %+v (should be sorted by id)", p.Identity.Artist.Matches)
	}
	for _, tr := range p.Tracks {
		if tr.Status != StatusNeedsReview {
			t.Fatalf("track %s status = %q, want needs_review", tr.FileName, tr.Status)
		}
	}
	foundQ := false
	for _, q := range p.PendingQuestions {
		if q.TrackFileName == "" && strings.Contains(q.Question, "匹配到 2 个已有歌手") {
			foundQ = true
		}
	}
	if !foundQ {
		t.Fatalf("missing ambiguous-artist question: %+v", p.PendingQuestions)
	}
}

func TestBuildProposalMissingFieldsAndProbeError(t *testing.T) {
	dir := "/albums/x"
	missingAlbum := mkTrack(dir, "01. ok.m4a", ".m4a", "OK", "歌手", "", "2020-01-02", "1", "3")
	probeFail := TrackCandidate{
		FileName:      "02. broken.m4a",
		Path:          filepath.Join(dir, "02. broken.m4a"),
		Ext:           ".m4a",
		SizeBytes:     7,
		Tags:          Tags{},
		RawTags:       map[string]string{},
		MissingFields: MissingFirstBatch(Tags{}),
		ProbeError:    "ffprobe failed: invalid data",
	}
	album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, Tracks: []TrackCandidate{missingAlbum, probeFail}}
	in := baseInput(album)
	in.FileHashes[probeFail.Path] = fakeHash('c')
	cat := &fakeCatalog{artists: map[string]ArtistLookup{}, releases: map[string]ReleaseLookup{}}

	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("overall status = %q, want needs_review", p.Status)
	}
	// Album tag derived from the track that has one; year still parsed.
	if p.Identity.AlbumTag != "" {
		// Both tracks lack album ("OK" has no album), so album identity is missing.
		t.Fatalf("album tag = %q, want empty", p.Identity.AlbumTag)
	}
	if p.Identity.Release.Status != StatusNeedsReview {
		t.Fatalf("release status = %q, want needs_review for missing album", p.Identity.Release.Status)
	}
	if len(p.Tracks) != 2 {
		t.Fatalf("tracks = %d", len(p.Tracks))
	}
	ok := p.Tracks[0]
	if ok.Status != StatusNeedsReview {
		t.Fatalf("missing-album track status = %q", ok.Status)
	}
	if !reflect.DeepEqual(ok.MissingFields, []TagField{TagAlbum}) {
		t.Fatalf("missing fields = %v", ok.MissingFields)
	}
	if !strings.Contains(strings.Join(ok.PendingQuestions, " | "), "缺少标签字段（album）") {
		t.Fatalf("track questions = %v", ok.PendingQuestions)
	}
	broken := p.Tracks[1]
	if broken.Status != StatusNeedsReview || !strings.Contains(strings.Join(broken.PendingQuestions, " | "), "文件探测失败") {
		t.Fatalf("broken track = %+v", broken)
	}
	// Placeholders in target: year from the good track's date, album/title
	// unknown, track number missing → 00.
	if broken.TargetPath != "歌手/2020 - Unknown/00 - Unknown.m4a" {
		t.Fatalf("broken target = %q", broken.TargetPath)
	}
	foundAlbumQ := false
	for _, q := range p.PendingQuestions {
		if q.TrackFileName == "" && strings.Contains(q.Question, "缺少 Album 标签") {
			foundAlbumQ = true
		}
	}
	if !foundAlbumQ {
		t.Fatalf("missing album pending question: %+v", p.PendingQuestions)
	}
}

func TestBuildProposalConflictsDoNotOverwrite(t *testing.T) {
	dir := "/albums/y"
	a := mkTrack(dir, "01. dup.m4a", ".m4a", "同名", "歌手", "专辑", "2021-05-06", "1", "")
	b := mkTrack(dir, "01b. dup.m4a", ".m4a", "同名", "歌手", "专辑", "2021-05-06", "1", "")
	album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, Tracks: []TrackCandidate{a, b}}
	in := baseInput(album)
	// Pre-existing archive target collides too.
	in.ExistingTargets = []string{"歌手/2021 - 专辑/01 - 同名.m4a"}
	cat := &fakeCatalog{artists: map[string]ArtistLookup{}, releases: map[string]ReleaseLookup{}}

	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("overall status = %q", p.Status)
	}
	target := "歌手/2021 - 专辑/01 - 同名.m4a"
	// Duplicate within proposal (2) + existing target for each file (2) = 4 conflicts.
	dupCount, existingCount := 0, 0
	for _, c := range p.Conflicts {
		if c.TargetPath != target {
			t.Fatalf("unexpected conflict target %q", c.TargetPath)
		}
		if strings.Contains(c.Reason, "提案内多个文件") {
			dupCount++
		}
		if strings.Contains(c.Reason, "目标已存在") {
			existingCount++
		}
	}
	if dupCount != 2 || existingCount != 2 {
		t.Fatalf("delta conflicts dup=%d existing=%d, want 2/2: %+v", dupCount, existingCount, p.Conflicts)
	}
	for _, tr := range p.Tracks {
		if tr.Status != StatusNeedsReview {
			t.Fatalf("track status = %q, want needs_review", tr.Status)
		}
	}
	if len(p.PendingQuestions) == 0 {
		t.Fatal("conflicts should add pending questions")
	}
}

func TestBuildProposalErrors(t *testing.T) {
	in := baseInput(baseAlbum())
	cat := &fakeCatalog{}
	if _, err := BuildProposal(context.Background(), in, nil); err == nil {
		t.Fatal("nil catalog accepted")
	}
	bad := in
	bad.Options.Template = "{artist}/{bogus}/{title}.{ext}"
	if _, err := BuildProposal(context.Background(), bad, cat); err == nil || !strings.Contains(err.Error(), "unknown placeholder") {
		t.Fatalf("bad template error = %v", err)
	}
	bad = in
	bad.Options.Template = "{artist:02} - {title}.{ext}"
	if _, err := BuildProposal(context.Background(), bad, cat); err == nil {
		t.Fatal("width on artist accepted")
	}
	missingHash := in
	delete(missingHash.FileHashes, in.Album.Tracks[0].Path)
	if _, err := BuildProposal(context.Background(), missingHash, cat); err == nil || !errors.Is(err, ErrMissingFileHash) || !strings.Contains(err.Error(), in.Album.Tracks[0].Path) {
		t.Fatalf("missing track hash error = %v", err)
	}
	missingCover := in
	delete(missingCover.FileHashes, filepath.Join(in.Album.Dir, "cover.jpg"))
	if _, err := BuildProposal(context.Background(), missingCover, cat); err == nil || !strings.Contains(err.Error(), "cover") {
		t.Fatalf("missing cover hash error = %v", err)
	}
}

func TestRenderTemplateSanitizesAndRejectsDangerousPaths(t *testing.T) {
	opts := DefaultNamingOptions()
	toks := map[string]string{
		"artist": "A/B", "album": " .. ", "year": "2026",
		"track": "3", "disc": "", "title": "x:*?\"<>|. ", "ext": "m4a",
	}
	got, err := renderTemplate(opts.Template, toks, opts)
	if err != nil {
		t.Fatalf("renderTemplate: %v", err)
	}
	if got != "A_B/2026 - Unknown/03 - x_______.m4a" {
		t.Fatalf("sanitized path = %q", got)
	}
	// Trailing dots/spaces trimmed; ".." becomes placeholder (never traversal).
	got, err = renderTemplate("{artist}/{album}/{title}.{ext}", map[string]string{
		"artist": "歌手", "album": "..", "title": ". .", "ext": "flac",
	}, opts)
	if err != nil {
		t.Fatalf("renderTemplate dots: %v", err)
	}
	if got != "歌手/Unknown/Unknown.flac" {
		t.Fatalf("dots path = %q", got)
	}
	// Unmatched brace / empty segment / bad width rejected.
	for _, tmpl := range []string{"{artist", "artist}/x", "{artist}//{title}", "{track:99} - {title}", "{title:x}", ""} {
		if _, err := renderTemplate(tmpl, toks, opts); err == nil {
			t.Fatalf("template %q accepted", tmpl)
		}
	}
	// Width padding and non-numeric fallback.
	got, err = renderTemplate("{track:03} - {title}", map[string]string{"track": "7", "title": "t"}, opts)
	if err != nil || got != "007 - t" {
		t.Fatalf("width pad = %q err=%v", got, err)
	}
	got, err = renderTemplate("{track:02} - {title}", map[string]string{"track": "A1", "title": "t"}, opts)
	if err != nil || got != "A1 - t" {
		t.Fatalf("non-numeric track = %q err=%v", got, err)
	}
	got, err = renderTemplate("{track:02} - {title}", map[string]string{"track": "", "title": "t"}, opts)
	if err != nil || got != "00 - t" {
		t.Fatalf("missing track = %q err=%v", got, err)
	}
	// Literal backslash / control characters are rejected at template level.
	for _, tmpl := range []string{`..\{title}`, "{artist}/{title}\x01", `{artist}\{title}`} {
		if _, err := renderTemplate(tmpl, toks, opts); err == nil {
			t.Fatalf("forbidden literal template %q accepted", tmpl)
		}
	}
	// canonicalTarget collapses ./ and case for collision checks.
	if CanonicalTargetPath("./A/B.M4A") != CanonicalTargetPath("a/b.m4a") || CanonicalTargetPath(`a\b.m4a`) != "a/b.m4a" {
		t.Fatalf("canonicalTarget mismatch: %q / %q", CanonicalTargetPath("./A/B.M4A"), CanonicalTargetPath("a/b.m4a"))
	}
}

func TestBuildProposalTrackMismatchNeedsReview(t *testing.T) {
	dir := "/albums/mix"
	a := mkTrack(dir, "01.m4a", ".m4a", "A", "宋冬野", "再想想", "2026-06-29", "1", "3")
	b := mkTrack(dir, "02.m4a", ".m4a", "B", "宋冬野", "再想想", "2026-06-29", "2", "3")
	c := mkTrack(dir, "03.m4a", ".m4a", "C", "别人", "再想想", "2026-06-29", "3", "3")
	album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []TrackCandidate{a, b, c}}
	in := baseInput(album)
	cat := &fakeCatalog{
		artists: map[string]ArtistLookup{
			"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
		},
	}
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Identity.Status != StatusConfirmed {
		t.Fatalf("identity status = %q, want confirmed (majority is 宋冬野)", p.Identity.Status)
	}
	if p.Tracks[0].Status != StatusConfirmed || p.Tracks[1].Status != StatusConfirmed {
		t.Fatalf("majority tracks = %q/%q, want confirmed", p.Tracks[0].Status, p.Tracks[1].Status)
	}
	if p.Tracks[2].Status != StatusNeedsReview {
		t.Fatalf("mismatching track status = %q, want needs_review", p.Tracks[2].Status)
	}
	joinedQ := strings.Join(p.Tracks[2].PendingQuestions, " | ")
	if !strings.Contains(joinedQ, "不一致") || !strings.Contains(joinedQ, "别人") {
		t.Fatalf("mismatch questions = %v", p.Tracks[2].PendingQuestions)
	}
	if !strings.Contains(strings.Join(p.Tracks[2].Identity.Basis, " | "), "本曲标签与专辑多数值不一致") {
		t.Fatalf("mismatch basis = %v", p.Tracks[2].Identity.Basis)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("overall status = %q, want needs_review", p.Status)
	}
}

func TestBuildProposalMissingArtistKeepsLocalTagNotDisplayName(t *testing.T) {
	dir := "/albums/missartist"
	a := mkTrack(dir, "01.m4a", ".m4a", "A", "宋冬野", "再想想", "2026-06-29", "1", "2")
	b := mkTrack(dir, "02.m4a", ".m4a", "B", "", "再想想", "2026-06-29", "2", "2")
	album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []TrackCandidate{a, b}}
	in := baseInput(album)
	cat := &fakeCatalog{
		artists: map[string]ArtistLookup{
			"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
		},
	}
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	tr := p.Tracks[1]
	if tr.Status != StatusNeedsReview {
		t.Fatalf("missing-artist track status = %q, want needs_review", tr.Status)
	}
	var artistWrite TagWrite
	for _, tw := range tr.TagWrites {
		if tw.Field == "Artist" {
			artistWrite = tw
		}
	}
	if artistWrite.PlannedValue != "宋冬野" {
		t.Fatalf("Artist tag write = %q, want local tag value 宋冬野 (never display name)", artistWrite.PlannedValue)
	}
	if tr.TargetPath != "宋冬野（民谣）/2026 - 再想想/02 - B.m4a" {
		t.Fatalf("target = %q, want display name in path only", tr.TargetPath)
	}
}

func TestBuildProposalEmptyAlbumAndJSONShape(t *testing.T) {
	in := ProposalInput{Album: AlbumCandidate{Dir: "/empty"}, FileHashes: map[string]string{}, Options: DefaultNamingOptions()}
	p, err := BuildProposal(context.Background(), in, &fakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal empty: %v", err)
	}
	if p.Tracks == nil || len(p.Tracks) != 0 {
		t.Fatalf("tracks = %#v, want non-nil empty slice", p.Tracks)
	}
	if p.Sources == nil || len(p.Sources) != 0 {
		t.Fatalf("sources = %#v, want non-nil empty slice", p.Sources)
	}
	j, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(j), `"tracks":[]`) || !strings.Contains(string(j), `"sources":[]`) {
		t.Fatalf("empty slices must render as [] in JSON: %s", string(j))
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("empty album status = %q, want needs_review", p.Status)
	}
}

func TestBuildProposalCaseInsensitiveTargetConflict(t *testing.T) {
	dir := "/albums/case"
	a := mkTrack(dir, "01a.m4a", ".m4a", "Song", "歌手", "专辑", "2021-05-06", "1", "")
	b := mkTrack(dir, "01b.m4a", ".m4a", "song", "歌手", "专辑", "2021-05-06", "1", "")
	album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []TrackCandidate{a, b}}
	in := baseInput(album)
	// Existing target differs only by case from the generated targets.
	in.ExistingTargets = []string{"歌手/2021 - 专辑/01 - SONG.m4a"}
	p, err := BuildProposal(context.Background(), in, &fakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("status = %q, want needs_review", p.Status)
	}
	for _, tr := range p.Tracks {
		if tr.Status != StatusNeedsReview {
			t.Fatalf("track %s status = %q, want needs_review (case-insensitive collision)", tr.FileName, tr.Status)
		}
		if len(tr.PendingQuestions) == 0 {
			t.Fatalf("track %s has no pending questions for case collision", tr.FileName)
		}
	}
	dup, existing := 0, 0
	dupFiles := map[string]bool{}
	for _, c := range p.Conflicts {
		if strings.Contains(c.Reason, "规范化后相同") {
			dup++
			dupFiles[c.TrackFileName] = true
		}
		if strings.Contains(c.Reason, "目标已存在") {
			existing++
		}
	}
	if dup != 2 || !dupFiles["01a.m4a"] || !dupFiles["01b.m4a"] {
		t.Fatalf("case-insensitive duplicate conflicts = %d files=%v, want 2 conflicts for both tracks: %+v", dup, dupFiles, p.Conflicts)
	}
	if existing != 2 {
		t.Fatalf("existing-target conflicts = %d, want 2: %+v", existing, p.Conflicts)
	}
	// Canonical equality of the two raw targets is the reason they collide.
	if CanonicalTargetPath("歌手/2021 - 专辑/01 - Song.m4a") != CanonicalTargetPath("歌手/2021 - 专辑/01 - song.m4a") {
		t.Fatal("canonicalTarget failed to fold case")
	}
}

func TestBuildProposalReleaseVersionEvidenceRequired(t *testing.T) {
	cases := []struct {
		name       string
		match      ReleaseMatch
		wantStatus ProposalStatus
	}{
		{"year matches and confirmed", ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}, StatusConfirmed},
		{"missing release year", ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 0, Status: "confirmed"}, StatusNeedsReview},
		{"year mismatch", ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 1999, Status: "confirmed"}, StatusNeedsReview},
		{"pending confirmation row", ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"}, StatusNeedsReview},
	}
	for _, c := range cases {
		in := baseInput(baseAlbum())
		cat := &fakeCatalog{
			artists: map[string]ArtistLookup{
				"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
			},
			releases: map[string]ReleaseLookup{"再想想\x00a1": {Matches: []ReleaseMatch{c.match}}},
		}
		p, err := BuildProposal(context.Background(), in, cat)
		if err != nil {
			t.Fatalf("%s: BuildProposal: %v", c.name, err)
		}
		if p.Identity.Release.Status != c.wantStatus {
			t.Fatalf("%s: release status = %q, want %q (basis=%v)", c.name, p.Identity.Release.Status, c.wantStatus, p.Identity.Release.Basis)
		}
		if len(p.Identity.Release.Matches) != 1 {
			t.Fatalf("%s: candidates not retained: %+v", c.name, p.Identity.Release.Matches)
		}
		if c.wantStatus == StatusNeedsReview {
			if p.Identity.Release.MatchedID != "" {
				t.Fatalf("%s: MatchedID must stay empty when not confirmed", c.name)
			}
			if p.Status != ProposalNeedsReview {
				t.Fatalf("%s: overall status = %q, want needs_review", c.name, p.Status)
			}
			found := false
			for _, q := range p.PendingQuestions {
				if strings.Contains(q.Question, "版本证据") || strings.Contains(q.Question, "发行版本") {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s: missing version-evidence question: %+v", c.name, p.PendingQuestions)
			}
		} else if p.Identity.Release.MatchedID != "r1" || p.Status != ProposalReady {
			t.Fatalf("%s: confirmed release should set MatchedID/ready, got %q/%q", c.name, p.Identity.Release.MatchedID, p.Status)
		}
	}
}

func TestBuildProposalReleaseMultipleSameTitleVersionsNeedsReview(t *testing.T) {
	in := baseInput(baseAlbum())
	cat := &fakeCatalog{
		artists: map[string]ArtistLookup{
			"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{
				{ID: "r2", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"},
				{ID: "r1", Title: "再想想", ReleaseYear: 2020, Status: "confirmed"},
			}},
		},
	}
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	rel := p.Identity.Release
	if rel.Status != StatusNeedsReview || rel.MatchedID != "" {
		t.Fatalf("release = %+v, want needs_review without MatchedID", rel)
	}
	if len(rel.Matches) != 2 || rel.Matches[0].ID != "r1" || rel.Matches[1].ID != "r2" {
		t.Fatalf("candidates = %+v, want both sorted by id", rel.Matches)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("overall status = %q", p.Status)
	}
	found := false
	for _, q := range p.PendingQuestions {
		if strings.Contains(q.Question, "同名不同版本") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing same-title-different-versions question: %+v", p.PendingQuestions)
	}
	for _, tr := range p.Tracks {
		if tr.Status != StatusNeedsReview {
			t.Fatalf("track %s status = %q, want needs_review inherited from release ambiguity", tr.FileName, tr.Status)
		}
	}
}

func TestBuildProposalConsumedAliasesNotReportedAsPreserved(t *testing.T) {
	dir := "/albums/alias"
	cases := []struct {
		name         string
		ext          string
		raw          map[string]string
		wantTrack    string
		wantPreserve []string
	}{
		{"m4a track", ".m4a", map[string]string{"title": "T", "artist": "A", "album": "B", "track": "1/11", "date": "2026-06-29", "album_artist": "A", "disc": "1/1"},
			"1/11", []string{"album_artist", "disc"}},
		{"mp3 tracknumber", ".mp3", map[string]string{"title": "T", "artist": "A", "album": "B", "tracknumber": "2/9", "date": "2026-06-29", "discnumber": "1/1", "TXXX:foo": "x"},
			"2/9", []string{"TXXX:foo", "discnumber"}},
		{"flac track+disc", ".flac", map[string]string{"title": "T", "artist": "A", "album": "B", "track": "7/10", "date": "2026-06-29", "disc": "2/2", "TRACKNUMBER": "7/10"},
			"7/10", []string{"disc"}},
		{"track_number alias", ".flac", map[string]string{"title": "T", "artist": "A", "album": "B", "track_number": "3/8", "date": "2026-06-29"},
			"3/8", []string{}},
	}
	for _, c := range cases {
		rawCopy := map[string]string{}
		for k, v := range c.raw {
			rawCopy[k] = v
		}
		tags := NormalizeTags(rawCopy)
		tr := TrackCandidate{
			FileName:      "01." + c.ext,
			Path:          filepath.Join(dir, "01."+c.ext),
			Ext:           c.ext,
			SizeBytes:     10,
			Tags:          tags,
			RawTags:       rawCopy,
			MissingFields: MissingFirstBatch(tags),
		}
		album := AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []TrackCandidate{tr}}
		p, err := BuildProposal(context.Background(), baseInput(album), &fakeCatalog{})
		if err != nil {
			t.Fatalf("%s: BuildProposal: %v", c.name, err)
		}
		got := p.Tracks[0]
		var trackWrite string
		for _, tw := range got.TagWrites {
			if tw.Field == "Track" {
				trackWrite = tw.PlannedValue
			}
		}
		if trackWrite != c.wantTrack {
			t.Fatalf("%s: Track write = %q, want %q", c.name, trackWrite, c.wantTrack)
		}
		if !reflect.DeepEqual(got.PreservedTagKeys, c.wantPreserve) {
			t.Fatalf("%s: preserved keys = %v, want %v (consumed aliases must not appear)", c.name, got.PreservedTagKeys, c.wantPreserve)
		}
		for _, k := range got.PreservedTagKeys {
			if strings.EqualFold(k, "tracknumber") || strings.EqualFold(k, "track_number") || strings.EqualFold(k, "track") {
				t.Fatalf("%s: track alias %q reported as preserved alongside Track write", c.name, k)
			}
		}
	}
}

func TestBuildProposalLookupErrorsAndInputImmutability(t *testing.T) {
	in := baseInput(baseAlbum())
	if _, err := BuildProposal(context.Background(), in, &fakeCatalog{artistErr: errors.New("boom-artist")}); err == nil || !strings.Contains(err.Error(), "lookup artist") {
		t.Fatalf("artist lookup error = %v", err)
	}
	cat := &fakeCatalog{
		artists:    map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
		releaseErr: errors.New("boom-release"),
	}
	if _, err := BuildProposal(context.Background(), in, cat); err == nil || !strings.Contains(err.Error(), "lookup release") {
		t.Fatalf("release lookup error = %v", err)
	}

	// Input must not be mutated by proposal building.
	before := cloneProposalInput(in)
	if _, err := BuildProposal(context.Background(), in, &fakeCatalog{}); err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if !reflect.DeepEqual(in, before) {
		t.Fatal("BuildProposal mutated its input")
	}
}

func cloneProposalInput(in ProposalInput) ProposalInput {
	out := ProposalInput{
		ArchiveRoot: in.ArchiveRoot,
		Options:     in.Options,
		FileHashes:  map[string]string{},
	}
	for k, v := range in.FileHashes {
		out.FileHashes[k] = v
	}
	out.ExistingTargets = append([]string(nil), in.ExistingTargets...)
	al := in.Album
	al.Covers = append([]string(nil), in.Album.Covers...)
	al.CoverSizes = map[string]int64{}
	for k, v := range in.Album.CoverSizes {
		al.CoverSizes[k] = v
	}
	al.Skipped = append([]SkippedFile(nil), in.Album.Skipped...)
	al.Tracks = make([]TrackCandidate, len(in.Album.Tracks))
	for i, tr := range in.Album.Tracks {
		cp := tr
		cp.MissingFields = append([]TagField(nil), tr.MissingFields...)
		cp.RawTags = map[string]string{}
		for k, v := range tr.RawTags {
			cp.RawTags[k] = v
		}
		al.Tracks[i] = cp
	}
	out.Album = al
	return out
}

func twoVersionCatalog() *fakeCatalog {
	return &fakeCatalog{
		artists: map[string]ArtistLookup{
			"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{
				{ID: "r1", Title: "再想想", ReleaseYear: 2020, Status: "confirmed"},
				{ID: "r2", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"},
			}},
		},
	}
}

func TestBuildProposalChooseReleaseResolvesAmbiguity(t *testing.T) {
	album := baseAlbum()
	in := baseInput(album)

	pAuto, err := BuildProposal(context.Background(), in, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal auto: %v", err)
	}
	if pAuto.Identity.Release.Status != StatusNeedsReview || pAuto.Status != ProposalNeedsReview {
		t.Fatalf("without choice: release=%q overall=%q, want needs_review", pAuto.Identity.Release.Status, pAuto.Status)
	}
	if len(pAuto.Identity.Release.Matches) != 2 {
		t.Fatalf("candidates = %+v", pAuto.Identity.Release.Matches)
	}

	inChosen := in
	inChosen.ChooseReleaseID = "r2"
	p, err := BuildProposal(context.Background(), inChosen, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal chosen: %v", err)
	}
	rel := p.Identity.Release
	if rel.Status != StatusConfirmed || rel.MatchedID != "r2" {
		t.Fatalf("chosen release = %+v, want confirmed r2", rel)
	}
	if len(rel.Matches) != 2 {
		t.Fatalf("candidates must stay visible: %+v", rel.Matches)
	}
	if rel.Selection == nil || rel.Selection.Mode != "manual" || rel.Selection.ReleaseID != "r2" || rel.Selection.CandidateCount != 2 || len(rel.Selection.Basis) == 0 {
		t.Fatalf("selection not recorded: %+v", rel.Selection)
	}
	if p.Status != ProposalReady {
		t.Fatalf("overall status = %q, want ready_for_approval after explicit selection", p.Status)
	}
	for _, tr := range p.Tracks {
		if tr.Status != StatusConfirmed {
			t.Fatalf("track %s status = %q, want confirmed", tr.FileName, tr.Status)
		}
	}
	if p.RequestHash == pAuto.RequestHash {
		t.Fatal("manual selection must change request_hash")
	}
	if err := VerifyProposalHash(p); err != nil {
		t.Fatalf("VerifyProposalHash chosen: %v", err)
	}
	// Choosing a different candidate changes the hash too (forces re-approval).
	inOther := in
	inOther.ChooseReleaseID = "r1"
	pOther, err := BuildProposal(context.Background(), inOther, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal other: %v", err)
	}
	if pOther.RequestHash == p.RequestHash {
		t.Fatal("different release choices must yield different request_hash values")
	}
	// Summary shows candidate list, the chosen candidate marker and selection basis.
	sum := RenderPlanSummary(p)
	for _, want := range []string{
		"候选发行版本（2 个", "id=r1", "id=r2", "← 人工选择",
		"人工选择: release_id=r2（来自 2 个候选）", "选择依据:", "状态=已确认",
	} {
		if !strings.Contains(sum, want) {
			t.Fatalf("summary missing %q:\n%s", want, sum)
		}
	}
}

func TestBuildProposalChooseReleaseErrors(t *testing.T) {
	album := baseAlbum()
	in := baseInput(album)

	bad := in
	bad.ChooseReleaseID = "nope"
	if _, err := BuildProposal(context.Background(), bad, twoVersionCatalog()); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "不在专辑级候选列表 [r1, r2]") {
		t.Fatalf("unknown candidate error = %v", err)
	}
	// pending_confirmation candidates may not be confirmed by manual selection.
	if _, err := BuildProposal(context.Background(), in, &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{
				{ID: "rp", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"},
			}},
		},
	}); err != nil {
		t.Fatalf("baseline auto proposal: %v", err)
	}
	badPending := in
	badPending.ChooseReleaseID = "rp"
	if _, err := BuildProposal(context.Background(), badPending, &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
		releases: map[string]ReleaseLookup{
			"再想想\x00a1": {Matches: []ReleaseMatch{
				{ID: "rp", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"},
			}},
		},
	}); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "pending_confirmation") {
		t.Fatalf("pending_confirmation choice error = %v", err)
	}
	// No candidates at all.
	noCand := in
	noCand.ChooseReleaseID = "r1"
	if _, err := BuildProposal(context.Background(), noCand, &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
	}); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "无已有发行物候选") {
		t.Fatalf("no-candidates error = %v", err)
	}
	// Artist not uniquely matched.
	if _, err := BuildProposal(context.Background(), bad, &fakeCatalog{}); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "需要 Artist 已唯一匹配") {
		t.Fatalf("artist-not-matched error = %v", err)
	}
	// No album tag at all.
	dir := "/albums/noalbum"
	tr := mkTrack(dir, "01.m4a", ".m4a", "T", "宋冬野", "", "2026-06-29", "1", "")
	noAlbum := baseInput(AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []TrackCandidate{tr}})
	noAlbum.ChooseReleaseID = "r1"
	if _, err := BuildProposal(context.Background(), noAlbum, twoVersionCatalog()); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "需要 Album 标签") {
		t.Fatalf("no-album error = %v", err)
	}
}

func TestVerifyProposalHashDetectsTampering(t *testing.T) {
	in := baseInput(baseAlbum())
	p, err := BuildProposal(context.Background(), in, &fakeCatalog{})
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if err := VerifyProposalHash(p); err != nil {
		t.Fatalf("valid proposal failed verification: %v", err)
	}
	tampered := p
	tampered.Tracks = append([]TrackProposal(nil), p.Tracks...)
	tampered.Tracks[0].TargetPath = "攻击者/路径/01.m4a"
	if err := VerifyProposalHash(tampered); err == nil || !strings.Contains(err.Error(), "request_hash mismatch") {
		t.Fatalf("tampered target accepted: %v", err)
	}
	badID := p
	badID.ProposalID = "prp_0000000000000000"
	if err := VerifyProposalHash(badID); err == nil || !strings.Contains(err.Error(), "proposal_id mismatch") {
		t.Fatalf("tampered id accepted: %v", err)
	}
	badSchema := p
	badSchema.SchemaVersion = "proposal/v999"
	if err := VerifyProposalHash(badSchema); err == nil || !strings.Contains(err.Error(), "unsupported schema_version") {
		t.Fatalf("bad schema accepted: %v", err)
	}
}

func TestRenderPlanSummarySectionsAndDeterminism(t *testing.T) {
	p, err := BuildProposal(context.Background(), baseInput(baseAlbum()), &fakeCatalog{})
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
		"跳过文件（1）:", "再想想 歌词文件.zip：不是音频或封面文件（歌词压缩包等待 D10 决策）",
		"musiclib apply --plan <提案文件> --approve --confirm-hash " + p.RequestHash,
	} {
		if !strings.Contains(s1, want) {
			t.Fatalf("summary missing %q:\n%s", want, s1)
		}
	}
	// Localized basis text (no English developer prose).
	for _, banned := range []string{"local tag artist", "local tags have no", "album-level title+artist", "matched existing release", "manual choice recorded", "首文件"} {
		if strings.Contains(s1, banned) {
			t.Fatalf("summary contains English/unexpected text %q:\n%s", banned, s1)
		}
	}
	// CleanText sanitization: control characters become spaces instead of breaking layout.
	dirty := p
	dirty.Tracks = append([]TrackProposal(nil), p.Tracks...)
	dirty.Tracks[0].FileName = "01.\x1b[31m坏\n名.m4a"
	dirty.Tracks[0].TagWrites = append([]TagWrite(nil), p.Tracks[0].TagWrites...)
	dirty.Tracks[0].TagWrites[0].PlannedValue = "A\nB"
	dirtySummary := RenderPlanSummary(dirty)
	if strings.ContainsAny(dirtySummary, "\x1b\nA\nB") && strings.Contains(dirtySummary, "A\nB") {
		t.Fatalf("control characters not sanitized:\n%s", dirtySummary)
	}
	if !strings.Contains(dirtySummary, "01. [31m坏 名.m4a") {
		t.Fatalf("sanitized file name not shown as single line:\n%s", dirtySummary)
	}

	// needs_review variant shows the warning and no apply instruction.
	in := baseInput(baseAlbum())
	in.Album.Tracks[0].Tags.Album = ""
	in.Album.Tracks[0].RawTags["album"] = ""
	in.Album.Tracks[0].MissingFields = MissingFirstBatch(in.Album.Tracks[0].Tags)
	in.Album.Tracks[1].Tags.Title = ""
	in.Album.Tracks[1].RawTags["title"] = ""
	in.Album.Tracks[1].MissingFields = MissingFirstBatch(in.Album.Tracks[1].Tags)
	pn, err := BuildProposal(context.Background(), in, &fakeCatalog{})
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
