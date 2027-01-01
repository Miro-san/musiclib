package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func seedUnifiedSearchFixture(t *testing.T) (dbPath string, ids map[string]string) {
	t.Helper()
	dbPath = filepath.Join(t.TempDir(), "musiclib.db")
	ctx := context.Background()
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer db.Close()

	ledger := NewLedgerService(db)
	gs := storage.NewGalleryStore(db)
	mustID := func(prefix, name string) core.Artist {
		res, err := ledger.CreateArtist(ctx, CreateArtistRequest{
			IdempotencyKey: "k-art-" + prefix,
			CanonicalName:  name,
		})
		if err != nil {
			t.Fatalf("CreateArtist(%s): %v", name, err)
		}
		return res.Value
	}

	beethoven := mustID("beethoven", "Ludwig van Beethoven")
	mozart := mustID("mozart", "Wolfgang Amadeus Mozart")
	jay := mustID("jay", "周杰伦")

	if _, err := ledger.AddAlias(ctx, AddAliasRequest{
		IdempotencyKey: "k-alias-beet",
		ArtistID:       beethoven.ID,
		Alias:          "贝多芬",
	}); err != nil {
		t.Fatalf("AddAlias beethoven: %v", err)
	}
	if _, err := ledger.AddAlias(ctx, AddAliasRequest{
		IdempotencyKey: "k-alias-mozart",
		ArtistID:       mozart.ID,
		Alias:          "莫扎特",
	}); err != nil {
		t.Fatalf("AddAlias mozart: %v", err)
	}

	// Set simplified Chinese display names.
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{
		IdempotencyKey: "k-disp-beet",
		ArtistID:       beethoven.ID,
		DisplayName:    "贝多芬",
	}); err != nil {
		t.Fatalf("SetDisplayName beethoven: %v", err)
	}
	if _, err := ledger.SetDisplayName(ctx, SetDisplayNameRequest{
		IdempotencyKey: "k-disp-mozart",
		ArtistID:       mozart.ID,
		DisplayName:    "莫扎特",
	}); err != nil {
		t.Fatalf("SetDisplayName mozart: %v", err)
	}

	y1963 := 1963
	relSym5Res, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		IdempotencyKey: "k-rel-sym5",
		Input: core.CreateReleaseInput{
			Title:         "Beethoven: Symphonies Nos. 5 & 7",
			Label:         "DG",
			CatalogNumber: "447 401-2",
			ReleaseYear:   &y1963,
			Format:        "CD",
			Artists:       []core.CreateReleaseArtistInput{{ArtistID: beethoven.ID, Position: 1, Role: core.RoleMain, CreditedName: "Ludwig van Beethoven"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease sym5: %v", err)
	}
	relSym5 := relSym5Res.Value
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		IdempotencyKey: "k-item-sym5",
		Input: core.AddItemInput{
			ReleaseID: relSym5.ID,
			Kind:      core.KindPhysical,
			Reason:    "seed fixture",
			DecidedBy: "test",
		},
	}); err != nil {
		t.Fatalf("AddItem sym5: %v", err)
	}

	y1985 := 1985
	relK448Res, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		IdempotencyKey: "k-rel-k448",
		Input: core.CreateReleaseInput{
			Title:         "Mozart: Sonata for Two Pianos",
			Label:         "Philips",
			CatalogNumber: "412 432-2",
			ReleaseYear:   &y1985,
			Format:        "CD",
			Artists:       []core.CreateReleaseArtistInput{{ArtistID: mozart.ID, Position: 1, Role: core.RoleMain, CreditedName: "Wolfgang Amadeus Mozart"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease k448: %v", err)
	}
	relK448 := relK448Res.Value
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		IdempotencyKey: "k-item-k448",
		Input: core.AddItemInput{
			ReleaseID: relK448.ID,
			Kind:      core.KindPhysical,
			Reason:    "seed fixture",
			DecidedBy: "test",
		},
	}); err != nil {
		t.Fatalf("AddItem k448: %v", err)
	}

	y2001 := 2001
	relPopRes, err := ledger.CreateRelease(ctx, CreateReleaseRequest{
		IdempotencyKey: "k-rel-jay",
		Input: core.CreateReleaseInput{
			Title:         "范特西",
			Label:         "BMG",
			CatalogNumber: "SDD-0101",
			ReleaseYear:   &y2001,
			Format:        "CD",
			Artists:       []core.CreateReleaseArtistInput{{ArtistID: jay.ID, Position: 1, Role: core.RoleMain, CreditedName: "周杰伦"}},
		},
	})
	if err != nil {
		t.Fatalf("CreateRelease jay: %v", err)
	}
	relPop := relPopRes.Value
	if _, err := ledger.AddItem(ctx, AddItemRequest{
		IdempotencyKey: "k-item-jay",
		Input: core.AddItemInput{
			ReleaseID: relPop.ID,
			Kind:      core.KindPhysical,
			Reason:    "seed fixture",
			DecidedBy: "test",
		},
	}); err != nil {
		t.Fatalf("AddItem jay: %v", err)
	}

	// Register a cover on relSym5 to verify cover_url alignment.
	covID := "cov-sym5-1"
	if _, err := gs.CreateCover(ctx, storage.GalleryCoverRow{
		ID:        covID,
		ReleaseID: relSym5.ID,
		RelPath:   "by-sha256/aa/sym5.jpg",
		MimeType:  "image/jpeg",
		SHA256:    "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}); err != nil {
		t.Fatalf("CreateCover: %v", err)
	}

	// Seed classical works, recordings, release profiles (with edition_note + review_badges).
	err = gs.ApplyClassicalSeed(ctx, storage.ClassicalSeedApplyInput{
		Works: []storage.GalleryWorkRow{
			{
				ID:               "w-sym5",
				Kind:             "composition",
				Title:            "第五交响曲",
				OriginalTitle:    "Symphony No. 5 in C minor",
				Nickname:         "命运",
				TitleAliasesJSON: `["命运","贝五","月光对照测试"]`,
				PrimaryArtistID:  beethoven.ID,
				CatalogueSystem:  "Op.",
				CatalogueNumber:  "67",
				WorkForm:         "交响曲",
			},
			{
				ID:               "w-k448",
				Kind:             "composition",
				Title:            "D大调双钢琴奏鸣曲",
				OriginalTitle:    "Sonata for Two Pianos in D major",
				TitleAliasesJSON: `["月光双钢琴"]`,
				PrimaryArtistID:  mozart.ID,
				CatalogueSystem:  "K.",
				CatalogueNumber:  "448",
				WorkForm:         "室内乐",
			},
		},
		Recordings: []storage.GalleryRecordingRow{
			{
				ID:             "r-sym5-kleiber",
				WorkID:         "w-sym5",
				PerformersJSON: `[{"role":"conductor","name":"Carlos Kleiber"},{"role":"orchestra","name":"Wiener Philharmoniker"}]`,
				AudioChannel:   "stereo",
			},
			{
				ID:             "r-k448-argerich",
				WorkID:         "w-k448",
				PerformersJSON: `[{"role":"soloist","name":"Martha Argerich"}]`,
				AudioChannel:   "stereo",
			},
		},
		ReleaseProfiles: []storage.GalleryReleaseProfileRow{
			{
				ReleaseID:        relSym5.ID,
				Repertoire:       "classical",
				EditionNote:      "DG 大禾花再版 SACD",
				ReviewBadgesJSON: `["企鹅三星","留声机百大"]`,
			},
			{
				ReleaseID:  relK448.ID,
				Repertoire: "classical",
			},
		},
		ReleaseContents: []storage.GalleryReleaseContentRow{
			{ID: "rc-sym5", ReleaseID: relSym5.ID, RecordingID: "r-sym5-kleiber", Position: 1},
			{ID: "rc-k448", ReleaseID: relK448.ID, RecordingID: "r-k448-argerich", Position: 1},
		},
	})
	if err != nil {
		t.Fatalf("ApplyClassicalSeed: %v", err)
	}

	return dbPath, map[string]string{
		"beethoven": beethoven.ID,
		"mozart":    mozart.ID,
		"jay":       jay.ID,
		"relSym5":   relSym5.ID,
		"relK448":   relK448.ID,
		"relPop":    relPop.ID,
		"coverSym5": covID,
	}
}

func TestSearchHTTPAndCLIRoundTrip(t *testing.T) {
	dbPath, ids := seedUnifiedSearchFixture(t)
	ctx := context.Background()

	// Run read-only server handler against query-only DB.
	roDB, err := storage.OpenQueryOnly(ctx, dbPath)
	if err != nil {
		t.Fatalf("OpenQueryOnly: %v", err)
	}
	defer roDB.Close()

	ledger := NewLedgerService(roDB)
	assets := NewAssetService(roDB)
	handler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{})

	doSearch := func(rawQuery string, limit string) SearchResponseDTO {
		t.Helper()
		u := "/api/v1/search?q=" + url.QueryEscape(rawQuery)
		if limit != "" {
			u += "&limit=" + url.QueryEscape(limit)
		}
		req := httptest.NewRequest(http.MethodGet, u, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d, body = %s", u, rec.Code, rec.Body.String())
		}
		var out SearchResponseDTO
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode %s: %v\nbody: %s", u, err, rec.Body.String())
		}
		return out
	}

	t.Run("empty query returns non-nil empty arrays", func(t *testing.T) {
		res := doSearch("   ", "")
		if res.Mode != "empty" || res.Works == nil || res.Albums == nil || res.People == nil || res.Catalogs == nil {
			t.Fatalf("unexpected empty response: %+v", res)
		}
	})

	t.Run("invalid limit returns 400", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/search?q=abc&limit=0", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for limit=0, got %d", rec.Code)
		}
	})

	t.Run("Mozart Kochel equivalence K. 448 / KV 448 / k448", func(t *testing.T) {
		for _, q := range []string{"K. 448", "KV 448", "k448"} {
			res := doSearch(q, "")
			if len(res.Works) == 0 || res.Works[0].ID != "w-k448" {
				t.Fatalf("query %q expected work w-k448, got %+v", q, res.Works)
			}
			if res.Works[0].MatchedField != "catalog" {
				t.Fatalf("query %q matched_field = %q, want catalog", q, res.Works[0].MatchedField)
			}
			if res.Works[0].Nav["work_id"] != "w-k448" || res.Works[0].Nav["view"] != "classical" {
				t.Fatalf("query %q unexpected nav: %+v", q, res.Works[0].Nav)
			}
		}
	})

	t.Run("2-char Chinese short words via LIKE fallback", func(t *testing.T) {
		for _, q := range []string{"命运", "贝五", "月光"} {
			res := doSearch(q, "")
			if res.Mode != "like_fallback" {
				t.Fatalf("query %q mode = %q, want like_fallback", q, res.Mode)
			}
			if len(res.Works) == 0 {
				t.Fatalf("query %q returned 0 works", q)
			}
		}
	})

	t.Run("3+ char Chinese and English trigram search", func(t *testing.T) {
		resZH := doSearch("第五交响曲", "")
		if resZH.Mode != "fts5_trigram" || len(resZH.Works) == 0 || resZH.Works[0].ID != "w-sym5" {
			t.Fatalf("第五交响曲 unexpected result: %+v", resZH)
		}
		if resZH.Works[0].CoverURL == nil || *resZH.Works[0].CoverURL != "/api/v1/gallery/covers/"+ids["coverSym5"] {
			t.Fatalf("cover_url mismatch: %v", resZH.Works[0].CoverURL)
		}

		resEN := doSearch("Argerich", "")
		if len(resEN.People) == 0 || resEN.People[0].Title != "Martha Argerich" {
			t.Fatalf("Argerich expected Martha Argerich in people, got %+v", resEN.People)
		}

		resPop := doSearch("范特西", "")
		if len(resPop.Albums) == 0 || resPop.Albums[0].ID != ids["relPop"] || resPop.Albums[0].Repertoire != "pop" {
			t.Fatalf("范特西 expected pop album %s, got %+v", ids["relPop"], resPop.Albums)
		}
	})

	t.Run("label catalog number spaced and compact", func(t *testing.T) {
		for _, q := range []string{"DG 447 401-2", "4474012"} {
			res := doSearch(q, "")
			if len(res.Catalogs) == 0 {
				t.Fatalf("query %q returned 0 catalogs", q)
			}
			found := false
			for _, h := range res.Catalogs {
				if h.ID == ids["relSym5"] {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("query %q catalogs did not contain relSym5 (%s): %+v", q, ids["relSym5"], res.Catalogs)
			}
		}
	})

	t.Run("classical work detail exposes edition_note and review_badges", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/classical/works/w-sym5", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET work detail status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var detail ClassicalWorkDetailResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
			t.Fatalf("decode detail: %v", err)
		}
		if len(detail.Recordings) != 1 || len(detail.Recordings[0].Releases) != 1 {
			t.Fatalf("unexpected recordings/releases: %+v", detail)
		}
		rel := detail.Recordings[0].Releases[0]
		if rel.EditionNote == nil || *rel.EditionNote != "DG 大禾花再版 SACD" {
			t.Fatalf("unexpected edition_note: %v", rel.EditionNote)
		}
		if len(rel.ReviewBadges) != 2 || rel.ReviewBadges[0] != "企鹅三星" {
			t.Fatalf("unexpected review_badges: %v", rel.ReviewBadges)
		}
	})

	t.Run("CLI gallery search-reindex --json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := RunGallery([]string{"search-reindex", "--db", dbPath, "--json"}, &stdout, &stderr)
		if code != ExitOK {
			t.Fatalf("RunGallery search-reindex exit = %d, stderr = %s", code, stderr.String())
		}
		var stats storage.GallerySearchRebuildStats
		if err := json.Unmarshal(stdout.Bytes(), &stats); err != nil {
			t.Fatalf("decode stats: %v\nout: %s", err, stdout.String())
		}
		if stats.Works != 2 || stats.Albums != 3 || stats.Total < 5 {
			t.Fatalf("unexpected rebuild stats: %+v", stats)
		}
	})
}
