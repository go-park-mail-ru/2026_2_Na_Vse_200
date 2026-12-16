package app

import (
	"context"
	"net/http"

	"2026_2_Na_Vse_200/internal/auth"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers"
	"2026_2_Na_Vse_200/internal/delivery/handlers/media"
	"2026_2_Na_Vse_200/internal/delivery/handlers/music"
	"2026_2_Na_Vse_200/internal/delivery/handlers/playlist"
	"2026_2_Na_Vse_200/internal/delivery/handlers/room"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/repository/postgres"
	"2026_2_Na_Vse_200/internal/storage"
	accountusecase "2026_2_Na_Vse_200/internal/usecase/account"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	catalogusecase "2026_2_Na_Vse_200/internal/usecase/catalog"
	"2026_2_Na_Vse_200/internal/usecase/partyroom"
	playlistusecase "2026_2_Na_Vse_200/internal/usecase/playlist"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"
)

func newHandler(
	ctx context.Context,
	cfg config.Config,
	pool *pgxpool.Pool,
	sessions *authClient,
	artists *artistClient,
	profiles *usersClient,
	roomChanges room.Changes,
	logger zerolog.Logger,
	metrics *middleware.HTTPMetrics,
) (http.Handler, error) {
	blobs, err := storage.NewLocal(cfg.MediaRoot)
	if err != nil {
		return nil, err
	}

	users := postgres.NewUserRepo(pool)
	mediaRepo := postgres.NewMediaRepo(pool)
	catalog := postgres.NewCatalogRepo(pool)
	tracks := postgres.NewTrackRepo(pool)
	playlists := playlistusecase.New(postgres.NewPlaylistRepo(pool), blobs)
	rooms := partyroom.New(postgres.NewPartyRoomRepo(pool))
	api := handlers.New(&cfg, &handlers.Deps{
		Favorites:          tracks,
		Music:              music.New(catalogusecase.NewSearch(catalog), catalog),
		Playlists:          playlist.New(playlists, blobs),
		Account:            accountusecase.NewAccountUsecase(users, users, auth.NewBcryptHasher()),
		Auth:               authusecase.NewAuthUsecase(users, sessions, auth.NewBcryptHasher()),
		CheckProfileAccess: sessions.CheckProfileAccess,
		Catalog:            catalogusecase.New(catalog),
		Profile:            profiles,
		Artist:             artists,
		Media:              media.NewMediaHandler(mediaRepo, blobs, tracks),
		Rooms:              room.New(ctx, rooms, roomChanges, cfg.AllowedOrigin),
	})
	return metrics.Wrap(
		api.Routes(),
		middleware.WithRequestID,
		middleware.WithLogging(logger, "http/middleware"),
		middleware.WithRecover(),
		middleware.WithCORS(cfg.AllowedOrigin, cfg.AllowedMethods, cfg.AllowedHeaders),
		middleware.WithCSRF,
		middleware.WithJSONErrors,
	), nil
}
