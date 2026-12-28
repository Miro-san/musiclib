package archive

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

func TestBuildTidyAlbumLayoutPopRules(t *testing.T) {
	// Reserved classical profile returns explicit error.
	if _, err := BuildTidyAlbumLayout("classical", TidyAlbumMeta{Album: "Symphony"}, nil, nil, nil, false); !errors.Is(err, ErrUnsupportedProfile) {
		t.Fatalf("expected ErrUnsupportedProfile, got %v", err)
	}

	// Missing year degrades to {album} without "Unknown -".
	nfdTitle := norm.NFD.String("Café")
	layout, err := BuildTidyAlbumLayout("pop", TidyAlbumMeta{Album: nfdTitle, AlbumArtist: "Artist A"}, []TidyTrackInput{
		{SourceName: "01.m4a", Ext: ".m4a", Title: "飞机场的10:30", Artist: "Artist A", TrackNum: 1, DiscNum: 1},
	}, []string{"01.lrc"}, []string{"lyrics.zip"}, true)
	if err != nil {
		t.Fatalf("BuildTidyAlbumLayout: %v", err)
	}
	if !layout.YearUnknown || layout.AlbumDirRel != "Artist A/"+norm.NFC.String("Café") {
		t.Fatalf("unexpected album dir: %+v", layout)
	}
	var audioDest, lrcDest, bookletDest, coverDest string
	for _, f := range layout.Files {
		switch f.Kind {
		case "audio":
			audioDest = f.DestRel
		case "lrc":
			lrcDest = f.DestRel
		case "booklet":
			bookletDest = f.DestRel
		case "cover":
			coverDest = f.DestRel
		}
	}
	if !strings.HasSuffix(audioDest, "01 - 飞机场的10_30.m4a") {
		t.Fatalf("audio dest = %q", audioDest)
	}
	if lrcDest != strings.TrimSuffix(audioDest, ".m4a")+".lrc" {
		t.Fatalf("lrc dest %q does not match audio stem %q", lrcDest, audioDest)
	}
	if !strings.HasSuffix(bookletDest, "/Booklet/lyrics.zip") {
		t.Fatalf("booklet dest = %q", bookletDest)
	}
	if !strings.HasSuffix(coverDest, "/cover.jpg") {
		t.Fatalf("cover dest = %q", coverDest)
	}

	// Multi-disc compilation with missing album_artist falls back to Various Artists.
	comp, err := BuildTidyAlbumLayout("", TidyAlbumMeta{Album: "Hits", Year: "2020", DiscTotal: 2}, []TidyTrackInput{
		{SourceName: "a.flac", Ext: ".flac", Title: "Song A", Artist: "Singer 1", TrackNum: 1, DiscNum: 1},
		{SourceName: "b.flac", Ext: ".flac", Title: "Song B", Artist: "Singer 2", TrackNum: 1, DiscNum: 2},
	}, nil, nil, false)
	if err != nil {
		t.Fatalf("compilation layout: %v", err)
	}
	if !comp.MultiDisc || !comp.Compilation || comp.AlbumArtist != "Various Artists" {
		t.Fatalf("unexpected comp meta: %+v", comp)
	}
	if comp.Files[0].DestRel != "Various Artists/2020 - Hits/Disc 01/01 - Singer 1 - Song A.flac" {
		t.Fatalf("comp disc 1 dest = %q", comp.Files[0].DestRel)
	}
	if comp.Files[1].DestRel != "Various Artists/2020 - Hits/Disc 02/01 - Singer 2 - Song B.flac" {
		t.Fatalf("comp disc 2 dest = %q", comp.Files[1].DestRel)
	}
}
