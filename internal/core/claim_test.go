package core

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestClaimProposalV2ShapeAndV1GoldenHash(t *testing.T) {
	// v1 behavior/hash must stay byte-for-byte identical to the R-003a
	// baseline. This fixed golden value locks the canonical JSON hash.
	album := baseAlbum()
	p1, err := BuildProposal(context.Background(), baseInput(album), twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal v1: %v", err)
	}
	if p1.SchemaVersion != ProposalSchemaVersion || p1.CollectionClaim != nil || p1.DBPath != "" {
		t.Fatalf("v1 proposal shape changed: schema=%q claim=%v db=%q", p1.SchemaVersion, p1.CollectionClaim, p1.DBPath)
	}
	const v1GoldenHash = "0cdffc35a5f4dbff55fc88dd24827a5594f2269d137199353207a4014d1bec6d"
	if p1.RequestHash != v1GoldenHash {
		t.Fatalf("v1 golden request_hash = %s, want %s", p1.RequestHash, v1GoldenHash)
	}
	if want := "prp_" + v1GoldenHash[:16]; p1.ProposalID != want {
		t.Fatalf("v1 golden proposal_id = %s, want %s", p1.ProposalID, want)
	}
	raw1, err := json.Marshal(p1)
	if err != nil {
		t.Fatalf("marshal v1: %v", err)
	}
	if strings.Contains(string(raw1), "collection_claim") || strings.Contains(string(raw1), "db_path") {
		t.Fatalf("v1 JSON leaked v2 fields: %s", raw1)
	}
	if err := VerifyProposalHash(p1); err != nil {
		t.Fatalf("VerifyProposalHash(v1): %v", err)
	}

	// v2 carries all collection_claim fields; any claim change changes hash.
	in2 := baseInput(album)
	in2.ChooseReleaseID = "r2"
	in2.Claim = &ClaimOptions{Kind: ClaimKindPhysical, ClaimID: "clm_0123456789abcdef", DBPath: "/tmp/catalog.db",
		CollectionCount: func(context.Context, string, string) (int, error) { return 0, nil }}
	p2, err := BuildProposal(context.Background(), in2, twoVersionCatalog())
	if err != nil {
		t.Fatalf("BuildProposal v2: %v", err)
	}
	if p2.SchemaVersion != ProposalSchemaVersionV2 || p2.CollectionClaim == nil {
		t.Fatalf("v2 proposal missing claim")
	}
	if p2.RequestHash == p1.RequestHash {
		t.Fatal("v2 hash equals v1 hash")
	}
	if err := VerifyProposalHash(p2); err != nil {
		t.Fatalf("VerifyProposalHash(v2): %v", err)
	}
	raw2, _ := json.Marshal(p2.CollectionClaim)
	var claimObj map[string]any
	if err := json.Unmarshal(raw2, &claimObj); err != nil {
		t.Fatalf("claim json: %v", err)
	}
	wantKeys := []string{
		"claim_id", "kind", "intent", "existing_count_at_plan", "claim_ordinal",
		"release_resolution", "duplicate_confirmation", "year_mismatch_overridden",
		"mismatch_reason", "acquisition_channel", "acquired_on", "notes",
	}
	if len(claimObj) != len(wantKeys) {
		t.Fatalf("claim keys = %v", claimObj)
	}
	for _, k := range wantKeys {
		if _, ok := claimObj[k]; !ok {
			t.Fatalf("claim missing key %q: %s", k, raw2)
		}
	}
	// Every claim field participates in request_hash.
	mutations := []func(*CollectionClaim){
		func(c *CollectionClaim) { c.ClaimID = "clm_fedcba9876543210" },
		func(c *CollectionClaim) { c.Kind = ClaimKindDigital },
		func(c *CollectionClaim) { c.Intent = ClaimIntentAdditional },
		func(c *CollectionClaim) { c.ExistingCountAtPlan = 1 },
		func(c *CollectionClaim) { c.ClaimOrdinal = 2 },
		func(c *CollectionClaim) { c.ReleaseResolution = ClaimResolutionExistingPending },
		func(c *CollectionClaim) { c.DuplicateConfirmation = true },
		func(c *CollectionClaim) { c.YearMismatchOverridden = true },
		func(c *CollectionClaim) { c.MismatchReason = "x" },
		func(c *CollectionClaim) { c.AcquisitionChannel = "shop" },
		func(c *CollectionClaim) { c.AcquiredOn = "2026-12-20" },
		func(c *CollectionClaim) { c.Notes = "x" },
	}
	for i, mut := range mutations {
		pc := p2
		cc := *p2.CollectionClaim
		mut(&cc)
		pc.CollectionClaim = &cc
		h, err := ComputeRequestHash(pc)
		if err != nil {
			t.Fatalf("hash mutation %d: %v", i, err)
		}
		if h == p2.RequestHash {
			t.Fatalf("claim mutation %d did not change request_hash", i)
		}
		pc.RequestHash = h
		pc.ProposalID = "prp_" + h[:16]
		if err := VerifyProposalHash(pc); err != nil {
			t.Fatalf("verify mutation %d: %v", i, err)
		}
	}

	// Schema/claim consistency.
	bad := p1
	bad.CollectionClaim = p2.CollectionClaim
	if err := VerifyProposalHash(bad); err == nil {
		t.Fatal("v1 with collection_claim accepted")
	}
	bad2 := p2
	bad2.CollectionClaim = nil
	if err := VerifyProposalHash(bad2); err == nil {
		t.Fatal("v2 without collection_claim accepted")
	}
	bad3 := p1
	bad3.SchemaVersion = "proposal/v3"
	if err := VerifyProposalHash(bad3); err == nil {
		t.Fatal("unknown schema accepted")
	}
}

func TestClaimClaimIDFormatUniquenessAndKeyScheme(t *testing.T) {
	pat := regexp.MustCompile(`^clm_[0-9a-f]{16}$`)
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		id, err := GenerateClaimID()
		if err != nil {
			t.Fatalf("GenerateClaimID: %v", err)
		}
		if !pat.MatchString(id) || !ValidClaimID(id) {
			t.Fatalf("claim id %q invalid", id)
		}
		if seen[id] {
			t.Fatalf("duplicate claim id %q", id)
		}
		seen[id] = true
	}
	for _, bad := range []string{"", "clm_", "clm_0123456789abcde", "clm_0123456789abcdef0", "CLM_0123456789abcdef", "clm_0123456789abcdeg", "clm_0123456789ABCDEF"} {
		if ValidClaimID(bad) {
			t.Fatalf("ValidClaimID(%q) = true", bad)
		}
	}
}

func TestClaimValidationRulesAndEvidenceMapping(t *testing.T) {
	base := CollectionClaim{
		ClaimID:             "clm_0123456789abcdef",
		Kind:                ClaimKindPhysical,
		Intent:              ClaimIntentInitial,
		ExistingCountAtPlan: 0,
		ClaimOrdinal:        1,
		ReleaseResolution:   ClaimResolutionExistingConfirmed,
	}
	if err := ValidateCollectionClaim(base); err != nil {
		t.Fatalf("valid base rejected: %v", err)
	}
	mutations := map[string]func(*CollectionClaim){
		"bad claim id":      func(c *CollectionClaim) { c.ClaimID = "clm_x" },
		"bad kind":          func(c *CollectionClaim) { c.Kind = "vinyl" },
		"bad intent":        func(c *CollectionClaim) { c.Intent = "second" },
		"negative count":    func(c *CollectionClaim) { c.ExistingCountAtPlan = -1 },
		"ordinal mismatch":  func(c *CollectionClaim) { c.ClaimOrdinal = 2 },
		"initial nonzero":   func(c *CollectionClaim) { c.ExistingCountAtPlan = 1; c.ClaimOrdinal = 2 },
		"initial duplicate": func(c *CollectionClaim) { c.DuplicateConfirmation = true },
		"additional zero":   func(c *CollectionClaim) { c.Intent = ClaimIntentAdditional; c.DuplicateConfirmation = true },
		"additional no dup": func(c *CollectionClaim) {
			c.Intent = ClaimIntentAdditional
			c.ExistingCountAtPlan = 1
			c.ClaimOrdinal = 2
		},
		"bad resolution":        func(c *CollectionClaim) { c.ReleaseResolution = "auto" },
		"new pending extra":     func(c *CollectionClaim) { c.ReleaseResolution = ClaimResolutionNewPending; c.AcquisitionChannel = "" }, // still valid
		"override no reason":    func(c *CollectionClaim) { c.YearMismatchOverridden = true },
		"override blank reason": func(c *CollectionClaim) { c.YearMismatchOverridden = true; c.MismatchReason = "   " },
		"no override reason":    func(c *CollectionClaim) { c.MismatchReason = "x" },
		"long reason": func(c *CollectionClaim) {
			c.YearMismatchOverridden = true
			c.MismatchReason = strings.Repeat("理", 2001)
		},
		"long notes":      func(c *CollectionClaim) { c.Notes = strings.Repeat("注", 2001) },
		"bad acquired_on": func(c *CollectionClaim) { c.AcquiredOn = "2026-2-3" },
	}
	for name, mut := range mutations {
		c := base
		mut(&c)
		err := ValidateCollectionClaim(c)
		if name == "new pending extra" {
			if err != nil {
				t.Fatalf("%s unexpectedly rejected: %v", name, err)
			}
			continue
		}
		if err == nil {
			t.Fatalf("%s accepted, want rejection", name)
		}
		if !errors.Is(err, ErrClaimField) {
			t.Fatalf("%s error = %v, want ErrClaimField", name, err)
		}
	}
	// Valid additional, valid override, len 2000 accepted.
	valid := []CollectionClaim{
		{ClaimID: base.ClaimID, Kind: ClaimKindDigital, Intent: ClaimIntentAdditional, ExistingCountAtPlan: 2, ClaimOrdinal: 3,
			ReleaseResolution: ClaimResolutionExistingConfirmed, DuplicateConfirmation: true},
		{ClaimID: base.ClaimID, Kind: ClaimKindPhysical, Intent: ClaimIntentInitial, ExistingCountAtPlan: 0, ClaimOrdinal: 1,
			ReleaseResolution: ClaimResolutionNewPending},
		{ClaimID: base.ClaimID, Kind: ClaimKindPhysical, Intent: ClaimIntentInitial, ExistingCountAtPlan: 0, ClaimOrdinal: 1,
			ReleaseResolution: ClaimResolutionExistingPending, YearMismatchOverridden: true, MismatchReason: "理由",
			Notes: strings.Repeat("注", 2000)},
	}
	for i, c := range valid {
		if err := ValidateCollectionClaim(c); err != nil {
			t.Fatalf("valid[%d] rejected: %v", i, err)
		}
	}
	// AcquiredOn matrix.
	goodDates := []string{"", "2024-02-29", "2026-12-20", "1000-01-01", "2100-12-31"}
	for _, d := range goodDates {
		if !ValidAcquiredOn(d) {
			t.Fatalf("ValidAcquiredOn(%q) = false", d)
		}
	}
	badDates := []string{"2023-02-29", "2026-2-3", "2026-13-01", "2026-00-10", "2026-04-31", " 2026-12-20", "2026-12-20 ", "2026-12-20T00:00:00Z", "２０２６-１２-２０", "2026/12/20"}
	for _, d := range badDates {
		if ValidAcquiredOn(d) {
			t.Fatalf("ValidAcquiredOn(%q) = true", d)
		}
	}
	// Evidence mapping table (4 paths).
	cases := []struct {
		res, wantMode, wantLevel string
		human                    bool
	}{
		{ClaimResolutionExistingConfirmed, SelectionModeAutoMatched, EditionEvidenceLocalConsistent, false},
		{ClaimResolutionExistingConfirmed, SelectionModeHumanSelectedConfirmed, EditionEvidenceHumanSelected, true},
		{ClaimResolutionExistingPending, SelectionModeHumanSelectedPending, EditionEvidenceHumanSelectedPending, true},
		{ClaimResolutionNewPending, SelectionModeNewLocal, EditionEvidenceNewLocalPending, false},
	}
	for _, tc := range cases {
		mode, level, err := ClaimEvidenceMapping(tc.res, tc.human)
		if err != nil || mode != tc.wantMode || level != tc.wantLevel {
			t.Fatalf("mapping(%s,%v) = %q/%q/%v, want %q/%q", tc.res, tc.human, mode, level, err, tc.wantMode, tc.wantLevel)
		}
	}
	if _, _, err := ClaimEvidenceMapping(ClaimResolutionExistingPending, false); err == nil {
		t.Fatal("existing_pending without human selection accepted")
	}
	if _, _, err := ClaimEvidenceMapping("bad", false); err == nil {
		t.Fatal("bad resolution accepted")
	}
}

func TestClaimBuildProposalCollectRules(t *testing.T) {
	album := baseAlbum()
	countCalls := 0
	mk := func(opt *ClaimOptions, catalog CatalogReader) (Proposal, error) {
		in := baseInput(album)
		if opt != nil {
			in.Claim = opt
		}
		p, err := BuildProposal(context.Background(), in, catalog)
		return p, err
	}
	countZero := func(context.Context, string, string) (int, error) { countCalls++; return 0, nil }

	// Auto matched confirmed candidate (single candidate, year matches) with
	// collect -> existing_confirmed auto mapping.
	single := &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
		releases: map[string]ReleaseLookup{"再想想\x00a1": {Matches: []ReleaseMatch{
			{ID: "r1", Title: "再想想", ReleaseYear: 2026, Status: "confirmed"},
		}}},
	}
	p, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, CollectionCount: countZero}, single)
	if err != nil {
		t.Fatalf("auto collect: %v", err)
	}
	if p.CollectionClaim == nil || p.CollectionClaim.ReleaseResolution != ClaimResolutionExistingConfirmed ||
		p.CollectionClaim.Intent != ClaimIntentInitial || p.CollectionClaim.ExistingCountAtPlan != 0 || p.CollectionClaim.ClaimOrdinal != 1 {
		t.Fatalf("auto claim = %+v", p.CollectionClaim)
	}
	if p.Identity.Release.Matches[0].ID == "" || p.Status != ProposalReady {
		t.Fatalf("auto status=%q", p.Status)
	}

	// k=1 without --another-copy -> ErrClaimAnotherCopyRequired.
	countOne := func(context.Context, string, string) (int, error) { return 1, nil }
	if _, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, CollectionCount: countOne}, single); !errors.Is(err, ErrClaimAnotherCopyRequired) {
		t.Fatalf("existing count without another-copy err = %v", err)
	}
	// k=1 with --another-copy -> additional/1/2.
	pAdd, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, AnotherCopy: true, CollectionCount: countOne}, single)
	if err != nil {
		t.Fatalf("another copy: %v", err)
	}
	if c := pAdd.CollectionClaim; c.Intent != ClaimIntentAdditional || c.ExistingCountAtPlan != 1 || c.ClaimOrdinal != 2 || !c.DuplicateConfirmation {
		t.Fatalf("additional claim = %+v", c)
	}
	// --another-copy at k=0 -> ErrClaimAnotherCopyNotNeeded.
	if _, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, AnotherCopy: true, CollectionCount: countZero}, single); !errors.Is(err, ErrClaimAnotherCopyNotNeeded) {
		t.Fatalf("another-copy k=0 err = %v", err)
	}

	// No candidates -> default new_pending.
	pNew, err := mk(&ClaimOptions{Kind: ClaimKindDigital, CollectionCount: countZero}, &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
	})
	if err != nil {
		t.Fatalf("default new: %v", err)
	}
	if pNew.CollectionClaim.ReleaseResolution != ClaimResolutionNewPending {
		t.Fatalf("default new resolution = %q", pNew.CollectionClaim.ReleaseResolution)
	}
	// --new-release with candidates present still creates new_pending and
	// keeps candidates listed.
	pForce, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, NewRelease: true, CollectionCount: countZero}, twoVersionCatalog())
	if err != nil {
		t.Fatalf("force new: %v", err)
	}
	if pForce.CollectionClaim.ReleaseResolution != ClaimResolutionNewPending || len(pForce.Identity.Release.Matches) != 2 {
		t.Fatalf("force new claim/res = %+v matches=%d", pForce.CollectionClaim, len(pForce.Identity.Release.Matches))
	}
	// --new-release + --another-copy rejected.
	if _, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, NewRelease: true, AnotherCopy: true, CollectionCount: countZero}, twoVersionCatalog()); !errors.Is(err, ErrInvalidCollect) {
		t.Fatalf("new-release+another err = %v", err)
	}
	// Ambiguous candidates without --choose-release -> needs_review, not ready.
	pAmb, err := mk(&ClaimOptions{Kind: ClaimKindPhysical, CollectionCount: countZero}, twoVersionCatalog())
	if err != nil {
		t.Fatalf("ambiguous collect: %v", err)
	}
	if pAmb.Status != ProposalNeedsReview || pAmb.CollectionClaim == nil || pAmb.CollectionClaim.ReleaseResolution != "" {
		t.Fatalf("ambiguous status=%q claim=%+v", pAmb.Status, pAmb.CollectionClaim)
	}

	// Pending candidate selection: allowed only with collect.
	pendingCat := &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
		releases: map[string]ReleaseLookup{"再想想\x00a1": {Matches: []ReleaseMatch{
			{ID: "rP", Title: "再想想", ReleaseYear: 2026, Status: "pending_confirmation"},
		}}},
	}
	inNoCollect := baseInput(album)
	inNoCollect.ChooseReleaseID = "rP"
	if _, err := BuildProposal(context.Background(), inNoCollect, pendingCat); !errors.Is(err, ErrInvalidChooseRelease) {
		t.Fatalf("v1 pending choose err = %v", err)
	}
	inCollect := baseInput(album)
	inCollect.ChooseReleaseID = "rP"
	inCollect.Claim = &ClaimOptions{Kind: ClaimKindPhysical, CollectionCount: countZero}
	pPend, err := BuildProposal(context.Background(), inCollect, pendingCat)
	if err != nil {
		t.Fatalf("collect pending choose: %v", err)
	}
	if pPend.CollectionClaim.ReleaseResolution != ClaimResolutionExistingPending {
		t.Fatalf("pending resolution = %q", pPend.CollectionClaim.ReleaseResolution)
	}

	// Year mismatch: needs confirm+reason; valid override; not applicable.
	mismatchCat := &fakeCatalog{
		artists: map[string]ArtistLookup{"宋冬野": {Matches: []ArtistMatch{{ID: "a1", CanonicalName: "宋冬野", MatchedVia: "canonical_name"}}}},
		releases: map[string]ReleaseLookup{"再想想\x00a1": {Matches: []ReleaseMatch{
			{ID: "r2020", Title: "再想想", ReleaseYear: 2020, Status: "confirmed"},
		}}},
	}
	inM := baseInput(album)
	inM.ChooseReleaseID = "r2020"
	inM.Claim = &ClaimOptions{Kind: ClaimKindPhysical, CollectionCount: countZero}
	if _, err := BuildProposal(context.Background(), inM, mismatchCat); !errors.Is(err, ErrClaimYearMismatch) {
		t.Fatalf("mismatch without confirm err = %v", err)
	}
	inM.Claim.ConfirmYearMismatch = true
	inM.Claim.MismatchReason = "原因"
	pOver, err := BuildProposal(context.Background(), inM, mismatchCat)
	if err != nil {
		t.Fatalf("mismatch override: %v", err)
	}
	if !pOver.CollectionClaim.YearMismatchOverridden || pOver.CollectionClaim.MismatchReason != "原因" {
		t.Fatalf("override claim = %+v", pOver.CollectionClaim)
	}
	inMatch := baseInput(album)
	inMatch.ChooseReleaseID = "r1"
	inMatch.Claim = &ClaimOptions{Kind: ClaimKindPhysical, ConfirmYearMismatch: true, MismatchReason: "原因", CollectionCount: countZero}
	if _, err := BuildProposal(context.Background(), inMatch, single); !errors.Is(err, ErrClaimYearMismatchNotApplicable) {
		t.Fatalf("not-applicable override err = %v", err)
	}
	// Invalid acquired-on rejected before planning.
	inBad := baseInput(album)
	inBad.Claim = &ClaimOptions{Kind: ClaimKindPhysical, AcquiredOn: " 2026-12-20", CollectionCount: countZero}
	if _, err := BuildProposal(context.Background(), inBad, single); !errors.Is(err, ErrClaimField) {
		t.Fatalf("bad acquired-on err = %v", err)
	}
	if countCalls == 0 {
		t.Fatal("collection count reader was never called")
	}
}

func TestClaimProposalDBPathBindingAndHash(t *testing.T) {
	// proposal/v2 db_path is part of the canonical request_hash: changing the
	// bound catalog database changes request_hash/proposal_id and tampering
	// with db_path after plan fails verification. proposal/v1 has no db_path
	// (locked by TestClaimProposalV2ShapeAndV1GoldenHash).
	album := baseAlbum()
	mk := func(db string) Proposal {
		t.Helper()
		in := baseInput(album)
		in.ChooseReleaseID = "r2"
		in.Claim = &ClaimOptions{Kind: ClaimKindPhysical, ClaimID: "clm_0123456789abcdef", DBPath: db,
			CollectionCount: func(context.Context, string, string) (int, error) { return 0, nil }}
		p, err := BuildProposal(context.Background(), in, twoVersionCatalog())
		if err != nil {
			t.Fatalf("BuildProposal(db=%q): %v", db, err)
		}
		return p
	}
	pa := mk("/data/catalog-a.db")
	pb := mk("/data/catalog-b.db")
	if pa.RequestHash == pb.RequestHash || pa.ProposalID == pb.ProposalID {
		t.Fatal("changing db_path did not change request_hash/proposal_id")
	}
	if pa.DBPath != "/data/catalog-a.db" {
		t.Fatalf("db_path = %q", pa.DBPath)
	}
	raw, err := json.Marshal(pa)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"db_path":"/data/catalog-a.db"`) {
		t.Fatalf("v2 JSON missing db_path: %s", raw)
	}
	if err := VerifyProposalHash(pa); err != nil {
		t.Fatalf("VerifyProposalHash: %v", err)
	}
	// Tamper only db_path (point the proposal at another catalog): rejected.
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	m["db_path"] = "/data/catalog-b.db"
	tamperedRaw, _ := json.Marshal(m)
	var tampered Proposal
	if err := json.Unmarshal(tamperedRaw, &tampered); err != nil {
		t.Fatalf("unmarshal tampered: %v", err)
	}
	if err := VerifyProposalHash(tampered); err == nil {
		t.Fatal("tampered db_path passed request_hash verification")
	}
}
