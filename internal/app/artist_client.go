package app

import (
	"context"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"2026_2_Na_Vse_200/internal/delivery/handlers/artist"
	"2026_2_Na_Vse_200/internal/models"
	artistusecase "2026_2_Na_Vse_200/internal/usecase/artist"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

type artistClient struct {
	rpc artistv1.ArtistServiceClient
}

var _ artist.ArtistUsecase = (*artistClient)(nil)

func newArtistClient(conn grpc.ClientConnInterface) *artistClient {
	return &artistClient{rpc: artistv1.NewArtistServiceClient(conn)}
}

func (c *artistClient) Page(ctx context.Context, id models.ArtistID) (artistusecase.ArtistPage, error) {
	return c.getPage(ctx, &artistv1.GetArtistPageRequest{ArtistId: string(id)})
}

func (c *artistClient) PageAt(ctx context.Context, id models.ArtistID, limit, offset int) (artistusecase.ArtistPage, error) {
	return c.getPage(ctx, &artistv1.GetArtistPageRequest{
		ArtistId: string(id),
		Limit:    proto.Int32(int32(limit)),
		Offset:   int32(offset),
	})
}

func (c *artistClient) getPage(ctx context.Context, req *artistv1.GetArtistPageRequest) (artistusecase.ArtistPage, error) {
	reply, err := c.rpc.GetArtistPage(ctx, req)
	if status.Code(err) == codes.NotFound {
		return artistusecase.ArtistPage{}, models.ErrArtistNotFound
	}
	if err != nil {
		return artistusecase.ArtistPage{}, err
	}

	page := artistusecase.ArtistPage{
		Artist: models.Artist{
			ID: models.ArtistID(reply.GetId()), Name: reply.GetName(),
			Biography: reply.GetBiography(), ImageFileID: rpcMediaFileID(reply.GetImageFileId(), reply.GetImageUrl()),
		},
		Tracks: make([]models.Track, 0, len(reply.GetTracks())),
		Albums: make([]models.Album, 0, len(reply.GetAlbums())),
	}
	for _, track := range reply.GetTracks() {
		page.Tracks = append(page.Tracks, models.Track{
			ID: models.TrackID(track.GetId()), Title: track.GetTitle(), DurationMS: int(track.GetDurationMs()),
			CoverFileID: rpcMediaFileID(track.GetCoverFileId(), track.GetCoverUrl()), Artists: decodeArtists(track.GetArtists()),
		})
	}
	for _, album := range reply.GetAlbums() {
		entry := models.Album{
			ID: models.AlbumID(album.GetId()), Title: album.GetTitle(),
			CoverFileID: rpcMediaFileID(album.GetCoverFileId(), album.GetCoverUrl()), Artists: decodeArtists(album.GetArtists()),
		}
		if date := album.GetReleaseDate(); date != nil {
			releaseDate := date.AsTime()
			entry.ReleaseDate = &releaseDate
		}
		page.Albums = append(page.Albums, entry)
	}
	return page, nil
}

func decodeArtists(artists []*artistv1.ArtistRef) []models.ArtistRef {
	result := make([]models.ArtistRef, 0, len(artists))
	for _, ref := range artists {
		result = append(result, models.ArtistRef{ID: models.ArtistID(ref.GetId()), Name: ref.GetName()})
	}
	return result
}
