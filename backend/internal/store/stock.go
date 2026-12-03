package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type Movement struct {
	ID        int64     `json:"id"`
	ProductID int64     `json:"product_id"`
	Type      string    `json:"type"`
	Qty       int64     `json:"qty"`
	Note      *string   `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

type StockAdjustment struct {
	Type string
	Qty  int64
	Note *string
}

var ErrQtyTooLarge = errors.New("qty too large")

type InsufficientStockError struct {
	SKU       string
	Available int64
}

func (e *InsufficientStockError) Error() string {
	return fmt.Sprintf("%s has %d in stock", e.SKU, e.Available)
}

func (s *Store) AdjustStock(ctx context.Context, id int64, input StockAdjustment) (Product, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Product{}, fmt.Errorf("begin adjust stock: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	const returning = ` RETURNING id, sku, name, price, stock, is_active, created_at, NULL::timestamptz`
	var product Product
	switch input.Type {
	case "out":
		// The stock guard lives in the UPDATE so concurrent withdrawals cannot both pass it.
		product, err = scanProduct(tx.QueryRow(ctx,
			`UPDATE products SET stock = stock - $1 WHERE id = $2 AND stock >= $1`+returning,
			input.Qty, id))
	case "in":
		// The upper bound keeps stock + qty from overflowing the int4 column.
		product, err = scanProduct(tx.QueryRow(ctx,
			`UPDATE products SET stock = stock + $1 WHERE id = $2 AND stock + $1::bigint <= 2147483647`+returning,
			input.Qty, id))
	default:
		return Product{}, fmt.Errorf("adjust stock: unsupported type %q", input.Type)
	}
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return Product{}, fmt.Errorf("adjust stock: %w", err)
		}
		if input.Type == "out" {
			return Product{}, stockShortfall(ctx, tx, id)
		}
		missing, diagErr := productMissing(ctx, tx, id)
		if diagErr != nil {
			return Product{}, diagErr
		}
		if missing {
			return Product{}, ErrNotFound
		}
		return Product{}, ErrQtyTooLarge
	}

	var movedAt time.Time
	if err := tx.QueryRow(ctx, `
		INSERT INTO stock_movements (product_id, type, qty, note)
		VALUES ($1, $2, $3, $4)
		RETURNING created_at`,
		id, input.Type, input.Qty, input.Note).Scan(&movedAt); err != nil {
		return Product{}, fmt.Errorf("insert movement: %w", err)
	}
	product.LastMovementAt = &movedAt

	if err := tx.Commit(ctx); err != nil {
		return Product{}, fmt.Errorf("commit adjust stock: %w", err)
	}
	return product, nil
}

// stockShortfall reads the row only after a failed guarded update, to tell a missing product from a 409.
func stockShortfall(ctx context.Context, tx pgx.Tx, id int64) error {
	var sku string
	var available int64
	if err := tx.QueryRow(ctx, "SELECT sku, stock FROM products WHERE id = $1", id).Scan(&sku, &available); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return fmt.Errorf("read stock after failed update: %w", err)
	}
	return &InsufficientStockError{SKU: sku, Available: available}
}

func productMissing(ctx context.Context, tx pgx.Tx, id int64) (bool, error) {
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM products WHERE id = $1)", id).Scan(&exists); err != nil {
		return false, fmt.Errorf("check product after failed update: %w", err)
	}
	return !exists, nil
}

func (s *Store) ListMovements(ctx context.Context, productID int64) ([]Movement, error) {
	// One statement keeps a concurrent delete from turning a missing product into an empty list.
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, m.id, m.type, m.qty, m.note, m.created_at
		FROM products p
		LEFT JOIN LATERAL (
			SELECT id, type, qty, note, created_at
			FROM stock_movements
			WHERE product_id = p.id
			ORDER BY created_at DESC, id DESC
		) m ON TRUE
		WHERE p.id = $1
		ORDER BY m.created_at DESC NULLS LAST, m.id DESC NULLS LAST`, productID)
	if err != nil {
		return nil, fmt.Errorf("list movements: %w", err)
	}
	defer rows.Close()

	movements := make([]Movement, 0)
	found := false
	for rows.Next() {
		found = true
		var movement Movement
		var id *int64
		var movementType *string
		var qty *int64
		var note *string
		var createdAt *time.Time
		if err := rows.Scan(
			&movement.ProductID,
			&id,
			&movementType,
			&qty,
			&note,
			&createdAt,
		); err != nil {
			return nil, fmt.Errorf("scan movement: %w", err)
		}
		if id == nil {
			continue
		}
		movement.ID = *id
		movement.Type = *movementType
		movement.Qty = *qty
		movement.Note = note
		movement.CreatedAt = *createdAt
		movements = append(movements, movement)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list movements: %w", err)
	}
	if !found {
		return nil, ErrNotFound
	}
	return movements, nil
}
