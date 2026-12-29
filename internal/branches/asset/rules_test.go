package asset

import (
	"reflect"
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

func TestPhysicalAliasAndIndependenceDerivation(t *testing.T) {
	copies := []DigitalCopy{{ID: "a"}}
	files := map[string][]AssetFile{
		"p": {{FileRole: FileRoleAudio, RelPath: "01.flac", SHA256: "abc", SizeBytes: 1}},
		"b": {{FileRole: FileRoleAudio, RelPath: "01.flac", SHA256: "abc", SizeBytes: 1}},
	}
	run := func(pPhys, bPhys, pAt, bAt string) ItemAssetStatus {
		t.Helper()
		sets := []FileSet{
			{ID: "p", DigitalCopyID: "a", StorageLocationID: "nas", Role: RolePrimary, VerifyStatus: VerifyVerified, LastVerifiedAt: pAt, PhysicalIdentity: pPhys},
			{ID: "b", DigitalCopyID: "a", StorageLocationID: "cold", Role: RoleBackup, VerifyStatus: VerifyVerified, LastVerifiedAt: bAt, PhysicalIdentity: bPhys},
		}
		return DeriveItemStatus(core.CollectionItem{Kind: core.KindPhysical}, "", "", copies, sets, files, nil)
	}

	// Same real path -> rejected as alias, not verified_backed_up.
	st := run(`{"real_path":"/data/alb","dev_id":"1","dir_ino":"10"}`, `{"real_path":"/data/alb","dev_id":"1","dir_ino":"10"}`, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z")
	if st.BackupStatus != BackupUnverified || st.StorageIndependence != StorageIndependenceSamePhysicalAlias {
		t.Fatalf("same real_path: %+v", st)
	}
	// Same dir inode (bind mount / alias) -> rejected.
	st = run(`{"real_path":"/mnt/a","dev_id":"1","dir_ino":"10"}`, `{"real_path":"/mnt/b","dev_id":"1","dir_ino":"10"}`, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z")
	if st.BackupStatus != BackupUnverified || st.StorageIndependence != StorageIndependenceSamePhysicalAlias {
		t.Fatalf("same dir inode: %+v", st)
	}
	// Hardlink file inode -> rejected.
	st = run(`{"real_path":"/mnt/a","dev_id":"1","dir_ino":"10","file_ids":{"01.flac":"1:99"}}`, `{"real_path":"/mnt/b","dev_id":"1","dir_ino":"20","file_ids":{"01.flac":"1:99"}}`, "2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z")
	if st.BackupStatus != BackupUnverified || st.StorageIndependence != StorageIndependenceSamePhysicalAlias {
		t.Fatalf("hardlink inode: %+v", st)
	}
	// Distinct directories & distinct file inodes on same device -> verified, same_filesystem_device, oldest timestamp.
	st = run(`{"real_path":"/mnt/a","dev_id":"1","dir_ino":"10","file_ids":{"01.flac":"1:100"}}`, `{"real_path":"/mnt/b","dev_id":"1","dir_ino":"20","file_ids":{"01.flac":"1:200"}}`, "2026-12-10T00:00:00Z", "2026-12-02T00:00:00Z")
	if st.BackupStatus != BackupVerified || !st.ConsistencyVerified || st.StorageIndependence != StorageIndependenceSameFilesystemDevice || st.LastVerifiedAt != "2026-12-02T00:00:00Z" {
		t.Fatalf("same dev distinct dir: %+v", st)
	}
	// Distinct devices -> distinct_device_unconfirmed.
	st = run(`{"real_path":"/mnt/a","dev_id":"1","dir_ino":"10","file_ids":{"01.flac":"1:100"}}`, `{"real_path":"/mnt/b","dev_id":"2","dir_ino":"20","file_ids":{"01.flac":"2:200"}}`, "2026-12-10T00:00:00Z", "2026-12-12T00:00:00Z")
	if st.BackupStatus != BackupVerified || st.StorageIndependence != StorageIndependenceDistinctDeviceUnconfirms || st.LastVerifiedAt != "2026-12-10T00:00:00Z" {
		t.Fatalf("distinct dev: %+v", st)
	}
	// Missing physical identity -> independence stays unknown.
	st = run("", "", "", "")
	if st.BackupStatus != BackupVerified || st.StorageIndependence != StorageIndependenceUnknown {
		t.Fatalf("missing phys: %+v", st)
	}
}

func TestDeriveItemStatusFromAggregatesMatchesFullDerivation(t *testing.T) {
	locP := StorageLocation{ID: "loc-1", RootID: "nas", Name: "NAS", Kind: LocationPrimaryLibrary}
	locB := StorageLocation{ID: "loc-2", RootID: "cold", Name: "Cold", Kind: LocationBackup}
	locs := map[string]StorageLocation{locP.ID: locP, locB.ID: locB}
	item := core.CollectionItem{ID: "i1", ReleaseID: "r1", Kind: core.KindPhysical}

	makeAggsAndMatches := func(sets []FileSet, filesBySet map[string][]AssetFile) ([]FileSetAggregate, map[string]map[string]bool) {
		aggs := make([]FileSetAggregate, 0, len(sets))
		for _, s := range sets {
			audio := 0
			var total int64
			for _, f := range filesBySet[s.ID] {
				total += f.SizeBytes
				if f.FileRole == FileRoleAudio {
					audio++
				}
			}
			aggs = append(aggs, FileSetAggregate{
				FileSet:    s,
				AudioFiles: audio,
				TotalFiles: len(filesBySet[s.ID]),
				TotalBytes: total,
			})
		}
		var matches map[string]map[string]bool
		for _, p := range sets {
			if p.Role != RolePrimary || len(filesBySet[p.ID]) == 0 {
				continue
			}
			for _, b := range sets {
				if b.Role != RoleBackup || b.DigitalCopyID != p.DigitalCopyID || b.StorageLocationID == p.StorageLocationID || b.VerifyStatus != VerifyVerified {
					continue
				}
				idx := map[string]AssetFile{}
				for _, f := range filesBySet[b.ID] {
					idx[f.RelPath] = f
				}
				ok := true
				for _, pf := range filesBySet[p.ID] {
					bf, exists := idx[pf.RelPath]
					if !exists || pf.SHA256 == "" || pf.SizeBytes != bf.SizeBytes || bf.SHA256 != pf.SHA256 {
						ok = false
						break
					}
				}
				if ok {
					if matches == nil {
						matches = map[string]map[string]bool{}
					}
					if matches[p.ID] == nil {
						matches[p.ID] = map[string]bool{}
					}
					matches[p.ID][b.ID] = true
				}
			}
		}
		return aggs, matches
	}

	audioA := []AssetFile{
		{ID: "f1", FileSetID: "p1", RelPath: "01.flac", FileRole: FileRoleAudio, SizeBytes: 100, SHA256: "abc"},
		{ID: "f2", FileSetID: "p1", RelPath: "cover.jpg", FileRole: FileRoleCover, SizeBytes: 20, SHA256: "def"},
	}
	audioMismatch := []AssetFile{
		{ID: "f3", FileSetID: "b1", RelPath: "01.flac", FileRole: FileRoleAudio, SizeBytes: 100, SHA256: "zzz"},
	}

	cases := []struct {
		name   string
		copies []DigitalCopy
		sets   []FileSet
		files  map[string][]AssetFile
	}{
		{name: "unrecorded"},
		{
			name:   "single copy",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets:   []FileSet{{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyVerified}},
			files:  map[string][]AssetFile{"p1": audioA},
		},
		{
			name:   "verified distinct device",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyVerified, LastVerifiedAt: "2026-12-01T00:00:00Z", PhysicalIdentity: `{"real_path":"/nas/a","dev_id":"1","dir_ino":"10"}`},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b", Role: RoleBackup, VerifyStatus: VerifyVerified, LastVerifiedAt: "2026-12-02T00:00:00Z", PhysicalIdentity: `{"real_path":"/cold/b","dev_id":"2","dir_ino":"20"}`},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioA},
		},
		{
			name:   "same filesystem device",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyVerified, PhysicalIdentity: `{"real_path":"/nas/a","dev_id":"1","dir_ino":"10"}`},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b", Role: RoleBackup, VerifyStatus: VerifyVerified, PhysicalIdentity: `{"real_path":"/nas/b","dev_id":"1","dir_ino":"20"}`},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioA},
		},
		{
			name:   "physical alias rejected",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyVerified, PhysicalIdentity: `{"real_path":"/same","dev_id":"1","dir_ino":"10"}`},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b", Role: RoleBackup, VerifyStatus: VerifyVerified, PhysicalIdentity: `{"real_path":"/same","dev_id":"1","dir_ino":"10"}`},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioA},
		},
		{
			name:   "mismatched backup files",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyVerified},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b", Role: RoleBackup, VerifyStatus: VerifyVerified},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioMismatch},
		},
		{
			name:   "failed verify",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a", Role: RolePrimary, VerifyStatus: VerifyFailed},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b", Role: RoleBackup, VerifyStatus: VerifyVerified},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioA},
		},
		{
			name:   "multi copy partial coverage",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}, {ID: "c2", CollectionItemID: "i1"}},
			sets: []FileSet{
				{ID: "p1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "a1", Role: RolePrimary, VerifyStatus: VerifyVerified},
				{ID: "b1", DigitalCopyID: "c1", StorageLocationID: "loc-2", RelDir: "b1", Role: RoleBackup, VerifyStatus: VerifyVerified},
				{ID: "p2", DigitalCopyID: "c2", StorageLocationID: "loc-1", RelDir: "a2", Role: RolePrimary, VerifyStatus: VerifyVerified},
			},
			files: map[string][]AssetFile{"p1": audioA, "b1": audioA, "p2": audioA},
		},
		{
			name:   "staging only",
			copies: []DigitalCopy{{ID: "c1", CollectionItemID: "i1"}},
			sets:   []FileSet{{ID: "st1", DigitalCopyID: "c1", StorageLocationID: "loc-1", RelDir: "stg", Role: RoleStaging, VerifyStatus: VerifyUnverified}},
			files:  map[string][]AssetFile{"st1": audioA},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := DeriveItemStatus(item, "Title", "Artist", tc.copies, tc.sets, tc.files, locs)
			aggs, matches := makeAggsAndMatches(tc.sets, tc.files)
			got := DeriveItemStatusFromAggregates(item, "Title", "Artist", tc.copies, aggs, matches, locs)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("mismatch:\ngot:  %+v\nwant: %+v", got, want)
			}
		})
	}
}
