package playlist

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"2026_2_Na_Vse_200/pkg/models"
)

type repoStub struct {
	Repository
	write      func(WriteInput) (WriteResult, error)
	findImport func() (models.PlaylistImportResult, error)
}

func (r repoStub) Write(_ context.Context, _ models.UserID, input WriteInput) (WriteResult, error) {
	return r.write(input)
}

func (r repoStub) FindImport(context.Context, models.UserID, string) (models.PlaylistImportResult, error) {
	return r.findImport()
}

type coverStorageStub struct {
	saved   string
	removed []string
}

func (s *coverStorageStub) Save(key string, reader io.Reader) error {
	s.saved = key
	_, err := io.Copy(io.Discard, reader)
	return err
}

func (s *coverStorageStub) Remove(key string) error {
	s.removed = append(s.removed, key)
	return nil
}

func TestSaveCoverCleanup(t *testing.T) {
	rollback := errors.New("rolled back")
	for _, tt := range []struct {
		name       string
		writeErr   error
		discardNew bool
		discardOld bool
	}{
		{name: "committed", discardOld: true},
		{name: "rolled back", writeErr: rollback, discardNew: true},
		{name: "commit result unknown", writeErr: ErrCommitUnknown},
	} {
		t.Run(tt.name, func(t *testing.T) {
			blobs := &coverStorageStub{}
			repo := repoStub{write: func(input WriteInput) (WriteResult, error) {
				if input.Cover == nil || blobs.saved == "" || input.Cover.StorageKey != blobs.saved {
					t.Fatalf("обложка должна быть сохранена до записи метаданных: %+v", input.Cover)
				}
				if input.Name != "Для дороги" {
					t.Fatalf("название: %q", input.Name)
				}
				return WriteResult{OldCoverKey: "old.jpg"}, tt.writeErr
			}}
			_, err := New(repo, blobs).Save(t.Context(), "owner", "playlist", models.PlaylistInput{
				Name: " Для дороги ", Cover: []byte("cover"), CoverMIME: "image/png",
			})
			if !errors.Is(err, tt.writeErr) {
				t.Fatalf("Save error: %v", err)
			}
			var want []string
			if tt.discardNew {
				want = append(want, blobs.saved)
			}
			if tt.discardOld {
				want = append(want, "old.jpg")
			}
			if !slices.Equal(blobs.removed, want) {
				t.Fatalf("удалено %v, ожидалось %v", blobs.removed, want)
			}
		})
	}
}

func TestImportCoverReplay(t *testing.T) {
	input := ImportInput{
		Playlist: models.PlaylistInput{Name: "Для дороги", Cover: []byte("cover"), CoverMIME: "image/jpeg"},
		LegacyID: "legacy", SourceAccountID: "owner", TrackIDs: []string{},
	}
	for _, found := range []bool{true, false} {
		name := "completed import"
		if !found {
			name = "concurrent import"
		}
		t.Run(name, func(t *testing.T) {
			existing := models.PlaylistImportResult{Playlist: models.PlaylistPage{ID: "existing"}}
			blobs := &coverStorageStub{}
			repo := repoStub{
				findImport: func() (models.PlaylistImportResult, error) {
					if found {
						return existing, nil
					}
					return models.PlaylistImportResult{}, models.ErrPlaylistNotFound
				},
				write: func(WriteInput) (WriteResult, error) {
					if found {
						t.Fatal("повторный импорт не должен изменять плейлист")
					}
					return WriteResult{Import: existing}, nil
				},
			}
			result, err := New(repo, blobs).Import(t.Context(), "owner", input)
			if err != nil || result.Created || result.Playlist.ID != existing.Playlist.ID {
				t.Fatalf("Import: %+v, %v", result, err)
			}
			if found {
				if blobs.saved != "" || len(blobs.removed) != 0 {
					t.Fatal("повторный импорт не должен сохранять обложку")
				}
			} else if blobs.saved == "" || !slices.Equal(blobs.removed, []string{blobs.saved}) {
				t.Fatal("при конкурентном импорте временная обложка должна быть удалена")
			}
		})
	}
}

func TestPlaylistInvalidText(t *testing.T) {
	for _, input := range []models.PlaylistInput{
		{Name: "Невалидное\xff"},
		{Name: "Плейлист", Description: "Описание\xff"},
		{Name: "Название\x00"},
	} {
		var invalid ValidationError
		if _, err := New(repoStub{}, nil).Save(t.Context(), "owner", "", input); !errors.As(err, &invalid) {
			t.Errorf("Save(%+v): ожидалась ошибка валидации, получено %v", input, err)
		}
	}
}

func TestImportInvalidIdentifiers(t *testing.T) {
	for _, test := range []struct {
		name     string
		legacyID string
		tracks   []string
	}{
		{"invalid legacy ID", "legacy\xff", []string{}},
		{"invalid track ID", "legacy", []string{"track\xff"}},
		{"empty track ID", "legacy", []string{""}},
		{"NUL in track ID", "legacy", []string{"track\x00"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := ImportInput{Playlist: models.PlaylistInput{Name: "Плейлист"}, LegacyID: test.legacyID, TrackIDs: test.tracks}
			var invalid ValidationError
			if _, err := New(repoStub{}, nil).Import(t.Context(), "owner", input); !errors.As(err, &invalid) {
				t.Fatalf("ожидалась ошибка валидации, получено %v", err)
			}
		})
	}
}

func TestImportSourceAccount(t *testing.T) {
	const owner = "abcdef01-2345-4678-9abc-def012345678"
	for _, test := range []struct {
		name   string
		source string
		want   error
	}{
		{"canonical", owner, nil},
		{"uppercase", strings.ToUpper(owner), nil},
		{"braced", "{" + owner + "}", nil},
		{"compact", strings.ReplaceAll(owner, "-", ""), nil},
		{"no source", "", nil},
		{"different account", "11111111-1111-4111-8111-111111111111", ErrImportAccountChanged},
		{"invalid source", "invalid", ErrImportAccountChanged},
	} {
		t.Run(test.name, func(t *testing.T) {
			writes := 0
			repo := repoStub{write: func(WriteInput) (WriteResult, error) {
				writes++
				return WriteResult{}, nil
			}}
			input := ImportInput{Playlist: models.PlaylistInput{Name: "Плейлист"}, LegacyID: "legacy", SourceAccountID: test.source, TrackIDs: []string{}}
			_, err := New(repo, nil).Import(t.Context(), owner, input)
			if !errors.Is(err, test.want) || (test.want == nil && writes != 1) || (test.want != nil && writes != 0) {
				t.Fatalf("Import: ошибка %v, записи %d; ожидалась %v", err, writes, test.want)
			}
		})
	}
}

func TestChangeTracksRejectsInvalidIDs(t *testing.T) {
	for _, id := range []string{"", "track\xff", "track\x00"} {
		var invalid ValidationError
		change := models.PlaylistTrackChange{Add: []string{id}}
		if _, err := New(repoStub{}, nil).ChangeTracks(t.Context(), "owner", "playlist", change); !errors.As(err, &invalid) {
			t.Errorf("ChangeTracks(%q): ожидалась ошибка валидации, получено %v", id, err)
		}
	}
}
