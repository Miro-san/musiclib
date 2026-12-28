package asset

import (
	"testing"

	"github.com/Miro-san/musiclib/internal/core"
)

func TestDeriveItemStatusR01(t *testing.T) {
	locPrimary := StorageLocation{ID: "loc-1", RootID: "nas", Name: "NAS Primary", Kind: LocationPrimaryLibrary}
	locBackup := StorageLocation{ID: "loc-2", RootID: "cold", Name: "Cold HDD", Kind: LocationBackup}
	locs := map[string]StorageLocation{locPrimary.ID: locPrimary, locBackup.ID: locBackup}
	audio := []AssetFile{{ID: "f1", FileSetID: "s1", RelPath: "01.flac", FileRole: FileRoleAudio, SizeBytes: 100, SHA256: "abc"}}

	t.Run("physical item without files is not_recorded and no_files", func(t *testing.T) {
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}, "Album", "Artist", nil, nil, nil, locs)
		if st.DigitizationStatus != DigitizationNotRecorded || st.BackupStatus != BackupNoFiles || st.Playable {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("single FLAC copy is digitized but single_copy_only (never backed up)", func(t *testing.T) {
		copies := []DigitalCopy{{ID: "c1", CollectionItemID: "i1", Provenance: ProvenanceCDRip}}
		sets := []FileSet{{ID: "s1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B", Role: RolePrimary, VerifyStatus: VerifyVerified}}
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}, "Album", "Artist", copies, sets, map[string][]AssetFile{"s1": audio}, locs)
		if st.DigitizationStatus != DigitizationDigitized || st.BackupStatus != BackupSingleCopyOnly || !st.Playable {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("two locations with unverified backup is backed_up_unverified", func(t *testing.T) {
		copies := []DigitalCopy{{ID: "c1", CollectionItemID: "i1", Provenance: ProvenanceCDRip}}
		sets := []FileSet{
			{ID: "s1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B", Role: RolePrimary, VerifyStatus: VerifyVerified},
			{ID: "s2", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "A/B", Role: RoleBackup, VerifyStatus: VerifyUnverified},
		}
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}, "Album", "Artist", copies, sets, map[string][]AssetFile{"s1": audio, "s2": audio}, locs)
		if st.BackupStatus != BackupUnverified || st.DistinctLocations != 2 || st.VerifiedLocations != 1 {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("primary + backup both verified is verified_backed_up", func(t *testing.T) {
		copies := []DigitalCopy{{ID: "c1", CollectionItemID: "i1", Provenance: ProvenanceDigitalPurchase}}
		sets := []FileSet{
			{ID: "s1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B", Role: RolePrimary, VerifyStatus: VerifyVerified},
			{ID: "s2", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "A/B", Role: RoleBackup, VerifyStatus: VerifyVerified},
		}
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindDigital}, "Album", "Artist", copies, sets, map[string][]AssetFile{"s1": audio, "s2": audio}, locs)
		if st.DigitizationStatus != DigitizationArchived || st.BackupStatus != BackupVerified || !st.Playable {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("failed verification overrides to attention_required", func(t *testing.T) {
		copies := []DigitalCopy{{ID: "c1", CollectionItemID: "i1", Provenance: ProvenanceCDRip}}
		sets := []FileSet{
			{ID: "s1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B", Role: RolePrimary, VerifyStatus: VerifyVerified},
			{ID: "s2", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "A/B", Role: RoleBackup, VerifyStatus: VerifyFailed},
		}
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}, "Album", "Artist", copies, sets, map[string][]AssetFile{"s1": audio, "s2": audio}, locs)
		if st.BackupStatus != BackupAttentionRequired {
			t.Fatalf("unexpected status: %+v", st)
		}
	})

	t.Run("same location twice is still single_copy_only", func(t *testing.T) {
		copies := []DigitalCopy{{ID: "c1", CollectionItemID: "i1", Provenance: ProvenanceCDRip}}
		sets := []FileSet{
			{ID: "s1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B", Role: RolePrimary, VerifyStatus: VerifyVerified},
			{ID: "s2", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "A/B-copy", Role: RoleBackup, VerifyStatus: VerifyVerified},
		}
		st := DeriveItemStatus(core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}, "Album", "Artist", copies, sets, map[string][]AssetFile{"s1": audio, "s2": audio}, locs)
		if st.BackupStatus != BackupSingleCopyOnly {
			t.Fatalf("two sets on same storage location must remain single_copy_only, got %+v", st)
		}
	})
}

func TestSummarizeLibraryStatus(t *testing.T) {
	sum := SummarizeLibraryStatus([]ItemAssetStatus{
		{DigitizationStatus: DigitizationNotRecorded, BackupStatus: BackupNoFiles},
		{DigitizationStatus: DigitizationDigitized, BackupStatus: BackupSingleCopyOnly, Playable: true},
		{DigitizationStatus: DigitizationArchived, BackupStatus: BackupVerified, Playable: true},
		{DigitizationStatus: DigitizationDigitized, BackupStatus: BackupUnverified, Playable: true},
		{DigitizationStatus: DigitizationDigitized, BackupStatus: BackupAttentionRequired},
	})
	if sum.TotalItems != 5 || sum.Digitized != 3 || sum.Archived != 1 || sum.NotRecorded != 1 ||
		sum.Playable != 3 || sum.VerifiedBackedUp != 1 || sum.BackedUpUnverified != 1 ||
		sum.SingleCopyOnly != 1 || sum.AttentionRequired != 1 || sum.NoFiles != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
}

func TestVerifiedBackupMustCoverEveryDigitalCopy(t *testing.T) {
	copies := []DigitalCopy{{ID: "a"}, {ID: "b"}}
	sets := []FileSet{
		{ID: "a1", DigitalCopyID: "a", StorageLocationID: "nas", Role: RolePrimary, VerifyStatus: VerifyVerified},
		{ID: "a2", DigitalCopyID: "a", StorageLocationID: "cold", Role: RoleBackup, VerifyStatus: VerifyVerified},
		{ID: "b1", DigitalCopyID: "b", StorageLocationID: "nas", Role: RolePrimary, VerifyStatus: VerifyVerified},
	}
	files := map[string][]AssetFile{}
	for _, fs := range sets {
		files[fs.ID] = []AssetFile{{FileRole: FileRoleAudio, RelPath: "01.flac", SHA256: fs.DigitalCopyID, SizeBytes: 1}}
	}
	check := func(want bool) {
		t.Helper()
		st := DeriveItemStatus(core.CollectionItem{}, "", "", copies, sets, files, nil)
		if (st.BackupStatus == BackupVerified) != want {
			t.Fatalf("want verified=%v, got %s", want, st.BackupStatus)
		}
	}
	check(false)
	sets = append(sets, FileSet{ID: "b2", DigitalCopyID: "b", StorageLocationID: "cold", Role: RoleBackup, VerifyStatus: VerifyVerified})
	files["b2"] = files["a1"]
	check(false)
	files["b2"] = files["b1"]
	check(true)
	sets[3].VerifyStatus = VerifyUnverified
	check(false)
	sets[3].VerifyStatus = VerifyVerified
	sets[3].StorageLocationID = "nas"
	check(false)
}
