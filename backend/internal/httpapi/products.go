package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"stockflow/backend/internal/httpapi/respond"
	"stockflow/backend/internal/store"
)

type api struct {
	store *store.Store
}

func New(pool *pgxpool.Pool) http.Handler {
	a := &api{store: store.New(pool)}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", healthz)
	mux.HandleFunc("GET /api/products", a.listProducts)
	mux.HandleFunc("POST /api/products", a.createProduct)
	mux.HandleFunc("PUT /api/products/{id}", a.updateProduct)
	mux.HandleFunc("DELETE /api/products/{id}", a.deleteProduct)
	mux.HandleFunc("POST /api/products/{id}/stock", a.adjustStock)
	mux.HandleFunc("GET /api/products/{id}/movements", a.listMovements)
	mux.HandleFunc("GET /api/summary", a.summary)
	mux.HandleFunc("POST /api/orders", a.createOrder)
	mux.HandleFunc("GET /api/orders/{id}", a.getOrder)
	mux.HandleFunc("POST /api/orders/{id}/cancel", a.cancelOrder)
	return mux
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, "ok")
}

func (a *api) listProducts(w http.ResponseWriter, r *http.Request) {
	query, details := parseProductQuery(r)
	if len(details) > 0 {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{"details": details})
		return
	}

	products, total, err := a.store.ListProducts(r.Context(), query)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	respond.List(w, query.Page, query.Limit, total, products)
}

type createProductRequest struct {
	SKU      string      `json:"sku"`
	Name     string      `json:"name"`
	Price    json.Number `json:"price"`
	IsActive *bool       `json:"is_active"`
}

func (a *api) createProduct(w http.ResponseWriter, r *http.Request) {
	var req createProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"invalid JSON body"},
		})
		return
	}

	sku := strings.TrimSpace(req.SKU)
	name := strings.TrimSpace(req.Name)
	price, priceDetail := parsePrice(req.Price)

	details := make([]string, 0, 3)
	if sku == "" {
		details = append(details, "sku is required")
	}
	if name == "" {
		details = append(details, "name is required")
	}
	if priceDetail != "" {
		details = append(details, priceDetail)
	}
	if len(details) > 0 {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{"details": details})
		return
	}

	isActive := true
	if req.IsActive != nil {
		isActive = *req.IsActive
	}
	product, err := a.store.CreateProduct(r.Context(), store.NewProduct{
		SKU:      sku,
		Name:     name,
		Price:    price,
		IsActive: isActive,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	respond.Data(w, http.StatusCreated, product)
}

type updateProductRequest struct {
	Name     string      `json:"name"`
	Price    json.Number `json:"price"`
	IsActive *bool       `json:"is_active"`
}

func (a *api) updateProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
		return
	}

	var req updateProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"invalid JSON body"},
		})
		return
	}

	name := strings.TrimSpace(req.Name)
	price, priceDetail := parsePrice(req.Price)

	details := make([]string, 0, 3)
	if name == "" {
		details = append(details, "name is required")
	}
	if priceDetail != "" {
		details = append(details, priceDetail)
	}
	if req.IsActive == nil {
		details = append(details, "is_active is required")
	}
	if len(details) > 0 {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{"details": details})
		return
	}

	product, err := a.store.UpdateProduct(r.Context(), id, store.ProductUpdate{
		Name:     name,
		Price:    price,
		IsActive: *req.IsActive,
	})
	if err != nil {
		writeStoreError(w, err)
		return
	}
	respond.Data(w, http.StatusOK, product)
}

func (a *api) deleteProduct(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
		return
	}
	if err := a.store.DeleteProduct(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) summary(w http.ResponseWriter, r *http.Request) {
	summary, err := a.store.Summary(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	respond.Data(w, http.StatusOK, summary)
}

func parseProductQuery(r *http.Request) (store.ProductQuery, []string) {
	values := r.URL.Query()
	query := store.ProductQuery{Page: 1, Limit: 20}
	var details []string

	query.Search = strings.TrimSpace(values.Get("search"))

	if raw := values.Get("page"); raw != "" {
		page, err := strconv.Atoi(raw)
		if err != nil {
			details = append(details, "page must be an integer")
		} else {
			query.Page = page
		}
	}
	if raw := values.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil {
			details = append(details, "limit must be an integer")
		} else {
			query.Limit = limit
		}
	}
	if query.Page < 1 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 20
	} else if query.Limit > 100 {
		query.Limit = 100
	}

	if raw := values.Get("is_active"); raw != "" {
		isActive, err := strconv.ParseBool(raw)
		if err != nil {
			details = append(details, "is_active must be true or false")
		} else {
			query.IsActive = &isActive
		}
	}

	lowStock := values.Get("low_stock")
	if lowStock != "" {
		if lowStock == "1" {
			query.LowStock = true
		} else {
			details = append(details, "low_stock must be 1")
		}
	}

	return query, details
}

func parsePrice(number json.Number) (int64, string) {
	raw := string(number)
	if raw == "" {
		return 0, "price is required"
	}
	price, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, "price must be an integer"
	}
	if price < 0 {
		return 0, "price must be 0 or greater"
	}
	if price > math.MaxInt32 {
		return 0, "price too large"
	}
	return price, ""
}

func parseID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		return 0, false
	}
	return id, true
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
	case errors.Is(err, store.ErrDuplicateSKU):
		respond.Error(w, http.StatusConflict, "DUPLICATE_SKU", map[string]any{"message": "sku already exists"})
	case errors.Is(err, store.ErrHasHistory):
		respond.Error(w, http.StatusConflict, "PRODUCT_HAS_HISTORY", map[string]any{"message": "product has history"})
	default:
		log.Printf("products api: %v", err)
		respond.Error(w, http.StatusInternalServerError, "INTERNAL", map[string]any{"message": "internal server error"})
	}
}
