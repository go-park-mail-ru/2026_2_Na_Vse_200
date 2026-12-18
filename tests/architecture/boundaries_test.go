package architecture

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Integration tests may assemble multiple services in one process.
func TestBoundaries(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, scope := range []string{"cmd", "internal", "pkg", "auth-microservice", "artist-microservice", "users-microservice"} {
		err := filepath.WalkDir(filepath.Join(root, scope), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			for _, spec := range f.Imports {
				imp, err := strconv.Unquote(spec.Path.Value)
				if err != nil {
					return err
				}
				if !allowed(scope, filepath.ToSlash(rel), imp) {
					t.Errorf("%s imports %s", rel, imp)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func allowed(scope, file, imp string) bool {
	core := strings.HasPrefix(file, "internal/usecase/") || strings.HasPrefix(file, "users-microservice/profile/") || strings.HasPrefix(file, "artist-microservice/artist/") || strings.HasPrefix(file, "auth-microservice/sessions/")
	dep := strings.TrimPrefix(imp, "2026_2_Na_Vse_200/")
	if core {
		for _, infra := range []string{"net/http", "database/sql", "github.com/jackc/", "github.com/rs/zerolog", "google.golang.org/grpc", "internal/delivery/", "internal/repository/", "pkg/postgres", "pkg/logger", "pkg/storage"} {
			if strings.HasPrefix(dep, infra) {
				return false
			}
		}
		if strings.Contains(dep, "/repository") || strings.Contains(dep, "/api/") {
			return false
		}
	}
	if dep == imp || strings.HasPrefix(dep, "pkg/") {
		return true
	}
	if scope == "pkg" {
		return false
	}
	owner, sub, _ := strings.Cut(dep, "/")
	if strings.HasSuffix(owner, "-microservice") {
		return owner == scope || strings.HasPrefix(sub, "api/")
	}
	if strings.HasSuffix(scope, "-microservice") {
		return false
	}
	return !strings.HasPrefix(file, "internal/delivery/") || !strings.HasPrefix(dep, "internal/repository/")
}
