package catalog

import (
	"context"
	"errors"
	"strings"

	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/validation"
)

var (
	ErrInvalidSearchKind       = errors.New("invalid search kind")
	ErrInvalidSearchPagination = errors.New("invalid search pagination")
)

type SearchRepository interface {
	Search(context.Context, models.SearchQuery) (models.SearchResult, error)
}

type SearchPage struct {
	models.SearchResult
	HasMoreTracks  bool
	HasMoreArtists bool
	HasMoreAlbums  bool
}

type SearchUsecase struct {
	repo SearchRepository
}

func NewSearch(repo SearchRepository) *SearchUsecase {
	return &SearchUsecase{repo: repo}
}

func (u *SearchUsecase) Search(ctx context.Context, query models.SearchQuery) (SearchPage, error) {
	switch query.Kind {
	case "":
		query.Kind = models.SearchAll
	case models.SearchAll, models.SearchTracks, models.SearchArtists, models.SearchAlbums:
	default:
		return SearchPage{}, ErrInvalidSearchKind
	}

	limit := query.Limit
	if limit < 1 || limit > validation.MaxPageLimit || query.Offset < 0 {
		return SearchPage{}, ErrInvalidSearchPagination
	}
	query.Text = strings.TrimSpace(query.Text)
	if query.Text == "" && query.Kind != models.SearchTracks {
		return SearchPage{}, nil
	}

	query.Limit++
	result, err := u.repo.Search(ctx, query)
	if err != nil {
		return SearchPage{}, err
	}
	return SearchPage{
		SearchResult: models.SearchResult{
			Tracks:  result.Tracks[:min(limit, len(result.Tracks))],
			Artists: result.Artists[:min(limit, len(result.Artists))],
			Albums:  result.Albums[:min(limit, len(result.Albums))],
		},
		HasMoreTracks:  len(result.Tracks) > limit,
		HasMoreArtists: len(result.Artists) > limit,
		HasMoreAlbums:  len(result.Albums) > limit,
	}, nil
}
