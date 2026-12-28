package archive

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/adapters/localfs"
	"github.com/Miro-san/musiclib/internal/core"
)

type fakeCatalog struct {
	artists    map[string]core.ArtistLookup
	releases   map[string]core.ReleaseLookup
	artistErr  error
	releaseErr error
}

func (f *fakeCatalog) LookupArtist(_ context.Context, name string) (core.ArtistLookup, error) {
	if f.artistErr != nil {
		return core.ArtistLookup{}, f.artistErr
	}
	if l, ok := f.artists[name]; ok {
		return l, nil
	}
	return core.ArtistLookup{}, nil
}

func (f *fakeCatalog) LookupRelease(_ context.Context, title, artistID string) (core.ReleaseLookup, error) {
	if f.releaseErr != nil {
		return core.ReleaseLookup{}, f.releaseErr
	}
	if l, ok := f.releases[title+"\x00"+artistID]; ok {
		return l, nil
	}
	return core.ReleaseLookup{}, nil
}

func mkTrack(dir, name, ext, title, artist, album, date, trackNo, total string) core.TrackCandidate {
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

func fakeHash(ch byte) string { return strings.Repeat(string(ch), 64) }

func baseAlbum() core.AlbumCandidate {
	dir := "/albums/zaixiangxiang"
	tracks := []core.TrackCandidate{
		mkTrack(dir, "01. 雨 (Intro).m4a", ".m4a", "雨 (Intro)", "宋冬野", "再想想", "2026-06-29", "1", "2"),
		mkTrack(dir, "02. 與我交談.m4a", ".m4a", "與我交談", "宋冬野", "再想想", "2026-06-29", "2", "2"),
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

func baseInput(album core.AlbumCandidate) ProposalInput {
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
	cat := &fakeCatalog{artists: map[string]core.ArtistLookup{}, releases: map[string]core.ReleaseLookup{}}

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
		{Field: "Track", PlannedValue: "1/2", Present: true},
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
	in.ChooseReleaseID = "rel-1" // Issue #30: explicit choice confirms file edition membership.
	cat := &fakeCatalog{
		artists: map[string]core.ArtistLookup{
			"宋冬野": {Matches: []core.ArtistMatch{{ID: "artist-1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00artist-1": {Matches: []core.ReleaseMatch{{ID: "rel-1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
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
	cat := &fakeCatalog{artists: map[string]core.ArtistLookup{
		"宋冬野": {Matches: []core.ArtistMatch{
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
	probeFail := core.TrackCandidate{
		FileName:      "02. broken.m4a",
		Path:          filepath.Join(dir, "02. broken.m4a"),
		Ext:           ".m4a",
		SizeBytes:     7,
		Tags:          core.Tags{},
		RawTags:       map[string]string{},
		MissingFields: core.MissingFirstBatch(core.Tags{}),
		ProbeError:    "ffprobe failed: invalid data",
	}
	album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, Tracks: []core.TrackCandidate{missingAlbum, probeFail}}
	in := baseInput(album)
	in.FileHashes[probeFail.Path] = fakeHash('c')
	cat := &fakeCatalog{artists: map[string]core.ArtistLookup{}, releases: map[string]core.ReleaseLookup{}}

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
	if !reflect.DeepEqual(ok.MissingFields, []core.TagField{core.TagAlbum}) {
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
	album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, Tracks: []core.TrackCandidate{a, b}}
	in := baseInput(album)
	// Pre-existing archive target collides too.
	in.ExistingTargets = []string{"歌手/2021 - 专辑/01 - 同名.m4a"}
	cat := &fakeCatalog{artists: map[string]core.ArtistLookup{}, releases: map[string]core.ReleaseLookup{}}

	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("BuildProposal: %v", err)
	}
	if p.Status != ProposalNeedsReview {
		t.Fatalf("overall status = %q, want needs_review", p.Status)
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
	if localfs.CanonicalTargetPath("./A/B.M4A") != localfs.CanonicalTargetPath("a/b.m4a") || localfs.CanonicalTargetPath(`a\b.m4a`) != "a/b.m4a" {
		t.Fatalf("canonicalTarget mismatch: %q / %q", localfs.CanonicalTargetPath("./A/B.M4A"), localfs.CanonicalTargetPath("a/b.m4a"))
	}
}

func TestBuildProposalTrackMismatchNeedsReview(t *testing.T) {
	dir := "/albums/mix"
	a := mkTrack(dir, "01.m4a", ".m4a", "A", "宋冬野", "再想想", "2026-06-29", "1", "3")
	b := mkTrack(dir, "02.m4a", ".m4a", "B", "宋冬野", "再想想", "2026-06-29", "2", "3")
	c := mkTrack(dir, "03.m4a", ".m4a", "C", "别人", "再想想", "2026-06-29", "3", "3")
	album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []core.TrackCandidate{a, b, c}}
	in := baseInput(album)
	in.ChooseReleaseID = "r1" // Issue #30: explicit choice confirms file edition membership.
	cat := &fakeCatalog{
		artists: map[string]core.ArtistLookup{
			"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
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
	album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []core.TrackCandidate{a, b}}
	in := baseInput(album)
	cat := &fakeCatalog{
		artists: map[string]core.ArtistLookup{
			"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", DisplayName: "宋冬野（民谣）", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}}},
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
	in := ProposalInput{Album: core.AlbumCandidate{Dir: "/empty"}, FileHashes: map[string]string{}, Options: DefaultNamingOptions()}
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
	album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []core.TrackCandidate{a, b}}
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
	if localfs.CanonicalTargetPath("歌手/2021 - 专辑/01 - Song.m4a") != localfs.CanonicalTargetPath("歌手/2021 - 专辑/01 - song.m4a") {
		t.Fatal("canonicalTarget failed to fold case")
	}
}

func TestBuildProposalReleaseVersionEvidenceRequired(t *testing.T) {
	cases := []struct {
		name       string
		match      core.ReleaseMatch
		wantStatus ProposalStatus
	}{
		{"year matches and confirmed (still edition_unverified under #30)", core.ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"}, StatusNeedsReview},
		{"missing release year", core.ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 0, Status: "confirmed"}, StatusNeedsReview},
		{"year mismatch", core.ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 1999, Status: "confirmed"}, StatusNeedsReview},
		{"pending confirmation row", core.ReleaseMatch{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"}, StatusNeedsReview},
	}
	for _, c := range cases {
		in := baseInput(baseAlbum())
		cat := &fakeCatalog{
			artists: map[string]core.ArtistLookup{
				"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
			},
			releases: map[string]core.ReleaseLookup{"再想想\x00a1": {Matches: []core.ReleaseMatch{c.match}}},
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
				if strings.Contains(q.Question, "版本证据") || strings.Contains(q.Question, "发行版本") || strings.Contains(q.Question, "文件版次待核对") {
					found = true
				}
			}
			if !found {
				t.Fatalf("%s: missing version-evidence/edition question: %+v", c.name, p.PendingQuestions)
			}
		} else if p.Identity.Release.MatchedID != "r1" || p.Status != ProposalReady {
			t.Fatalf("%s: confirmed release should set MatchedID/ready, got %q/%q", c.name, p.Identity.Release.MatchedID, p.Status)
		}
	}
}

func TestBuildProposalReleaseMultipleSameTitleVersionsNeedsReview(t *testing.T) {
	in := baseInput(baseAlbum())
	cat := &fakeCatalog{
		artists: map[string]core.ArtistLookup{
			"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{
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
		tags := core.NormalizeTags(rawCopy)
		tr := core.TrackCandidate{
			FileName:      "01." + c.ext,
			Path:          filepath.Join(dir, "01."+c.ext),
			Ext:           c.ext,
			SizeBytes:     10,
			Tags:          tags,
			RawTags:       rawCopy,
			MissingFields: core.MissingFirstBatch(tags),
		}
		album := core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []core.TrackCandidate{tr}}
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
		artists:    map[string]core.ArtistLookup{"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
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
	al.Skipped = append([]core.SkippedFile(nil), in.Album.Skipped...)
	al.Tracks = make([]core.TrackCandidate, len(in.Album.Tracks))
	for i, tr := range in.Album.Tracks {
		cp := tr
		cp.MissingFields = append([]core.TagField(nil), tr.MissingFields...)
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
		artists: map[string]core.ArtistLookup{
			"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{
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
	// Choosing a different candidate (year mismatch 2026 vs 2020) requires ChooseReason (#30).
	inOther := in
	inOther.ChooseReleaseID = "r1"
	if _, err := BuildProposal(context.Background(), inOther, twoVersionCatalog()); err == nil || !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "--choose-reason") {
		t.Fatalf("expected --choose-reason required error, got %v", err)
	}
	inOther.ChooseReason = "reissue tag matches"
	pOther, err := BuildProposal(context.Background(), inOther, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal other: %v", err)
	}
	if pOther.RequestHash == p.RequestHash {
		t.Fatal("different release choices must yield different request_hash values")
	}
	inOther2 := inOther
	inOther2.ChooseReason = "updated reason"
	pOther2, err := BuildProposal(context.Background(), inOther2, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal other2: %v", err)
	}
	if pOther2.RequestHash == pOther.RequestHash {
		t.Fatal("changing choose-reason must change request_hash")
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
		artists: map[string]core.ArtistLookup{"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{
				{ID: "rp", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"},
			}},
		},
	}); err != nil {
		t.Fatalf("baseline auto proposal: %v", err)
	}
	badPending := in
	badPending.ChooseReleaseID = "rp"
	if _, err := BuildProposal(context.Background(), badPending, &fakeCatalog{
		artists: map[string]core.ArtistLookup{"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
		releases: map[string]core.ReleaseLookup{
			"再想想\x00a1": {Matches: []core.ReleaseMatch{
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
		artists: map[string]core.ArtistLookup{"宋冬野": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "宋冬野"}}}},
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
	noAlbum := baseInput(core.AlbumCandidate{Dir: dir, Covers: []string{"cover.jpg"}, CoverSizes: map[string]int64{"cover.jpg": 3}, Tracks: []core.TrackCandidate{tr}})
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

func TestProposalStatusFromIdentity(t *testing.T) {
	cases := []struct {
		in   core.IdentityStatus
		want ProposalStatus
	}{
		{core.IdentityConfirmed, StatusConfirmed},
		{core.IdentityNewCandidate, StatusNewCandidate},
		{core.IdentityNeedsReview, StatusNeedsReview},
	}
	for _, tc := range cases {
		if got := proposalStatusFromIdentity(tc.in); got != tc.want {
			t.Fatalf("proposalStatusFromIdentity(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("expected panic on unknown core.IdentityStatus")
		}
	}()
	_ = proposalStatusFromIdentity(core.IdentityStatus("unexpected"))
}

// TestBuildProposalCatalogNumberMismatchAndEditionUnverified covers Issue #30.
func TestBuildProposalCatalogNumberMismatchAndEditionUnverified(t *testing.T) {
	cat := &fakeCatalog{
		artists: map[string]core.ArtistLookup{
			"ArtistX": {Matches: []core.ArtistMatch{{ID: "ax", CanonicalName: "ArtistX", MatchedVia: "canonical_name"}}},
		},
		releases: map[string]core.ReleaseLookup{
			"AlbumX\x00ax": {Matches: []core.ReleaseMatch{{
				ID: "TEST-JP", Title: "AlbumX", ReleaseYear: 1991, Status: "confirmed",
				CatalogNumber: "TEST-JP", Label: "Sony JP", Country: "JP", Format: "CD",
			}}},
		},
	}
	makeCatInput := func(catNo, date string) ProposalInput {
		dir := "/albums/cat"
		raw := map[string]string{
			"title": "T1", "artist": "ArtistX", "album": "AlbumX",
			"date": date, "track": "1/1", "disc": "1/1", "CATALOGNUMBER": catNo,
		}
		tags := core.NormalizeTags(raw)
		tr := core.TrackCandidate{
			FileName: "01.flac", Path: filepath.Join(dir, "01.flac"), Ext: ".flac",
			SizeBytes: 100, Tags: tags, RawTags: raw, MissingFields: core.MissingFirstBatch(tags),
		}
		return baseInput(core.AlbumCandidate{Dir: dir, Tracks: []core.TrackCandidate{tr}})
	}

	// 1. Same catalog number TEST-JP: still needs_review (edition_unverified).
	pSame, err := BuildProposal(context.Background(), makeCatInput("TEST-JP", "1991"), cat)
	if err != nil {
		t.Fatalf("same cat: %v", err)
	}
	if pSame.Identity.Release.Status != StatusNeedsReview || pSame.Status != ProposalNeedsReview || pSame.Identity.Release.MatchedID != "" {
		t.Fatalf("same cat should stay edition_unverified/needs_review: %+v", pSame.Identity.Release)
	}
	if !strings.Contains(strings.Join(pSame.Identity.Release.Basis, " "), "文件版次待核对") {
		t.Fatalf("expected 文件版次待核对 basis: %+v", pSame.Identity.Release.Basis)
	}

	// 2. Conflicting catalog number TEST-DE: needs_review with side-by-side label/country/format.
	pDiff, err := BuildProposal(context.Background(), makeCatInput("TEST-DE", "1991"), cat)
	if err != nil {
		t.Fatalf("diff cat: %v", err)
	}
	if pDiff.Identity.Release.Status != StatusNeedsReview || pDiff.Status != ProposalNeedsReview {
		t.Fatalf("diff cat should be needs_review: %+v", pDiff.Identity.Release)
	}
	diffText := strings.Join(pDiff.Identity.Release.Basis, " ")
	for _, want := range []string{"TEST-DE", "TEST-JP", "Sony JP", "JP", "CD"} {
		if !strings.Contains(diffText, want) {
			t.Fatalf("catalog mismatch basis missing %q: %s", want, diffText)
		}
	}

	// 3. Explicit --new-release creates pending new edition cleanly.
	inNew := makeCatInput("TEST-DE", "1991")
	inNew.NewReleaseEdition = true
	inNew.ChooseReason = "German pressing differs from JP"
	pNew, err := BuildProposal(context.Background(), inNew, cat)
	if err != nil {
		t.Fatalf("new edition: %v", err)
	}
	if pNew.Identity.Release.Status != StatusNewCandidate || pNew.Status != ProposalReady ||
		pNew.Identity.Release.Selection == nil || pNew.Identity.Release.Selection.Mode != "new_edition" {
		t.Fatalf("unexpected new edition result: %+v (status=%s)", pNew.Identity.Release, pNew.Status)
	}

	// 4. Year mismatch 2013 vs 1991: ChooseReleaseID without ChooseReason rejected; with reason succeeds.
	inYr := makeCatInput("TEST-JP", "2013")
	inYr.ChooseReleaseID = "TEST-JP"
	if _, err := BuildProposal(context.Background(), inYr, cat); !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "--choose-reason") {
		t.Fatalf("expected --choose-reason error, got %v", err)
	}
	inYr.ChooseReason = "2013 remaster filed under 1991 entry"
	pYr, err := BuildProposal(context.Background(), inYr, cat)
	if err != nil {
		t.Fatalf("year override with reason: %v", err)
	}
	if pYr.Status != ProposalReady || pYr.Identity.Release.Selection == nil || pYr.Identity.Release.Selection.Reason != inYr.ChooseReason {
		t.Fatalf("unexpected year override result: %+v", pYr.Identity.Release)
	}
}

// TestBuildProposalMultiDiscAndTrackCompleteness covers all 4 table rows + edge cases of Issue #31.
func TestBuildProposalMultiDiscAndTrackCompleteness(t *testing.T) {
	mkDT := func(dir, file, title, disc, track string) core.TrackCandidate {
		raw := map[string]string{
			"title": title, "artist": "Band", "album": "Live",
			"date": "2020", "disc": disc, "track": track,
		}
		tags := core.NormalizeTags(raw)
		return core.TrackCandidate{
			FileName: file, Path: filepath.Join(dir, file), Ext: ".flac",
			SizeBytes: 100, Tags: tags, RawTags: raw, MissingFields: core.MissingFirstBatch(tags),
		}
	}
	dir := "/albums/live"
	cat := &fakeCatalog{}

	// Row 1: Only Disc=1/2, Track=1/1 -> needs_review "本次未见 Disc 2".
	p1, err := BuildProposal(context.Background(), baseInput(core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{mkDT(dir, "01.flac", "Intro", "1/2", "1/1")},
	}), cat)
	if err != nil {
		t.Fatal(err)
	}
	if p1.Status != ProposalNeedsReview || !hasQuestionContaining(p1.PendingQuestions, "本次未见 Disc 2") {
		t.Fatalf("row 1 expected missing Disc 2 question, got status=%s qs=%+v", p1.Status, p1.PendingQuestions)
	}

	// Row 1b: With --partial-note, intentional single-disc batch passes.
	in1b := baseInput(core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{mkDT(dir, "01.flac", "Intro", "1/2", "1/1")},
	})
	in1b.PartialBatchNote = "CD1 ripped today, CD2 next week"
	p1b, err := BuildProposal(context.Background(), in1b, cat)
	if err != nil {
		t.Fatal(err)
	}
	if p1b.Status != ProposalReady || !strings.Contains(p1b.Identity.CompletenessNote, "CD1 ripped today") {
		t.Fatalf("row 1b partial note failed: status=%s note=%q qs=%+v", p1b.Status, p1b.Identity.CompletenessNote, p1b.PendingQuestions)
	}

	// Row 2: Disc=1/1, Track=1/3 and 3/3 -> needs_review "本次未见第 2 轨".
	p2, err := BuildProposal(context.Background(), baseInput(core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{
			mkDT(dir, "01.flac", "One", "1/1", "1/3"),
			mkDT(dir, "03.flac", "Three", "1/1", "3/3"),
		},
	}), cat)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Status != ProposalNeedsReview || !hasQuestionContaining(p2.PendingQuestions, "本次未见第 2 轨") {
		t.Fatalf("row 2 expected missing track 2 question, got status=%s qs=%+v", p2.Status, p2.PendingQuestions)
	}

	// Row 3: Two discs each track 1 (Intro / Encore), default template -> needs_review recommending CD{disc:02}.
	twoDisc := core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{
			mkDT(dir, "d1_01.flac", "Intro", "1/2", "1/1"),
			mkDT(dir, "d2_01.flac", "Encore", "2/2", "1/1"),
		},
	}
	p3, err := BuildProposal(context.Background(), baseInput(twoDisc), cat)
	if err != nil {
		t.Fatal(err)
	}
	if p3.Status != ProposalNeedsReview || !hasQuestionContaining(p3.PendingQuestions, "CD{disc:02}") {
		t.Fatalf("row 3 expected disc-template recommendation, got status=%s qs=%+v", p3.Status, p3.PendingQuestions)
	}

	// Complete two discs with {disc} template -> ready_for_approval!
	in3OK := baseInput(twoDisc)
	in3OK.Options.Template = "{artist}/{year} - {album}/CD{disc:02}/{track:02} - {title}.{ext}"
	p3OK, err := BuildProposal(context.Background(), in3OK, cat)
	if err != nil {
		t.Fatal(err)
	}
	if p3OK.Status != ProposalReady {
		t.Fatalf("complete 2-disc with {disc} template should be ready, got %s qs=%+v", p3OK.Status, p3OK.PendingQuestions)
	}

	// Row 4: Two discs each track 1 both named "Intro" -> conflict preserved.
	p4, err := BuildProposal(context.Background(), baseInput(core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{
			mkDT(dir, "d1_01.flac", "Intro", "1/2", "1/1"),
			mkDT(dir, "d2_01.flac", "Intro", "2/2", "1/1"),
		},
	}), cat)
	if err != nil {
		t.Fatal(err)
	}
	if p4.Status != ProposalNeedsReview || len(p4.Conflicts) == 0 {
		t.Fatalf("row 4 expected collision conflict, got status=%s conflicts=%+v", p4.Status, p4.Conflicts)
	}

	// No totals anywhere -> informational "完整性未知", still ready_for_approval.
	pNoTot, err := BuildProposal(context.Background(), baseInput(core.AlbumCandidate{
		Dir: dir, Tracks: []core.TrackCandidate{
			mkDT(dir, "01.flac", "A", "", "1"),
			mkDT(dir, "02.flac", "B", "", "2"),
		},
	}), cat)
	if err != nil {
		t.Fatal(err)
	}
	if pNoTot.Status != ProposalReady || !strings.Contains(pNoTot.Identity.CompletenessNote, "完整性未知") {
		t.Fatalf("no totals should be ready with 完整性未知 note: status=%s note=%q qs=%+v", pNoTot.Status, pNoTot.Identity.CompletenessNote, pNoTot.PendingQuestions)
	}
}

func hasQuestionContaining(qs []PendingQuestion, substr string) bool {
	for _, q := range qs {
		if strings.Contains(q.Question, substr) {
			return true
		}
	}
	return false
}

func TestDiscNumberCannotExceedTotalEvenForPartialBatch(t *testing.T) {
	for _, note := range []string{"", "partial"} {
		tr := core.TrackCandidate{}
		tr.Tags.Disc = "3"
		tr.Tags.DiscTotal = "2"
		_, qs := checkDiscAndTrackCompleteness([]core.TrackCandidate{tr}, "{disc}/{track}", note)
		if !strings.Contains(strings.Join(qs, " "), "碟号 3 超出标签标明总数 2") {
			t.Fatalf("%q: %v", note, qs)
		}
	}
}

func TestChooseReleaseWithConflictingCatalogRequiresReason(t *testing.T) {
	dir := t.TempDir()
	tr := core.TrackCandidate{Path: filepath.Join(dir, "01.flac"), FileName: "01.flac", Ext: ".flac", SizeBytes: 10}
	tr.Tags = core.Tags{Artist: "Artist", Album: "Album", Title: "Song", Track: "1/1", Date: "2020", CatalogNumber: "CL-9999"}
	cat := &fakeCatalog{
		artists:  map[string]core.ArtistLookup{"Artist": {Matches: []core.ArtistMatch{{ID: "a1", CanonicalName: "Artist", MatchedVia: "canonical_name"}}}},
		releases: map[string]core.ReleaseLookup{"Album\x00a1": {Matches: []core.ReleaseMatch{{ID: "r1", Title: "Album", ReleaseYear: 2020, Status: "confirmed", CatalogNumber: "CL-1355"}}}},
	}
	in := ProposalInput{
		Album:           core.AlbumCandidate{Dir: dir, Tracks: []core.TrackCandidate{tr}},
		FileHashes:      map[string]string{tr.Path: strings.Repeat("a", 64)},
		Options:         NamingOptions{Template: DefaultNamingTemplate, UnknownText: "Unknown", UnknownNumber: "00"},
		ChooseReleaseID: "r1",
	}
	if _, err := BuildProposal(context.Background(), in, cat); !errors.Is(err, ErrInvalidChooseRelease) || !strings.Contains(err.Error(), "目录号") {
		t.Fatalf("expected catalog conflict ErrInvalidChooseRelease, got %v", err)
	}
	in.ChooseReason = "核对盘面确认为同一母版"
	p, err := BuildProposal(context.Background(), in, cat)
	if err != nil {
		t.Fatalf("unexpected error with choose reason: %v", err)
	}
	if p.Identity.Release.Selection == nil || p.Identity.Release.Selection.Reason != in.ChooseReason {
		t.Fatalf("expected selection reason recorded, got %+v", p.Identity.Release.Selection)
	}
	if !strings.Contains(strings.Join(p.Identity.Release.Selection.Basis, " "), "目录号") {
		t.Fatalf("expected catalog override recorded in basis: %+v", p.Identity.Release.Selection.Basis)
	}
}
