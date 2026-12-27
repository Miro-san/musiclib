package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestLedgerStoreEndToEndAndIdempotency(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewLedgerStore(db)

	// 1. Create artist + replay + conflict.
	aReq := IdempotencyRequest{Scope: "artist.create", Key: "k-a1", RequestHash: "h-a1"}
	aRes, err := store.CreateArtist(ctx, aReq, CreateArtistParams{ID: fixtureArtistID, CanonicalName: "David Tao"})
	if err != nil || aRes.Replayed || aRes.Value.CanonicalName != "David Tao" {
		t.Fatalf("CreateArtist = %+v err=%v", aRes, err)
	}
	aReplay, err := store.CreateArtist(ctx, aReq, CreateArtistParams{ID: fixtureArtist2ID, CanonicalName: "Other"})
	if err != nil || !aReplay.Replayed || aReplay.Value.ID != fixtureArtistID {
		t.Fatalf("CreateArtist replay = %+v err=%v", aReplay, err)
	}
	if _, err := store.CreateArtist(ctx, IdempotencyRequest{Scope: "artist.create", Key: "k-a1", RequestHash: "h-diff"}, CreateArtistParams{ID: fixtureArtist2ID, CanonicalName: "Other"}); !errors.Is(err, ErrIdempotencyConflict) {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}

	// 2. Add alias + duplicate conflict.
	if _, err := store.AddAlias(ctx, IdempotencyRequest{Scope: "alias.add", Key: "k-al1", RequestHash: "h-al1"}, AddAliasParams{
		ID: fixtureAliasID, ArtistID: fixtureArtistID, Alias: "陶喆", Kind: core.AliasAlternate,
	}); err != nil {
		t.Fatalf("AddAlias: %v", err)
	}
	if _, err := store.AddAlias(ctx, IdempotencyRequest{Scope: "alias.add", Key: "k-al2", RequestHash: "h-al2"}, AddAliasParams{
		ID: "22222222-2222-4222-8222-222222222223", ArtistID: fixtureArtistID, Alias: "陶喆", Kind: core.AliasAlternate,
	}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate alias err = %v, want core.ErrConflict", err)
	}

	// 3. Set display name twice -> history has 2 append-only rows, canonical name intact.
	if _, err := store.SetDisplayName(ctx, IdempotencyRequest{Scope: "artist.display", Key: "k-d1", RequestHash: "h-d1"}, SetDisplayNameParams{
		PreferenceID: fixturePrefID, HistoryID: fixturePrefHistID, ArtistID: fixtureArtistID, DisplayName: "陶喆", Reason: "prefer Chinese",
	}); err != nil {
		t.Fatalf("SetDisplayName #1: %v", err)
	}
	if _, err := store.SetDisplayName(ctx, IdempotencyRequest{Scope: "artist.display", Key: "k-d2", RequestHash: "h-d2"}, SetDisplayNameParams{
		PreferenceID: "33333333-3333-4333-8333-333333333339", HistoryID: "33333333-3333-4333-8333-333333333335", ArtistID: fixtureArtistID, DisplayName: "陶喆 (David Tao)", Reason: "bilingual",
	}); err != nil {
		t.Fatalf("SetDisplayName #2: %v", err)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM display_preference_history`); n != 2 {
		t.Fatalf("display_preference_history rows = %d, want 2", n)
	}
	artists, err := store.FindArtists(ctx, "陶喆")
	if err != nil || len(artists) != 1 || artists[0].CanonicalName != "David Tao" || artists[0].DisplayName != "陶喆 (David Tao)" {
		t.Fatalf("FindArtists = %+v err=%v", artists, err)
	}

	// 4. Create pending release (with credited_name preserved), then confirm it.
	yr := 1997
	relRes, err := store.CreateRelease(ctx, IdempotencyRequest{Scope: "release.create", Key: "k-r1", RequestHash: "h-r1"}, CreateReleaseParams{
		ID: fixtureRelease1ID,
		Input: core.CreateReleaseInput{
			Title:         "David Tao",
			ReleaseYear:   &yr,
			YearPrecision: core.YearExact,
			Artists:       []core.CreateReleaseArtistInput{{ArtistID: fixtureArtistID, Position: 1, Role: core.RoleMain, CreditedName: "David Tao"}},
		},
	})
	if err != nil || relRes.Value.Status != core.ReleasePendingConfirmation {
		t.Fatalf("CreateRelease = %+v err=%v", relRes, err)
	}
	if relRes.Value.Artists[0].CreditedName != "David Tao" {
		t.Fatalf("credited_name mutated: %+v", relRes.Value.Artists)
	}
	confRes, err := store.ConfirmRelease(ctx, IdempotencyRequest{Scope: "release.confirm", Key: "k-rc1", RequestHash: "h-rc1"}, ConfirmReleaseParams{
		DecisionID: fixtureDecisionID, ReleaseID: fixtureRelease1ID, Reason: "checked booklet", EvidenceJSON: `{"barcode":"4710000000001"}`, DecidedBy: "owner",
	})
	if err != nil || confRes.Value.Release.Status != core.ReleaseConfirmed {
		t.Fatalf("ConfirmRelease = %+v err=%v", confRes, err)
	}
	if _, err := store.ConfirmRelease(ctx, IdempotencyRequest{Scope: "release.confirm", Key: "k-rc2", RequestHash: "h-rc2"}, ConfirmReleaseParams{
		DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee2", ReleaseID: fixtureRelease1ID, Reason: "again", EvidenceJSON: `{}`, DecidedBy: "owner",
	}); !errors.Is(err, core.ErrReleaseAlreadyConfirmed) {
		t.Fatalf("second confirm err = %v", err)
	}

	// 5. Add physical copy, reject implicit duplicate, allow explicit additional copy, add separate digital.
	item1, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i1", RequestHash: "h-i1"}, AddItemParams{
		ItemID: fixtureItem1ID, DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee3",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, Reason: "bought CD #1", DecidedBy: "owner"},
	})
	if err != nil || item1.Value.ClaimIntent != "initial" || item1.Value.ClaimOrdinal != 1 {
		t.Fatalf("AddItem #1 = %+v err=%v", item1, err)
	}
	if _, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i2-bad", RequestHash: "h-i2-bad"}, AddItemParams{
		ItemID: fixtureItem2ID, DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee4",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, Reason: "bought CD #2", DecidedBy: "owner"},
	}); !errors.Is(err, core.ErrAdditionalCopyRequired) {
		t.Fatalf("duplicate without flag err = %v", err)
	}
	item2, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i2", RequestHash: "h-i2"}, AddItemParams{
		ItemID: fixtureItem2ID, DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee5",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, AdditionalCopy: true, Reason: "bought CD #2", DecidedBy: "owner"},
	})
	if err != nil || item2.Value.ClaimIntent != "additional" || item2.Value.ClaimOrdinal != 2 {
		t.Fatalf("AddItem #2 = %+v err=%v", item2, err)
	}
	if _, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i3", RequestHash: "h-i3"}, AddItemParams{
		ItemID: fixtureItem3ID, DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee6",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindDigital, Reason: "bought FLAC", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("AddItem digital: %v", err)
	}

	// 6. UpdateItem modifies shelf_location without altering kind or release_id.
	shelf := "Box A"
	upd, err := store.UpdateItem(ctx, IdempotencyRequest{Scope: "item.update", Key: "k-u1", RequestHash: "h-u1"}, core.UpdateItemInput{
		ItemID: fixtureItem1ID, ShelfLocation: &shelf,
	})
	if err != nil || upd.Value.ShelfLocation != "Box A" || upd.Value.Kind != core.KindPhysical || upd.Value.ReleaseID != fixtureRelease1ID || upd.Value.Version != 2 {
		t.Fatalf("UpdateItem = %+v err=%v", upd, err)
	}

	// 7. Pagination returns all 3 items across pages deterministically.
	p1, err := store.ListItems(ctx, ItemFilter{Limit: 2})
	if err != nil || len(p1.Items) != 2 || p1.NextCursor == "" {
		t.Fatalf("page1 = %+v err=%v", p1, err)
	}
	p2, err := store.ListItems(ctx, ItemFilter{Limit: 2, Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 1 || p2.NextCursor != "" {
		t.Fatalf("page2 = %+v err=%v", p2, err)
	}

	// 8. Stats computed by core match exact K2/K3 semantics.
	items, releases, err := store.LoadItemsAndReleases(ctx)
	if err != nil {
		t.Fatalf("LoadItemsAndReleases: %v", err)
	}
	stats, err := core.ComputeCollectionStats(items, releases)
	if err != nil {
		t.Fatalf("ComputeCollectionStats: %v", err)
	}
	wantStats := core.CollectionStats{TotalItems: 3, PhysicalItems: 2, DigitalItems: 1, TotalDistinctReleases: 1, ConfirmedReleases: 1}
	if stats != wantStats {
		t.Fatalf("stats = %+v, want %+v", stats, wantStats)
	}

	// 9. Evidence and external identity link write append-only audit rows.
	ev, err := store.RecordEvidence(ctx, IdempotencyRequest{Scope: "evidence.record", Key: "k-ev1", RequestHash: "h-ev1"}, RecordEvidenceParams{
		ID: fixtureSourceID, EntityType: "release", EntityID: fixtureRelease1ID, Provider: "musicbrainz", PayloadJSON: `{"id":"mb-1"}`, ContentHash: "sha256:abc",
	})
	if err != nil {
		t.Fatalf("RecordEvidence: %v", err)
	}
	if _, err := store.LinkExternalIdentity(ctx, IdempotencyRequest{Scope: "extid.link", Key: "k-ext1", RequestHash: "h-ext1"}, LinkExternalIdentityParams{
		ExtID: fixtureExtID, DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeee7",
		Provider: "musicbrainz", EntityType: "release", EntityID: fixtureRelease1ID, ExternalID: "mb-1",
		SourceMetadataID: ev.Value.ID, Reason: "manual match", DecidedBy: "owner",
	}); err != nil {
		t.Fatalf("LinkExternalIdentity: %v", err)
	}
	if n := queryInt(t, db, `SELECT COUNT(*) FROM identity_decisions`); n != 1 {
		t.Fatalf("identity_decisions rows = %d, want 1", n)
	}
	decisions, err := store.ListDecisions(ctx, fixtureRelease1ID)
	if err != nil || len(decisions) != 4 {
		t.Fatalf("ListDecisions = %d err=%v, want 4 (1 confirm + 3 claims)", len(decisions), err)
	}
}

func TestListItemsWholeSecondTimestampOrdering(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewLedgerStore(db)

	if _, err := store.CreateArtist(ctx, IdempotencyRequest{Scope: "artist.create", Key: "k-a", RequestHash: "h-a"}, CreateArtistParams{
		ID: fixtureArtistID, CanonicalName: "Artist",
	}); err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	relIDs := []string{
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa2",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa3",
		"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa4",
	}
	for i, rid := range relIDs {
		if _, err := store.CreateRelease(ctx, IdempotencyRequest{Scope: "release.create", Key: "k-r-" + rid, RequestHash: "h-r-" + rid}, CreateReleaseParams{
			ID: rid, Input: core.CreateReleaseInput{Title: "Album " + string(rune('A'+i)), YearPrecision: core.YearUnknown},
		}); err != nil {
			t.Fatalf("CreateRelease %d: %v", i, err)
		}
	}

	times := []time.Time{
		time.Date(2026, 12, 27, 10, 0, 5, 0, time.UTC),
		time.Date(2026, 12, 27, 10, 0, 5, 100_000_000, time.UTC),
		time.Date(2026, 12, 27, 10, 0, 5, 900_000_000, time.UTC),
		time.Date(2026, 12, 27, 10, 0, 6, 0, time.UTC),
	}
	// Deliberately use descending IDs so ordering can only come from fixed-width timestamps.
	itemIDs := []string{
		"dddddddd-dddd-4ddd-8ddd-ddddddddddd4",
		"dddddddd-dddd-4ddd-8ddd-ddddddddddd3",
		"dddddddd-dddd-4ddd-8ddd-ddddddddddd2",
		"dddddddd-dddd-4ddd-8ddd-ddddddddddd1",
	}
	idx := 0
	store.now = func() time.Time { return times[idx] }

	for i := range itemIDs {
		idx = i
		res, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i-" + itemIDs[i], RequestHash: "h-i-" + itemIDs[i]}, AddItemParams{
			ItemID:     itemIDs[i],
			DecisionID: "eeeeeeee-eeee-4eee-8eee-eeeeeeeeee0" + string(rune('1'+i)),
			Input:      core.AddItemInput{ReleaseID: relIDs[i], Kind: core.KindPhysical, Reason: "test", DecidedBy: "owner"},
		})
		if err != nil {
			t.Fatalf("AddItem %d: %v", i, err)
		}
		ts := res.Value.Item.CreatedAt
		if len(ts) != 30 || ts[len(ts)-1] != 'Z' {
			t.Fatalf("item %d CreatedAt = %q (len=%d), want fixed-width 30-char UTC timestamp", i, ts, len(ts))
		}
	}

	p1, err := store.ListItems(ctx, ItemFilter{Limit: 2})
	if err != nil || len(p1.Items) != 2 || p1.NextCursor == "" {
		t.Fatalf("page1 = %+v err=%v", p1, err)
	}
	p2, err := store.ListItems(ctx, ItemFilter{Limit: 2, Cursor: p1.NextCursor})
	if err != nil || len(p2.Items) != 2 || p2.NextCursor != "" {
		t.Fatalf("page2 = %+v err=%v", p2, err)
	}
	gotOrder := []string{p1.Items[0].ID, p1.Items[1].ID, p2.Items[0].ID, p2.Items[1].ID}
	for i := range itemIDs {
		if gotOrder[i] != itemIDs[i] {
			t.Fatalf("order = %v, want %v", gotOrder, itemIDs)
		}
	}
}

func TestUpdateItemOptimisticLock(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewLedgerStore(db)

	if _, err := store.CreateRelease(ctx, IdempotencyRequest{Scope: "release.create", Key: "k-r", RequestHash: "h-r"}, CreateReleaseParams{
		ID: fixtureRelease1ID, Input: core.CreateReleaseInput{Title: "Album", YearPrecision: core.YearUnknown},
	}); err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}
	if _, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i", RequestHash: "h-i"}, AddItemParams{
		ItemID: fixtureItem1ID, DecisionID: fixtureDecisionID,
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, Reason: "buy", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}

	v1, v2 := 1, 2
	note1, noteStale, note2 := "first edit", "stale edit", "second edit"

	res1, err := store.UpdateItem(ctx, IdempotencyRequest{Scope: "item.update", Key: "k-u1", RequestHash: "h-u1"}, core.UpdateItemInput{
		ItemID: fixtureItem1ID, ExpectedVersion: &v1, Notes: &note1,
	})
	if err != nil || res1.Value.Version != 2 || res1.Value.Notes != note1 {
		t.Fatalf("update v1 = %+v err=%v", res1, err)
	}

	if _, err := store.UpdateItem(ctx, IdempotencyRequest{Scope: "item.update", Key: "k-u-stale", RequestHash: "h-u-stale"}, core.UpdateItemInput{
		ItemID: fixtureItem1ID, ExpectedVersion: &v1, Notes: &noteStale,
	}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale update err = %v, want core.ErrConflict", err)
	}

	detail, err := store.GetItem(ctx, fixtureItem1ID)
	if err != nil || detail.Item.Notes != note1 || detail.Item.Version != 2 {
		t.Fatalf("after stale conflict item = %+v err=%v", detail.Item, err)
	}

	res2, err := store.UpdateItem(ctx, IdempotencyRequest{Scope: "item.update", Key: "k-u2", RequestHash: "h-u2"}, core.UpdateItemInput{
		ItemID: fixtureItem1ID, ExpectedVersion: &v2, Notes: &note2,
	})
	if err != nil || res2.Value.Version != 3 || res2.Value.Notes != note2 {
		t.Fatalf("update v2 = %+v err=%v", res2, err)
	}
}

func TestEvidenceAndExternalIdentityRejectMissingEntity(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewLedgerStore(db)

	if _, err := store.RecordEvidence(ctx, IdempotencyRequest{Scope: "evidence.record", Key: "k-ev-miss", RequestHash: "h-ev-miss"}, RecordEvidenceParams{
		ID: fixtureSourceID, EntityType: "release", EntityID: "no-such-release",
		Provider: "musicbrainz", PayloadJSON: `{"id":"mb-1"}`, ContentHash: "sha256:miss",
	}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("RecordEvidence missing entity err = %v, want core.ErrNotFound", err)
	}

	if _, err := store.LinkExternalIdentity(ctx, IdempotencyRequest{Scope: "extid.link", Key: "k-ext-miss", RequestHash: "h-ext-miss"}, LinkExternalIdentityParams{
		ExtID: fixtureExtID, DecisionID: fixtureDecisionID,
		Provider: "musicbrainz", EntityType: "artist", EntityID: "no-such-artist",
		ExternalID: "mb-1", Reason: "test", DecidedBy: "owner",
	}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("LinkExternalIdentity missing entity err = %v, want core.ErrNotFound", err)
	}
}

func TestK6UpdateArtistReleaseRevokeAndSearch(t *testing.T) {
	ctx := context.Background()
	db, _ := openFixtureDB(t)
	store := NewLedgerStore(db)
	strPtr := func(s string) *string { return &s }
	intPtr := func(v int) *int { return &v }

	// Seed artist, alias, display_name, release (with original credited_name).
	if _, err := store.CreateArtist(ctx, IdempotencyRequest{Scope: "artist.create", Key: "k-a", RequestHash: "h-a"}, CreateArtistParams{
		ID: fixtureArtistID, CanonicalName: "Old Name",
	}); err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	if _, err := store.AddAlias(ctx, IdempotencyRequest{Scope: "alias.add", Key: "k-al", RequestHash: "h-al"}, AddAliasParams{
		ID: fixtureAliasID, ArtistID: fixtureArtistID, Alias: "100%_Wildcard", Kind: core.AliasAlternate,
	}); err != nil {
		t.Fatalf("AddAlias: %v", err)
	}
	if _, err := store.SetDisplayName(ctx, IdempotencyRequest{Scope: "artist.dn", Key: "k-dn", RequestHash: "h-dn"}, SetDisplayNameParams{
		PreferenceID: fixturePrefID, HistoryID: fixturePrefHistID, ArtistID: fixtureArtistID, DisplayName: "我的陶喆",
	}); err != nil {
		t.Fatalf("SetDisplayName: %v", err)
	}
	if _, err := store.CreateRelease(ctx, IdempotencyRequest{Scope: "rel.create", Key: "k-r1", RequestHash: "h-r1"}, CreateReleaseParams{
		ID: fixtureRelease1ID,
		Input: core.CreateReleaseInput{
			Title:         "Typo Album",
			YearPrecision: core.YearUnknown,
			Artists:       []core.CreateReleaseArtistInput{{ArtistID: fixtureArtistID, Position: 1, Role: core.RoleMain, CreditedName: "Original Credit"}},
		},
	}); err != nil {
		t.Fatalf("CreateRelease: %v", err)
	}

	// UpdateArtist preserves credited_name and display_name; optimistic lock works.
	ua, err := store.UpdateArtist(ctx, IdempotencyRequest{Scope: "artist.update", Key: "k-au1", RequestHash: "h-au1"}, UpdateArtistParams{
		Input: core.UpdateArtistInput{ArtistID: fixtureArtistID, ExpectedVersion: intPtr(1), CanonicalName: strPtr("David Tao")},
	})
	if err != nil || ua.Value.CanonicalName != "David Tao" || ua.Value.Version != 2 || ua.Value.DisplayName != "我的陶喆" {
		t.Fatalf("UpdateArtist = (%+v, %v)", ua, err)
	}
	if _, err := store.UpdateArtist(ctx, IdempotencyRequest{Scope: "artist.update", Key: "k-au-stale", RequestHash: "h-au-stale"}, UpdateArtistParams{
		Input: core.UpdateArtistInput{ArtistID: fixtureArtistID, ExpectedVersion: intPtr(1), Notes: strPtr("stale")},
	}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale UpdateArtist err = %v, want ErrConflict", err)
	}

	// UpdateRelease on pending_confirmation needs no reason/audit.
	ur1, err := store.UpdateRelease(ctx, IdempotencyRequest{Scope: "rel.update", Key: "k-ru1", RequestHash: "h-ru1"}, UpdateReleaseParams{
		DecisionID: "d-ru1",
		Input:      core.UpdateReleaseInput{ReleaseID: fixtureRelease1ID, ExpectedVersion: intPtr(1), Title: strPtr("Blue Album"), ReleaseYear: intPtr(1997)},
	})
	if err != nil || ur1.Value.Release.Title != "Blue Album" || ur1.Value.Release.YearPrecision != core.YearExact || ur1.Value.Decision != nil {
		t.Fatalf("UpdateRelease(pending) = (%+v, %v)", ur1, err)
	}
	if ur1.Value.Release.Artists[0].CreditedName != "Original Credit" {
		t.Fatalf("credited_name mutated after UpdateArtist: %+v", ur1.Value.Release.Artists)
	}

	// Confirm release, then verify confirmed identity edit requires reason and appends amend_confirmed_release.
	if _, err := store.ConfirmRelease(ctx, IdempotencyRequest{Scope: "rel.confirm", Key: "k-rc", RequestHash: "h-rc"}, ConfirmReleaseParams{
		DecisionID: fixtureDecisionID, ReleaseID: fixtureRelease1ID, Reason: "checked booklet", EvidenceJSON: `{"barcode":"4710"}`, DecidedBy: "owner",
	}); err != nil {
		t.Fatalf("ConfirmRelease: %v", err)
	}
	if _, err := store.UpdateRelease(ctx, IdempotencyRequest{Scope: "rel.update", Key: "k-ru-noreason", RequestHash: "h-ru-nr"}, UpdateReleaseParams{
		DecisionID: "d-ru-nr",
		Input:      core.UpdateReleaseInput{ReleaseID: fixtureRelease1ID, Title: strPtr("No Reason")},
	}); !errors.Is(err, core.ErrInvalidInput) {
		t.Fatalf("confirmed identity edit without reason err = %v, want ErrInvalidInput", err)
	}
	ur2, err := store.UpdateRelease(ctx, IdempotencyRequest{Scope: "rel.update", Key: "k-ru2", RequestHash: "h-ru2"}, UpdateReleaseParams{
		DecisionID: "d-ru2",
		Input:      core.UpdateReleaseInput{ReleaseID: fixtureRelease1ID, Label: strPtr("Shock"), Reason: "read obi", DecidedBy: "owner"},
	})
	if err != nil || ur2.Value.Decision == nil || ur2.Value.Decision.Action != core.DecisionAmendConfirmedRelease {
		t.Fatalf("UpdateRelease(confirmed identity) = (%+v, %v)", ur2, err)
	}
	ur3, err := store.UpdateRelease(ctx, IdempotencyRequest{Scope: "rel.update", Key: "k-ru3", RequestHash: "h-ru3"}, UpdateReleaseParams{
		DecisionID: "d-ru3",
		Input:      core.UpdateReleaseInput{ReleaseID: fixtureRelease1ID, Notes: strPtr("mint sleeve")},
	})
	if err != nil || ur3.Value.Decision != nil {
		t.Fatalf("UpdateRelease(confirmed notes-only) = (%+v, %v)", ur3, err)
	}

	// Claim item, test search across title/canonical/alias/display/credited/ArtistID and LIKE escaping.
	if _, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i1", RequestHash: "h-i1"}, AddItemParams{
		ItemID: fixtureItem1ID, DecisionID: "d-ci1",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, Reason: "bought", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("AddItem: %v", err)
	}
	for _, q := range []string{"blue", "DAVID", "我的陶喆", "original credit", "100%_wild"} {
		page, err := store.ListItems(ctx, ItemFilter{Query: q})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != fixtureItem1ID {
			t.Fatalf("ListItems(Query=%q) = (%+v, %v), want 1 hit", q, page.Items, err)
		}
	}
	// Escaped wildcard must not match arbitrary text.
	if page, err := store.ListItems(ctx, ItemFilter{Query: "100%Xwild"}); err != nil || len(page.Items) != 0 {
		t.Fatalf("escaped LIKE wildcard matched unexpectedly: %+v err=%v", page.Items, err)
	}
	if page, err := store.ListItems(ctx, ItemFilter{ArtistID: fixtureArtistID}); err != nil || len(page.Items) != 1 {
		t.Fatalf("ListItems(ArtistID) = (%+v, %v), want 1", page.Items, err)
	}

	// Soft-revoke item: audit recorded, double revoke & UpdateItem rejected, excluded from default list & stats.
	rev, err := store.RevokeItem(ctx, IdempotencyRequest{Scope: "item.revoke", Key: "k-rev1", RequestHash: "h-rev1"}, RevokeItemParams{
		DecisionID: "d-rev1",
		Input:      core.RevokeItemInput{ItemID: fixtureItem1ID, ExpectedVersion: intPtr(1), Reason: "sold CD", DecidedBy: "owner"},
	})
	if err != nil || rev.Value.Item.Status != core.ItemRevoked || rev.Value.Item.RevokedAt == "" {
		t.Fatalf("RevokeItem = (%+v, %v)", rev, err)
	}
	if _, err := store.RevokeItem(ctx, IdempotencyRequest{Scope: "item.revoke", Key: "k-rev-dup", RequestHash: "h-rev-dup"}, RevokeItemParams{
		DecisionID: "d-rev-dup",
		Input:      core.RevokeItemInput{ItemID: fixtureItem1ID, Reason: "again", DecidedBy: "owner"},
	}); !errors.Is(err, core.ErrItemAlreadyRevoked) {
		t.Fatalf("double RevokeItem err = %v, want ErrItemAlreadyRevoked", err)
	}
	if _, err := store.UpdateItem(ctx, IdempotencyRequest{Scope: "item.update", Key: "k-u-rev", RequestHash: "h-u-rev"}, core.UpdateItemInput{
		ItemID: fixtureItem1ID, Notes: strPtr("nope"),
	}); !errors.Is(err, core.ErrItemAlreadyRevoked) {
		t.Fatalf("UpdateItem on revoked err = %v, want ErrItemAlreadyRevoked", err)
	}
	if page, err := store.ListItems(ctx, ItemFilter{}); err != nil || len(page.Items) != 0 {
		t.Fatalf("default ListItems after revoke = (%+v, %v), want 0", page.Items, err)
	}
	if page, err := store.ListItems(ctx, ItemFilter{IncludeRevoked: true}); err != nil || len(page.Items) != 1 {
		t.Fatalf("ListItems(IncludeRevoked) = (%+v, %v), want 1", page.Items, err)
	}
	if items, rels, err := store.LoadItemsAndReleases(ctx); err != nil {
		t.Fatalf("LoadItemsAndReleases: %v", err)
	} else if st, err := core.ComputeCollectionStats(items, rels); err != nil || st.TotalItems != 0 {
		t.Fatalf("stats after revoke = (%+v, %v), want TotalItems=0", st, err)
	}

	// Re-claiming same release & kind after revoke counts as initial (no --another-copy required).
	reclaim, err := store.AddItem(ctx, IdempotencyRequest{Scope: "item.add", Key: "k-i2", RequestHash: "h-i2"}, AddItemParams{
		ItemID: fixtureItem2ID, DecisionID: "d-ci2",
		Input: core.AddItemInput{ReleaseID: fixtureRelease1ID, Kind: core.KindPhysical, Reason: "rebought", DecidedBy: "owner"},
	})
	if err != nil || reclaim.Value.ClaimIntent != "initial" || reclaim.Value.ClaimOrdinal != 1 {
		t.Fatalf("reclaim after revoke = (%+v, %v), want initial ordinal 1", reclaim, err)
	}

	detail, err := store.GetItem(ctx, fixtureItem1ID)
	if err != nil || detail.ClaimDecision == nil || detail.RevokeDecision == nil {
		t.Fatalf("GetItem(revoked) missing audit decisions: %+v err=%v", detail, err)
	}
}
