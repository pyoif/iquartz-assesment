package httpapi

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net/http"
	"strconv"

	"stockflow/backend/internal/httpapi/respond"
	"stockflow/backend/internal/store"
)

type stockAdjustRequest struct {
	Type string      `json:"type"`
	Qty  json.Number `json:"qty"`
	Note *string     `json:"note"`
}

func (a *api) adjustStock(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
		return
	}

	var req stockAdjustRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
			"details": []string{"invalid JSON body"},
		})
		return
	}

	qty, qtyDetail := parseQuantity(req.Qty)
	details := make([]string, 0, 2)
	if req.Type != "in" && req.Type != "out" {
		details = append(details, "type must be in or out")
	}
	if qtyDetail != "" {
		details = append(details, qtyDetail)
	}
	if len(details) > 0 {
		respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{"details": details})
		return
	}

	product, err := a.store.AdjustStock(r.Context(), id, store.StockAdjustment{
		Type: req.Type,
		Qty:  qty,
		Note: req.Note,
	})
	if err != nil {
		var shortfall *store.InsufficientStockError
		switch {
		case errors.As(err, &shortfall):
			respond.Error(w, http.StatusConflict, "INSUFFICIENT_STOCK", map[string]any{
				"sku":       shortfall.SKU,
				"available": shortfall.Available,
			})
		case errors.Is(err, store.ErrNotFound):
			respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
		case errors.Is(err, store.ErrQtyTooLarge):
			respond.Error(w, http.StatusBadRequest, "VALIDATION", map[string]any{
				"details": []string{"qty too large"},
			})
		default:
			log.Printf("stock api: %v", err)
			respond.Error(w, http.StatusInternalServerError, "INTERNAL", map[string]any{"message": "internal server error"})
		}
		return
	}
	respond.Data(w, http.StatusOK, product)
}

func (a *api) listMovements(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
		return
	}

	movements, err := a.store.ListMovements(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			respond.Error(w, http.StatusNotFound, "NOT_FOUND", map[string]any{"message": "product not found"})
			return
		}
		log.Printf("movements api: %v", err)
		respond.Error(w, http.StatusInternalServerError, "INTERNAL", map[string]any{"message": "internal server error"})
		return
	}
	respond.Data(w, http.StatusOK, movements)
}

func parseQuantity(number json.Number) (int64, string) {
	raw := string(number)
	if raw == "" {
		return 0, "qty is required"
	}
	qty, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, "qty must be an integer"
	}
	if qty < 1 {
		return 0, "qty must be greater than 0"
	}
	if qty > math.MaxInt32 {
		return 0, "qty too large"
	}
	return qty, ""
}
