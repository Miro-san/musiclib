package gallery

import (
	"reflect"
	"testing"
)

func TestNormalizeCatalogNorm(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"K. 448", "k448"},
		{"KV 448", "kv448"},
		{"Op. 67", "op67"},
		{"BWV 988", "bwv988"},
		{"DG 447 401-2", "dg4474012"},
		{"  ", ""},
		{"D. 960", "d960"},
	}
	for _, tc := range cases {
		if got := NormalizeCatalogNorm(tc.in); got != tc.want {
			t.Errorf("NormalizeCatalogNorm(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestExpandCatalogTokensKochelEquivalence(t *testing.T) {
	if got, want := ExpandCatalogTokens("K. 448"), []string{"k448", "kv448"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandCatalogTokens(K. 448) = %v, want %v", got, want)
	}
	if got, want := ExpandCatalogTokens("KV 448"), []string{"kv448", "k448"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandCatalogTokens(KV 448) = %v, want %v", got, want)
	}
	if got, want := ExpandCatalogTokens("Op. 67"), []string{"op67"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ExpandCatalogTokens(Op. 67) = %v, want %v", got, want)
	}
	if got := ExpandCatalogTokens("   "); got != nil {
		t.Fatalf("ExpandCatalogTokens(blank) = %v, want nil", got)
	}
}

func TestBuildSearchQueryPlan(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		p := BuildSearchQueryPlan("   ")
		if len(p.Tokens) != 0 || p.UseFTSMatch {
			t.Fatalf("unexpected empty plan: %+v", p)
		}
	})

	t.Run("kochel space merged and expanded", func(t *testing.T) {
		p := BuildSearchQueryPlan("K. 448")
		if !p.UseFTSMatch {
			t.Fatalf("expected UseFTSMatch=true for K. 448, got %+v", p)
		}
		if p.FTSMatchExpr != `("k448" OR "kv448")` {
			t.Fatalf("FTSMatchExpr = %q, want %q", p.FTSMatchExpr, `("k448" OR "kv448")`)
		}
	})

	t.Run("kochel KV compact", func(t *testing.T) {
		p := BuildSearchQueryPlan("kv448")
		if !p.UseFTSMatch || p.FTSMatchExpr != `("kv448" OR "k448")` {
			t.Fatalf("unexpected plan for kv448: %+v", p)
		}
	})

	t.Run("2-char Chinese triggers LIKE fallback", func(t *testing.T) {
		for _, q := range []string{"命运", "月光", "贝五"} {
			p := BuildSearchQueryPlan(q)
			if p.UseFTSMatch {
				t.Fatalf("expected LIKE fallback for %q, got %+v", q, p)
			}
			if len(p.LikeTokenGroups) != 1 || p.LikeTokenGroups[0][0] != q {
				t.Fatalf("unexpected LikeTokenGroups for %q: %+v", q, p.LikeTokenGroups)
			}
		}
	})

	t.Run("3+ char Chinese uses FTS5", func(t *testing.T) {
		p := BuildSearchQueryPlan("第五交响曲")
		if !p.UseFTSMatch || p.FTSMatchExpr != `"第五交响曲"` {
			t.Fatalf("unexpected plan: %+v", p)
		}
	})

	t.Run("label catalog with 2-char prefix falls back to LIKE", func(t *testing.T) {
		p := BuildSearchQueryPlan("DG 447 401-2")
		if p.UseFTSMatch {
			t.Fatalf("expected LIKE fallback for DG 447 401-2, got %+v", p)
		}
		if len(p.Tokens) != 3 {
			t.Fatalf("tokens = %v, want 3 tokens", p.Tokens)
		}
	})

	t.Run("mixed query quotes safely", func(t *testing.T) {
		p := BuildSearchQueryPlan(`莫扎特 "K. 448"`)
		if !p.UseFTSMatch {
			t.Fatalf("expected UseFTSMatch=true: %+v", p)
		}
		if p.FTSMatchExpr != `"莫扎特" AND ("k448" OR "kv448")` {
			t.Fatalf("FTSMatchExpr = %q", p.FTSMatchExpr)
		}
	})
}

func TestClassifyMatchedField(t *testing.T) {
	doc := SearchDocFields{
		PrimaryText: "第五交响曲 Symphony No. 5",
		AliasText:   "命运 贝五",
		CatalogText: "Op. 67 op67 DG 447 401-2 dg4474012",
		PeopleText:  "贝多芬 卡拉扬 柏林爱乐",
		ExtraText:   "SACD 首版 企鹅三星",
	}
	if got := ClassifyMatchedField(BuildSearchQueryPlan("op67"), doc); got != "catalog" {
		t.Fatalf("op67 matched_field = %q, want catalog", got)
	}
	if got := ClassifyMatchedField(BuildSearchQueryPlan("命运"), doc); got != "alias" {
		t.Fatalf("命运 matched_field = %q, want alias", got)
	}
	if got := ClassifyMatchedField(BuildSearchQueryPlan("卡拉扬"), doc); got != "people" {
		t.Fatalf("卡拉扬 matched_field = %q, want people", got)
	}
	if got := ClassifyMatchedField(BuildSearchQueryPlan("SACD"), doc); got != "edition" {
		t.Fatalf("SACD matched_field = %q, want edition", got)
	}
	if got := ClassifyMatchedField(BuildSearchQueryPlan("第五交响曲"), doc); got != "title" {
		t.Fatalf("第五交响曲 matched_field = %q, want title", got)
	}
}

func TestFoldSearchDiacriticsAndQueryPlan(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Antonín Dvořák", "Antonin Dvorak"},
		{"Béla Bartók", "Bela Bartok"},
		{"Karl Böhm", "Karl Bohm"},
		{"Camille Saint-Saëns", "Camille Saint-Saens"},
		{"Witold Lutosławski", "Witold Lutoslawski"},
		{"Søren Kierkegaard", "Soren Kierkegaard"},
		{"Đorđe", "dorde"},
		{"Strauß", "Strauss"},
		{"César Franck", "Cesar Franck"},
		// CJK, Japanese kana (including dakuten/handakuten), and Hangul must remain intact.
		{"がぎぐげご パピプペポ", "がぎぐげご パピプペポ"},
		{"德沃夏克 第九交响曲", "德沃夏克 第九交响曲"},
		{"드보르자크", "드보르자크"},
	}
	for _, tc := range cases {
		if got := FoldSearchDiacritics(tc.in); got != tc.want {
			t.Errorf("FoldSearchDiacritics(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Querying with diacritics folds cleanly into ASCII FTS5 match expression.
	p := BuildSearchQueryPlan("Dvořák")
	if !p.UseFTSMatch || p.FTSMatchExpr != `"dvorak"` {
		t.Fatalf("BuildSearchQueryPlan(Dvořák) = %+v, want FTSMatchExpr=\"dvorak\"", p)
	}
	// Japanese kana with dakuten is NOT folded to unvoiced kana.
	jp := BuildSearchQueryPlan("がっこう")
	if !jp.UseFTSMatch || jp.FTSMatchExpr != `"がっこう"` {
		t.Fatalf("BuildSearchQueryPlan(がっこう) = %+v, want preserved kana", jp)
	}
}
