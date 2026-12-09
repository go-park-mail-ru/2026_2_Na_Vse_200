package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	artistv1 "2026_2_Na_Vse_200/artist-microservice/api/artist/v1"
	"2026_2_Na_Vse_200/artist-microservice/artistrpc"
	artisthttp "2026_2_Na_Vse_200/internal/delivery/handlers/artist"
	"2026_2_Na_Vse_200/internal/models"
	"2026_2_Na_Vse_200/internal/usecase/artist"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"google.golang.org/protobuf/proto"
)

const testArtistID = "aaaaaaaa-0000-4000-8000-000000000001"
const testArtistMediaID = "aaaaaaaa-0000-4000-8000-000000000003"

func TestArtistPageThroughGRPC(t *testing.T) {
	listener := bufconn.Listen(1 << 20)
	t.Cleanup(func() { _ = listener.Close() })
	server := grpc.NewServer()
	t.Cleanup(server.Stop)
	artistv1.RegisterArtistServiceServer(server, artistrpc.NewServer(artist.NewArtistUsecase(artistPageRepo{})))
	go func() { _ = server.Serve(listener) }()

	conn, err := artistv1.Dial("passthrough:///artist-test",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpc.WithUnaryInterceptor(withRPCTimeout),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/artists/{id}", artisthttp.NewArtistHandler(newArtistClient(conn)).Get)
	for _, tc := range []struct {
		query, title string
	}{
		{"", "50/0"},
		{"?offset=2", "100/2"},
		{"?limit=3&offset=5", "3/5"},
	} {
		t.Run(tc.title, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/artists/"+testArtistID+tc.query, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("HTTP %d: %s", w.Code, w.Body)
			}
			var page struct {
				ID       string
				ImageURL string `json:"image_url"`
				Tracks   []struct {
					Title    string
					CoverURL string `json:"cover_url"`
				}
				Albums []struct {
					ReleaseDate string `json:"release_date"`
					CoverURL    string `json:"cover_url"`
				}
			}
			if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			if page.ID != testArtistID || len(page.Tracks) != 1 || page.Tracks[0].Title != tc.title ||
				len(page.Albums) != 1 || page.Albums[0].ReleaseDate != "2001-02-03" {
				t.Fatalf("неверный ответ: %s", w.Body)
			}
			wantURL := "/api/v1/media/" + testArtistMediaID
			if page.ImageURL != wantURL || page.Tracks[0].CoverURL != wantURL || page.Albums[0].CoverURL != wantURL {
				t.Fatalf("неверные ссылки на изображения: %s", w.Body)
			}
		})
	}

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/artists/aaaaaaaa-0000-4000-8000-000000000002", nil))
	if w.Code != http.StatusNotFound {
		t.Fatalf("отсутствующий исполнитель: HTTP %d", w.Code)
	}
	_, err = artistv1.NewArtistServiceClient(conn).GetArtistPage(t.Context(), &artistv1.GetArtistPageRequest{
		ArtistId: testArtistID,
		Limit:    proto.Int32(0),
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("нулевой limit: %v", err)
	}
}

type artistPageRepo struct{}

func (artistPageRepo) GetByID(_ context.Context, id models.ArtistID) (models.Artist, error) {
	if id != testArtistID {
		return models.Artist{}, models.ErrArtistNotFound
	}
	fileID := models.MediaFileID(testArtistMediaID)
	return models.Artist{ID: id, Name: "Artist", ImageFileID: &fileID}, nil
}

func (artistPageRepo) Tracks(_ context.Context, _ models.ArtistID, limit, offset int) ([]models.Track, error) {
	fileID := models.MediaFileID(testArtistMediaID)
	return []models.Track{{ID: "bbbbbbbb-0000-4000-8000-000000000001", Title: fmt.Sprintf("%d/%d", limit, offset), CoverFileID: &fileID}}, nil
}

func (artistPageRepo) Albums(context.Context, models.ArtistID, int, int) ([]models.Album, error) {
	release := time.Date(2001, time.February, 3, 0, 0, 0, 0, time.UTC)
	fileID := models.MediaFileID(testArtistMediaID)
	return []models.Album{{ID: "cccccccc-0000-4000-8000-000000000001", ReleaseDate: &release, CoverFileID: &fileID}}, nil
}
