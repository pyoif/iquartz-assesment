package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
)

type Order struct {
	ID             int64       `json:"id"`
	Customer       string      `json:"customer"`
	Status         string      `json:"status"`
	Total          int64       `json:"total"`
	CreatedAt      time.Time   `json:"created_at"`
	CancelledAt    *time.Time  `json:"cancelled_at"`
	IdempotencyKey *string     `json:"-"`
	Items          []OrderItem `json:"items"`
}

type OrderItem struct {
	ID        int64  `json:"id"`
	OrderID   int64  `json:"order_id"`
	SKU       string `json:"sku"`
	Qty       int64  `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
}

type NewOrderItem struct {
	SKU string
	Qty int64
}

type NewOrder struct {
	Customer       string
	Items          []NewOrderItem
	IdempotencyKey *string
}

var (
	ErrAlreadyCancelled   = errors.New("order already cancelled")
	ErrOrderTotalTooLarge = errors.New("order total too large")
)

type UnknownSKUError struct {
	SKU string
}

func (e *UnknownSKUError) Error() string {
	return fmt.Sprintf("unknown sku %s", e.SKU)
}

type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// CreateOrder reports whether a new order was written; a replay of an idempotency key is not.
func (s *Store) CreateOrder(ctx context.Context, input NewOrder) (Order, bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, false, fmt.Errorf("begin create order: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	// Reserve the key before touching stock so a duplicate request cannot decrement twice.
	var orderID int64
	if input.IdempotencyKey != nil {
		err := tx.QueryRow(ctx, `
			INSERT INTO sales_orders (customer, total, idempotency_key)
			VALUES ($1, 0, $2)
			ON CONFLICT (idempotency_key) DO NOTHING
			RETURNING id`,
			input.Customer, *input.IdempotencyKey).Scan(&orderID)
		if errors.Is(err, pgx.ErrNoRows) {
			existing, err := orderByKey(ctx, tx, *input.IdempotencyKey)
			if err != nil {
				return Order{}, false, err
			}
			// A replay returns the creation-time body; only cancel changes an order after creation.
			existing.Status = "CREATED"
			existing.CancelledAt = nil
			return existing, false, nil
		}
		if err != nil {
			return Order{}, false, fmt.Errorf("reserve idempotency key: %w", err)
		}
	}

	skus := make([]string, 0, len(input.Items))
	for _, item := range input.Items {
		skus = append(skus, item.SKU)
	}

	// Lock every product in id order so concurrent orders cannot deadlock each other.
	rows, err := tx.Query(ctx, `
		SELECT id, sku, price
		FROM products
		WHERE sku = ANY($1)
		ORDER BY id
		FOR UPDATE`, skus)
	if err != nil {
		return Order{}, false, fmt.Errorf("lock order products: %w", err)
	}
	type lockedProduct struct {
		id    int64
		price int64
	}
	products := make(map[string]lockedProduct, len(skus))
	for rows.Next() {
		var id, price int64
		var sku string
		if err := rows.Scan(&id, &sku, &price); err != nil {
			rows.Close()
			return Order{}, false, fmt.Errorf("scan locked product: %w", err)
		}
		products[sku] = lockedProduct{id: id, price: price}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Order{}, false, fmt.Errorf("lock order products: %w", err)
	}

	var total int64
	for _, item := range input.Items {
		product, ok := products[item.SKU]
		if !ok {
			return Order{}, false, &UnknownSKUError{SKU: item.SKU}
		}
		tag, err := tx.Exec(ctx,
			"UPDATE products SET stock = stock - $1 WHERE id = $2 AND stock >= $1",
			item.Qty, product.id)
		if err != nil {
			return Order{}, false, fmt.Errorf("decrement stock for %s: %w", item.SKU, err)
		}
		if tag.RowsAffected() == 0 {
			available, err := currentStock(ctx, tx, product.id)
			if err != nil {
				return Order{}, false, err
			}
			return Order{}, false, &InsufficientStockError{SKU: item.SKU, Available: available}
		}

		line := item.Qty * product.price
		if line > math.MaxInt32 || total > math.MaxInt32-line {
			return Order{}, false, ErrOrderTotalTooLarge
		}
		total += line
	}

	var order Order
	if orderID != 0 {
		err = tx.QueryRow(ctx, `
			UPDATE sales_orders SET total = $1 WHERE id = $2
			RETURNING id, customer, status, total, created_at, cancelled_at, idempotency_key`,
			total, orderID).Scan(
			&order.ID, &order.Customer, &order.Status, &order.Total,
			&order.CreatedAt, &order.CancelledAt, &order.IdempotencyKey)
	} else {
		err = tx.QueryRow(ctx, `
			INSERT INTO sales_orders (customer, total)
			VALUES ($1, $2)
			RETURNING id, customer, status, total, created_at, cancelled_at, idempotency_key`,
			input.Customer, total).Scan(
			&order.ID, &order.Customer, &order.Status, &order.Total,
			&order.CreatedAt, &order.CancelledAt, &order.IdempotencyKey)
	}
	if err != nil {
		return Order{}, false, fmt.Errorf("write order: %w", err)
	}

	order.Items = make([]OrderItem, 0, len(input.Items))
	for _, item := range input.Items {
		var stored OrderItem
		if err := tx.QueryRow(ctx, `
			INSERT INTO sales_order_items (order_id, sku, qty, unit_price)
			VALUES ($1, $2, $3, $4)
			RETURNING id, order_id, sku, qty, unit_price`,
			order.ID, item.SKU, item.Qty, products[item.SKU].price).Scan(
			&stored.ID, &stored.OrderID, &stored.SKU, &stored.Qty, &stored.UnitPrice); err != nil {
			return Order{}, false, fmt.Errorf("insert order item %s: %w", item.SKU, err)
		}
		order.Items = append(order.Items, stored)
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, false, fmt.Errorf("commit create order: %w", err)
	}
	return order, true, nil
}

func (s *Store) GetOrder(ctx context.Context, id int64) (Order, error) {
	order, err := orderByID(ctx, s.pool, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("get order: %w", err)
	}
	return order, nil
}

func (s *Store) CancelOrder(ctx context.Context, id int64) (Order, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("begin cancel order: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	order, err := orderByID(ctx, tx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, ErrNotFound
	}
	if err != nil {
		return Order{}, fmt.Errorf("load order for cancel: %w", err)
	}

	// Lock product rows in id order to match order creation and avoid deadlocks.
	skus := make([]string, 0, len(order.Items))
	for _, item := range order.Items {
		skus = append(skus, item.SKU)
	}
	productIDs := make(map[string]int64, len(skus))
	if len(skus) > 0 {
		rows, err := tx.Query(ctx, "SELECT id, sku FROM products WHERE sku = ANY($1) ORDER BY id FOR UPDATE", skus)
		if err != nil {
			return Order{}, fmt.Errorf("lock cancel products: %w", err)
		}
		for rows.Next() {
			var productID int64
			var sku string
			if err := rows.Scan(&productID, &sku); err != nil {
				rows.Close()
				return Order{}, fmt.Errorf("scan locked cancel product: %w", err)
			}
			productIDs[sku] = productID
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return Order{}, fmt.Errorf("lock cancel products: %w", err)
		}
	}

	var cancelledAt time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE sales_orders
		SET status = 'CANCELLED', cancelled_at = now()
		WHERE id = $1 AND status = 'CREATED'
		RETURNING cancelled_at`, id).Scan(&cancelledAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrAlreadyCancelled
		}
		return Order{}, fmt.Errorf("cancel order: %w", err)
	}

	for _, item := range order.Items {
		productID, ok := productIDs[item.SKU]
		if !ok {
			return Order{}, fmt.Errorf("restore stock: product %s disappeared", item.SKU)
		}
		// Restoring is the inverse of the guarded decrement; the ledger stays supply-only.
		tag, err := tx.Exec(ctx,
			"UPDATE products SET stock = stock + $1 WHERE id = $2 AND stock + $1::bigint <= 2147483647",
			item.Qty, productID)
		if err != nil {
			return Order{}, fmt.Errorf("restore stock for %s: %w", item.SKU, err)
		}
		if tag.RowsAffected() == 0 {
			return Order{}, fmt.Errorf("restore stock for %s: would exceed maximum stock", item.SKU)
		}
	}

	order, err = orderByID(ctx, tx, id)
	if err != nil {
		return Order{}, fmt.Errorf("reload cancelled order: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Order{}, fmt.Errorf("commit cancel order: %w", err)
	}
	return order, nil
}

func orderByID(ctx context.Context, q querier, id int64) (Order, error) {
	var order Order
	if err := q.QueryRow(ctx, `
		SELECT id, customer, status, total, created_at, cancelled_at, idempotency_key
		FROM sales_orders WHERE id = $1`, id).Scan(
		&order.ID, &order.Customer, &order.Status, &order.Total,
		&order.CreatedAt, &order.CancelledAt, &order.IdempotencyKey); err != nil {
		return Order{}, err
	}
	items, err := orderItems(ctx, q, id)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	return order, nil
}

func orderByKey(ctx context.Context, q querier, key string) (Order, error) {
	var order Order
	if err := q.QueryRow(ctx, `
		SELECT id, customer, status, total, created_at, cancelled_at, idempotency_key
		FROM sales_orders WHERE idempotency_key = $1`, key).Scan(
		&order.ID, &order.Customer, &order.Status, &order.Total,
		&order.CreatedAt, &order.CancelledAt, &order.IdempotencyKey); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrNotFound
		}
		return Order{}, fmt.Errorf("load order by idempotency key: %w", err)
	}
	items, err := orderItems(ctx, q, order.ID)
	if err != nil {
		return Order{}, err
	}
	order.Items = items
	return order, nil
}

func orderItems(ctx context.Context, q querier, orderID int64) ([]OrderItem, error) {
	rows, err := q.Query(ctx, `
		SELECT id, order_id, sku, qty, unit_price
		FROM sales_order_items
		WHERE order_id = $1
		ORDER BY id`, orderID)
	if err != nil {
		return nil, fmt.Errorf("list order items: %w", err)
	}
	defer rows.Close()

	items := make([]OrderItem, 0)
	for rows.Next() {
		var item OrderItem
		if err := rows.Scan(&item.ID, &item.OrderID, &item.SKU, &item.Qty, &item.UnitPrice); err != nil {
			return nil, fmt.Errorf("scan order item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list order items: %w", err)
	}
	return items, nil
}

// currentStock reads the row only after a failed guarded update, to fill the 409 payload.
func currentStock(ctx context.Context, q querier, id int64) (int64, error) {
	var stock int64
	if err := q.QueryRow(ctx, "SELECT stock FROM products WHERE id = $1", id).Scan(&stock); err != nil {
		return 0, fmt.Errorf("read stock after failed update: %w", err)
	}
	return stock, nil
}
