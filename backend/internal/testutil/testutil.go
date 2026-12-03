package testutil

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"stockflow/backend/internal/db"
	"stockflow/backend/internal/httpapi"
	"stockflow/backend/internal/migrate"
)

const setupTimeout = 2 * time.Minute

func NewAPI(t *testing.T) http.Handler {
	t.Helper()
	handler, _ := NewAPIWithPool(t)
	return handler
}

func NewAPIWithPool(t *testing.T) (http.Handler, *pgxpool.Pool) {
	t.Helper()

	rawURL := os.Getenv("TEST_DATABASE_URL")
	if rawURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), setupTimeout)
	defer cancel()

	adminURL, baseName, err := splitDatabaseURL(rawURL)
	if err != nil {
		t.Fatalf("derive admin URL: %v", err)
	}
	if baseName == "postgres" {
		t.Fatal("TEST_DATABASE_URL must point at a dedicated test database, not postgres")
	}

	// Use a sibling database so this package's DROP does not race the migrate package under go test ./...
	dbName := baseName + "_httpapi"
	testURL, err := replaceDatabase(rawURL, dbName)
	if err != nil {
		t.Fatalf("derive test URL: %v", err)
	}

	admin, err := pgxpool.New(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to admin database: %v", err)
	}
	defer admin.Close()

	identifier := pgx.Identifier{dbName}.Sanitize()
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+identifier+" WITH (FORCE)"); err != nil {
		t.Fatalf("drop test database: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+identifier); err != nil {
		t.Fatalf("create test database: %v", err)
	}

	pool, err := db.New(ctx, testURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close)

	if err := migrate.Run(ctx, pool, migrate.Files); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	return httpapi.New(pool), pool
}

func splitDatabaseURL(raw string) (adminURL string, dbName string, err error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", "", err
	}
	dbName = strings.TrimPrefix(parsed.Path, "/")
	if dbName == "" || strings.Contains(dbName, "/") {
		return "", "", fmt.Errorf("TEST_DATABASE_URL must include a database name")
	}
	parsed.Path = "/postgres"
	return parsed.String(), dbName, nil
}

func replaceDatabase(raw, dbName string) (string, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	parsed.Path = "/" + dbName
	return parsed.String(), nil
}
