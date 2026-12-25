package handlers

//sdsdfsdfsdfs
import (
	"net/http"

	"2026_2_Na_Vse_200/internal/config"
	"2026_2_Na_Vse_200/internal/delivery/handlers/artist"
	"2026_2_Na_Vse_200/internal/delivery/handlers/auth"
	"2026_2_Na_Vse_200/internal/delivery/handlers/favorites"
	"2026_2_Na_Vse_200/internal/delivery/handlers/health"
	"2026_2_Na_Vse_200/internal/delivery/handlers/home"
	"2026_2_Na_Vse_200/internal/delivery/handlers/listening"
	"2026_2_Na_Vse_200/internal/delivery/handlers/media"
	"2026_2_Na_Vse_200/internal/delivery/handlers/music"
	"2026_2_Na_Vse_200/internal/delivery/handlers/playlist"
	"2026_2_Na_Vse_200/internal/delivery/handlers/profile"
	"2026_2_Na_Vse_200/internal/delivery/handlers/room"
	"2026_2_Na_Vse_200/internal/delivery/middleware"
	"2026_2_Na_Vse_200/pkg/mediaurl"
)

const sessionCookieName = "session_id"

type Deps struct {
	Email              *EmailService
	Music              *music.Handler
	Playlists          *playlist.Handler
	Favorites          favorites.Usecase
	Auth               auth.Usecase
	Catalog            home.CatalogUsecase
	Listening          listening.Usecase
	Profile            profile.ProfileService
	Account            profile.AccountUsecase
	Artist             artist.ArtistUsecase
	Media              *media.MediaHandler
	Rooms              *room.Handler
	CheckProfileAccess profile.CheckAccess
}

type API struct {
	email          *EmailService
	favorites      *favorites.Handler
	music          *music.Handler
	playlists      *playlist.Handler
	auth           auth.Usecase
	authH          *auth.Handler
	home           *home.Handler
	listening      *listening.Handler
	profile        *profile.ProfileHandler
	account        *profile.AccountHandler
	accountEnabled bool
	artist         *artist.ArtistHandler
	media          *media.MediaHandler
	rooms          *room.Handler
}

func New(cfg *config.Config, deps *Deps) *API {
	api := &API{
		email:          deps.Email,
		auth:           deps.Auth,
		authH:          auth.New(cfg, deps.Auth),
		home:           home.New(deps.Catalog),
		account:        profile.NewAccountHandler(deps.Account, cfg, deps.CheckProfileAccess),
		accountEnabled: deps.Account != nil,
		artist:         artist.NewArtistHandler(deps.Artist),
		media:          deps.Media,
		rooms:          deps.Rooms,
		music:          deps.Music,
		playlists:      deps.Playlists,
	}
	if deps.Profile != nil {
		api.profile = profile.NewProfileHandler(deps.Profile, sessionCookieName)
	}
	if deps.Favorites != nil {
		api.favorites = favorites.NewFavoritesHandler(deps.Favorites)
	}
	if deps.Listening != nil {
		api.listening = listening.New(deps.Listening)
	}
	return api
}

func (a *API) Routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", health.Health)
	if a.email != nil {
		protect := middleware.WithAuth(sessionCookieName, a.auth.SessionByID)
		mux.Handle("GET /api/v1/auth/email/status", protect(http.HandlerFunc(a.email.status)))
		mux.Handle("POST /api/v1/auth/email/resend", protect(http.HandlerFunc(a.email.handle)))
		mux.HandleFunc("POST /api/v1/auth/email/verify", a.email.handle)
		mux.HandleFunc("POST /api/v1/auth/password/forgot", a.email.handle)
		mux.HandleFunc("POST /api/v1/auth/password/reset", a.email.handle)
	}
	mux.HandleFunc("GET /api/v1/auth/csrf", a.authH.CSRF)
	mux.HandleFunc("POST /api/v1/auth/signup", a.authH.Signup)
	mux.HandleFunc("POST /api/v1/auth/login", a.authH.Login)
	mux.HandleFunc("GET /api/v1/auth/me", a.authH.Me)
	mux.HandleFunc("POST /api/v1/auth/logout", a.authH.Logout)
	mux.HandleFunc("GET /api/v1/home", a.home.Home)

	if a.auth != nil && a.accountEnabled {
		authUser := middleware.WithAuth(sessionCookieName, a.auth.SessionByID)
		mux.Handle("PUT /api/v1/users/{id}/email", authUser(http.HandlerFunc(a.account.ChangeEmail)))
		mux.Handle("PUT /api/v1/users/{id}/password", authUser(http.HandlerFunc(a.account.ChangePassword)))
		mux.Handle("DELETE /api/v1/users/{id}", authUser(http.HandlerFunc(a.account.Delete)))
	}
	if a.profile != nil {
		mux.HandleFunc("GET /api/v1/users/{id}", a.profile.Get)
		mux.HandleFunc("PUT /api/v1/users/{id}", a.profile.Update)
		mux.HandleFunc("POST /api/v1/users/{id}/avatar", a.profile.UploadAvatar)
	}
	if a.music != nil {
		mux.HandleFunc("GET /api/v1/search", a.music.Search)
		mux.HandleFunc("GET /api/v1/albums/{id}", a.music.Album)
	}
	if a.auth != nil && a.playlists != nil {
		a.playlists.Register(mux, middleware.WithAuth(sessionCookieName, a.auth.SessionByID))
	}
	if a.auth != nil && a.rooms != nil {
		a.rooms.Register(mux, middleware.WithAuth(sessionCookieName, a.auth.SessionByID), a.auth.SessionByID)
	}
	if a.auth != nil && a.favorites != nil {
		authUser := middleware.WithAuth(sessionCookieName, a.auth.SessionByID)
		mux.Handle("GET /api/v1/favorites", authUser(http.HandlerFunc(a.favorites.List)))
		mux.Handle("PUT /api/v1/tracks/{id}/favorite", authUser(http.HandlerFunc(a.favorites.Set)))
		mux.Handle("DELETE /api/v1/tracks/{id}/favorite", authUser(http.HandlerFunc(a.favorites.Set)))
	}
	if a.auth != nil && a.listening != nil {
		authUser := middleware.WithAuth(sessionCookieName, a.auth.SessionByID)
		mux.Handle("POST /api/v1/listening/events", authUser(http.HandlerFunc(a.listening.Record)))
		mux.Handle("GET /api/v1/users/me/music-profile", authUser(http.HandlerFunc(a.listening.Profile)))
	}
	if a.artist != nil {
		mux.HandleFunc("GET /api/v1/artists/{id}", a.artist.Get)
	}
	if a.media != nil {
		mux.HandleFunc("GET "+mediaurl.Prefix+"{id}", a.media.Get)
		mux.HandleFunc("GET /api/v1/tracks/{id}/audio", a.media.Audio)
	}
	return mux
}
