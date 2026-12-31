package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/storage"
)

func setupClassicalTestEnv(t *testing.T) (*sql.DB, http.Handler) {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "classical.db")
	db, err := storage.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	ts := "2026-12-01T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("exec failed: %v\nquery: %s", err, q)
		}
	}

	// Core artists & display preferences & aliases.
	exec(`INSERT INTO artists (id, canonical_name, version, created_at, updated_at) VALUES
		('art-bach', 'Johann Sebastian Bach', 1, ?, ?),
		('art-beethoven', 'Ludwig van Beethoven', 1, ?, ?),
		('art-mozart', 'Wolfgang Amadeus Mozart', 1, ?, ?),
		('art-gould', 'Glenn Gould', 1, ?, ?),
		('art-pop', 'Pop Singer', 1, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	exec(`INSERT INTO display_preferences (id, entity_type, entity_id, field, value, decided_at, created_at, updated_at) VALUES
		('dp-bach', 'artist', 'art-bach', 'display_name', '巴赫', ?, ?, ?),
		('dp-beethoven', 'artist', 'art-beethoven', 'display_name', '贝多芬', ?, ?, ?),
		('dp-mozart', 'artist', 'art-mozart', 'display_name', '莫扎特', ?, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts)
	exec(`INSERT INTO artist_aliases (id, artist_id, alias, kind, created_at) VALUES
		('al-bach-1', 'art-bach', 'J.S. Bach', 'alternate', ?),
		('al-bach-2', 'art-bach', '巴哈', 'transliteration', ?),
		('al-gould-1', 'art-gould', '古尔德', 'transliteration', ?)`,
		ts, ts, ts)

	// Gallery artist profiles.
	exec(`INSERT INTO gallery_artist_profiles (artist_id, era, birth_year, death_year, hero_image_rel_path, updated_at) VALUES
		('art-bach', 'baroque', 1685, 1750, 'artists/bach.jpg', ?),
		('art-beethoven', 'classical', 1770, 1827, NULL, ?),
		('art-mozart', 'classical', 1756, 1791, NULL, ?)`,
		ts, ts, ts)

	// Core releases.
	exec(`INSERT INTO releases (id, title, label, catalog_number, release_year, year_precision, country, format, status, notes, version, created_at, updated_at) VALUES
		('rel-ml5060', 'Bach: The Goldberg Variations (1955)', 'Columbia Masterworks', 'ML 5060', 1956, 'exact', 'US', 'LP', 'confirmed', NULL, 1, ?, ?),
		('rel-im37779', 'Bach: The Goldberg Variations (1981)', 'CBS Masterworks', 'IM 37779', 1982, 'exact', 'US', 'CD', 'confirmed', '首版日压 DADC 盘', 1, ?, ?),
		('rel-gould-box', 'Glenn Gould Remastered Complete Columbia', 'Sony Classical', '88875023442', 2015, 'exact', 'EU', 'CD', 'confirmed', '81CD 纪念盒装', 1, ?, ?),
		('rel-b9-live', 'Beethoven: Symphony No. 9 Live', 'DG', '479 1234', 1989, 'exact', 'DE', 'CD', 'confirmed', NULL, 1, ?, ?),
		('rel-b9-exc', 'Beethoven: Symphony No. 9 Excerpts', 'EMI', 'CDC 7 47001', 1995, 'exact', 'UK', 'CD', 'confirmed', NULL, 1, ?, ?),
		('rel-pop-1', 'Pop Album One', 'Pop Label', 'POP-001', 2020, 'exact', 'US', 'CD', 'confirmed', NULL, 1, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)

	// Collection items:
	// - rel-im37779: 2 active items (physical + digital) + 1 revoked item
	// - rel-ml5060: 1 active item with NULL notes
	// - rel-gould-box: 1 active item (box set carrying BOTH rec-gould-1955 and rec-gould-1981)
	// - rel-b9-live: 1 active item
	// - rel-b9-exc: 1 active item (excerpt)
	// - rel-pop-1: 1 active pop item
	exec(`INSERT INTO collection_items (id, release_id, kind, status, revoked_at, condition, shelf_location, acquired_on, notes, version, created_at, updated_at) VALUES
		('item-ml-1', 'rel-ml5060', 'physical', 'active', NULL, 'VG+', 'A-01-01', '2022-01-10', NULL, 1, '2026-01-01T00:00:00Z', ?),
		('item-im-1', 'rel-im37779', 'physical', 'active', NULL, 'NM', 'A-02-04', '2024-06-15', '品相极佳，带原版小册子', 1, '2026-01-02T00:00:00Z', ?),
		('item-im-2', 'rel-im37779', 'physical', 'active', NULL, 'M', 'A-02-05', '2025-01-02', NULL, 1, '2026-01-03T00:00:00Z', ?),
		('item-im-rev', 'rel-im37779', 'physical', 'revoked', '2026-02-01T00:00:00Z', 'G', NULL, NULL, '已转让', 2, '2026-01-04T00:00:00Z', ?),
		('item-box-1', 'rel-gould-box', 'physical', 'active', NULL, 'NM', 'B-01-01', '2023-05-01', NULL, 1, '2026-01-05T00:00:00Z', ?),
		('item-b9-live-1', 'rel-b9-live', 'physical', 'active', NULL, 'NM', 'C-01-01', NULL, NULL, 1, '2026-01-06T00:00:00Z', ?),
		('item-b9-exc-1', 'rel-b9-exc', 'digital', 'active', NULL, NULL, NULL, NULL, NULL, 1, '2026-01-07T00:00:00Z', ?),
		('item-pop-1', 'rel-pop-1', 'physical', 'active', NULL, 'NM', 'P-01-01', NULL, NULL, 1, '2026-01-08T00:00:00Z', ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts)

	// B2 digital assets attached to item-im-1 (verified with real independent backup)
	// and item-ml-1 (single copy, unverified) and item-box-1 (failed verification).
	exec(`INSERT INTO asset_storage_locations (id, root_id, name, kind, created_at, updated_at) VALUES
		('loc-nas', 'nas-main', 'NAS Main', 'primary_library', ?, ?),
		('loc-bak', 'nas-bak', 'Offsite HDD', 'backup', ?, ?)`,
		ts, ts, ts, ts)
	exec(`INSERT INTO asset_digital_copies (id, collection_item_id, provenance, format_summary, created_at, updated_at) VALUES
		('dc-im-1', 'item-im-1', 'cd_rip', 'FLAC 16bit/44.1kHz', ?, ?),
		('dc-ml-1', 'item-ml-1', 'vinyl_rip', 'FLAC 24bit/96kHz', ?, ?),
		('dc-box-1', 'item-box-1', 'cd_rip', 'FLAC 16bit/44.1kHz', ?, ?)`,
		ts, ts, ts, ts, ts, ts)
	exec(`INSERT INTO asset_file_sets (id, digital_copy_id, storage_location_id, rel_dir, role, verify_status, last_verified_at, physical_identity, created_at, updated_at) VALUES
		('fs-im-p', 'dc-im-1', 'loc-nas', 'bach/im37779', 'primary', 'verified', ?, '{"dev_id":"d1","dir_ino":"100","real_path":"/nas/im37779","file_ids":["d1:1"]}', ?, ?),
		('fs-im-b', 'dc-im-1', 'loc-bak', 'bach/im37779', 'backup', 'verified', ?, '{"dev_id":"d2","dir_ino":"200","real_path":"/bak/im37779","file_ids":["d2:2"]}', ?, ?),
		('fs-ml-p', 'dc-ml-1', 'loc-nas', 'bach/ml5060', 'primary', 'unverified', NULL, NULL, ?, ?),
		('fs-box-p', 'dc-box-1', 'loc-nas', 'bach/box', 'primary', 'failed', ?, NULL, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)
	exec(`INSERT INTO asset_files (id, file_set_id, rel_path, file_role, size_bytes, sha256, created_at) VALUES
		('af-1', 'fs-im-p', '01.flac', 'audio', 1000, 'abcdef1234', ?),
		('af-2', 'fs-im-b', '01.flac', 'audio', 1000, 'abcdef1234', ?),
		('af-3', 'fs-ml-p', '01.flac', 'audio', 2000, '1111111111', ?),
		('af-4', 'fs-box-p', '01.flac', 'audio', 3000, '2222222222', ?)`,
		ts, ts, ts, ts)

	// Gallery covers (1 cover shared by both active items of rel-im37779).
	exec(`INSERT INTO gallery_covers (id, work_id, release_id, rel_path, mime_type, width, height, dominant_rgb, sha256, created_at) VALUES
		('cov-im37779', NULL, 'rel-im37779', 'covers/im37779.jpg', 'image/jpeg', 600, 600, '#112233', 'sha-im', ?)`, ts)

	// Gallery release profiles.
	exec(`INSERT INTO gallery_release_profiles (release_id, repertoire, is_box_set, disc_count, created_at, updated_at) VALUES
		('rel-ml5060', 'classical', 0, 1, ?, ?),
		('rel-im37779', 'classical', 0, 1, ?, ?),
		('rel-gould-box', 'classical', 1, 81, ?, ?),
		('rel-b9-live', 'classical', 0, 1, ?, ?),
		('rel-b9-exc', 'classical', 0, 1, ?, ?),
		('rel-pop-1', 'pop', 0, NULL, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)

	// Gallery works (3 compositions + 1 pop album).
	// - w-bwv988: 2 distinct recordings (1955, 1981) -> appears in curation_works
	// - w-op125: 1 live recording -> recording_count = 1 (NOT in curation_works), has_live = true, has_excerpt_only = false
	// - w-op125-exc: 1 excerpt-only recording -> has_excerpt_only = true
	// - w-pop-1: kind = 'album' -> must NOT appear in classical endpoints
	exec(`INSERT INTO gallery_works (id, kind, title, title_aliases_json, primary_artist_id, original_title, nickname, catalogue_system, catalogue_number, work_form, key_signature, composition_year_text, created_at, updated_at) VALUES
		('w-bwv988', 'composition', '哥德堡变奏曲', '["Goldberg","BWV 988"]', 'art-bach', 'Goldberg-Variationen', NULL, 'BWV', '988', 'keyboard', 'G major', '1741', ?, ?),
		('w-op125', 'composition', '第九交响曲', '["贝九","Beethoven 9"]', 'art-beethoven', 'Symphonie Nr. 9 d-Moll', '合唱', 'Op.', '125', 'symphony', 'D minor', '1824', ?, ?),
		('w-op125-exc', 'composition', '第九交响曲（选段）', '[]', 'art-beethoven', NULL, NULL, 'Op.', '125', 'symphony', 'D minor', '1824', ?, ?),
		('w-pop-1', 'album', 'Pop Album One', '[]', 'art-pop', NULL, NULL, NULL, NULL, NULL, NULL, NULL, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts)

	// Gallery recordings.
	exec(`INSERT INTO gallery_recordings (id, work_id, performers_json, recording_year_start, recording_year_end, recording_date_text, recording_venue, audio_channel, is_live, is_excerpt, excerpt_note, personal_note, created_at, updated_at) VALUES
		('rec-gould-1955', 'w-bwv988', '[{"role":"soloist","name":"Glenn Gould","artist_id":"art-gould"}]', 1955, 1955, '1955-06', 'CBS 30th Street Studio', 'mono', 0, 0, NULL, NULL, ?, ?),
		('rec-gould-1981', 'w-bwv988', '[{"role":"soloist","name":"Glenn Gould","artist_id":"art-gould"}]', 1981, 1981, '1981-04/05', 'CBS 30th Street Studio', 'stereo', 0, 0, NULL, '晚年二次录音，声部清晰。', ?, ?),
		('rec-b9-1989', 'w-op125', '[{"role":"conductor","name":"Leonard Bernstein","artist_id":null}]', 1989, 1989, '1989-12-25', 'Berlin Schauspielhaus', 'stereo', 1, 0, NULL, NULL, ?, ?),
		('rec-b9-exc', 'w-op125-exc', '[]', 1995, 1995, NULL, NULL, 'stereo', 0, 1, '仅第四乐章欢乐颂', NULL, ?, ?),
		('rec-pop-1', 'w-pop-1', '[]', 2020, 2020, NULL, NULL, 'stereo', 0, 0, NULL, NULL, ?, ?)`,
		ts, ts, ts, ts, ts, ts, ts, ts, ts, ts)

	// Release contents:
	// - rec-gould-1955 appears in rel-ml5060 AND rel-gould-box (Disc 1)
	// - rec-gould-1981 appears in rel-im37779 AND rel-gould-box (Disc 80)
	exec(`INSERT INTO gallery_release_contents (id, release_id, recording_id, position, disc_start, track_start, disc_end, track_end) VALUES
		('rc-ml', 'rel-ml5060', 'rec-gould-1955', 1, 1, 1, 1, 32),
		('rc-im', 'rel-im37779', 'rec-gould-1981', 1, 1, 1, 1, 32),
		('rc-box-55', 'rel-gould-box', 'rec-gould-1955', 1, 1, 1, 1, 32),
		('rc-box-81', 'rel-gould-box', 'rec-gould-1981', 2, 80, 1, 80, 32),
		('rc-b9-live', 'rel-b9-live', 'rec-b9-1989', 1, 1, 1, 1, 4),
		('rc-b9-exc', 'rel-b9-exc', 'rec-b9-exc', 1, 1, 1, 1, 1),
		('rc-pop-1', 'rel-pop-1', 'rec-pop-1', 1, 1, 1, 1, 10)`)

	ledger := NewLedgerService(db)
	assets := NewAssetService(db)
	handler := NewReadOnlyAPIHandler(ledger, assets, ServeOptions{
		GalleryWritable: true,
		GalleryWriteDB:  db,
		Now:             func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) },
	})
	return db, handler
}

func doJSONGet(t *testing.T, h http.Handler, path string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var m map[string]any
	if len(rec.Body.Bytes()) > 0 {
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("GET %s invalid JSON (%v): %s", path, err, rec.Body.String())
		}
	}
	return rec, m
}

func TestClassicalEndpointsTableDriven(t *testing.T) {
	_, handler := setupClassicalTestEnv(t)

	t.Run("P1 composers summary curation and forbidden counts", func(t *testing.T) {
		rec, raw := doJSONGet(t, handler, "/api/v1/classical/composers")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, `"release_count"`) || strings.Contains(body, `"item_count"`) {
			t.Fatalf("P1 must NEVER expose release_count or item_count: %s", body)
		}

		var resp ClassicalComposersResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Summary.ComposerCount != 2 || resp.Summary.WorkCount != 3 || resp.Summary.RecordingCount != 4 {
			t.Fatalf("summary = %+v, want {2, 3, 4}", resp.Summary)
		}
		if len(resp.CurationWorks) != 1 || resp.CurationWorks[0].WorkID != "w-bwv988" || resp.CurationWorks[0].RecordingCount != 2 {
			t.Fatalf("curation_works = %+v, want only w-bwv988 (2 recordings)", resp.CurationWorks)
		}
		// Ensure explicit null on nickname (not omitted / not "").
		cw := raw["curation_works"].([]any)[0].(map[string]any)
		if v, exists := cw["nickname"]; !exists || v != nil {
			t.Fatalf("curation_works[0].nickname = (%v, exists=%v), want explicit null", v, exists)
		}
		// Bach sorted before Beethoven (baroque < classical).
		if resp.Composers[0].ArtistID != "art-bach" || resp.Composers[0].HeroImageURL == nil || *resp.Composers[0].HeroImageURL != "/api/v1/gallery/artists/art-bach/hero" {
			t.Fatalf("composers[0] = %+v", resp.Composers[0])
		}
		if resp.Composers[1].ArtistID != "art-beethoven" || resp.Composers[1].HeroImageURL != nil {
			t.Fatalf("composers[1] = %+v", resp.Composers[1])
		}
	})

	t.Run("P2 composer works live excerpt and empty composer", func(t *testing.T) {
		rec, _ := doJSONGet(t, handler, "/api/v1/classical/composers/art-beethoven/works")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		body := rec.Body.String()
		if strings.Contains(body, `"release_count"`) || strings.Contains(body, `"item_count"`) {
			t.Fatalf("P2 must NEVER expose release_count or item_count: %s", body)
		}
		var resp ClassicalComposerWorksResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Works) != 2 {
			t.Fatalf("works len = %d, want 2", len(resp.Works))
		}
		byID := map[string]ClassicalComposerWorkDTO{}
		for _, w := range resp.Works {
			byID[w.WorkID] = w
		}
		if !byID["w-op125"].HasLive || byID["w-op125"].HasExcerptOnly {
			t.Fatalf("w-op125 flags = %+v", byID["w-op125"])
		}
		if byID["w-op125-exc"].HasLive || !byID["w-op125-exc"].HasExcerptOnly {
			t.Fatalf("w-op125-exc flags = %+v", byID["w-op125-exc"])
		}

		// Existing Core artist with 0 classical works returns 200 with [].
		emptyRec, emptyRaw := doJSONGet(t, handler, "/api/v1/classical/composers/art-mozart/works")
		if emptyRec.Code != http.StatusOK {
			t.Fatalf("empty composer status = %d, body = %s", emptyRec.Code, emptyRec.Body.String())
		}
		if arr, ok := emptyRaw["works"].([]any); !ok || len(arr) != 0 {
			t.Fatalf("empty composer works = %#v, want []", emptyRaw["works"])
		}
	})

	t.Run("P3 work detail dedup multi-item digital copies box-set and nulls", func(t *testing.T) {
		rec, raw := doJSONGet(t, handler, "/api/v1/classical/works/w-bwv988")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var resp ClassicalWorkDetailResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		if len(resp.Recordings) != 2 {
			t.Fatalf("recordings len = %d, want 2 deduplicated", len(resp.Recordings))
		}

		rec55 := resp.Recordings[0]
		if rec55.RecordingID != "rec-gould-1955" || rec55.PersonalNote != nil || len(rec55.Releases) != 2 {
			t.Fatalf("rec55 = %+v", rec55)
		}
		// Check raw JSON explicit null on personal_note and release notes.
		rawRec55 := raw["recordings"].([]any)[0].(map[string]any)
		if v, exists := rawRec55["personal_note"]; !exists || v != nil {
			t.Fatalf("rec55.personal_note = (%v, exists=%v), want explicit null", v, exists)
		}
		// Box Set entry on rec55.
		boxRel := rec55.Releases[1]
		if boxRel.ReleaseID != "rel-gould-box" || !boxRel.IsBoxSet || boxRel.DiscCount == nil || *boxRel.DiscCount != 81 || boxRel.DiscStart == nil || *boxRel.DiscStart != 1 {
			t.Fatalf("rec55 boxRel = %+v", boxRel)
		}
		if boxRel.Items[0].DigitalCopies[0].VerifyStatus != "failed" || boxRel.Items[0].DigitalCopies[0].HasBackup {
			t.Fatalf("box digital copy = %+v", boxRel.Items[0].DigitalCopies[0])
		}
		// Single copy unverified on ml5060.
		mlRel := rec55.Releases[0]
		if mlRel.Items[0].DigitalCopies[0].VerifyStatus != "unverified" || mlRel.Items[0].DigitalCopies[0].HasBackup {
			t.Fatalf("ml5060 digital copy = %+v", mlRel.Items[0].DigitalCopies[0])
		}
		rawMLItem := rawRec55["releases"].([]any)[0].(map[string]any)["items"].([]any)[0].(map[string]any)
		if v, exists := rawMLItem["notes"]; !exists || v != nil {
			t.Fatalf("ml5060 item.notes = (%v, exists=%v), want explicit null", v, exists)
		}

		// rec81: IM 37779 has 2 active items (revoked excluded), shared cover_url, digital copy verified+backed up NOT inflating items.
		rec81 := resp.Recordings[1]
		if rec81.RecordingID != "rec-gould-1981" || rec81.PersonalNote == nil || len(rec81.Releases) != 2 {
			t.Fatalf("rec81 = %+v", rec81)
		}
		imRel := rec81.Releases[0]
		if imRel.ReleaseID != "rel-im37779" || imRel.CoverURL == nil || *imRel.CoverURL != "/api/v1/gallery/covers/cov-im37779" {
			t.Fatalf("imRel cover = %+v", imRel)
		}
		if len(imRel.Items) != 2 {
			t.Fatalf("imRel active items = %d, want 2 (revoked excluded, digital_copies excluded)", len(imRel.Items))
		}
		if imRel.Items[0].DigitalCopies[0].VerifyStatus != "verified" || !imRel.Items[0].DigitalCopies[0].HasBackup {
			t.Fatalf("im-1 digital copy = %+v, want verified + has_backup=true", imRel.Items[0].DigitalCopies[0])
		}
		rawItem2Copies := raw["recordings"].([]any)[1].(map[string]any)["releases"].([]any)[0].(map[string]any)["items"].([]any)[1].(map[string]any)["digital_copies"]
		if arr, ok := rawItem2Copies.([]any); !ok || len(arr) != 0 {
			t.Fatalf("item-im-2 digital_copies = %#v, want []", rawItem2Copies)
		}
		// Box Set entry on rec81 points to Disc 80.
		if rec81.Releases[1].DiscStart == nil || *rec81.Releases[1].DiscStart != 80 {
			t.Fatalf("rec81 box DiscStart = %v, want 80", rec81.Releases[1].DiscStart)
		}
	})

	t.Run("search-index 5 groups aliases and notes scopes", func(t *testing.T) {
		rec, _ := doJSONGet(t, handler, "/api/v1/classical/search-index")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		var idx ClassicalSearchIndexResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &idx); err != nil {
			t.Fatal(err)
		}
		if len(idx.Works) != 3 || len(idx.Composers) != 2 || len(idx.Performers) != 2 || len(idx.Releases) != 5 || len(idx.Notes) != 2 {
			t.Fatalf("unexpected counts: works=%d composers=%d performers=%d releases=%d notes=%d",
				len(idx.Works), len(idx.Composers), len(idx.Performers), len(idx.Releases), len(idx.Notes))
		}
		// Check Gould performer primary recording points to latest (1981).
		foundGould := false
		foundBernstein := false
		for _, p := range idx.Performers {
			if p.Name == "Glenn Gould" {
				foundGould = true
				if p.ArtistID == nil || *p.ArtistID != "art-gould" || p.RecordingCount != 2 || p.PrimaryRecordingID != "rec-gould-1981" {
					t.Fatalf("gould performer = %+v", p)
				}
				if len(p.Aliases) == 0 {
					t.Fatalf("expected gould aliases, got %+v", p)
				}
			}
			if p.Name == "Leonard Bernstein" {
				foundBernstein = true
				if p.ArtistID != nil || p.PrimaryWorkID != "w-op125" {
					t.Fatalf("bernstein performer = %+v", p)
				}
			}
		}
		if !foundGould || !foundBernstein {
			t.Fatalf("missing expected performers: %+v", idx.Performers)
		}
	})

	t.Run("404 405 and Pop isolation", func(t *testing.T) {
		for _, path := range []string{
			"/api/v1/classical/composers/nonexistent/works",
			"/api/v1/classical/works/nonexistent",
			"/api/v1/classical/works/w-pop-1",
		} {
			r := httptest.NewRecorder()
			handler.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
			if r.Code != http.StatusNotFound {
				t.Fatalf("GET %s status = %d, want 404", path, r.Code)
			}
		}
		// Even with GalleryWritable=true, classical routes remain read-only.
		r := httptest.NewRecorder()
		handler.ServeHTTP(r, httptest.NewRequest(http.MethodPost, "/api/v1/classical/composers", nil))
		if r.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST classical status = %d, want 405", r.Code)
		}
		// Pop albums only includes rel-pop-1 (classical excluded).
		popRec, _ := doJSONGet(t, handler, "/api/v1/pop/albums")
		if popRec.Code != http.StatusOK {
			t.Fatalf("GET pop/albums status = %d", popRec.Code)
		}
		if !strings.Contains(popRec.Body.String(), "Pop Album One") || strings.Contains(popRec.Body.String(), "Goldberg") {
			t.Fatalf("unexpected pop/albums isolation: %s", popRec.Body.String())
		}
	})

	t.Run("empty database returns non-nil empty arrays", func(t *testing.T) {
		emptyDB, err := storage.Open(context.Background(), filepath.Join(t.TempDir(), "empty.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = emptyDB.Close() })
		h := NewReadOnlyAPIHandler(NewLedgerService(emptyDB), NewAssetService(emptyDB), ServeOptions{})

		_, p1 := doJSONGet(t, h, "/api/v1/classical/composers")
		if a, ok := p1["curation_works"].([]any); !ok || len(a) != 0 {
			t.Fatalf("empty curation_works = %#v", p1["curation_works"])
		}
		if a, ok := p1["composers"].([]any); !ok || len(a) != 0 {
			t.Fatalf("empty composers = %#v", p1["composers"])
		}
		_, si := doJSONGet(t, h, "/api/v1/classical/search-index")
		for _, k := range []string{"works", "composers", "performers", "releases", "notes"} {
			if a, ok := si[k].([]any); !ok || len(a) != 0 {
				t.Fatalf("empty search-index.%s = %#v", k, si[k])
			}
		}
	})
}
