package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"

	"stockflow/backend/internal/httpapi/respond"
	"stockflow/backend/internal/store"
)

type orderItemRequest struct {
	SKU string      `json:"sku"`
	Qty json.Number `json:"qty"`
}

type createOrderRequest struct {
	Customer string             `json:"customer"`
	Items    []orderItemRequest `json:"items"`
}

func (a *api) createOrder(w http.ResponseWriter, r *http.Request) {
	var req createOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"invalid JSON body"},
		})
		return
	}

	customer := strings.TrimSpace(req.Customer)
	details := make([]string, 0, len(req.Items)+2)
	if customer == "" {
		details = append(details, "customer is required")
	}
	if len(req.Items) == 0 {
		details = append(details, "items are required")
	}

	items := make([]store.NewOrderItem, 0, len(req.Items))
	seen := make(map[string]bool, len(req.Items))
	for _, raw := range req.Items {
		sku := strings.TrimSpace(raw.SKU)
		if sku == "" {
			details = append(details, "sku is required")
			continue
		}
		if seen[sku] {
			details = append(details, "duplicate sku: "+sku)
			continue
		}
		seen[sku] = true

		qty, detail := parseOrderQty(raw.Qty, sku)
		if detail != "" {
			details = append(details, detail)
			continue
		}
		items = append(items, store.NewOrderItem{SKU: sku, Qty: qty})
	}
	if len(details) > 0 {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{"details": details})
		return
	}

	var idempotencyKey *string
	if key := strings.TrimSpace(r.Header.Get("Idempotency-Key")); key != "" {
		idempotencyKey = &key
	}

	order, created, err := a.store.CreateOrder(r.Context(), store.NewOrder{
		Customer:       customer,
		Items:          items,
		IdempotencyKey: idempotencyKey,
	})
	if err != nil {
		writeOrderError(w, err)
		return
	}
	if created {
		respond.Data(w, http.StatusCreated, order)
		return
	}
	respond.Data(w, http.StatusOK, order)
}

func (a *api) getOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "order not found"})
		return
	}
	order, err := a.store.GetOrder(r.Context(), id)
	if err != nil {
		writeOrderError(w, err)
		return
	}
	respond.Data(w, http.StatusOK, order)
}

func (a *api) cancelOrder(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "order not found"})
		return
	}
	order, err := a.store.CancelOrder(r.Context(), id)
	if err != nil {
		writeOrderError(w, err)
		return
	}
	respond.Data(w, http.StatusOK, order)
}

func parseOrderQty(number json.Number, sku string) (int64, string) {
	raw := string(number)
	if raw == "" {
		return 0, "qty is required for sku: " + sku
	}
	qty, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, "qty must be an integer for sku: " + sku
	}
	if qty < 1 {
		return 0, "qty must be greater than 0 for sku: " + sku
	}
	if qty > math.MaxInt32 {
		return 0, "qty too large for sku: " + sku
	}
	return qty, ""
}

func writeOrderError(w http.ResponseWriter, err error) {
	var shortfall *store.InsufficientStockError
	var unknownSKU *store.UnknownSKUError
	switch {
	case errors.As(err, &shortfall):
		respond.Error(w, http.StatusConflict, "INSUFFICIENT_STOCK", map[string]any{
			"sku":       shortfall.SKU,
			"available": shortfall.Available,
		})
	case errors.As(err, &unknownSKU):
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"unknown sku: " + unknownSKU.SKU},
		})
	case errors.Is(err, store.ErrOrderTotalTooLarge):
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"order total too large"},
		})
	case errors.Is(err, store.ErrNotFound):
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "order not found"})
	case errors.Is(err, store.ErrAlreadyCancelled):
		respond.Error(w, http.StatusConflict, "ORDER_ALREADY_CANCELLED", map[string]any{"message": "order is already cancelled"})
	default:
		log.Printf("orders api: %v", err)
		respond.Error(w, http.StatusInternalServerError, "INTERNAL", map[string]any{"message": "internal server error"})
	}
}
