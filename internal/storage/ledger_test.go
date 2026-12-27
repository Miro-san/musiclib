package storage

import (
	"context"
	"errors"
	"testing"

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
