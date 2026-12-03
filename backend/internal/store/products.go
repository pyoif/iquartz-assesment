package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound     = errors.New("not found")
	ErrDuplicateSKU = errors.New("duplicate sku")
	ErrHasHistory   = errors.New("product has stock history")
)

type Product struct {
	ID             int64      `json:"id"`
	SKU            string     `json:"sku"`
	Name           string     `json:"name"`
	Price          int64      `json:"price"`
	Stock          int64      `json:"stock"`
	IsActive       bool       `json:"is_active"`
	CreatedAt      time.Time  `json:"created_at"`
	LastMovementAt *time.Time `json:"last_movement_at"`
}

type ProductQuery struct {
	Search   string
	Page     int
	Limit    int
	IsActive *bool
	LowStock bool
}

type NewProduct struct {
	SKU      string
	Name     string
	Price    int64
	IsActive bool
}

type ProductUpdate struct {
	Name     string
	Price    int64
	IsActive bool
}

type Summary struct {
	TotalProducts   int64 `json:"total_products"`
	ActiveProducts  int64 `json:"active_products"`
	TotalStockValue int64 `json:"total_stock_value"`
	LowStockCount   int64 `json:"low_stock_count"`
}

type Store struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

const productFilter = `
	WHERE ($1 = '' OR lower(p.sku) LIKE '%' || lower($1) || '%' OR lower(p.name) LIKE '%' || lower($1) || '%')
	  AND ($2::boolean IS NULL OR p.is_active = $2)
	  AND (NOT $3 OR p.stock <= 10)`

func (s *Store) ListProducts(ctx context.Context, query ProductQuery) ([]Product, int, error) {
	var total int
	if err := s.pool.QueryRow(ctx, "SELECT count(*) FROM products p"+productFilter,
		query.Search, query.IsActive, query.LowStock).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count products: %w", err)
	}

	offset := (query.Page - 1) * query.Limit
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.sku, p.name, p.price, p.stock, p.is_active, p.created_at,
		       movement.last_movement_at
		FROM products p
		LEFT JOIN LATERAL (
			SELECT max(created_at) AS last_movement_at
			FROM stock_movements
			WHERE product_id = p.id
		) AS movement ON TRUE`+productFilter+`
		ORDER BY p.id
		LIMIT $4 OFFSET $5`,
		query.Search, query.IsActive, query.LowStock, query.Limit, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("list products: %w", err)
	}
	defer rows.Close()

	products := make([]Product, 0, query.Limit)
	for rows.Next() {
		product, err := scanProduct(rows)
		if err != nil {
			return nil, 0, err
		}
		products = append(products, product)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("list products: %w", err)
	}
	return products, total, nil
}

func (s *Store) CreateProduct(ctx context.Context, input NewProduct) (Product, error) {
	product, err := scanProduct(s.pool.QueryRow(ctx, `
		INSERT INTO products (sku, name, price, is_active)
		VALUES ($1, $2, $3, $4)
		RETURNING id, sku, name, price, stock, is_active, created_at, NULL::timestamptz`,
		input.SKU, input.Name, input.Price, input.IsActive))
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Product{}, ErrDuplicateSKU
		}
		return Product{}, fmt.Errorf("create product: %w", err)
	}
	return product, nil
}

func (s *Store) UpdateProduct(ctx context.Context, id int64, input ProductUpdate) (Product, error) {
	product, err := scanProduct(s.pool.QueryRow(ctx, `
		WITH updated AS (
			UPDATE products
			SET name = $2, price = $3, is_active = $4
			WHERE id = $1
			RETURNING id, sku, name, price, stock, is_active, created_at
		)
		SELECT u.id, u.sku, u.name, u.price, u.stock, u.is_active, u.created_at,
		       (SELECT max(created_at) FROM stock_movements WHERE product_id = u.id)
		FROM updated u`,
		id, input.Name, input.Price, input.IsActive))
	if errors.Is(err, pgx.ErrNoRows) {
		return Product{}, ErrNotFound
	}
	if err != nil {
		return Product{}, fmt.Errorf("update product: %w", err)
	}
	return product, nil
}

func (s *Store) DeleteProduct(ctx context.Context, id int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin delete product: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	var lockedID int64
	if err := tx.QueryRow(ctx, "SELECT id FROM products WHERE id = $1 FOR UPDATE", id).Scan(&lockedID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("lock product: %w", err)
	}

	var hasHistory bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM stock_movements WHERE product_id = $1)", id).Scan(&hasHistory); err != nil {
		return fmt.Errorf("check stock history: %w", err)
	}
	if hasHistory {
		return ErrHasHistory
	}

	if _, err := tx.Exec(ctx, "DELETE FROM products WHERE id = $1", id); err != nil {
		// Order items reference products by sku, so an order is history even without a movement.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return ErrHasHistory
		}
		return fmt.Errorf("delete product: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit delete product: %w", err)
	}
	return nil
}

func (s *Store) Summary(ctx context.Context) (Summary, error) {
	var summary Summary
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*),
		       count(*) FILTER (WHERE is_active),
		       coalesce(sum(price * stock), 0),
		       count(*) FILTER (WHERE stock <= 10)
		FROM products`).Scan(
		&summary.TotalProducts,
		&summary.ActiveProducts,
		&summary.TotalStockValue,
		&summary.LowStockCount,
	); err != nil {
		return Summary{}, fmt.Errorf("summarize products: %w", err)
	}
	return summary, nil
}

func scanProduct(row pgx.Row) (Product, error) {
	var product Product
	if err := row.Scan(
		&product.ID,
		&product.SKU,
		&product.Name,
		&product.Price,
		&product.Stock,
		&product.IsActive,
		&product.CreatedAt,
		&product.LastMovementAt,
	); err != nil {
		return Product{}, err
	}
	return product, nil
}
