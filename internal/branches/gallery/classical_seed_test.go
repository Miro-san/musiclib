package gallery

import (
	"errors"
	"strings"
	"testing"
)

func TestParseClassicalSeedYAML(t *testing.T) {
	validYAML := `
schema_version: 1
composers:
  - artist_id: art-bach
    era: baroque
    birth_year: 1685
    death_year: 1750
works:
  - id: w-bwv988
    composer_artist_id: art-bach
    title: 哥德堡变奏曲
    original_title: Goldberg-Variationen
    nickname: "  "
    title_aliases: ["Goldberg", "BWV 988", "Goldberg"]
    catalogue_system: BWV
    catalogue_number: "988"
    work_form: keyboard
    key_signature: G major
    composition_year_text: "1741"
recordings:
  - id: rec-gould-1981
    work_id: w-bwv988
    performers:
      - role: soloist
        name: Glenn Gould
        artist_id: art-gould
      - role: ensemble
        name: Unlinked Ensemble
        artist_id: "   "
    recording_year_start: 1981
    recording_year_end: 1981
    recording_date_text: "1981-04/05"
    recording_venue: CBS 30th Street Studio, New York
    audio_channel: stereo
    is_live: false
    is_excerpt: false
    personal_note: 晚年二次录音
release_profiles:
  - release_id: rel-im37779
    is_box_set: false
    disc_count: 1
release_contents:
  - id: rc-01
    release_id: rel-im37779
    recording_id: rec-gould-1981
    position: 1
    disc_start: 1
    track_start: 1
    disc_end: 1
    track_end: 32
`

	t.Run("valid full document and normalization", func(t *testing.T) {
		got, err := ParseClassicalSeedYAML([]byte(validYAML))
		if err != nil {
			t.Fatalf("ParseClassicalSeedYAML: %v", err)
		}
		if got.SchemaVersion != 1 {
			t.Fatalf("schema_version = %d, want 1", got.SchemaVersion)
		}
		if len(got.Composers) != 1 || got.Composers[0].Era == nil || *got.Composers[0].Era != "baroque" {
			t.Fatalf("composers = %+v", got.Composers)
		}
		if got.Works[0].Nickname != nil {
			t.Fatalf("blank nickname should normalize to nil, got %q", *got.Works[0].Nickname)
		}
		if len(got.Works[0].TitleAliases) != 2 {
			t.Fatalf("aliases should dedupe to 2, got %v", got.Works[0].TitleAliases)
		}
		if got.Recordings[0].Performers[1].ArtistID != nil {
			t.Fatalf("blank performer artist_id should normalize to nil, got %v", got.Recordings[0].Performers[1].ArtistID)
		}
		if got.ReleaseProfiles[0].Repertoire != "classical" {
			t.Fatalf("repertoire default = %q, want classical", got.ReleaseProfiles[0].Repertoire)
		}
	})

	t.Run("defaults schema_version and audio_channel", func(t *testing.T) {
		minYAML := `
recordings:
  - id: rec-1
    work_id: w-1
`
		got, err := ParseClassicalSeedYAML([]byte(minYAML))
		if err != nil {
			t.Fatalf("ParseClassicalSeedYAML: %v", err)
		}
		if got.SchemaVersion != 1 {
			t.Fatalf("schema_version = %d, want 1", got.SchemaVersion)
		}
		if got.Recordings[0].AudioChannel != "unknown" {
			t.Fatalf("audio_channel = %q, want unknown", got.Recordings[0].AudioChannel)
		}
	})

	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "empty input",
			yaml:    "   \n ",
			wantErr: "empty",
		},
		{
			name:    "unknown field rejected",
			yaml:    "composers:\n  - artist_id: a1\n    bogus_field: 123\n",
			wantErr: "bogus_field",
		},
		{
			name:    "unsupported schema version",
			yaml:    "schema_version: 2\n",
			wantErr: "schema_version",
		},
		{
			name:    "invalid era",
			yaml:    "composers:\n  - artist_id: a1\n    era: medieval\n",
			wantErr: "era",
		},
		{
			name:    "death precedes birth",
			yaml:    "composers:\n  - artist_id: a1\n    birth_year: 1900\n    death_year: 1899\n",
			wantErr: "death_year",
		},
		{
			name:    "duplicate composer id",
			yaml:    "composers:\n  - artist_id: a1\n  - artist_id: a1\n",
			wantErr: "duplicate",
		},
		{
			name:    "duplicate work id",
			yaml:    "works:\n  - id: w1\n    composer_artist_id: a1\n    title: A\n  - id: w1\n    composer_artist_id: a1\n    title: B\n",
			wantErr: "duplicate",
		},
		{
			name:    "invalid performer role",
			yaml:    "recordings:\n  - id: r1\n    work_id: w1\n    performers:\n      - role: producer\n        name: X\n",
			wantErr: "role",
		},
		{
			name:    "invalid audio channel",
			yaml:    "recordings:\n  - id: r1\n    work_id: w1\n    audio_channel: quad\n",
			wantErr: "audio_channel",
		},
		{
			name:    "recording year end before start",
			yaml:    "recordings:\n  - id: r1\n    work_id: w1\n    recording_year_start: 1981\n    recording_year_end: 1980\n",
			wantErr: "recording_year_end",
		},
		{
			name:    "non-classical repertoire rejected",
			yaml:    "release_profiles:\n  - release_id: rel1\n    repertoire: pop\n",
			wantErr: "classical",
		},
		{
			name:    "disc_count zero rejected",
			yaml:    "release_profiles:\n  - release_id: rel1\n    disc_count: 0\n",
			wantErr: "disc_count",
		},
		{
			name:    "duplicate release content slot",
			yaml:    "release_contents:\n  - id: rc1\n    release_id: rel1\n    recording_id: r1\n    position: 1\n  - id: rc2\n    release_id: rel1\n    recording_id: r2\n    position: 1\n",
			wantErr: "duplicate release_contents slot",
		},
		{
			name:    "invalid track range",
			yaml:    "release_contents:\n  - id: rc1\n    release_id: rel1\n    recording_id: r1\n    position: 1\n    disc_start: 2\n    track_start: 1\n    disc_end: 1\n    track_end: 10\n",
			wantErr: "precedes start",
		},
		{
			name:    "multi-document YAML rejected",
			yaml:    "schema_version: 1\n---\nschema_version: 1\n",
			wantErr: "one document",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseClassicalSeedYAML([]byte(tc.yaml))
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !errors.Is(err, ErrInvalidGalleryInput) {
				t.Fatalf("expected ErrInvalidGalleryInput, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %q, want substring %q", err.Error(), tc.wantErr)
			}
		})
	}
}
