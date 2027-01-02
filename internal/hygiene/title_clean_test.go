package hygiene

import "testing"

func TestCleanAlbumTitleSpecSuffix(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		// Positive cases: pure audio-spec trailing groups MUST be stripped.
		{name: "24/48 parens", in: "Minutes to Midnight (24/48)", want: "Minutes to Midnight"},
		{name: "24_48 parens", in: "Minutes to Midnight (24_48)", want: "Minutes to Midnight"},
		{name: "24-96 parens", in: "Random Access Memories (24-96)", want: "Random Access Memories"},
		{name: "24bit-96kHz brackets", in: "Kind of Blue [24bit-96kHz]", want: "Kind of Blue"},
		{name: "24-bit/48kHz brackets", in: "In Rainbows [24-bit/48kHz]", want: "In Rainbows"},
		{name: "FLAC brackets", in: "Hybrid Theory [FLAC]", want: "Hybrid Theory"},
		{name: "ALAC brackets", in: "再想想 [ALAC]", want: "再想想"},
		{name: "WAV brackets", in: "Demo [WAV]", want: "Demo"},
		{name: "Hi-Res brackets", in: "Abbey Road [Hi-Res]", want: "Abbey Road"},
		{name: "DSD64 brackets", in: "Time Out [DSD64]", want: "Time Out"},
		{name: "MQA brackets", in: "Aja [MQA]", want: "Aja"},
		{name: "combined spec tokens", in: "Dark Side [24-bit/96kHz Hi-Res FLAC]", want: "Dark Side"},
		{name: "multiple trailing spec groups", in: "OK Computer [Hi-Res] (24/96) [FLAC]", want: "OK Computer"},
		{name: "strip spec but preserve edition before it", in: "Abbey Road (Remastered) [24-bit/96kHz]", want: "Abbey Road (Remastered)"},
		{name: "case insensitive", in: "Album (flac / 16-44.1)", want: "Album"},

		// Negative/protected cases: musical/edition/year/catalog suffixes MUST be preserved.
		{name: "Deluxe", in: "1989 (Deluxe)", want: "1989 (Deluxe)"},
		{name: "Remastered", in: "Abbey Road (Remastered)", want: "Abbey Road (Remastered)"},
		{name: "Reimagined Single", in: "流沙 (Reimagined) - Single", want: "流沙 (Reimagined) - Single"},
		{name: "Live", in: "Unplugged (Live)", want: "Unplugged (Live)"},
		{name: "Acoustic", in: "MTV (Acoustic)", want: "MTV (Acoustic)"},
		{name: "Bonus Track Version", in: "Hybrid Theory (Bonus Track Version)", want: "Hybrid Theory (Bonus Track Version)"},
		{name: "20th Anniversary", in: "Hybrid Theory (20th Anniversary)", want: "Hybrid Theory (20th Anniversary)"},
		{name: "Year parens", in: "Master Of Puppets (1986)", want: "Master Of Puppets (1986)"},
		{name: "Metallica DCC Gold Disc", in: "Master Of Puppets (GZS-1133, 24k DCC Gold Disc)", want: "Master Of Puppets (GZS-1133, 24k DCC Gold Disc)"},
		{name: "Mixed non-spec and spec inside same parens", in: "Live at Budokan (Live 24/96)", want: "Live at Budokan (Live 24/96)"},
		{name: "Entire title is bracketed spec", in: "[FLAC]", want: "[FLAC]"},
		{name: "Empty string", in: "", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := CleanAlbumTitleSpecSuffix(tc.in); got != tc.want {
				t.Fatalf("CleanAlbumTitleSpecSuffix(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
