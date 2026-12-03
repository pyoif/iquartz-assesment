package migrate_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"stockflow/backend/internal/db"
	"stockflow/backend/internal/migrate"
)

func TestMigrationsApplyTwice(t *testing.T) {
	rawURL := os.Getenv("TEST_DATABASE_URL")
	if rawURL == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database migration test")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	adminURL, dbName, err := deriveAdminURL(rawURL)
	if err != nil {
		t.Fatalf("derive admin URL: %v", err)
	}
	if dbName == "postgres" {
		t.Fatal("TEST_DATABASE_URL must point at a dedicated test database, not postgres")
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

	pool, err := db.New(ctx, rawURL)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	defer pool.Close()

	if err := migrate.Run(ctx, pool, migrate.Files); err != nil {
		t.Fatalf("first migration run: %v", err)
	}

	firstApplied := appliedCount(t, ctx, pool)
	if firstApplied != 2 {
		t.Fatalf("applied migrations after first run = %d, want 2", firstApplied)
	}
	var firstAppliedAt time.Time
	if err := pool.QueryRow(ctx, "SELECT max(applied_at) FROM schema_migrations").Scan(&firstAppliedAt); err != nil {
		t.Fatalf("read applied_at: %v", err)
	}

	if err := migrate.Run(ctx, pool, migrate.Files); err != nil {
		t.Fatalf("second migration run: %v", err)
	}

	if secondApplied := appliedCount(t, ctx, pool); secondApplied != firstApplied {
		t.Fatalf("applied migrations after second run = %d, want %d", secondApplied, firstApplied)
	}
	var secondAppliedAt time.Time
	if err := pool.QueryRow(ctx, "SELECT max(applied_at) FROM schema_migrations").Scan(&secondAppliedAt); err != nil {
		t.Fatalf("read applied_at after second run: %v", err)
	}
	if !secondAppliedAt.Equal(firstAppliedAt) {
		t.Fatalf("second run changed schema_migrations: %v -> %v", firstAppliedAt, secondAppliedAt)
	}

	if products := rowCount(t, ctx, pool, "products"); products != 12 {
		t.Fatalf("seeded products = %d, want 12", products)
	}
	if orders := rowCount(t, ctx, pool, "sales_orders"); orders != 2 {
		t.Fatalf("seeded sales orders = %d, want 2", orders)
	}

	var mismatches int
	if err := pool.QueryRow(ctx, `
		SELECT count(*)
		FROM products p
		LEFT JOIN (
			SELECT product_id, sum(CASE type WHEN 'in' THEN qty ELSE -qty END) AS qty
			FROM stock_movements
			GROUP BY product_id
		) m ON m.product_id = p.id
		WHERE p.stock <> COALESCE(m.qty, 0)
	`).Scan(&mismatches); err != nil {
		t.Fatalf("check stock ledger consistency: %v", err)
	}
	if mismatches != 0 {
		t.Fatalf("products whose stock differs from the movement ledger = %d, want 0", mismatches)
	}

	var cancelledWithoutTimestamp int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM sales_orders
		WHERE status = 'CANCELLED' AND cancelled_at IS NULL
	`).Scan(&cancelledWithoutTimestamp); err != nil {
		t.Fatalf("check cancelled orders: %v", err)
	}
	if cancelledWithoutTimestamp != 0 {
		t.Fatalf("cancelled orders missing cancelled_at = %d, want 0", cancelledWithoutTimestamp)
	}
}

func deriveAdminURL(raw string) (adminURL string, dbName string, err error) {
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

func appliedCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations").Scan(&count); err != nil {
		t.Fatalf("count applied migrations: %v", err)
	}
	return count
}

func rowCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&count); err != nil {
		t.Fatalf("count rows in %s: %v", table, err)
	}
	return count
}
