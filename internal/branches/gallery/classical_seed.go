package gallery

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

// ClassicalSeedFile represents a local YAML seed document for Classical Hall.
// It only populates gallery_* branch tables and never creates Core entities.
type ClassicalSeedFile struct {
	SchemaVersion   int                           `yaml:"schema_version"`
	Composers       []ClassicalSeedComposer       `yaml:"composers"`
	Works           []ClassicalSeedWork           `yaml:"works"`
	Recordings      []ClassicalSeedRecording      `yaml:"recordings"`
	ReleaseProfiles []ClassicalSeedReleaseProfile `yaml:"release_profiles"`
	ReleaseContents []ClassicalSeedReleaseContent `yaml:"release_contents"`
}

// ClassicalSeedComposer carries classical profile fields for an existing Core artist.
type ClassicalSeedComposer struct {
	ArtistID         string  `yaml:"artist_id"`
	Era              *string `yaml:"era"`
	BirthYear        *int    `yaml:"birth_year"`
	DeathYear        *int    `yaml:"death_year"`
	HeroImageRelPath *string `yaml:"hero_image_rel_path"`
	BioShort         *string `yaml:"bio_short"`
}

// ClassicalSeedWork defines a composition-kind gallery_works row.
type ClassicalSeedWork struct {
	ID                  string   `yaml:"id"`
	ComposerArtistID    string   `yaml:"composer_artist_id"`
	Title               string   `yaml:"title"`
	OriginalTitle       *string  `yaml:"original_title"`
	Nickname            *string  `yaml:"nickname"`
	TitleAliases        []string `yaml:"title_aliases"`
	CatalogueSystem     *string  `yaml:"catalogue_system"`
	CatalogueNumber     *string  `yaml:"catalogue_number"`
	WorkForm            *string  `yaml:"work_form"`
	KeySignature        *string  `yaml:"key_signature"`
	CompositionYearText *string  `yaml:"composition_year_text"`
}

// ClassicalSeedRecording defines a gallery_recordings row for a composition.
type ClassicalSeedRecording struct {
	ID                 string      `yaml:"id"`
	WorkID             string      `yaml:"work_id"`
	Performers         []Performer `yaml:"performers"`
	RecordingYearStart *int        `yaml:"recording_year_start"`
	RecordingYearEnd   *int        `yaml:"recording_year_end"`
	RecordingDateText  *string     `yaml:"recording_date_text"`
	RecordingVenue     *string     `yaml:"recording_venue"`
	AudioChannel       string      `yaml:"audio_channel"`
	IsLive             bool        `yaml:"is_live"`
	IsExcerpt          bool        `yaml:"is_excerpt"`
	ExcerptNote        *string     `yaml:"excerpt_note"`
	PersonalNote       *string     `yaml:"personal_note"`
	SungLanguage       *string     `yaml:"sung_language"`
}

// ClassicalSeedReleaseProfile sets classical profile metadata for an existing Core release.
type ClassicalSeedReleaseProfile struct {
	ReleaseID    string   `yaml:"release_id"`
	Repertoire   string   `yaml:"repertoire"`
	IsBoxSet     bool     `yaml:"is_box_set"`
	DiscCount    *int     `yaml:"disc_count"`
	EditionNote  *string  `yaml:"edition_note"`
	ReviewBadges []string `yaml:"review_badges"`
}

// ClassicalSeedReleaseContent links an existing Core release to a recording slot.
type ClassicalSeedReleaseContent struct {
	ID          string `yaml:"id"`
	ReleaseID   string `yaml:"release_id"`
	RecordingID string `yaml:"recording_id"`
	Position    int    `yaml:"position"`
	DiscStart   *int   `yaml:"disc_start"`
	TrackStart  *int   `yaml:"track_start"`
	DiscEnd     *int   `yaml:"disc_end"`
	TrackEnd    *int   `yaml:"track_end"`
}

// PerformerYAML aliases Performer decoding with YAML snake_case field tags.
type rawClassicalSeedRecording struct {
	ID                 string            `yaml:"id"`
	WorkID             string            `yaml:"work_id"`
	Performers         []rawSeedPerfomer `yaml:"performers"`
	RecordingYearStart *int              `yaml:"recording_year_start"`
	RecordingYearEnd   *int              `yaml:"recording_year_end"`
	RecordingDateText  *string           `yaml:"recording_date_text"`
	RecordingVenue     *string           `yaml:"recording_venue"`
	AudioChannel       string            `yaml:"audio_channel"`
	IsLive             bool              `yaml:"is_live"`
	IsExcerpt          bool              `yaml:"is_excerpt"`
	ExcerptNote        *string           `yaml:"excerpt_note"`
	PersonalNote       *string           `yaml:"personal_note"`
	SungLanguage       *string           `yaml:"sung_language"`
}

type rawSeedPerfomer struct {
	Role     string  `yaml:"role"`
	Name     string  `yaml:"name"`
	ArtistID *string `yaml:"artist_id"`
}

type rawClassicalSeedFile struct {
	SchemaVersion   int                           `yaml:"schema_version"`
	Composers       []ClassicalSeedComposer       `yaml:"composers"`
	Works           []ClassicalSeedWork           `yaml:"works"`
	Recordings      []rawClassicalSeedRecording   `yaml:"recordings"`
	ReleaseProfiles []ClassicalSeedReleaseProfile `yaml:"release_profiles"`
	ReleaseContents []ClassicalSeedReleaseContent `yaml:"release_contents"`
}

// ParseClassicalSeedYAML strictly decodes and validates a Classical Hall seed
// YAML document. Unknown keys are rejected.
func ParseClassicalSeedYAML(data []byte) (ClassicalSeedFile, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return ClassicalSeedFile{}, fmt.Errorf("%w: seed YAML is empty", ErrInvalidGalleryInput)
	}

	var raw rawClassicalSeedFile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&raw); err != nil {
		return ClassicalSeedFile{}, fmt.Errorf("%w: parse seed YAML: %v", ErrInvalidGalleryInput, err)
	}
	// Reject trailing extra YAML documents.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return ClassicalSeedFile{}, fmt.Errorf("%w: seed YAML must contain exactly one document", ErrInvalidGalleryInput)
	}

	if raw.SchemaVersion == 0 {
		raw.SchemaVersion = 1
	} else if raw.SchemaVersion != 1 {
		return ClassicalSeedFile{}, fmt.Errorf("%w: unsupported seed schema_version %d (want 1)", ErrInvalidGalleryInput, raw.SchemaVersion)
	}

	out := ClassicalSeedFile{
		SchemaVersion:   raw.SchemaVersion,
		Composers:       make([]ClassicalSeedComposer, 0, len(raw.Composers)),
		Works:           make([]ClassicalSeedWork, 0, len(raw.Works)),
		Recordings:      make([]ClassicalSeedRecording, 0, len(raw.Recordings)),
		ReleaseProfiles: make([]ClassicalSeedReleaseProfile, 0, len(raw.ReleaseProfiles)),
		ReleaseContents: make([]ClassicalSeedReleaseContent, 0, len(raw.ReleaseContents)),
	}

	seenComposer := make(map[string]bool, len(raw.Composers))
	for i, c := range raw.Composers {
		c.ArtistID = strings.TrimSpace(c.ArtistID)
		if c.ArtistID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: composers[%d].artist_id is required", ErrInvalidGalleryInput, i)
		}
		if seenComposer[c.ArtistID] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate composers[].artist_id %q", ErrInvalidGalleryInput, c.ArtistID)
		}
		seenComposer[c.ArtistID] = true

		c.Era = trimOptStringPtr(c.Era)
		if c.Era != nil && !ValidClassicalEra(ClassicalEra(*c.Era)) {
			return ClassicalSeedFile{}, fmt.Errorf("%w: composers[%d].era %q is invalid", ErrInvalidGalleryInput, i, *c.Era)
		}
		if c.BirthYear != nil && c.DeathYear != nil && *c.DeathYear < *c.BirthYear {
			return ClassicalSeedFile{}, fmt.Errorf("%w: composers[%d].death_year (%d) precedes birth_year (%d)",
				ErrInvalidGalleryInput, i, *c.DeathYear, *c.BirthYear)
		}
		c.HeroImageRelPath = trimOptStringPtr(c.HeroImageRelPath)
		c.BioShort = trimOptStringPtr(c.BioShort)
		out.Composers = append(out.Composers, c)
	}

	seenWork := make(map[string]bool, len(raw.Works))
	for i, w := range raw.Works {
		w.ID = strings.TrimSpace(w.ID)
		w.ComposerArtistID = strings.TrimSpace(w.ComposerArtistID)
		w.Title = strings.TrimSpace(w.Title)
		if w.ID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: works[%d].id is required", ErrInvalidGalleryInput, i)
		}
		if seenWork[w.ID] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate works[].id %q", ErrInvalidGalleryInput, w.ID)
		}
		seenWork[w.ID] = true
		if w.ComposerArtistID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: works[%d].composer_artist_id is required", ErrInvalidGalleryInput, i)
		}
		if w.Title == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: works[%d].title is required", ErrInvalidGalleryInput, i)
		}
		w.OriginalTitle = trimOptStringPtr(w.OriginalTitle)
		w.Nickname = trimOptStringPtr(w.Nickname)
		w.CatalogueSystem = trimOptStringPtr(w.CatalogueSystem)
		w.CatalogueNumber = trimOptStringPtr(w.CatalogueNumber)
		w.WorkForm = trimOptStringPtr(w.WorkForm)
		w.KeySignature = trimOptStringPtr(w.KeySignature)
		w.CompositionYearText = trimOptStringPtr(w.CompositionYearText)
		w.TitleAliases = normalizeStringList(w.TitleAliases)
		out.Works = append(out.Works, w)
	}

	seenRec := make(map[string]bool, len(raw.Recordings))
	for i, r := range raw.Recordings {
		id := strings.TrimSpace(r.ID)
		workID := strings.TrimSpace(r.WorkID)
		if id == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].id is required", ErrInvalidGalleryInput, i)
		}
		if seenRec[id] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate recordings[].id %q", ErrInvalidGalleryInput, id)
		}
		seenRec[id] = true
		if workID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].work_id is required", ErrInvalidGalleryInput, i)
		}
		channel := strings.TrimSpace(r.AudioChannel)
		if channel == "" {
			channel = string(AudioChannelUnknown)
		}
		if !ValidAudioChannel(AudioChannel(channel)) {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].audio_channel %q is invalid", ErrInvalidGalleryInput, i, channel)
		}
		if r.RecordingYearStart != nil && (*r.RecordingYearStart < 1000 || *r.RecordingYearStart > 2100) {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].recording_year_start %d out of range [1000,2100]",
				ErrInvalidGalleryInput, i, *r.RecordingYearStart)
		}
		if r.RecordingYearEnd != nil && (*r.RecordingYearEnd < 1000 || *r.RecordingYearEnd > 2100) {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].recording_year_end %d out of range [1000,2100]",
				ErrInvalidGalleryInput, i, *r.RecordingYearEnd)
		}
		if r.RecordingYearStart != nil && r.RecordingYearEnd != nil && *r.RecordingYearEnd < *r.RecordingYearStart {
			return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].recording_year_end (%d) precedes recording_year_start (%d)",
				ErrInvalidGalleryInput, i, *r.RecordingYearEnd, *r.RecordingYearStart)
		}

		performers := make([]Performer, 0, len(r.Performers))
		for j, p := range r.Performers {
			role := PerformerRole(strings.TrimSpace(p.Role))
			name := strings.TrimSpace(p.Name)
			if !ValidPerformerRole(role) {
				return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].performers[%d].role %q is invalid",
					ErrInvalidGalleryInput, i, j, p.Role)
			}
			if name == "" {
				return ClassicalSeedFile{}, fmt.Errorf("%w: recordings[%d].performers[%d].name is required",
					ErrInvalidGalleryInput, i, j)
			}
			performers = append(performers, Performer{
				Role:     role,
				Name:     name,
				ArtistID: trimOptStringPtr(p.ArtistID),
			})
		}

		out.Recordings = append(out.Recordings, ClassicalSeedRecording{
			ID:                 id,
			WorkID:             workID,
			Performers:         performers,
			RecordingYearStart: r.RecordingYearStart,
			RecordingYearEnd:   r.RecordingYearEnd,
			RecordingDateText:  trimOptStringPtr(r.RecordingDateText),
			RecordingVenue:     trimOptStringPtr(r.RecordingVenue),
			AudioChannel:       channel,
			IsLive:             r.IsLive,
			IsExcerpt:          r.IsExcerpt,
			ExcerptNote:        trimOptStringPtr(r.ExcerptNote),
			PersonalNote:       trimOptStringPtr(r.PersonalNote),
			SungLanguage:       trimOptStringPtr(r.SungLanguage),
		})
	}

	seenRelProf := make(map[string]bool, len(raw.ReleaseProfiles))
	for i, rp := range raw.ReleaseProfiles {
		rp.ReleaseID = strings.TrimSpace(rp.ReleaseID)
		if rp.ReleaseID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_profiles[%d].release_id is required", ErrInvalidGalleryInput, i)
		}
		if seenRelProf[rp.ReleaseID] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate release_profiles[].release_id %q", ErrInvalidGalleryInput, rp.ReleaseID)
		}
		seenRelProf[rp.ReleaseID] = true

		rep := strings.TrimSpace(rp.Repertoire)
		if rep == "" {
			rep = string(RepertoireClassical)
		}
		if rep != string(RepertoireClassical) {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_profiles[%d].repertoire must be %q (got %q)",
				ErrInvalidGalleryInput, i, RepertoireClassical, rep)
		}
		rp.Repertoire = rep
		if rp.DiscCount != nil && *rp.DiscCount < 1 {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_profiles[%d].disc_count must be >= 1", ErrInvalidGalleryInput, i)
		}
		rp.EditionNote = trimOptStringPtr(rp.EditionNote)
		rp.ReviewBadges = normalizeStringList(rp.ReviewBadges)
		out.ReleaseProfiles = append(out.ReleaseProfiles, rp)
	}

	seenContentID := make(map[string]bool, len(raw.ReleaseContents))
	type relPosKey struct {
		releaseID string
		position  int
	}
	seenRelPos := make(map[relPosKey]bool, len(raw.ReleaseContents))
	for i, rc := range raw.ReleaseContents {
		rc.ID = strings.TrimSpace(rc.ID)
		rc.ReleaseID = strings.TrimSpace(rc.ReleaseID)
		rc.RecordingID = strings.TrimSpace(rc.RecordingID)
		if rc.ID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_contents[%d].id is required", ErrInvalidGalleryInput, i)
		}
		if seenContentID[rc.ID] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate release_contents[].id %q", ErrInvalidGalleryInput, rc.ID)
		}
		seenContentID[rc.ID] = true
		if rc.ReleaseID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_contents[%d].release_id is required", ErrInvalidGalleryInput, i)
		}
		if rc.RecordingID == "" {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_contents[%d].recording_id is required", ErrInvalidGalleryInput, i)
		}
		if rc.Position < 1 {
			return ClassicalSeedFile{}, fmt.Errorf("%w: release_contents[%d].position must be >= 1", ErrInvalidGalleryInput, i)
		}
		key := relPosKey{releaseID: rc.ReleaseID, position: rc.Position}
		if seenRelPos[key] {
			return ClassicalSeedFile{}, fmt.Errorf("%w: duplicate release_contents slot (release_id=%q, position=%d)",
				ErrInvalidGalleryInput, rc.ReleaseID, rc.Position)
		}
		seenRelPos[key] = true
		if err := ValidateTrackRange(rc.DiscStart, rc.TrackStart, rc.DiscEnd, rc.TrackEnd); err != nil {
			return ClassicalSeedFile{}, fmt.Errorf("release_contents[%d]: %w", i, err)
		}
		out.ReleaseContents = append(out.ReleaseContents, rc)
	}

	return out, nil
}

func trimOptStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	s := strings.TrimSpace(*p)
	if s == "" {
		return nil
	}
	return &s
}

func normalizeStringList(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	return out
}
