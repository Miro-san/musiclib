package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Miro-san/musiclib/internal/branches/gallery"
	"github.com/Miro-san/musiclib/internal/storage"
)

const (
	defaultSearchLimit = 10
	maxSearchLimit     = 50
)

// SearchHitDTO is a single grouped Cmd+K search hit returned by GET /api/v1/search.
type SearchHitDTO struct {
	ID           string            `json:"id"`
	Group        string            `json:"group"`
	Repertoire   string            `json:"repertoire"`
	Title        string            `json:"title"`
	Subtitle     string            `json:"subtitle,omitempty"`
	MatchedField string            `json:"matched_field"`
	CoverURL     *string           `json:"cover_url"`
	Nav          map[string]string `json:"nav"`
}

// SearchResponseDTO is the grouped JSON payload for GET /api/v1/search.
type SearchResponseDTO struct {
	Query    string         `json:"query"`
	Mode     string         `json:"mode"`
	Limit    int            `json:"limit"`
	Works    []SearchHitDTO `json:"works"`
	Albums   []SearchHitDTO `json:"albums"`
	People   []SearchHitDTO `json:"people"`
	Catalogs []SearchHitDTO `json:"catalogs"`
}

// SearchService executes read-only unified FTS5 searches over gallery_search_fts.
type SearchService struct {
	store *storage.GalleryStore
}

// NewSearchService constructs a SearchService backed by a read-only GalleryStore.
func NewSearchService(store *storage.GalleryStore) *SearchService {
	return &SearchService{store: store}
}

// Search runs a grouped read-only search query against gallery_search_fts.
// Empty queries return empty non-nil slices without querying SQLite.
func (s *SearchService) Search(ctx context.Context, rawQuery string, limit int) (SearchResponseDTO, error) {
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	trimmed := strings.TrimSpace(rawQuery)
	resp := SearchResponseDTO{
		Query:    trimmed,
		Mode:     "empty",
		Limit:    limit,
		Works:    []SearchHitDTO{},
		Albums:   []SearchHitDTO{},
		People:   []SearchHitDTO{},
		Catalogs: []SearchHitDTO{},
	}
	if trimmed == "" {
		return resp, nil
	}

	plan := gallery.BuildSearchQueryPlan(trimmed)
	if len(plan.Tokens) == 0 {
		return resp, nil
	}
	if plan.UseFTSMatch {
		resp.Mode = "fts5_trigram"
	} else {
		resp.Mode = "like_fallback"
	}

	runGroup := func(group string) ([]SearchHitDTO, error) {
		rows, err := s.store.SearchGalleryFTS(ctx, group, plan.UseFTSMatch, plan.FTSMatchExpr, plan.LikeTokenGroups, limit)
		if err != nil {
			return nil, err
		}
		hits := make([]SearchHitDTO, 0, len(rows))
		for _, r := range rows {
			nav := map[string]string{}
			if strings.TrimSpace(r.NavJSON) != "" {
				_ = json.Unmarshal([]byte(r.NavJSON), &nav)
			}
			var coverURL *string
			if strings.TrimSpace(r.CoverURL) != "" {
				u := r.CoverURL
				coverURL = &u
			}
			matched := gallery.ClassifyMatchedField(plan, gallery.SearchDocFields{
				PrimaryText: r.PrimaryText,
				AliasText:   r.AliasText,
				CatalogText: r.CatalogText,
				PeopleText:  r.PeopleText,
				ExtraText:   r.ExtraText,
			})
			hits = append(hits, SearchHitDTO{
				ID:           r.EntityID,
				Group:        r.EntityGroup,
				Repertoire:   r.Repertoire,
				Title:        r.Title,
				Subtitle:     r.Subtitle,
				MatchedField: matched,
				CoverURL:     coverURL,
				Nav:          nav,
			})
		}
		return hits, nil
	}

	var err error
	if resp.Works, err = runGroup("works"); err != nil {
		return SearchResponseDTO{}, err
	}
	if resp.Albums, err = runGroup("albums"); err != nil {
		return SearchResponseDTO{}, err
	}
	if resp.People, err = runGroup("people"); err != nil {
		return SearchResponseDTO{}, err
	}
	if resp.Catalogs, err = runGroup("catalogs"); err != nil {
		return SearchResponseDTO{}, err
	}
	return resp, nil
}
