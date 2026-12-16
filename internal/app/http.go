package app

import (
	applog "2026_2_Na_Vse_200/pkg/logger"
	"net/http"

	"2026_2_Na_Vse_200/internal/auth"
	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers"
	"2026_2_Na_Vse_200/internal/delivery/handlers/media"
	"2026_2_Na_Vse_200/internal/delivery/handlers/music"
	"2026_2_Na_Vse_200/internal/delivery/handlers/playlist"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/internal/repository/postgres"
	accountusecase "2026_2_Na_Vse_200/internal/usecase/account"
	authusecase "2026_2_Na_Vse_200/internal/usecase/auth"
	catalogusecase "2026_2_Na_Vse_200/internal/usecase/catalog"
	playlistusecase "2026_2_Na_Vse_200/internal/usecase/playlist"
	"2026_2_Na_Vse_200/pkg/storage"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"
)

func newHandler(
	cfg config.Config,
	pool *pgxpool.Pool,
	sessions *authClient,
	artists *artistClient,
	profiles *usersClient,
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
	library := catalogusecase.NewLibrary(catalog, tracks, mediaRepo)
	playlists := playlistusecase.New(postgres.NewPlaylistRepo(pool), blobs).WithEvents(applog.RecordEvent)
	api := handlers.New(&cfg, &handlers.Deps{
		Favorites:          library,
		Music:              music.New(catalogusecase.NewSearch(catalog), library),
		Playlists:          playlist.New(playlists, blobs),
		Account:            accountusecase.NewAccountUsecase(users, users, auth.NewBcryptHasher()).WithEvents(applog.RecordEvent),
		Auth:               authusecase.NewAuthUsecase(users, sessions, auth.NewBcryptHasher()).WithEvents(applog.RecordEvent),
		CheckProfileAccess: sessions.CheckProfileAccess,
		Catalog:            catalogusecase.New(catalog).WithEvents(applog.RecordEvent),
		Profile:            profiles,
		Artist:             artists,
		Media:              media.NewMediaHandler(library, blobs, library),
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
