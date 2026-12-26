package core

import (
	"reflect"
	"testing"
)

func TestNormalizeTagsSplitsNumbersAndIsCaseInsensitive(t *testing.T) {
	raw := map[string]string{
		"TITLE":        " 雨 (Intro) ",
		"Artist":       "宋冬野",
		"album":        "再想想",
		"ALBUM_ARTIST": "宋冬野",
		"DATE":         "2026-06-29",
		"track":        "1/11",
		"disc":         "2 of 3",
		"comment":      "unknown key stays only in raw",
	}
	got := NormalizeTags(raw)
	want := Tags{
		Title: "雨 (Intro)", Artist: "宋冬野", Album: "再想想", AlbumArtist: "宋冬野",
		Date: "2026-06-29", Track: "1", TrackTotal: "11", Disc: "2", DiscTotal: "3",
	}
	if got != want {
		t.Fatalf("NormalizeTags = %+v, want %+v", got, want)
	}
}

func TestNormalizeTagsPlainNumberAndMissing(t *testing.T) {
	got := NormalizeTags(map[string]string{"track": "5", "year": "2021"})
	if got.Track != "5" || got.TrackTotal != "" || got.Date != "2021" {
		t.Fatalf("unexpected normalize result: %+v", got)
	}
	empty := NormalizeTags(nil)
	if empty != (Tags{}) {
		t.Fatalf("NormalizeTags(nil) = %+v, want zero Tags", empty)
	}
}

func TestNormalizeTagsTrackAndDiscAliasesAcrossContainers(t *testing.T) {
	cases := []struct {
		name                   string
		raw                    map[string]string
		track, total, disc, dt string
	}{
		{"m4a track 1/11", map[string]string{"track": "1/11"}, "1", "11", "", ""},
		{"mp3 tracknumber 2/9", map[string]string{"tracknumber": "2/9"}, "2", "9", "", ""},
		{"mp3 TRACKNUMBER plain", map[string]string{"TRACKNUMBER": "5"}, "5", "", "", ""},
		{"flac track 7/10 disc 2/2", map[string]string{"track": "7/10", "disc": "2/2"}, "7", "10", "2", "2"},
		{"flac discnumber 2/3", map[string]string{"track": "7/10", "discnumber": "2/3"}, "7", "10", "2", "3"},
		{"track preferred over tracknumber", map[string]string{"track": "1/9", "tracknumber": "8/9"}, "1", "9", "", ""},
	}
	for _, c := range cases {
		got := NormalizeTags(c.raw)
		if got.Track != c.track || got.TrackTotal != c.total || got.Disc != c.disc || got.DiscTotal != c.dt {
			t.Fatalf("%s: raw=%v normalized track=%q/%q disc=%q/%q, want %q/%q %q/%q",
				c.name, c.raw, got.Track, got.TrackTotal, got.Disc, got.DiscTotal, c.track, c.total, c.disc, c.dt)
		}
	}
	// Raw tags remain untouched so the original spelling is auditable.
	raw := map[string]string{"tracknumber": "2/9"}
	_ = NormalizeTags(raw)
	if raw["tracknumber"] != "2/9" {
		t.Fatalf("raw tags mutated: %v", raw)
	}
}

func TestMissingFirstBatch(t *testing.T) {
	got := MissingFirstBatch(Tags{Title: "T", Artist: "A", Album: "", Track: "1", Date: ""})
	want := []TagField{TagAlbum, TagDate}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("MissingFirstBatch = %v, want %v", got, want)
	}
	if all := MissingFirstBatch(Tags{}); len(all) != len(TagFieldsFirstBatch) {
		t.Fatalf("MissingFirstBatch(empty) = %v, want all %d fields", all, len(TagFieldsFirstBatch))
	}
}

func TestNormalizeTagsDeterministicWithAliasDuplicates(t *testing.T) {
	// Several aliases and case variants for the same field: the priority
	// list (date > year) and sorted-key folding must make every run identical.
	raw := map[string]string{
		"date":          "2026-06-29",
		"year":          "2020",
		"DATE":          "1999-01-01",
		"alb":           "alias-album",
		"album":         "canonical-album",
		"nam":           "alias-title",
		"title":         "canonical-title",
		"disc":          "1/2",
		"disk":          "9/9",
		"album_artist":  "canonical-aa",
		"albumartist":   "alias-aa",
		"day":           "should-not-become-date",
		"track":         "3/10",
		"ART":           "alias-artist",
		"artist":        "canonical-artist",
		"name-unknown":  "kept only in raw",
		"comment":       "ignored for Tags",
		"another-alias": "ignored",
	}
	want := Tags{
		Title: "canonical-title", Artist: "canonical-artist", Album: "canonical-album",
		AlbumArtist: "canonical-aa", Date: "2026-06-29", Track: "3", TrackTotal: "10",
		Disc: "1", DiscTotal: "2",
	}
	for i := 0; i < 50; i++ {
		if got := NormalizeTags(raw); got != want {
			t.Fatalf("run %d: NormalizeTags = %+v, want %+v", i, got, want)
		}
	}
	// "day" alone must not be treated as the release date.
	if got := NormalizeTags(map[string]string{"day": "31"}); got.Date != "" {
		t.Fatalf("day alias mapped to Date = %q, want empty", got.Date)
	}
}
