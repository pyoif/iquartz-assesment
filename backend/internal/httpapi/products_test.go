package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"stockflow/backend/internal/testutil"
)

type productPayload struct {
	ID             int64   `json:"id"`
	SKU            string  `json:"sku"`
	Name           string  `json:"name"`
	Price          int64   `json:"price"`
	Stock          int64   `json:"stock"`
	IsActive       bool    `json:"is_active"`
	CreatedAt      string  `json:"created_at"`
	LastMovementAt *string `json:"last_movement_at"`
}

type listPayload struct {
	Data  []productPayload `json:"data"`
	Page  int              `json:"page"`
	Limit int              `json:"limit"`
	Total int              `json:"total"`
}

type errorPayload struct {
	Error struct {
		Code    string   `json:"code"`
		Details []string `json:"details"`
		Message string   `json:"message"`
	} `json:"error"`
}

type dataPayload[T any] struct {
	Data T `json:"data"`
}

type summaryPayload struct {
	TotalProducts   int64 `json:"total_products"`
	ActiveProducts  int64 `json:"active_products"`
	TotalStockValue int64 `json:"total_stock_value"`
	LowStockCount   int64 `json:"low_stock_count"`
}

func TestListProductsSearchAndPagination(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/products?search=MINYAK", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got := decodeBody[listPayload](t, rec)
	if got.Total != 2 || len(got.Data) != 2 {
		t.Fatalf("search minyak returned total=%d len=%d, want 2/2", got.Total, len(got.Data))
	}
	if got.Data[0].SKU != "BML-002" || got.Data[1].SKU != "MGR-002" {
		t.Fatalf("search minyak skus = %q, %q, want BML-002, MGR-002", got.Data[0].SKU, got.Data[1].SKU)
	}
	for _, item := range got.Data {
		if !strings.Contains(strings.ToLower(item.Name), "minyak") {
			t.Fatalf("search minyak returned product without minyak in name: %q", item.Name)
		}
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=idm", nil)
	got = decodeBody[listPayload](t, rec)
	if got.Total != 1 || len(got.Data) != 1 {
		t.Fatalf("search idm returned total=%d len=%d, want 1/1", got.Total, len(got.Data))
	}
	if got.Data[0].SKU != "IDM-001" {
		t.Fatalf("search idm sku = %q, want IDM-001", got.Data[0].SKU)
	}
	if got.Data[0].LastMovementAt == nil {
		t.Fatal("seeded product last_movement_at is null, want a timestamp")
	}
	if _, err := time.Parse(time.RFC3339Nano, *got.Data[0].LastMovementAt); err != nil {
		t.Fatalf("last_movement_at %q is not RFC3339: %v", *got.Data[0].LastMovementAt, err)
	}
	if _, err := time.Parse(time.RFC3339Nano, got.Data[0].CreatedAt); err != nil {
		t.Fatalf("created_at %q is not RFC3339: %v", got.Data[0].CreatedAt, err)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?page=2&limit=5", nil)
	got = decodeBody[listPayload](t, rec)
	if got.Page != 2 || got.Limit != 5 || got.Total != 12 {
		t.Fatalf("page 2 envelope = page %d limit %d total %d, want 2/5/12", got.Page, got.Limit, got.Total)
	}
	if len(got.Data) != 5 {
		t.Fatalf("page 2 len = %d, want 5", len(got.Data))
	}
	if got.Data[0].SKU != "KPA-165" || got.Data[4].SKU != "SSU-250" {
		t.Fatalf("page 2 skus = %q..%q, want KPA-165..SSU-250", got.Data[0].SKU, got.Data[4].SKU)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?is_active=false", nil)
	got = decodeBody[listPayload](t, rec)
	if got.Total != 1 || len(got.Data) != 1 || got.Data[0].SKU != "MSD-001" {
		t.Fatalf("is_active=false returned total=%d data=%+v, want only MSD-001", got.Total, got.Data)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?low_stock=1", nil)
	got = decodeBody[listPayload](t, rec)
	if got.Total != 4 || len(got.Data) != 4 {
		t.Fatalf("low_stock=1 returned total=%d len=%d, want 4/4", got.Total, len(got.Data))
	}
	for _, item := range got.Data {
		if item.Stock > 10 {
			t.Fatalf("low_stock=1 returned %s with stock %d", item.SKU, item.Stock)
		}
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=minyak&low_stock=1", nil)
	got = decodeBody[listPayload](t, rec)
	if got.Total != 1 || len(got.Data) != 1 || got.Data[0].SKU != "MGR-002" {
		t.Fatalf("combined filters returned total=%d data=%+v, want only MGR-002", got.Total, got.Data)
	}
}

func TestListProductsPaginationEdges(t *testing.T) {
	handler := testutil.NewAPI(t)

	cases := []struct {
		name      string
		query     string
		wantPage  int
		wantLimit int
		wantLen   int
	}{
		{name: "page zero", query: "?page=0", wantPage: 1, wantLimit: 20, wantLen: 12},
		{name: "negative page", query: "?page=-3", wantPage: 1, wantLimit: 20, wantLen: 12},
		{name: "limit zero", query: "?limit=0", wantPage: 1, wantLimit: 20, wantLen: 12},
		{name: "limit above max", query: "?limit=1000", wantPage: 1, wantLimit: 100, wantLen: 12},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := send(t, handler, http.MethodGet, "/api/products"+tc.query, nil)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
			}
			got := decodeBody[listPayload](t, rec)
			if got.Page != tc.wantPage || got.Limit != tc.wantLimit {
				t.Fatalf("envelope page=%d limit=%d, want %d/%d", got.Page, got.Limit, tc.wantPage, tc.wantLimit)
			}
			if got.Total != 12 {
				t.Fatalf("total = %d, want 12", got.Total)
			}
			if len(got.Data) != tc.wantLen {
				t.Fatalf("len(data) = %d, want %d", len(got.Data), tc.wantLen)
			}
		})
	}

	rec := send(t, handler, http.MethodGet, "/api/products?page=9999", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("page beyond total status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got := decodeBody[listPayload](t, rec)
	if got.Page != 9999 || got.Total != 12 {
		t.Fatalf("page beyond total envelope = page %d total %d, want 9999/12", got.Page, got.Total)
	}
	if len(got.Data) != 0 {
		t.Fatalf("page beyond total len(data) = %d, want 0", len(got.Data))
	}
	if !strings.Contains(rec.Body.String(), `"data":[]`) {
		t.Fatalf("empty page body = %s, want data to encode as []", rec.Body.String())
	}
}

func TestListProductsInvalidLowStock(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/products?low_stock=2", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
	}
	got := decodeBody[errorPayload](t, rec)
	if got.Error.Code != "VALIDATION" {
		t.Fatalf("code = %q, want VALIDATION", got.Error.Code)
	}
	if len(got.Error.Details) == 0 {
		t.Fatalf("details = %v, want at least one message", got.Error.Details)
	}
}

func TestCreateProductOk(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodPost, "/api/products", map[string]any{
		"sku":       "NEW-001",
		"name":      "Kopi Susu Gula Aren",
		"price":     18000,
		"is_active": false,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want %d: %s", rec.Code, http.StatusCreated, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"last_movement_at":null`) {
		t.Fatalf("create body = %s, want last_movement_at null", rec.Body.String())
	}
	got := decodeBody[dataPayload[productPayload]](t, rec)
	product := got.Data
	if product.ID <= 0 {
		t.Fatalf("created id = %d, want positive", product.ID)
	}
	if product.SKU != "NEW-001" || product.Name != "Kopi Susu Gula Aren" {
		t.Fatalf("created sku/name = %q/%q", product.SKU, product.Name)
	}
	if product.Price != 18000 || product.Stock != 0 || product.IsActive {
		t.Fatalf("created price/stock/is_active = %d/%d/%v, want 18000/0/false", product.Price, product.Stock, product.IsActive)
	}
	if product.CreatedAt == "" || product.LastMovementAt != nil {
		t.Fatalf("created created_at/last_movement_at = %q/%v, want timestamp/null", product.CreatedAt, product.LastMovementAt)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=NEW-001", nil)
	list := decodeBody[listPayload](t, rec)
	if list.Total != 1 || len(list.Data) != 1 || list.Data[0].ID != product.ID {
		t.Fatalf("created product not listed: total=%d data=%+v", list.Total, list.Data)
	}
}

func TestCreateProductValidation(t *testing.T) {
	handler := testutil.NewAPI(t)

	cases := []struct {
		name string
		body string
	}{
		{name: "empty sku", body: `{"sku":"","name":"Produk","price":1000}`},
		{name: "blank sku", body: `{"sku":"   ","name":"Produk","price":1000}`},
		{name: "empty name", body: `{"sku":"NEW-002","name":"","price":1000}`},
		{name: "blank name", body: `{"sku":"NEW-003","name":"   ","price":1000}`},
		{name: "negative price", body: `{"sku":"NEW-004","name":"Produk","price":-1}`},
		{name: "float price", body: `{"sku":"NEW-005","name":"Produk","price":1.5}`},
		{name: "price above int4", body: `{"sku":"NEW-007","name":"Produk","price":3000000000}`},
		{name: "missing price", body: `{"sku":"NEW-006","name":"Produk"}`},
		{name: "malformed json", body: `{"sku":`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := send(t, handler, http.MethodPost, "/api/products", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusBadRequest, rec.Body.String())
			}
			got := decodeBody[errorPayload](t, rec)
			if got.Error.Code != "VALIDATION" {
				t.Fatalf("code = %q, want VALIDATION", got.Error.Code)
			}
			if len(got.Error.Details) == 0 {
				t.Fatalf("details = %v, want at least one message", got.Error.Details)
			}
		})
	}

	rec := send(t, handler, http.MethodGet, "/api/products", nil)
	list := decodeBody[listPayload](t, rec)
	if list.Total != 12 {
		t.Fatalf("products after invalid creates = %d, want 12", list.Total)
	}
}

func TestCreateProductDuplicateSKU409(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodPost, "/api/products", map[string]any{
		"sku":   "IDM-001",
		"name":  "Indomie Duplicate",
		"price": 3500,
	})
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[errorPayload](t, rec)
	if got.Error.Code != "DUPLICATE_SKU" {
		t.Fatalf("code = %q, want DUPLICATE_SKU", got.Error.Code)
	}
}

func TestUpdateProductOk(t *testing.T) {
	handler := testutil.NewAPI(t)
	created := createProduct(t, handler, "UPD-001", "Produk Awal", 9000, true)

	rec := send(t, handler, http.MethodPut, "/api/products/"+itoa(created.ID), map[string]any{
		"sku":       "HACK-999",
		"name":      "Produk Diperbarui",
		"price":     12500,
		"is_active": false,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	updated := decodeBody[dataPayload[productPayload]](t, rec).Data
	if updated.ID != created.ID {
		t.Fatalf("updated id = %d, want %d", updated.ID, created.ID)
	}
	if updated.SKU != "UPD-001" {
		t.Fatalf("updated sku = %q, want immutable UPD-001", updated.SKU)
	}
	if updated.Name != "Produk Diperbarui" || updated.Price != 12500 || updated.IsActive {
		t.Fatalf("updated name/price/is_active = %q/%d/%v, want Produk Diperbarui/12500/false", updated.Name, updated.Price, updated.IsActive)
	}
	if updated.Stock != created.Stock {
		t.Fatalf("updated stock = %d, want %d", updated.Stock, created.Stock)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=UPD-001", nil)
	list := decodeBody[listPayload](t, rec)
	if list.Total != 1 || list.Data[0].Name != "Produk Diperbarui" || list.Data[0].Price != 12500 {
		t.Fatalf("updated product not persisted: total=%d data=%+v", list.Total, list.Data)
	}
}

func TestUpdateMissingProduct404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodPut, "/api/products/999999", map[string]any{
		"name":      "Tidak Ada",
		"price":     1000,
		"is_active": true,
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[errorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}

func TestDeleteProductNoHistory204(t *testing.T) {
	handler := testutil.NewAPI(t)
	created := createProduct(t, handler, "DEL-001", "Produk Tanpa Riwayat", 5000, true)

	rec := send(t, handler, http.MethodDelete, "/api/products/"+itoa(created.ID), nil)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d, want %d: %s", rec.Code, http.StatusNoContent, rec.Body.String())
	}
	if rec.Body.Len() != 0 {
		t.Fatalf("delete body = %q, want empty", rec.Body.String())
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=DEL-001", nil)
	list := decodeBody[listPayload](t, rec)
	if list.Total != 0 || len(list.Data) != 0 {
		t.Fatalf("deleted product still listed: total=%d data=%+v", list.Total, list.Data)
	}

	rec = send(t, handler, http.MethodDelete, "/api/products/"+itoa(created.ID), nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second delete status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestDeleteProductWithHistory409(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodDelete, "/api/products/1", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusConflict, rec.Body.String())
	}
	got := decodeBody[errorPayload](t, rec)
	if got.Error.Code != "PRODUCT_HAS_HISTORY" {
		t.Fatalf("code = %q, want PRODUCT_HAS_HISTORY", got.Error.Code)
	}

	rec = send(t, handler, http.MethodGet, "/api/products?search=IDM-001", nil)
	list := decodeBody[listPayload](t, rec)
	if list.Total != 1 {
		t.Fatalf("product with history removed: total=%d", list.Total)
	}
}

func TestDeleteMissingProduct404(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodDelete, "/api/products/999999", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
	got := decodeBody[errorPayload](t, rec)
	if got.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", got.Error.Code)
	}
}

func TestSummaryCards(t *testing.T) {
	handler := testutil.NewAPI(t)

	rec := send(t, handler, http.MethodGet, "/api/summary", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	got := decodeBody[dataPayload[summaryPayload]](t, rec).Data
	if got.TotalProducts != 12 {
		t.Fatalf("total_products = %d, want 12", got.TotalProducts)
	}
	if got.ActiveProducts != 11 {
		t.Fatalf("active_products = %d, want 11", got.ActiveProducts)
	}
	if got.TotalStockValue != 8339500 {
		t.Fatalf("total_stock_value = %d, want 8339500", got.TotalStockValue)
	}
	if got.LowStockCount != 4 {
		t.Fatalf("low_stock_count = %d, want 4", got.LowStockCount)
	}
}

func createProduct(t *testing.T, handler http.Handler, sku, name string, price int64, active bool) productPayload {
	t.Helper()
	rec := send(t, handler, http.MethodPost, "/api/products", map[string]any{
		"sku":       sku,
		"name":      name,
		"price":     price,
		"is_active": active,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create %s status = %d, want %d: %s", sku, rec.Code, http.StatusCreated, rec.Body.String())
	}
	return decodeBody[dataPayload[productPayload]](t, rec).Data
}

func send(t *testing.T, handler http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader io.Reader
	switch value := body.(type) {
	case nil:
	case string:
		reader = strings.NewReader(value)
	default:
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}

	req := httptest.NewRequest(method, target, reader)
	if reader != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(rec.Body.Bytes(), &value); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
	return value
}

func itoa(value int64) string {
	return strconv.FormatInt(value, 10)
}
