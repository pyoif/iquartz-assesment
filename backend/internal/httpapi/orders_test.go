package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"stockflow/backend/internal/testutil"
)

type orderItemPayload struct {
	ID        int64  `json:"id"`
	OrderID   int64  `json:"order_id"`
	SKU       string `json:"sku"`
	Qty       int64  `json:"qty"`
	UnitPrice int64  `json:"unit_price"`
}

type orderPayload struct {
	ID          int64              `json:"id"`
	Customer    string             `json:"customer"`
	Status      string             `json:"status"`
	Total       int64              `json:"total"`
	CreatedAt   string             `json:"created_at"`
	CancelledAt *string            `json:"cancelled_at"`
	Items       []orderItemPayload `json:"items"`
}

func TestCreateOrderHappyPath(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	movementsBefore := countRows(t, pool, "SELECT count(*) FROM stock_movements")

	rec := send(t, handler, http.MethodPost, "/api/orders", map[string]any{
		"customer": "Warung Test",
		"items": []map[string]any{
			{"sku": "IDM-001", "qty": 3},
			{"sku": "AQA-600", "qty": 2},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	order := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if order.ID <= 0 {
		t.Fatalf("id = %d, want positive", order.ID)
	}
	if order.Customer != "Warung Test" || order.Status != "CREATED" {
		t.Fatalf("customer/status = %q/%q, want Warung Test/CREATED", order.Customer, order.Status)
	}
	if order.Total != 18500 {
		t.Fatalf("total = %d, want 18500", order.Total)
	}
	if order.CancelledAt != nil {
		t.Fatalf("cancelled_at = %v, want null", *order.CancelledAt)
	}
	if _, err := time.Parse(time.RFC3339Nano, order.CreatedAt); err != nil {
		t.Fatalf("created_at %q is not RFC3339: %v", order.CreatedAt, err)
	}
	if len(order.Items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(order.Items))
	}
	if order.Items[0].SKU != "IDM-001" || order.Items[0].Qty != 3 || order.Items[0].UnitPrice != 3500 {
		t.Fatalf("item 0 = %+v, want IDM-001/3/3500", order.Items[0])
	}
	if order.Items[1].SKU != "AQA-600" || order.Items[1].Qty != 2 || order.Items[1].UnitPrice != 4000 {
		t.Fatalf("item 1 = %+v, want AQA-600/2/4000", order.Items[1])
	}
	for _, item := range order.Items {
		if item.ID <= 0 || item.OrderID != order.ID {
			t.Fatalf("item ids = %d/%d, want positive and order id %d", item.ID, item.OrderID, order.ID)
		}
	}

	if stock := readStock(t, pool, "IDM-001"); stock != 237 {
		t.Fatalf("IDM-001 stock = %d, want 237", stock)
	}
	if stock := readStock(t, pool, "AQA-600"); stock != 298 {
		t.Fatalf("AQA-600 stock = %d, want 298", stock)
	}
	if movements := countRows(t, pool, "SELECT count(*) FROM stock_movements"); movements != movementsBefore {
		t.Fatalf("movement count = %d, want unchanged %d", movements, movementsBefore)
	}

	var dbTotal int64
	var dbStatus string
	if err := pool.QueryRow(ctx, "SELECT total, status FROM sales_orders WHERE id = $1", order.ID).Scan(&dbTotal, &dbStatus); err != nil {
		t.Fatalf("read stored order: %v", err)
	}
	if dbTotal != 18500 || dbStatus != "CREATED" {
		t.Fatalf("stored order = %d/%q, want 18500/CREATED", dbTotal, dbStatus)
	}
}

func TestCreateOrderValidation(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	cases := []struct {
		name       string
		body       string
		wantDetail string
	}{
		{name: "empty customer", body: `{"customer":"","items":[{"sku":"IDM-001","qty":1}]}`, wantDetail: "customer"},
		{name: "blank customer", body: `{"customer":"   ","items":[{"sku":"IDM-001","qty":1}]}`, wantDetail: "customer"},
		{name: "empty items", body: `{"customer":"Warung","items":[]}`, wantDetail: "items"},
		{name: "missing items", body: `{"customer":"Warung"}`, wantDetail: "items"},
		{name: "unknown sku", body: `{"customer":"Warung","items":[{"sku":"NOPE-999","qty":1}]}`, wantDetail: "NOPE-999"},
		{name: "qty zero", body: `{"customer":"Warung","items":[{"sku":"IDM-001","qty":0}]}`, wantDetail: "IDM-001"},
		{name: "qty negative", body: `{"customer":"Warung","items":[{"sku":"IDM-001","qty":-2}]}`, wantDetail: "IDM-001"},
		{name: "qty float", body: `{"customer":"Warung","items":[{"sku":"IDM-001","qty":1.5}]}`, wantDetail: "IDM-001"},
		{name: "duplicate sku", body: `{"customer":"Warung","items":[{"sku":"IDM-001","qty":1},{"sku":"IDM-001","qty":2}]}`, wantDetail: "IDM-001"},
		{name: "malformed json", body: `{"customer":"Warung","items":[`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := send(t, handler, http.MethodPost, "/api/orders", tc.body)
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
			if tc.wantDetail != "" {
				if joined := strings.Join(got.Error.Details, "; "); !strings.Contains(joined, tc.wantDetail) {
					t.Fatalf("details = %v, want mention of %q", got.Error.Details, tc.wantDetail)
				}
			}
		})
	}

	if orders := countRows(t, pool, "SELECT count(*) FROM sales_orders"); orders != 2 {
		t.Fatalf("orders after invalid creates = %d, want 2", orders)
	}
	if stock := readStock(t, pool, "IDM-001"); stock != 240 {
		t.Fatalf("IDM-001 stock after invalid creates = %d, want 240", stock)
	}
}

func TestCreateOrderInsufficientStockWritesNothing(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	ordersBefore := countRows(t, pool, "SELECT count(*) FROM sales_orders")
	itemsBefore := countRows(t, pool, "SELECT count(*) FROM sales_order_items")
	movementsBefore := countRows(t, pool, "SELECT count(*) FROM stock_movements")
	idmBefore := readStock(t, pool, "IDM-001")
	mgrBefore := readStock(t, pool, "MGR-002")

	rec := send(t, handler, http.MethodPost, "/api/orders", map[string]any{
		"customer": "Warung Test",
		"items": []map[string]any{
			{"sku": "IDM-001", "qty": 1},
			{"sku": "MGR-002", "qty": 100},
		},
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "INSUFFICIENT_STOCK" {
		t.Fatalf("code = %q, want INSUFFICIENT_STOCK", got.Error.Code)
	}
	if got.Error.SKU != "MGR-002" {
		t.Fatalf("sku = %q, want MGR-002", got.Error.SKU)
	}
	if got.Error.Available != mgrBefore {
		t.Fatalf("available = %d, want %d", got.Error.Available, mgrBefore)
	}

	if orders := countRows(t, pool, "SELECT count(*) FROM sales_orders"); orders != ordersBefore {
		t.Fatalf("orders = %d after rejected create, want unchanged %d", orders, ordersBefore)
	}
	if items := countRows(t, pool, "SELECT count(*) FROM sales_order_items"); items != itemsBefore {
		t.Fatalf("items = %d after rejected create, want unchanged %d", items, itemsBefore)
	}
	if movements := countRows(t, pool, "SELECT count(*) FROM stock_movements"); movements != movementsBefore {
		t.Fatalf("movements = %d after rejected create, want unchanged %d", movements, movementsBefore)
	}
	if stock := readStock(t, pool, "IDM-001"); stock != idmBefore {
		t.Fatalf("IDM-001 stock = %d after rejected create, want unchanged %d", stock, idmBefore)
	}
	if stock := readStock(t, pool, "MGR-002"); stock != mgrBefore {
		t.Fatalf("MGR-002 stock = %d after rejected create, want unchanged %d", stock, mgrBefore)
	}
}

func TestGetOrder404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/orders/999999", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}

func TestGetOrderOk(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/orders/1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	order := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if order.ID != 1 || order.Customer != "Warung Bu Sri" || order.Status != "CREATED" {
		t.Fatalf("order = %d/%q/%q, want 1/Warung Bu Sri/CREATED", order.ID, order.Customer, order.Status)
	}
	if order.Total != 131000 {
		t.Fatalf("total = %d, want 131000", order.Total)
	}
	if order.CancelledAt != nil {
		t.Fatalf("cancelled_at = %v, want null", *order.CancelledAt)
	}
	if len(order.Items) != 2 {
		t.Fatalf("len(items) = %d, want 2", len(order.Items))
	}
	if order.Items[0].SKU != "IDM-001" || order.Items[0].Qty != 10 || order.Items[0].UnitPrice != 3500 {
		t.Fatalf("item 0 = %+v, want IDM-001/10/3500", order.Items[0])
	}
	if order.Items[1].SKU != "AQA-600" || order.Items[1].Qty != 24 || order.Items[1].UnitPrice != 4000 {
		t.Fatalf("item 1 = %+v, want AQA-600/24/4000", order.Items[1])
	}

	rec = send(t, handler, http.MethodGet, "/api/orders/2", nil)
	order = decodeBody[dataPayload[orderPayload]](t, rec).Data
	if order.Status != "CANCELLED" || order.CancelledAt == nil {
		t.Fatalf("seeded cancelled order = %q/%v, want CANCELLED with timestamp", order.Status, order.CancelledAt)
	}
}

func TestCancelRestoresStock(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	movementsBefore := countRows(t, pool, "SELECT count(*) FROM stock_movements")

	rec := send(t, handler, http.MethodPost, "/api/orders", map[string]any{
		"customer": "Warung Test",
		"items": []map[string]any{
			{"sku": "IDM-001", "qty": 3},
			{"sku": "AQA-600", "qty": 2},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	created := decodeBody[dataPayload[orderPayload]](t, rec).Data

	rec = send(t, handler, http.MethodPost, "/api/orders/"+itoa(created.ID)+"/cancel", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	cancelled := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if cancelled.ID != created.ID || cancelled.Status != "CANCELLED" {
		t.Fatalf("cancelled order = %d/%q, want %d/CANCELLED", cancelled.ID, cancelled.Status, created.ID)
	}
	if cancelled.CancelledAt == nil {
		t.Fatal("cancelled_at is null, want timestamp")
	}
	if _, err := time.Parse(time.RFC3339Nano, *cancelled.CancelledAt); err != nil {
		t.Fatalf("cancelled_at %q is not RFC3339: %v", *cancelled.CancelledAt, err)
	}
	if cancelled.Total != created.Total || len(cancelled.Items) != len(created.Items) {
		t.Fatalf("cancelled order total/items = %d/%d, want %d/%d", cancelled.Total, len(cancelled.Items), created.Total, len(created.Items))
	}

	if stock := readStock(t, pool, "IDM-001"); stock != 240 {
		t.Fatalf("IDM-001 stock after cancel = %d, want 240", stock)
	}
	if stock := readStock(t, pool, "AQA-600"); stock != 300 {
		t.Fatalf("AQA-600 stock after cancel = %d, want 300", stock)
	}
	if movements := countRows(t, pool, "SELECT count(*) FROM stock_movements"); movements != movementsBefore {
		t.Fatalf("movement count after cancel = %d, want unchanged %d", movements, movementsBefore)
	}

	rec = send(t, handler, http.MethodGet, "/api/orders/"+itoa(created.ID), nil)
	order := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if order.Status != "CANCELLED" || order.CancelledAt == nil {
		t.Fatalf("stored order = %q/%v, want CANCELLED with timestamp", order.Status, order.CancelledAt)
	}
}

func TestCancelTwice409(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	rec := send(t, handler, http.MethodPost, "/api/orders", map[string]any{
		"customer": "Warung Test",
		"items":    []map[string]any{{"sku": "IDM-001", "qty": 3}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	created := decodeBody[dataPayload[orderPayload]](t, rec).Data

	rec = send(t, handler, http.MethodPost, "/api/orders/"+itoa(created.ID)+"/cancel", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("first cancel status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	rec = send(t, handler, http.MethodPost, "/api/orders/"+itoa(created.ID)+"/cancel", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second cancel status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "ORDER_ALREADY_CANCELLED" {
		t.Fatalf("code = %q, want ORDER_ALREADY_CANCELLED", got.Error.Code)
	}
	if stock := readStock(t, pool, "IDM-001"); stock != 240 {
		t.Fatalf("IDM-001 stock after double cancel = %d, want 240", stock)
	}

	rec = send(t, handler, http.MethodPost, "/api/orders/2/cancel", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("seeded cancelled order status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
}

func TestCancelMissingOrder404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodPost, "/api/orders/999999/cancel", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}

func TestIdempotencyReplayReturnsSameOrder(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	ordersBefore := countRows(t, pool, "SELECT count(*) FROM sales_orders")
	itemsBefore := countRows(t, pool, "SELECT count(*) FROM sales_order_items")

	body := map[string]any{
		"customer": "Warung Test",
		"items": []map[string]any{
			{"sku": "IDM-001", "qty": 2},
			{"sku": "AQA-600", "qty": 1},
		},
	}
	rec := sendWithKey(t, handler, http.MethodPost, "/api/orders", "replay-key-1", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	first := decodeBody[dataPayload[orderPayload]](t, rec).Data

	rec = sendWithKey(t, handler, http.MethodPost, "/api/orders", "replay-key-1", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	second := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replay body = %+v, want original %+v", second, first)
	}

	if orders := countRows(t, pool, "SELECT count(*) FROM sales_orders"); orders != ordersBefore+1 {
		t.Fatalf("orders = %d, want %d", orders, ordersBefore+1)
	}
	if items := countRows(t, pool, "SELECT count(*) FROM sales_order_items"); items != itemsBefore+2 {
		t.Fatalf("items = %d, want %d", items, itemsBefore+2)
	}
	if stock := readStock(t, pool, "IDM-001"); stock != 238 {
		t.Fatalf("IDM-001 stock = %d, want 238", stock)
	}
	if stock := readStock(t, pool, "AQA-600"); stock != 299 {
		t.Fatalf("AQA-600 stock = %d, want 299", stock)
	}
}

func TestIdempotencyReplayAfterCancel(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	body := map[string]any{
		"customer": "Warung Test",
		"items":    []map[string]any{{"sku": "IDM-001", "qty": 4}},
	}
	rec := sendWithKey(t, handler, http.MethodPost, "/api/orders", "replay-key-cancel", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	original := decodeBody[dataPayload[orderPayload]](t, rec).Data

	rec = send(t, handler, http.MethodPost, "/api/orders/"+itoa(original.ID)+"/cancel", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	if stock := readStock(t, pool, "IDM-001"); stock != 240 {
		t.Fatalf("IDM-001 stock after cancel = %d, want 240", stock)
	}

	rec = sendWithKey(t, handler, http.MethodPost, "/api/orders", "replay-key-cancel", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("replay status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	replayed := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if !reflect.DeepEqual(original, replayed) {
		t.Fatalf("replay body = %+v, want creation-time body %+v", replayed, original)
	}
	if replayed.Status != "CREATED" || replayed.CancelledAt != nil {
		t.Fatalf("replay status/cancelled_at = %q/%v, want CREATED/null", replayed.Status, replayed.CancelledAt)
	}

	if stock := readStock(t, pool, "IDM-001"); stock != 240 {
		t.Fatalf("IDM-001 stock after replay = %d, want 240 (no restock, no decrement)", stock)
	}

	rec = send(t, handler, http.MethodGet, "/api/orders/"+itoa(original.ID), nil)
	stored := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if stored.Status != "CANCELLED" || stored.CancelledAt == nil {
		t.Fatalf("stored order = %q/%v after replay, want CANCELLED with timestamp", stored.Status, stored.CancelledAt)
	}
}

func TestIdempotencyKeyReusableAfterInvalidAttempt(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)

	const key = "invalid-then-valid-key"
	ordersBefore := countRows(t, pool, "SELECT count(*) FROM sales_orders")
	itemsBefore := countRows(t, pool, "SELECT count(*) FROM sales_order_items")
	movementsBefore := countRows(t, pool, "SELECT count(*) FROM stock_movements")
	stockBefore := countRows(t, pool, "SELECT COALESCE(SUM(stock), 0) FROM products")

	rec := sendWithKey(t, handler, http.MethodPost, "/api/orders", key, map[string]any{
		"customer": "Warung Test",
		"items":    []map[string]any{{"sku": "NOPE-999", "qty": 1}},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid attempt status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "VALIDATION" {
		t.Fatalf("invalid attempt code = %q, want VALIDATION", got.Error.Code)
	}

	if orders := countRows(t, pool, "SELECT count(*) FROM sales_orders"); orders != ordersBefore {
		t.Fatalf("orders after invalid attempt = %d, want unchanged %d", orders, ordersBefore)
	}
	if items := countRows(t, pool, "SELECT count(*) FROM sales_order_items"); items != itemsBefore {
		t.Fatalf("items after invalid attempt = %d, want unchanged %d", items, itemsBefore)
	}
	if movements := countRows(t, pool, "SELECT count(*) FROM stock_movements"); movements != movementsBefore {
		t.Fatalf("movements after invalid attempt = %d, want unchanged %d", movements, movementsBefore)
	}
	if stock := countRows(t, pool, "SELECT COALESCE(SUM(stock), 0) FROM products"); stock != stockBefore {
		t.Fatalf("total stock after invalid attempt = %d, want unchanged %d", stock, stockBefore)
	}
	if keyed := countRows(t, pool, "SELECT count(*) FROM sales_orders WHERE idempotency_key = $1", key); keyed != 0 {
		t.Fatalf("orders holding the key after invalid attempt = %d, want 0", keyed)
	}

	rec = sendWithKey(t, handler, http.MethodPost, "/api/orders", key, map[string]any{
		"customer": "Warung Test",
		"items":    []map[string]any{{"sku": "IDM-001", "qty": 2}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("valid attempt status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	order := decodeBody[dataPayload[orderPayload]](t, rec).Data
	if order.ID <= 0 {
		t.Fatalf("created id = %d, want positive", order.ID)
	}
	if orders := countRows(t, pool, "SELECT count(*) FROM sales_orders"); orders != ordersBefore+1 {
		t.Fatalf("orders after valid attempt = %d, want %d", orders, ordersBefore+1)
	}
	if items := countRows(t, pool, "SELECT count(*) FROM sales_order_items"); items != itemsBefore+1 {
		t.Fatalf("items after valid attempt = %d, want %d", items, itemsBefore+1)
	}
	if stock := readStock(t, pool, "IDM-001"); stock != 238 {
		t.Fatalf("IDM-001 stock = %d, want 238", stock)
	}
}

func TestDeleteProductWithOrderButNoMovements409(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	ctx := context.Background()

	created := createProduct(t, handler, "ORD-DEL-001", "Produk Untuk Dihapus", 1000, true)
	if _, err := pool.Exec(ctx, "UPDATE products SET stock = 10 WHERE id = $1", created.ID); err != nil {
		t.Fatalf("set stock without movement: %v", err)
	}

	rec := send(t, handler, http.MethodPost, "/api/orders", map[string]any{
		"customer": "Warung Test",
		"items":    []map[string]any{{"sku": "ORD-DEL-001", "qty": 2}},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create order status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}

	rec = send(t, handler, http.MethodDelete, "/api/products/"+itoa(created.ID), nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("delete status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[stockErrorPayload](t, rec)
	if got.Error.Code != "PRODUCT_HAS_HISTORY" {
		t.Fatalf("code = %q, want PRODUCT_HAS_HISTORY", got.Error.Code)
	}
	if stock := readStock(t, pool, "ORD-DEL-001"); stock != 8 {
		t.Fatalf("product stock = %d after rejected delete, want 8", stock)
	}
}

func sendWithKey(t *testing.T, handler http.Handler, method, target, key string, body any) *httptest.ResponseRecorder {
	t.Helper()

	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal request body: %v", err)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int64 {
	t.Helper()

	var count int64
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return count
}

func readStock(t *testing.T, pool *pgxpool.Pool, sku string) int64 {
	t.Helper()

	var stock int64
	if err := pool.QueryRow(context.Background(), "SELECT stock FROM products WHERE sku = $1", sku).Scan(&stock); err != nil {
		t.Fatalf("read stock for %s: %v", sku, err)
	}
	return stock
}
