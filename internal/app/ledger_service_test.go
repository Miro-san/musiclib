package app

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
	"github.com/Miro-san/musiclib/internal/storage"
)

func openTestService(t *testing.T) *LedgerService {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "musiclib.db")
	db, err := storage.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewLedgerService(db)
}

func TestLedgerServiceCoreV1Workflow(t *testing.T) {
	ctx := context.Background()
	svc := openTestService(t)

	// UUID v4 artist with alias and display preference.
	ar, err := svc.CreateArtist(ctx, CreateArtistRequest{IdempotencyKey: "a1", CanonicalName: "David Tao"})
	if err != nil {
		t.Fatalf("CreateArtist: %v", err)
	}
	if err := core.ValidateUUIDv4(ar.Value.ID); err != nil {
		t.Fatalf("artist ID not UUID v4: %v", err)
	}
	// Replay returns exact same artist.
	ar2, err := svc.CreateArtist(ctx, CreateArtistRequest{IdempotencyKey: "a1", CanonicalName: "David Tao"})
	if err != nil || !ar2.Replayed || ar2.Value.ID != ar.Value.ID {
		t.Fatalf("replay artist = %+v err=%v", ar2, err)
	}

	if _, err := svc.AddAlias(ctx, AddAliasRequest{ArtistID: ar.Value.ID, Alias: "陶喆"}); err != nil {
		t.Fatalf("AddAlias: %v", err)
	}
	if _, err := svc.SetDisplayName(ctx, SetDisplayNameRequest{ArtistID: ar.Value.ID, DisplayName: "陶喆", Reason: "personal"}); err != nil {
		t.Fatalf("SetDisplayName: %v", err)
	}

	yr := 1997
	rel, err := svc.CreateRelease(ctx, CreateReleaseRequest{
		Input: core.CreateReleaseInput{
			Title:       "David Tao",
			ReleaseYear: &yr,
			Artists:     []core.CreateReleaseArtistInput{{ArtistID: ar.Value.ID, Position: 1, CreditedName: "David Tao"}},
		},
	})
	if err != nil || rel.Value.Status != core.ReleasePendingConfirmation {
		t.Fatalf("CreateRelease = %+v err=%v", rel, err)
	}

	// Claim item while release is still pending_confirmation (K4).
	it1, err := svc.AddItem(ctx, AddItemRequest{
		IdempotencyKey: "i1",
		Input: core.AddItemInput{
			ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "own CD", DecidedBy: "owner",
		},
	})
	if err != nil {
		t.Fatalf("AddItem pending: %v", err)
	}
	if st, err := svc.Stats(ctx); err != nil || st.TotalItems != 1 || st.PendingConfirmationReleases != 1 || st.ConfirmedReleases != 0 {
		t.Fatalf("stats while pending = %+v err=%v", st, err)
	}

	// Confirm release -> stats move release from pending to confirmed.
	if _, err := svc.ConfirmRelease(ctx, ConfirmReleaseRequest{
		ReleaseID: rel.Value.ID, Reason: "checked matrix", EvidenceJSON: `{"matrix":"TW-97"}`, DecidedBy: "owner",
	}); err != nil {
		t.Fatalf("ConfirmRelease: %v", err)
	}
	if st, err := svc.Stats(ctx); err != nil || st.ConfirmedReleases != 1 || st.PendingConfirmationReleases != 0 {
		t.Fatalf("stats after confirm = %+v err=%v", st, err)
	}

	// Explicit duplicate physical copy + separate digital copy.
	if _, err := svc.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, Reason: "dup", DecidedBy: "owner"},
	}); !errors.Is(err, core.ErrAdditionalCopyRequired) {
		t.Fatalf("implicit dup err = %v", err)
	}
	if _, err := svc.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindPhysical, AdditionalCopy: true, Reason: "sealed spare", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("explicit additional copy: %v", err)
	}
	if _, err := svc.AddItem(ctx, AddItemRequest{
		Input: core.AddItemInput{ReleaseID: rel.Value.ID, Kind: core.KindDigital, Reason: "bought Qobuz", DecidedBy: "owner"},
	}); err != nil {
		t.Fatalf("digital purchase: %v", err)
	}

	// Barcode rejected as external identity provider (K5).
	if _, err := svc.LinkExternalIdentity(ctx, LinkExternalIdentityRequest{
		Provider: "barcode", EntityType: "release", EntityID: rel.Value.ID, ExternalID: "471", Reason: "scan", DecidedBy: "owner",
	}); !errors.Is(err, core.ErrBarcodeNotExternalID) {
		t.Fatalf("barcode link err = %v", err)
	}

	detail, err := svc.GetItem(ctx, it1.Value.Item.ID)
	if err != nil || detail.ClaimDecision == nil || detail.Release.Status != core.ReleaseConfirmed {
		t.Fatalf("GetItem = %+v err=%v", detail, err)
	}
	if v, err := svc.SchemaVersion(ctx); err != nil || v != storage.LatestSchemaVersion {
		t.Fatalf("SchemaVersion = (%d, %v)", v, err)
	}
}
