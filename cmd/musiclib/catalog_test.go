package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Miro-san/musiclib/internal/storage"
)

// Insert in reverse order, duplicate a credit, alias and backup, and keep
// multiple items per edition. A join across all children would inflate K2.
const catalogFixture = `
INSERT INTO releases(id,title,release_year,status,catalog_number,barcode,format,created_at,updated_at) VALUES
 ('r3','Withdrawn',2000,'confirmed',NULL,NULL,'CD','t','t'),
 ('r2','Tape',NULL,'pending_confirmation',NULL,NULL,' Cassette ','t','t'),
 ('r1','Album',1999,'confirmed','A1','00102','LP','t','t');
INSERT INTO artists(id,canonical_name,created_at,updated_at) VALUES
 ('b','Bravo','t','t'),('a','Alpha','t','t');
INSERT INTO release_artists(release_id,artist_id,position,credited_name) VALUES
 ('r1','b',1,'B'),('r1','a',2,'A'),('r1','a',3,'A');
INSERT INTO artist_aliases(id,artist_id,alias,kind,created_at) VALUES
 ('x','a','X','alternate','t'),('y','a','Y','alternate','t'),('z','a','X','personal','t');
INSERT INTO display_preferences(id,entity_type,entity_id,field,value,decided_at,created_at,updated_at)
 VALUES ('d','artist','a','display_name','甲','t','t','t');
INSERT INTO collection_items(id,release_id,kind,notes,created_at,updated_at) VALUES
 ('p1','r1','physical','private purchase','t','t'),('p2','r1','physical',NULL,'t','t'),
 ('d1','r1','digital',NULL,'t','t'),('d2','r1','digital',NULL,'t','t'),
 ('active','r2','physical',NULL,'t','t'),('revoked','r2','digital',NULL,'t','t'),
 ('gone','r3','physical',NULL,'t','t');
UPDATE collection_items SET status='revoked',revoked_at='t' WHERE id IN ('gone','revoked');
INSERT INTO asset_digital_copies(id,collection_item_id,provenance,format_summary,created_at,updated_at) VALUES
 ('rip','p1','vinyl_rip','FLAC','t','t'),('copy','p1','tidy_archive','ALAC','t','t'),
 ('purchase','d1','digital_purchase',' FLAC ','t','t'),('backup','d1','other','flac','t','t');
INSERT INTO external_identities(id,provider,entity_type,entity_id,external_id,status,first_seen_at,created_at,updated_at) VALUES
 ('one','discogs_release','release','r1','101','active','t','t','t'),
 ('two','discogs_master','release','r1','707','active','t','t','t'),
 ('three','discogs_release','release','r2','102','superseded','t','t','t'),
 ('four','discogs_master','release','r2','708','conflict','t','t','t'),
 ('five','other','release','r2','abc','active','t','t','t'),
 ('six','discogs_master','artist','a','999','active','t','t','t');
`

func catalogDB(t *testing.T, fixture string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.db")
	db, err := storage.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if fixture != "" {
		if _, err = db.Exec(fixture); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
func exportSnapshot(t *testing.T, ok bool, args ...string) []byte {
	t.Helper()
	var out, stderr bytes.Buffer
	code := runWithIO(append([]string{"export-catalog"}, args...), &out, &stderr)
	if (code == 0) != ok || (!ok && out.Len() != 0) || (ok && stderr.Len() != 0) {
		t.Fatalf("%v exit=%d out=%s err=%s", args, code, &out, &stderr)
	}
	return out.Bytes()
}
func snapshotFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func assertCatalog(t *testing.T, data []byte, want string) {
	t.Helper()
	var actual, expected map[string]any
	if err := json.Unmarshal(data, &actual); err != nil {
		t.Fatal(err)
	}
	stamp, _ := actual["generated_at"].(string)
	if _, err := time.Parse(time.RFC3339, stamp); err != nil || !strings.HasSuffix(stamp, "Z") {
		t.Fatalf("timestamp %q", stamp)
	}
	delete(actual, "generated_at")
	if err := json.Unmarshal([]byte(want), &expected); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf("got %s\nwant %s", data, want)
	}
}

func TestExportCatalogK2(t *testing.T) {
	path := catalogDB(t, catalogFixture)
	orig := snapshotFile(t, path)
	const expected = `{"schema_version":"catalog_snapshot/v1","item_count":5,"discogs_id_coverage":0.5,"releases":[
 {"release_id":"r1","title":"Album","release_year":1999,"release_status":"confirmed","catalog_no":"A1","barcode":"00102",
 "external_ids":[{"provider":"discogs_master","external_id":"707"},{"provider":"discogs_release","external_id":"101"}],
 "artists":[{"artist_id":"a","canonical_name":"Alpha","display_name":"甲","aliases":["X","Y"]},{"artist_id":"b","canonical_name":"Bravo","display_name":"Bravo","aliases":[]}],
 "owned_items":[{"kind":"digital","format":"digital","count":1,"note_hint":""},{"kind":"digital","format":"flac","count":1,"note_hint":""},{"kind":"physical","format":"vinyl","count":2,"note_hint":"has_note"}]},
 {"release_id":"r2","title":"Tape","release_year":null,"release_status":"pending_confirmation","catalog_no":"","barcode":"",
 "external_ids":[{"provider":"other","external_id":"abc"}],"artists":[],"owned_items":[{"kind":"physical","format":"cassette","count":1,"note_hint":""}]}]}`
	for range 2 {
		assertCatalog(t, exportSnapshot(t, true, "--db", path), expected)
	}
	if !bytes.Equal(orig, snapshotFile(t, path)) {
		t.Fatal("ledger changed")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatalf("unexpected side files %v %v", entries, err)
	}
}

func TestExportCatalogAtomicEmpty(t *testing.T) {
	path := catalogDB(t, "")
	dest := path + ".json"
	if len(exportSnapshot(t, true, "--db", path, "--out", dest)) != 0 {
		t.Fatal("file export wrote to stdout")
	}
	assertCatalog(t, snapshotFile(t, dest), `{"schema_version":"catalog_snapshot/v1","item_count":0,"discogs_id_coverage":0,"releases":[]}`)
	if err := os.WriteFile(dest, []byte("keep me"), 0600); err != nil {
		t.Fatal(err)
	}
	orig := snapshotFile(t, path)
	for _, target := range []string{dest, path, path + "-wal", path + "-shm", path + "-journal"} {
		exportSnapshot(t, false, "--db", path, "--out", target)
	}
	exportSnapshot(t, false, "--db", path, "--out=")
	exportSnapshot(t, false, "--db", path+"-missing")
	exportSnapshot(t, false)
	if string(snapshotFile(t, dest)) != "keep me" || !bytes.Equal(orig, snapshotFile(t, path)) {
		t.Fatal("overwrote existing path")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 2 {
		t.Fatalf("leaked files %v %v", entries, err)
	}
	if err = os.WriteFile(path+"-wal", []byte("pending"), 0600); err != nil {
		t.Fatal(err)
	}
	exportSnapshot(t, false, "--db", path)
	if string(snapshotFile(t, path+"-wal")) != "pending" {
		t.Fatal("WAL changed")
	}
}

func TestExportCatalogMasterOnly(t *testing.T) {
	path := catalogDB(t, `
 INSERT INTO releases(id,title,format,created_at,updated_at) VALUES ('r','Single',' CD ','t','t');
 INSERT INTO collection_items(id,release_id,kind,created_at,updated_at) VALUES ('p','r','physical','t','t');
 INSERT INTO asset_digital_copies(id,collection_item_id,provenance,format_summary,created_at,updated_at)
 VALUES ('rip','p','cd_rip','FLAC','t','t');
 INSERT INTO external_identities(id,provider,entity_type,entity_id,external_id,first_seen_at,created_at,updated_at)
 VALUES ('m','discogs_master','release','r','707','t','t','t');`)
	assertCatalog(t, exportSnapshot(t, true, "--db", path), `{"schema_version":"catalog_snapshot/v1","item_count":1,"discogs_id_coverage":1,"releases":[
 {"release_id":"r","title":"Single","release_year":null,"release_status":"confirmed","catalog_no":"","barcode":"",
 "external_ids":[{"provider":"discogs_master","external_id":"707"}],"artists":[],"owned_items":[{"kind":"physical","format":"cd","count":1,"note_hint":""}]}]}`)
}
