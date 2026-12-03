package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"stockflow/backend/internal/testutil"
)

func TestConcurrentOrdersAndAdjustsNeverNegative(t *testing.T) {
	handler, pool := testutil.NewAPIWithPool(t)
	server := httptest.NewServer(handler)
	defer server.Close()

	const (
		startStock  = 50
		orderCount  = 20
		orderQty    = 3
		adjustCount = 10
		adjustQty   = 2
	)

	product := createProduct(t, handler, "RACE-001", "Concurrent Guard", 2500, true)
	rec := send(t, handler, http.MethodPost, "/api/products/"+itoa(product.ID)+"/stock", map[string]any{
		"type": "in",
		"qty":  startStock,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("seed stock status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	type result struct {
		kind   string
		status int
		code   string
		body   string
	}

	results := make(chan result, orderCount+adjustCount)
	var wg sync.WaitGroup
	start := make(chan struct{})

	post := func(kind, target string, body map[string]any) {
		defer wg.Done()
		<-start

		raw, err := json.Marshal(body)
		if err != nil {
			results <- result{kind: kind, body: "marshal request: " + err.Error()}
			return
		}
		resp, err := http.Post(server.URL+target, "application/json", bytes.NewReader(raw))
		if err != nil {
			results <- result{kind: kind, body: "send request: " + err.Error()}
			return
		}
		defer resp.Body.Close()

		payload, err := io.ReadAll(resp.Body)
		if err != nil {
			results <- result{kind: kind, status: resp.StatusCode, body: "read response: " + err.Error()}
			return
		}
		var envelope stockErrorPayload
		_ = json.Unmarshal(payload, &envelope)
		results <- result{kind: kind, status: resp.StatusCode, code: envelope.Error.Code, body: string(payload)}
	}

	for i := 0; i < orderCount; i++ {
		wg.Add(1)
		go post("order", "/api/orders", map[string]any{
			"customer": "Race Test",
			"items":    []map[string]any{{"sku": "RACE-001", "qty": orderQty}},
		})
		if i < adjustCount {
			wg.Add(1)
			go post("adjust-out", "/api/products/"+itoa(product.ID)+"/stock", map[string]any{
				"type": "out",
				"qty":  adjustQty,
			})
		}
	}

	// Release every request together so the stock guard sees real contention.
	close(start)
	wg.Wait()
	close(results)

	orders, adjusts := 0, 0
	for res := range results {
		switch res.status {
		case http.StatusCreated:
			if res.kind != "order" {
				t.Fatalf("%s returned 201: %s", res.kind, res.body)
			}
			orders++
		case http.StatusOK:
			if res.kind != "adjust-out" {
				t.Fatalf("%s returned 200: %s", res.kind, res.body)
			}
			adjusts++
		case http.StatusConflict:
			if res.code != "INSUFFICIENT_STOCK" {
				t.Fatalf("%s conflict code = %q, want INSUFFICIENT_STOCK: %s", res.kind, res.code, res.body)
			}
		default:
			t.Fatalf("%s returned status %d, want 201, 200, or 409: %s", res.kind, res.status, res.body)
		}
	}

	// Both counters must be non-zero so a guard that rejects everything cannot pass vacuously.
	if orders == 0 || adjusts == 0 {
		t.Fatalf("no successful writes; guard rejected everything (orders=%d, adjusts=%d)", orders, adjusts)
	}

	stock := readStock(t, pool, "RACE-001")
	if stock < 0 {
		t.Fatalf("final stock = %d, want non-negative", stock)
	}
	want := int64(startStock - orderQty*orders - adjustQty*adjusts)
	if stock != want {
		t.Fatalf("final stock = %d, want %d after %d orders and %d adjust-outs", stock, want, orders, adjusts)
	}
}
