package archive

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
)

// ErrUnsupportedProfile is returned when an unimplemented naming profile
// (such as "classical", reserved for a later phase) is requested.
var ErrUnsupportedProfile = errors.New("archive: unsupported naming profile")

// TidyAlbumMeta carries resolved album-level identity values for naming.
type TidyAlbumMeta struct {
	AlbumArtist string
	Album       string
	Year        string
	Compilation bool
	DiscTotal   int
}

// TidyTrackInput describes one track to place in the archive layout.
type TidyTrackInput struct {
	SourceName string
	Ext        string // lowercase with leading dot, e.g. ".m4a"
	Title      string
	Artist     string
	TrackNum   int
	DiscNum    int
}

// TidyFilePlan maps one source filename inside the album directory to its
// relative destination path inside the archive root (POSIX slashes, NFC).
type TidyFilePlan struct {
	Kind       string `json:"kind"` // "audio" | "lrc" | "cover" | "booklet"
	SourceName string `json:"source_name"`
	DestRel    string `json:"dest_rel"` // relative to archive root
}

// TidyAlbumLayout is the deterministic target directory layout for one album.
type TidyAlbumLayout struct {
	Profile     string         `json:"profile"`
	AlbumArtist string         `json:"album_artist"`
	AlbumDirRel string         `json:"album_dir_rel"` // e.g. "周蕙/1999 - 周蕙精選"
	YearUnknown bool           `json:"year_unknown,omitempty"`
	MultiDisc   bool           `json:"multi_disc,omitempty"`
	Compilation bool           `json:"compilation,omitempty"`
	Files       []TidyFilePlan `json:"files"`
}

// BuildTidyAlbumLayout computes the FILE-STANDARD.md directory layout for one
// album. Currently only the "pop" profile is implemented; "classical" is
// reserved as an extension point.
func BuildTidyAlbumLayout(profile string, meta TidyAlbumMeta, tracks []TidyTrackInput, lrcFiles []string, bookletFiles []string, hasCover bool) (TidyAlbumLayout, error) {
	if strings.TrimSpace(profile) == "" {
		profile = "pop"
	}
	if strings.ToLower(strings.TrimSpace(profile)) != "pop" {
		return TidyAlbumLayout{}, fmt.Errorf("%w: %q (v1 supports only \"pop\"; \"classical\" is reserved)", ErrUnsupportedProfile, profile)
	}

	// Resolve album artist fallback order (FILE-STANDARD.md §1.1).
	aa := strings.TrimSpace(meta.AlbumArtist)
	distinctArtists := map[string]bool{}
	for _, tr := range tracks {
		if a := strings.TrimSpace(tr.Artist); a != "" {
			distinctArtists[a] = true
		}
	}
	isComp := meta.Compilation
	if aa == "" {
		switch {
		case isComp || len(distinctArtists) > 1:
			aa = "Various Artists"
			isComp = true
		case len(distinctArtists) == 1:
			for a := range distinctArtists {
				aa = a
			}
		default:
			aa = "Unknown Artist"
		}
	} else if strings.EqualFold(aa, "Various Artists") {
		isComp = true
	}

	artistSeg, _, _ := SanitizeFileName(aa, MaxSegmentBytes)
	albumTitle := SanitizeSegment(meta.Album, "Unknown Album")
	year := SanitizeSegment(meta.Year, "")
	yearUnknown := year == ""
	var albumDirName string
	if yearUnknown {
		albumDirName = albumTitle
	} else {
		albumDirName, _, _ = SanitizeFileName(year+" - "+albumTitle, MaxSegmentBytes)
	}
	albumDirRel := path.Join(artistSeg, albumDirName)

	multiDisc := meta.DiscTotal > 1
	for _, tr := range tracks {
		if tr.DiscNum > 1 {
			multiDisc = true
		}
	}

	sortedTracks := append([]TidyTrackInput(nil), tracks...)
	sort.SliceStable(sortedTracks, func(i, j int) bool {
		if sortedTracks[i].DiscNum != sortedTracks[j].DiscNum {
			return sortedTracks[i].DiscNum < sortedTracks[j].DiscNum
		}
		if sortedTracks[i].TrackNum != sortedTracks[j].TrackNum {
			return sortedTracks[i].TrackNum < sortedTracks[j].TrackNum
		}
		return strings.ToLower(sortedTracks[i].SourceName) < strings.ToLower(sortedTracks[j].SourceName)
	})

	used := map[string]string{}
	addFile := func(kind, src, dest string) error {
		key := strings.ToLower(dest)
		if prev, dup := used[key]; dup {
			return fmt.Errorf("archive: target path collision %q (%s vs %s)", dest, prev, src)
		}
		used[key] = src
		return nil
	}

	var files []TidyFilePlan
	trackDestByStem := map[string]string{} // lowercase source stem -> dest path without ext

	for _, tr := range sortedTracks {
		ext := strings.ToLower(strings.TrimSpace(tr.Ext))
		if ext != "" && !strings.HasPrefix(ext, ".") {
			ext = "." + ext
		}
		num := fmt.Sprintf("%02d", tr.TrackNum)
		if tr.TrackNum <= 0 {
			num = "00"
		}
		title := SanitizeSegment(tr.Title, stemNoExt(tr.SourceName))
		var baseName string
		if isComp && strings.TrimSpace(tr.Artist) != "" {
			baseName = num + " - " + SanitizeSegment(tr.Artist, "Unknown Artist") + " - " + title + ext
		} else {
			baseName = num + " - " + title + ext
		}
		sanName, _, _ := SanitizeFileName(baseName, MaxSegmentBytes)
		subDir := albumDirRel
		if multiDisc {
			d := tr.DiscNum
			if d <= 0 {
				d = 1
			}
			subDir = path.Join(albumDirRel, fmt.Sprintf("Disc %02d", d))
		}
		dest := path.Join(subDir, sanName)
		if err := addFile("audio", tr.SourceName, dest); err != nil {
			return TidyAlbumLayout{}, err
		}
		files = append(files, TidyFilePlan{Kind: "audio", SourceName: tr.SourceName, DestRel: dest})
		trackDestByStem[strings.ToLower(stemNoExt(tr.SourceName))] = stemNoExt(dest)
	}

	// .lrc files stay in the SAME directory with the EXACT same sanitized stem (H-008).
	sortedLRC := append([]string(nil), lrcFiles...)
	sort.Strings(sortedLRC)
	for _, lrc := range sortedLRC {
		if targetStem, ok := trackDestByStem[strings.ToLower(stemNoExt(lrc))]; ok {
			dest := targetStem + ".lrc"
			if err := addFile("lrc", lrc, dest); err != nil {
				return TidyAlbumLayout{}, err
			}
			files = append(files, TidyFilePlan{Kind: "lrc", SourceName: lrc, DestRel: dest})
		}
	}

	if hasCover {
		dest := path.Join(albumDirRel, "cover.jpg")
		if err := addFile("cover", "cover.jpg", dest); err != nil {
			return TidyAlbumLayout{}, err
		}
		files = append(files, TidyFilePlan{Kind: "cover", SourceName: "cover.jpg", DestRel: dest})
	}

	// Booklet/ holds only attachments (PDF, scans, log, non-image cue, lyrics zip) (H-009).
	sortedBooklet := append([]string(nil), bookletFiles...)
	sort.Strings(sortedBooklet)
	for _, b := range sortedBooklet {
		sanB, _, _ := SanitizeFileName(b, MaxSegmentBytes)
		dest := path.Join(albumDirRel, "Booklet", sanB)
		if err := addFile("booklet", b, dest); err != nil {
			return TidyAlbumLayout{}, err
		}
		files = append(files, TidyFilePlan{Kind: "booklet", SourceName: b, DestRel: dest})
	}

	return TidyAlbumLayout{
		Profile:     "pop",
		AlbumArtist: aa,
		AlbumDirRel: albumDirRel,
		YearUnknown: yearUnknown,
		MultiDisc:   multiDisc,
		Compilation: isComp,
		Files:       files,
	}, nil
}

func stemNoExt(p string) string {
	slash := strings.LastIndexByte(p, '/')
	dot := strings.LastIndexByte(p, '.')
	if dot <= slash || dot <= 0 {
		return p
	}
	return p[:dot]
}
