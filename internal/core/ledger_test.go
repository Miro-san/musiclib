package core

import (
	"errors"
	"strings"
	"testing"
)

func intPtr(v int) *int       { return &v }
func int64Ptr(v int64) *int64 { return &v }

func TestValidateArtistAliasAndDisplayName(t *testing.T) {
	name, err := ValidateCreateArtist("  David Tao  ")
	if err != nil || name != "David Tao" {
		t.Fatalf("ValidateCreateArtist = (%q, %v)", name, err)
	}
	if _, err := ValidateCreateArtist("   "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty artist err = %v", err)
	}

	alias, kind, err := ValidateAddAlias("a1", "  陶喆  ", "")
	if err != nil || alias != "陶喆" || kind != AliasAlternate {
		t.Fatalf("ValidateAddAlias = (%q, %q, %v)", alias, kind, err)
	}
	if _, _, err := ValidateAddAlias("a1", "x", AliasKind("bogus")); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad alias kind err = %v", err)
	}

	dn, err := ValidateSetDisplayName("a1", "  陶喆  ")
	if err != nil || dn != "陶喆" {
		t.Fatalf("ValidateSetDisplayName = (%q, %v)", dn, err)
	}
	if _, err := ValidateSetDisplayName("a1", ""); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty display name err = %v", err)
	}
}

func TestValidateCreateAndConfirmRelease(t *testing.T) {
	in := CreateReleaseInput{
		Title:       "  再想想  ",
		ReleaseYear: intPtr(2026),
		Artists: []CreateReleaseArtistInput{
			{ArtistID: "a1", Position: 1, CreditedName: "David Tao"},
		},
	}
	got, err := ValidateCreateRelease(in)
	if err != nil {
		t.Fatalf("ValidateCreateRelease: %v", err)
	}
	if got.Title != "再想想" || got.YearPrecision != YearExact || got.Artists[0].Role != RoleMain {
		t.Fatalf("normalized = %+v", got)
	}

	// No year defaults precision to unknown.
	got2, err := ValidateCreateRelease(CreateReleaseInput{Title: "NoYear"})
	if err != nil || got2.YearPrecision != YearUnknown {
		t.Fatalf("no year = %+v err=%v", got2, err)
	}

	for _, bad := range []CreateReleaseInput{
		{Title: ""},
		{Title: "X", ReleaseYear: intPtr(999)},
		{Title: "X", ReleaseYear: intPtr(2101)},
		{Title: "X", YearPrecision: YearPrecision("invalid")},
		{Title: "X", Artists: []CreateReleaseArtistInput{{ArtistID: "a1", Position: 0, CreditedName: "A"}}},
		{Title: "X", Artists: []CreateReleaseArtistInput{{ArtistID: "a1", Position: 1, CreditedName: "A"}, {ArtistID: "a2", Position: 1, CreditedName: "B"}}},
		{Title: "X", Artists: []CreateReleaseArtistInput{{ArtistID: "a1", Position: 1, Role: ArtistRole("dj"), CreditedName: "A"}}},
	} {
		if _, err := ValidateCreateRelease(bad); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput for %+v, got %v", bad, err)
		}
	}

	if err := ValidateConfirmRelease(ReleasePendingConfirmation, "verified barcode", `{"barcode":"123"}`, "owner"); err != nil {
		t.Fatalf("valid confirm failed: %v", err)
	}
	if err := ValidateConfirmRelease(ReleaseConfirmed, "again", `{"barcode":"123"}`, "owner"); !errors.Is(err, ErrReleaseAlreadyConfirmed) {
		t.Fatalf("already confirmed err = %v", err)
	}
	for _, ev := range []string{"", "null", "[]", "not-json"} {
		if err := ValidateConfirmRelease(ReleasePendingConfirmation, "r", ev, "owner"); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("expected ErrInvalidInput for evidence %q, got %v", ev, err)
		}
	}
}

func TestValidateAddAndUpdateItem(t *testing.T) {
	base := AddItemInput{
		ReleaseID: "r1",
		Kind:      KindPhysical,
		Reason:    "bought CD",
		DecidedBy: "owner",
	}
	plan, err := ValidateAddItem(base, 0)
	if err != nil {
		t.Fatalf("initial add: %v", err)
	}
	if plan.ClaimIntent != "initial" || plan.ExistingCount != 0 || plan.ClaimOrdinal != 1 {
		t.Fatalf("plan = %+v", plan)
	}

	// K2/K8: second identical copy requires explicit AdditionalCopy=true.
	if _, err := ValidateAddItem(base, 1); !errors.Is(err, ErrAdditionalCopyRequired) {
		t.Fatalf("duplicate without flag err = %v", err)
	}
	add2 := base
	add2.AdditionalCopy = true
	plan2, err := ValidateAddItem(add2, 1)
	if err != nil || plan2.ClaimIntent != "additional" || plan2.ClaimOrdinal != 2 {
		t.Fatalf("additional add = %+v err=%v", plan2, err)
	}
	if _, err := ValidateAddItem(add2, 0); !errors.Is(err, ErrNoExistingCopyForAdditional) {
		t.Fatalf("additional without existing err = %v", err)
	}

	// Missing actor or reason violates K1.
	noReason := base
	noReason.Reason = " "
	if _, err := ValidateAddItem(noReason, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no reason err = %v", err)
	}
	noActor := base
	noActor.DecidedBy = ""
	if _, err := ValidateAddItem(noActor, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("no actor err = %v", err)
	}

	neg := base
	neg.PriceCents = int64Ptr(-1)
	if _, err := ValidateAddItem(neg, 0); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("negative price err = %v", err)
	}

	if err := ValidateUpdateItem(UpdateItemInput{ItemID: "i1", PriceCents: int64Ptr(100)}); err != nil {
		t.Fatalf("valid update: %v", err)
	}
	if err := ValidateUpdateItem(UpdateItemInput{ItemID: "i1", ExpectedVersion: intPtr(1)}); err != nil {
		t.Fatalf("valid expected_version update: %v", err)
	}
	if err := ValidateUpdateItem(UpdateItemInput{ItemID: "i1", ExpectedVersion: intPtr(0)}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected_version=0 err = %v, want ErrInvalidInput", err)
	}
	if err := ValidateUpdateItem(UpdateItemInput{ItemID: "i1", PriceCents: int64Ptr(100), ClearPrice: true}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("conflicting price update err = %v", err)
	}
}

func TestValidateEvidenceAndExternalIdentity(t *testing.T) {
	hash, err := ValidateRecordEvidence("release", "r1", "musicbrainz", `{"id":"mb-1"}`)
	if err != nil || !strings.HasPrefix(hash, "sha256:") || len(hash) != 7+64 {
		t.Fatalf("hash = %q err=%v", hash, err)
	}
	if _, err := ValidateRecordEvidence("recording", "x", "musicbrainz", `{}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("unsupported entity type err = %v", err)
	}
	if _, err := ValidateRecordEvidence("release", "r1", "musicbrainz", `{bad`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("bad json err = %v", err)
	}

	if err := ValidateLinkExternalIdentity("musicbrainz", "release", "r1", "mb-1", "matched", "owner"); err != nil {
		t.Fatalf("valid link: %v", err)
	}
	if err := ValidateLinkExternalIdentity("BarCode", "release", "r1", "4900", "scan", "owner"); !errors.Is(err, ErrBarcodeNotExternalID) {
		t.Fatalf("barcode provider err = %v", err)
	}
}

func TestComputeCollectionStats(t *testing.T) {
	releases := map[string]Release{
		"r1": {ID: "r1", Status: ReleaseConfirmed},
		"r2": {ID: "r2", Status: ReleasePendingConfirmation},
		"r3": {ID: "r3", Status: ReleaseConfirmed}, // unowned release must not be counted
	}
	items := []CollectionItem{
		{ID: "i1", ReleaseID: "r1", Kind: KindPhysical},
		{ID: "i2", ReleaseID: "r1", Kind: KindPhysical}, // duplicate physical copy -> +1 item, same release
		{ID: "i3", ReleaseID: "r1", Kind: KindDigital},  // separate digital purchase -> +1 digital, same release
		{ID: "i4", ReleaseID: "r2", Kind: KindPhysical}, // pending confirmation release
	}
	got, err := ComputeCollectionStats(items, releases)
	if err != nil {
		t.Fatalf("ComputeCollectionStats: %v", err)
	}
	want := CollectionStats{
		TotalItems:                  4,
		PhysicalItems:               3,
		DigitalItems:                1,
		TotalDistinctReleases:       2,
		ConfirmedReleases:           1,
		PendingConfirmationReleases: 1,
	}
	if got != want {
		t.Fatalf("stats = %+v, want %+v", got, want)
	}

	// Missing release fails closed.
	if _, err := ComputeCollectionStats([]CollectionItem{{ID: "x", ReleaseID: "missing", Kind: KindPhysical}}, releases); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing release err = %v", err)
	}
	// Invalid kind fails closed.
	if _, err := ComputeCollectionStats([]CollectionItem{{ID: "x", ReleaseID: "r1", Kind: CollectionKind("vinyl")}}, releases); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid kind err = %v", err)
	}
	// Revoked items are excluded from counts; invalid status fails closed.
	withRevoked := append(items, CollectionItem{ID: "i5", ReleaseID: "r3", Kind: KindDigital, Status: ItemRevoked})
	if got2, err := ComputeCollectionStats(withRevoked, releases); err != nil || got2 != want {
		t.Fatalf("stats with revoked = (%+v, %v), want %+v", got2, err, want)
	}
	if _, err := ComputeCollectionStats([]CollectionItem{{ID: "x", ReleaseID: "r1", Kind: KindPhysical, Status: CollectionItemStatus("deleted")}}, releases); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid status err = %v", err)
	}
}

func TestValidateK6UpdateAndRevokeRules(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	// UpdateArtist
	if _, err := ValidateUpdateArtist(UpdateArtistInput{ArtistID: "a1"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty artist update err = %v", err)
	}
	if _, err := ValidateUpdateArtist(UpdateArtistInput{ArtistID: "a1", CanonicalName: strPtr("   ")}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("blank canonical_name err = %v", err)
	}
	if _, err := ValidateUpdateArtist(UpdateArtistInput{ArtistID: "a1", ExpectedVersion: intPtr(0), Notes: strPtr("x")}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected_version=0 err = %v", err)
	}
	if ua, err := ValidateUpdateArtist(UpdateArtistInput{ArtistID: " a1 ", CanonicalName: strPtr(" New Name ")}); err != nil || ua.ArtistID != "a1" || *ua.CanonicalName != "New Name" {
		t.Fatalf("valid UpdateArtist = (%+v, %v)", ua, err)
	}

	// UpdateRelease
	if _, _, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1"}, ReleasePendingConfirmation); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty release update err = %v", err)
	}
	if _, _, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1", ReleaseYear: intPtr(1999), ClearYear: true}, ReleasePendingConfirmation); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("year + clear_year err = %v", err)
	}
	if _, reqAudit, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1", Title: strPtr("Fixed")}, ReleasePendingConfirmation); err != nil || reqAudit {
		t.Fatalf("pending title edit = (reqAudit=%v, err=%v)", reqAudit, err)
	}
	if _, reqAudit, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1", Notes: strPtr("note")}, ReleaseConfirmed); err != nil || reqAudit {
		t.Fatalf("confirmed notes-only edit = (reqAudit=%v, err=%v)", reqAudit, err)
	}
	if _, reqAudit, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1", Title: strPtr("Fixed")}, ReleaseConfirmed); !errors.Is(err, ErrInvalidInput) || !reqAudit {
		t.Fatalf("confirmed title edit without reason = (reqAudit=%v, err=%v)", reqAudit, err)
	}
	if _, reqAudit, err := ValidateUpdateRelease(UpdateReleaseInput{ReleaseID: "r1", Title: strPtr("Fixed"), Reason: "typo", DecidedBy: "owner"}, ReleaseConfirmed); err != nil || !reqAudit {
		t.Fatalf("confirmed title edit with reason = (reqAudit=%v, err=%v)", reqAudit, err)
	}

	// RevokeItem
	if _, err := ValidateRevokeItem(RevokeItemInput{ItemID: "i1", Reason: "sold", DecidedBy: "owner"}, ItemRevoked); !errors.Is(err, ErrItemAlreadyRevoked) {
		t.Fatalf("already revoked err = %v, want ErrItemAlreadyRevoked", err)
	}
	if _, err := ValidateRevokeItem(RevokeItemInput{ItemID: "i1", Reason: "  ", DecidedBy: "owner"}, ItemActive); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty revoke reason err = %v", err)
	}
	if ev, err := ValidateRevokeItem(RevokeItemInput{ItemID: "i1", Reason: "sold", DecidedBy: "owner"}, ItemActive); err != nil || ev != `{"action":"revoke_collection"}` {
		t.Fatalf("valid revoke = (%q, %v)", ev, err)
	}
	if _, err := ValidateRevokeItem(RevokeItemInput{ItemID: "i1", Reason: "sold", DecidedBy: "owner", EvidenceJSON: "[]"}, ItemActive); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("non-object revoke evidence err = %v", err)
	}
}
