package artistrpc

import (
	"context"
	"errors"
	"uuid"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"2026_2_Na_Vse_200/pkg/mediaurl"
	"2026_2_Na_Vse_200/pkg/models"
	"2026_2_Na_Vse_200/artist-microservice/artist"
	"2026_2_Na_Vse_200/pkg/validation"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type ArtistService interface {
	Page(context.Context, models.ArtistID) (artist.ArtistPage, error)
	PageAt(context.Context, models.ArtistID, int, int) (artist.ArtistPage, error)
}

type Server struct {
	artistv1.UnimplementedArtistServiceServer
	artists ArtistService
}

func NewServer(artists ArtistService) *Server {
	return &Server{artists: artists}
}

func (s *Server) GetArtistPage(ctx context.Context, req *artistv1.GetArtistPageRequest) (*artistv1.ArtistPage, error) {
	id, err := uuid.Parse(req.GetArtistId())
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid artist ID")
	}

	var page artist.ArtistPage
	if req.Limit == nil && req.GetOffset() == 0 {
		page, err = s.artists.Page(ctx, models.ArtistID(id.String()))
	} else {
		limit, offset := validation.DefaultPageLimit, int(req.GetOffset())
		if req.Limit != nil {
			limit = int(req.GetLimit())
		}
		page, err = s.artists.PageAt(ctx, models.ArtistID(id.String()), limit, offset)
	}
	switch {
	case errors.Is(err, artist.ErrInvalidPagination):
		return nil, status.Error(codes.InvalidArgument, "invalid pagination")
	case errors.Is(err, models.ErrArtistNotFound):
		return nil, status.Error(codes.NotFound, "artist not found")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nil, status.FromContextError(err).Err()
	case err != nil:
		return nil, status.Error(codes.Internal, "artist page failed")
	}
	return encodePage(page), nil
}

func encodePage(page artist.ArtistPage) *artistv1.ArtistPage {
	result := &artistv1.ArtistPage{
		Id:          string(page.Artist.ID),
		Name:        page.Artist.Name,
		Biography:   page.Artist.Biography,
		ImageFileId: page.Artist.ImageFileID.String(),
		ImageUrl:    mediaurl.Path(page.Artist.ImageFileID),
		Tracks:      make([]*artistv1.Track, 0, len(page.Tracks)),
		Albums:      make([]*artistv1.Album, 0, len(page.Albums)),
	}
	for _, track := range page.Tracks {
		result.Tracks = append(result.Tracks, &artistv1.Track{
			Id: string(track.ID), Title: track.Title, DurationMs: int64(track.DurationMS),
			CoverFileId: track.CoverFileID.String(), CoverUrl: mediaurl.Path(track.CoverFileID),
			Artists: encodeArtists(track.Artists),
		})
	}
	for _, album := range page.Albums {
		entry := &artistv1.Album{
			Id: string(album.ID), Title: album.Title,
			CoverFileId: album.CoverFileID.String(), CoverUrl: mediaurl.Path(album.CoverFileID),
			Artists: encodeArtists(album.Artists),
		}
		if album.ReleaseDate != nil {
			entry.ReleaseDate = timestamppb.New(*album.ReleaseDate)
		}
		result.Albums = append(result.Albums, entry)
	}
	return result
}

func encodeArtists(artists []models.ArtistRef) []*artistv1.ArtistRef {
	result := make([]*artistv1.ArtistRef, 0, len(artists))
	for _, ref := range artists {
		result = append(result, &artistv1.ArtistRef{Id: string(ref.ID), Name: ref.Name})
	}
	return result
}
