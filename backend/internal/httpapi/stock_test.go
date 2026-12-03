package httpapi_test

import (
	"context"
	"math"
	"net/http"
	"testing"
	"time"

	"stockflow/backend/internal/testutil"
)

type movementPayload struct {
	ID        int64   `json:"id"`
	ProductID int64   `json:"product_id"`
	Type      string  `json:"type"`
	Qty       int64   `json:"qty"`
	Note      *string `json:"note"`
	CreatedAt string  `json:"created_at"`
}

type stockErrorPayload struct {
	Error struct {
		Code      string   `json:"code"`
		SKU       string   `json:"sku"`
		Available int64    `json:"available"`
		Details   []string `json:"details"`
	} `json:"error"`
}

func TestStockAdjustInHappyPath(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	var stockBefore, movementsBefore int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockBefore); err != nil {
		t.Fatalf("read stock before: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsBefore); err != nil {
		t.Fatalf("count movements before: %v", err)
	}

	rec := send(t, handler, http.MethodPost, "/api/products/1/stock", map[string]any{
		"type": "in",
		"qty":  7,
		"note": "Restock from supplier",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	product := decodeBody[dataPayload[productPayload]](t, rec).Data
	if product.ID != 1 || product.SKU != "IDM-001" {
		t.Fatalf("updated product = %d/%q, want 1/IDM-001", product.ID, product.SKU)
	}
	if product.Stock != stockBefore+7 {
		t.Fatalf("response stock = %d, want %d", product.Stock, stockBefore+7)
	}
	if product.LastMovementAt == nil {
		t.Fatal("response last_movement_at is null, want timestamp")
	}

	var stockAfter int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockAfter); err != nil {
		t.Fatalf("read stock after: %v", err)
	}
	if stockAfter != stockBefore+7 {
		t.Fatalf("db stock = %d, want %d", stockAfter, stockBefore+7)
	}

	var movementsAfter int64
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsAfter); err != nil {
		t.Fatalf("count movements after: %v", err)
	}
	if movementsAfter != movementsBefore+1 {
		t.Fatalf("movement count = %d, want %d", movementsAfter, movementsBefore+1)
	}

	var movementType, note string
	var qty int64
	if err := pool.QueryRow(ctx, `
		SELECT type, qty, note FROM stock_movements
		WHERE product_id = 1 ORDER BY id DESC LIMIT 1`).Scan(&movementType, &qty, &note); err != nil {
		t.Fatalf("read inserted movement: %v", err)
	}
	if movementType != "in" || qty != 7 || note != "Restock from supplier" {
		t.Fatalf("movement = %q/%d/%q, want in/7/Restock from supplier", movementType, qty, note)
	}
}

func TestStockAdjustOutUpdatesStock(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	var stockBefore int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockBefore); err != nil {
		t.Fatalf("read stock before: %v", err)
	}

	rec := send(t, handler, http.MethodPost, "/api/products/1/stock", map[string]any{
		"type": "out",
		"qty":  5,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	product := decodeBody[dataPayload[productPayload]](t, rec).Data
	if product.Stock != stockBefore-5 {
		t.Fatalf("response stock = %d, want %d", product.Stock, stockBefore-5)
	}

	var stockAfter int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockAfter); err != nil {
		t.Fatalf("read stock after: %v", err)
	}
	if stockAfter != stockBefore-5 {
		t.Fatalf("db stock = %d, want %d", stockAfter, stockBefore-5)
	}

	var movementType string
	var qty int64
	var note *string
	if err := pool.QueryRow(ctx, `
		SELECT type, qty, note FROM stock_movements
		WHERE product_id = 1 ORDER BY id DESC LIMIT 1`).Scan(&movementType, &qty, &note); err != nil {
		t.Fatalf("read inserted movement: %v", err)
	}
	if movementType != "out" || qty != 5 {
		t.Fatalf("movement = %q/%d, want out/5", movementType, qty)
	}
	if note != nil {
		t.Fatalf("movement note = %q, want null", *note)
	}
}

func TestStockAdjustOverdrawNothingWritten(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	var stockBefore, movementsBefore int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockBefore); err != nil {
		t.Fatalf("read stock before: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsBefore); err != nil {
		t.Fatalf("count movements before: %v", err)
	}

	rec := send(t, handler, http.MethodPost, "/api/products/1/stock", map[string]any{
		"type": "out",
		"qty":  10000,
		"note": "Impossible order",
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "INSUFFICIENT_STOCK" {
		t.Fatalf("code = %q, want INSUFFICIENT_STOCK", got.Error.Code)
	}
	if got.Error.SKU != "IDM-001" {
		t.Fatalf("sku = %q, want IDM-001", got.Error.SKU)
	}
	if got.Error.Available != stockBefore {
		t.Fatalf("available = %d, want %d", got.Error.Available, stockBefore)
	}

	var stockAfter, movementsAfter int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockAfter); err != nil {
		t.Fatalf("read stock after: %v", err)
	}
	if stockAfter != stockBefore {
		t.Fatalf("db stock = %d after rejected out, want unchanged %d", stockAfter, stockBefore)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsAfter); err != nil {
		t.Fatalf("count movements after: %v", err)
	}
	if movementsAfter != movementsBefore {
		t.Fatalf("movement count = %d after rejected out, want unchanged %d", movementsAfter, movementsBefore)
	}
}

func TestStockAdjustBadBody(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	var stockBefore, movementsBefore int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockBefore); err != nil {
		t.Fatalf("read stock before: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsBefore); err != nil {
		t.Fatalf("count movements before: %v", err)
	}

	cases := []struct {
		name string
		body string
	}{
		{name: "malformed json", body: `{"type":"in","qty":`},
		{name: "qty zero", body: `{"type":"in","qty":0}`},
		{name: "qty negative", body: `{"type":"in","qty":-3}`},
		{name: "qty float", body: `{"type":"in","qty":1.5}`},
		{name: "type up", body: `{"type":"up","qty":1}`},
		{name: "missing type", body: `{"qty":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := send(t, handler, http.MethodPost, "/api/products/1/stock", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			got := decodeBody[stockErrorPayload](t, rec)
			if got.Error.Code != "VALIDATION" {
				t.Fatalf("code = %q, want VALIDATION", got.Error.Code)
			}
			if len(got.Error.Details) == 0 {
				t.Fatalf("details = %v, want at least one message", got.Error.Details)
			}
		})
	}

	var stockAfter, movementsAfter int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockAfter); err != nil {
		t.Fatalf("read stock after: %v", err)
	}
	if stockAfter != stockBefore {
		t.Fatalf("db stock = %d after invalid bodies, want unchanged %d", stockAfter, stockBefore)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsAfter); err != nil {
		t.Fatalf("count movements after: %v", err)
	}
	if movementsAfter != movementsBefore {
		t.Fatalf("movement count = %d after invalid bodies, want unchanged %d", movementsAfter, movementsBefore)
	}
}

func TestStockAdjustMissingProduct404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodPost, "/api/products/999999/stock", map[string]any{
		"type": "in",
		"qty":  1,
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}

func TestStockAdjustInOverflow(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	var stockBefore, movementsBefore int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockBefore); err != nil {
		t.Fatalf("read stock before: %v", err)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsBefore); err != nil {
		t.Fatalf("count movements before: %v", err)
	}

	rec := send(t, handler, http.MethodPost, "/api/products/1/stock", map[string]any{
		"type": "in",
		"qty":  math.MaxInt32,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "VALIDATION" {
		t.Fatalf("code = %q, want VALIDATION", got.Error.Code)
	}
	if len(got.Error.Details) != 1 || got.Error.Details[0] != "qty too large" {
		t.Fatalf("details = %v, want [qty too large]", got.Error.Details)
	}

	var stockAfter, movementsAfter int64
	if err := pool.QueryRow(ctx, "SELECT stock FROM products WHERE id = 1").Scan(&stockAfter); err != nil {
		t.Fatalf("read stock after: %v", err)
	}
	if stockAfter != stockBefore {
		t.Fatalf("db stock = %d after overflow, want unchanged %d", stockAfter, stockBefore)
	}
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM stock_movements WHERE product_id = 1").Scan(&movementsAfter); err != nil {
		t.Fatalf("count movements after: %v", err)
	}
	if movementsAfter != movementsBefore {
		t.Fatalf("movement count = %d after overflow, want unchanged %d", movementsAfter, movementsBefore)
	}
}

func TestMovementsNewestFirst(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	tiedAt := time.Now().Add(-2 * time.Hour)
	var firstID, secondID int64
	if err := pool.QueryRow(ctx, `
		INSERT INTO stock_movements (product_id, type, qty, note, created_at)
		VALUES (1, 'in', 1, 'tie first', $1) RETURNING id`, tiedAt).Scan(&firstID); err != nil {
		t.Fatalf("insert first tied movement: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO stock_movements (product_id, type, qty, note, created_at)
		VALUES (1, 'out', 1, 'tie second', $1) RETURNING id`, tiedAt).Scan(&secondID); err != nil {
		t.Fatalf("insert second tied movement: %v", err)
	}

	rec := send(t, handler, http.MethodGet, "/api/products/1/movements", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	movements := decodeBody[dataPayload[[]movementPayload]](t, rec).Data
	if len(movements) != 4 {
		t.Fatalf("len(data) = %d, want 4", len(movements))
	}
	if movements[0].ID != secondID || movements[1].ID != firstID {
		t.Fatalf("tied movements = %d,%d, want %d,%d", movements[0].ID, movements[1].ID, secondID, firstID)
	}
	for _, movement := range movements {
		if movement.ProductID != 1 {
			t.Fatalf("movement product_id = %d, want 1", movement.ProductID)
		}
		if _, err := time.Parse(time.RFC3339Nano, movement.CreatedAt); err != nil {
			t.Fatalf("created_at %q is not RFC3339: %v", movement.CreatedAt, err)
		}
	}
	if movements[2].Type != "out" || movements[3].Type != "in" {
		t.Fatalf("seeded order = %q,%q, want out,in", movements[2].Type, movements[3].Type)
	}
	for i := 1; i < len(movements); i++ {
		if movements[i].CreatedAt > movements[i-1].CreatedAt {
			t.Fatalf("movements not newest first: %q before %q", movements[i-1].CreatedAt, movements[i].CreatedAt)
		}
	}
}

func TestMovementsMissingProduct404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/products/999999/movements", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}
