package intake

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestParseIntakeItemsFormats(t *testing.T) {
	t.Run("single object with inline raw evidence json", func(t *testing.T) {
		raw := []byte(`{
			"artist": "Lamp",
			"title": "恋人へ",
			"raw_evidence_provider": "cratescout",
			"raw_evidence_json": {"confidence": 0.92, "ocr": ["Lamp"]}
		}`)
		items, isBatch, err := ParseIntakeItems(raw)
		if err != nil {
			t.Fatalf("ParseIntakeItems: %v", err)
		}
		if isBatch || len(items) != 1 {
			t.Fatalf("got isBatch=%v len=%d, want false, 1", isBatch, len(items))
		}
		if string(items[0].RawEvidenceJSON) != `{"confidence":0.92,"ocr":["Lamp"]}` {
			t.Fatalf("unexpected raw_evidence_json: %q", items[0].RawEvidenceJSON)
		}
	})

	t.Run("array with stringified raw evidence json", func(t *testing.T) {
		raw := []byte(`[
			{"artist":"A","title":"T1","raw_evidence_provider":"discogs","raw_evidence_json":"{\"id\":1}"},
			{"artist":"B","title":"T2"}
		]`)
		items, isBatch, err := ParseIntakeItems(raw)
		if err != nil {
			t.Fatalf("ParseIntakeItems: %v", err)
		}
		if !isBatch || len(items) != 2 {
			t.Fatalf("got isBatch=%v len=%d, want true, 2", isBatch, len(items))
		}
		if string(items[0].RawEvidenceJSON) != `{"id":1}` {
			t.Fatalf("unexpected stringified raw_evidence_json: %q", items[0].RawEvidenceJSON)
		}
	})

	t.Run("envelope items", func(t *testing.T) {
		raw := []byte(`{"items":[{"artist":"Lamp","title":"恋人へ"}]}`)
		items, isBatch, err := ParseIntakeItems(raw)
		if err != nil || !isBatch || len(items) != 1 {
			t.Fatalf("got isBatch=%v len=%d err=%v", isBatch, len(items), err)
		}
	})

	t.Run("ndjson", func(t *testing.T) {
		raw := []byte("{\"artist\":\"A\",\"title\":\"1\"}\n{\"artist\":\"B\",\"title\":\"2\"}\n")
		items, isBatch, err := ParseIntakeItems(raw)
		if err != nil || !isBatch || len(items) != 2 {
			t.Fatalf("got isBatch=%v len=%d err=%v", isBatch, len(items), err)
		}
	})

	t.Run("empty payload rejected", func(t *testing.T) {
		if _, _, err := ParseIntakeItems([]byte("  \n ")); !errors.Is(err, ErrInvalidIntakeInput) {
			t.Fatalf("err=%v, want ErrInvalidIntakeInput", err)
		}
	})
}

func TestValidateAndNormalizeItem(t *testing.T) {
	y := 2004
	in := IntakeItem{
		Artist:      "  Lamp ",
		Title:       " 恋人へ ",
		ReleaseYear: &y,
		ReleaseType: " STUDIO ",
		MBID:        "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE",
	}
	got, err := ValidateAndNormalizeItem(in, false)
	if err != nil {
		t.Fatalf("ValidateAndNormalizeItem: %v", err)
	}
	if got.Schema != SchemaIntakeItemV1 || got.Artist != "Lamp" || got.Title != "恋人へ" || got.ReleaseType != "studio" {
		t.Fatalf("unexpected normalized item: %+v", got)
	}
	if got.MBID != "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee" {
		t.Fatalf("mbid not lowercased: %q", got.MBID)
	}
	if got.DecidedBy != "owner" || got.Reason == "" {
		t.Fatalf("expected defaults for decided_by/reason: %+v", got)
	}

	if _, err := ValidateAndNormalizeItem(in, true); !errors.Is(err, ErrInvalidIntakeInput) {
		t.Fatalf("expected idempotency_key error, got %v", err)
	}
	if _, err := ValidateAndNormalizeItem(IntakeItem{Artist: "A", Title: "B", RawEvidenceJSON: `{}`}, false); !errors.Is(err, ErrInvalidIntakeInput) {
		t.Fatalf("expected raw_evidence_provider required error, got %v", err)
	}
}

func TestUpgradeITunesArtworkURLAndPriority(t *testing.T) {
	cases := []struct {
		in      string
		want    string
		changed bool
	}{
		{
			in:      "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/100x100bb.jpg",
			want:    "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/1200x1200bb.jpg",
			changed: true,
		},
		{
			in:      "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/600x600bb.webp",
			want:    "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/1200x1200bb.jpg",
			changed: true,
		},
		{
			in:      "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/600x600bb.png",
			want:    "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/1200x1200bb.png",
			changed: true,
		},
		{
			in:      "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/1400x1400bb.jpg",
			want:    "https://is1-ssl.mzstatic.com/image/thumb/Music123/v4/aa/bb/cc/cover/1400x1400bb.jpg",
			changed: false,
		},
		{
			in:      "https://i.discogs.com/abc/def.jpg",
			want:    "https://i.discogs.com/abc/def.jpg",
			changed: false,
		},
	}
	for _, tc := range cases {
		got, changed := UpgradeITunesArtworkURL(tc.in)
		if got != tc.want || changed != tc.changed {
			t.Errorf("UpgradeITunesArtworkURL(%q) = (%q, %v), want (%q, %v)", tc.in, got, changed, tc.want, tc.changed)
		}
	}

	cands := BuildCoverCandidates(IntakeItem{
		ITunesArtworkURL: "https://is1-ssl.mzstatic.com/image/thumb/Music/100x100bb.jpg",
		MBID:             "11111111-2222-3333-4444-555555555555",
		DiscogsCoverURL:  "https://i.discogs.com/cover.jpg",
		CoverDataBase64:  base64.StdEncoding.EncodeToString([]byte("img")),
	})
	wantSources := []CoverSource{
		CoverSourceITunesUpgraded,
		CoverSourceITunesOriginal,
		CoverSourceCAA,
		CoverSourceDiscogs,
		CoverSourceInlineBase64,
	}
	if len(cands) != len(wantSources) {
		t.Fatalf("len(cands)=%d, want %d: %+v", len(cands), len(wantSources), cands)
	}
	for i, ws := range wantSources {
		if cands[i].Source != ws {
			t.Errorf("cands[%d].Source=%s, want %s", i, cands[i].Source, ws)
		}
	}
}

func TestDecodeCoverBase64(t *testing.T) {
	payload := []byte("hello-image-bytes")
	encoded := base64.StdEncoding.EncodeToString(payload)
	got1, err := DecodeCoverBase64(encoded, 100)
	if err != nil || string(got1) != string(payload) {
		t.Fatalf("bare decode got (%q, %v)", got1, err)
	}
	got2, err := DecodeCoverBase64("data:image/jpeg;base64,\n"+encoded, 100)
	if err != nil || string(got2) != string(payload) {
		t.Fatalf("data uri decode got (%q, %v)", got2, err)
	}
	if _, err := DecodeCoverBase64(encoded, 4); !errors.Is(err, ErrInvalidIntakeInput) {
		t.Fatalf("expected size limit error, got %v", err)
	}
}

func TestEvaluatePreviewRules(t *testing.T) {
	t.Run("minimal barcodeless indie release is ready pending_confirmation", func(t *testing.T) {
		dec := EvaluatePreview(IntakeItem{Artist: "Lamp", Title: "恋人へ"}, PreviewContext{})
		if dec.Status != StatusReady || dec.ReleaseStatus != core.ReleasePendingConfirmation || dec.ArtistAction != ArtistCreateNew {
			t.Fatalf("unexpected decision: %+v", dec)
		}
	})

	t.Run("external id promotes release_status to confirmed", func(t *testing.T) {
		dec := EvaluatePreview(IntakeItem{Artist: "Lamp", Title: "恋人へ", DiscogsReleaseID: 12345}, PreviewContext{})
		if dec.ReleaseStatus != core.ReleaseConfirmed {
			t.Fatalf("got release_status=%s, want confirmed", dec.ReleaseStatus)
		}
	})

	t.Run("K5 homonymous artists force create_new", func(t *testing.T) {
		dec := EvaluatePreview(IntakeItem{Artist: "Lamp", Title: "恋人へ"}, PreviewContext{
			ExactArtists: []ExistingArtistCandidate{
				{ID: "a1", CanonicalName: "Lamp"},
				{ID: "a2", CanonicalName: "Lamp"},
			},
		})
		if dec.ArtistAction != ArtistCreateNew || len(dec.Warnings) == 0 {
			t.Fatalf("expected create_new with warning, got %+v", dec)
		}
	})

	t.Run("duplicate edition blocked unless add_copy", func(t *testing.T) {
		ctx := PreviewContext{
			DuplicateReleases: []ExistingReleaseSummary{{ReleaseID: "r1", Title: "A", MatchReasons: []string{"discogs_release_id"}}},
		}
		blocked := EvaluatePreview(IntakeItem{Artist: "X", Title: "A", DiscogsReleaseID: 99}, ctx)
		if blocked.Status != StatusNeedsDecision || blocked.ConflictKind != ConflictDuplicateEdition {
			t.Fatalf("expected blocked duplicate_edition, got %+v", blocked)
		}
		ok := EvaluatePreview(IntakeItem{Artist: "X", Title: "A", DiscogsReleaseID: 99, Resolution: ResolutionAddCopy}, ctx)
		if ok.Status != StatusReady || ok.EffectiveResolution != ResolutionAddCopy || ok.TargetReleaseID != "r1" {
			t.Fatalf("expected ready add_copy targeting r1, got %+v", ok)
		}
	})

	t.Run("existing_work_match recommends link_same_work and supports overrides", func(t *testing.T) {
		ctx := PreviewContext{
			ExactArtists: []ExistingArtistCandidate{{ID: "a1", CanonicalName: "David Tao"}},
			WorkMatches: []ExistingWorkSummary{{
				WorkID:   "w1",
				Title:    "David Tao",
				Releases: []ExistingReleaseSummary{{ReleaseID: "r-dig", Title: "David Tao", WorkID: "w1", MediaKinds: []string{"digital"}}},
			}},
		}
		def := EvaluatePreview(IntakeItem{Artist: "David Tao", Title: "David Tao"}, ctx)
		if def.Status != StatusNeedsDecision || def.ConflictKind != ConflictExistingWorkMatch || def.RecommendedResolution != ResolutionLinkSameWork || def.ProposedWorkID != "w1" {
			t.Fatalf("unexpected default existing_work_match: %+v", def)
		}
		link := EvaluatePreview(IntakeItem{Artist: "David Tao", Title: "David Tao", Resolution: ResolutionLinkSameWork}, ctx)
		if link.Status != StatusReady || link.ProposedWorkID != "w1" {
			t.Fatalf("unexpected link_same_work: %+v", link)
		}
		attach := EvaluatePreview(IntakeItem{Artist: "David Tao", Title: "David Tao", Resolution: ResolutionAttachExistingRelease}, ctx)
		if attach.Status != StatusReady || attach.TargetReleaseID != "r-dig" {
			t.Fatalf("unexpected attach_existing_release: %+v", attach)
		}
		newWork := EvaluatePreview(IntakeItem{Artist: "David Tao", Title: "David Tao", Resolution: ResolutionNewWork}, ctx)
		if newWork.Status != StatusReady || newWork.ProposedWorkID != "" || !strings.EqualFold(string(newWork.EffectiveResolution), "new_work") {
			t.Fatalf("unexpected new_work: %+v", newWork)
		}
	})
}
