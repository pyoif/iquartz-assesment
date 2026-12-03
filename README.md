# StockFlow

StockFlow is a small inventory and sales module with products, stock movements, and sales orders. Prices and stock are integers; stock in and out is recorded in a movement ledger, and sales orders reserve stock on creation and release it on cancel.

## Run it

Compose is the primary path. From the repo root:

```sh
docker compose up --build
```

Open http://localhost:3000. The stack runs Postgres 18, the Go API on the internal network, and nginx serving the built frontend. The backend applies its embedded migrations on boot, including the seed data. Database files live in the `pgdata` volume.

### Without Docker

1. Start a Postgres 13+ server and create a database named `stockflow`.
2. `export DATABASE_URL='postgres://user:pass@localhost:5432/stockflow?sslmode=disable'`
3. `cd backend && go run ./cmd/server`
4. In another shell, `cd frontend && npm install && npm run dev`

Open http://localhost:5173. The Vite dev server proxies `/api` and `/healthz` to `http://localhost:8080`, so the browser stays same-origin.

### Tests

Backend tests read `TEST_DATABASE_URL`:

```sh
cd backend
TEST_DATABASE_URL='postgres://user:pass@localhost:5432/stockflow_test?sslmode=disable' go test ./...
TEST_DATABASE_URL='postgres://user:pass@localhost:5432/stockflow_test?sslmode=disable' go test -race ./...
```

The tests create and drop databases derived from `TEST_DATABASE_URL`, so point it at a dedicated test server or database. When it is unset, tests skip with a message. Use the `-race` run for the concurrent order test; it is slower and reports data races.

Frontend tests:

```sh
cd frontend
npm install
npm run test -- --run
```

## API

Single resources come back as `{"data": ...}`. List responses add `page`, `limit`, and `total`. Errors use `{"error":{"code":"...", ...}}`.

| Method | Path | Result |
| --- | --- | --- |
| GET | `/healthz` | `200` with plain text `ok` |
| GET | `/api/products` | `200` product list; `search`, `page`, `limit`, `is_active`, `low_stock=1` filters; `400 VALIDATION` on a bad filter |
| POST | `/api/products` | `201` created product; `400 VALIDATION`; `409 DUPLICATE_SKU` |
| PUT | `/api/products/{id}` | `200` updated product; `400 VALIDATION`; `404 NOT_FOUND` |
| DELETE | `/api/products/{id}` | `204` with no body; `404 NOT_FOUND`; `409 PRODUCT_HAS_HISTORY` |
| POST | `/api/products/{id}/stock` | `200` product after an `in` or `out` adjustment; `400 VALIDATION`; `404 NOT_FOUND`; `409 INSUFFICIENT_STOCK` |
| GET | `/api/products/{id}/movements` | `200` movement list, newest first; `404 NOT_FOUND` |
| GET | `/api/summary` | `200` product counts and total stock value |
| POST | `/api/orders` | `201` created order, or `200` replay of an `Idempotency-Key`; `400 VALIDATION`; `409 INSUFFICIENT_STOCK` |
| GET | `/api/orders/{id}` | `200` order with items; `404 NOT_FOUND` |
| POST | `/api/orders/{id}/cancel` | `200` cancelled order; `404 NOT_FOUND`; `409 ORDER_ALREADY_CANCELLED` |

The examples below use the compose stack on port 3000.

Create a product:

```sh
curl -s -X POST http://localhost:3000/api/products \
  -H 'Content-Type: application/json' \
  -d '{"sku":"TST-001","name":"Test Kerupuk","price":12500}'
```

```json
{"data":{"id":13,"sku":"TST-001","name":"Test Kerupuk","price":12500,"stock":0,"is_active":true,"created_at":"2026-12-03T22:39:35.542933+07:00","last_movement_at":null}}
```

Add 5 units:

```sh
curl -s -X POST http://localhost:3000/api/products/13/stock \
  -H 'Content-Type: application/json' \
  -d '{"type":"in","qty":5}'
```

```json
{"data":{"id":13,"sku":"TST-001","name":"Test Kerupuk","price":12500,"stock":5,"is_active":true,"created_at":"2026-12-03T22:39:35.542933+07:00","last_movement_at":"2026-12-03T22:39:35.650111+07:00"}}
```

Try to withdraw 9 units, more than the 5 on hand:

```sh
curl -s -X POST http://localhost:3000/api/products/13/stock \
  -H 'Content-Type: application/json' \
  -d '{"type":"out","qty":9}'
```

```json
{"error":{"available":5,"code":"INSUFFICIENT_STOCK","sku":"TST-001"}}
```

Create an order for 2 units. The server prices it from the product table:

```sh
curl -s -X POST http://localhost:3000/api/orders \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: demo-order-1' \
  -d '{"customer":"Budi","items":[{"sku":"TST-001","qty":2}]}'
```

```json
{"data":{"id":3,"customer":"Budi","status":"CREATED","total":25000,"created_at":"2026-12-03T22:39:36.204118+07:00","cancelled_at":null,"items":[{"id":5,"order_id":3,"sku":"TST-001","qty":2,"unit_price":12500}]}}
```

Cancel it twice:

```sh
curl -s -X POST http://localhost:3000/api/orders/3/cancel
curl -s -X POST http://localhost:3000/api/orders/3/cancel
```

The first call returns `200` with the order in `CANCELLED` state. The second returns:

```json
{"error":{"code":"ORDER_ALREADY_CANCELLED","message":"order is already cancelled"}}
```

The summary endpoint aggregates every product:

```sh
curl -s http://localhost:3000/api/summary
```

```json
{"data":{"total_products":13,"active_products":12,"total_stock_value":8402000,"low_stock_count":5}}
```

## Design decisions

Prices and stock quantities are integers in Postgres, and prices are IDR. There are no float columns for money.

Stock safety is a single guarded update, `stock = stock - n WHERE id = k AND stock >= n`, run inside a transaction. Product rows are locked in id order before writes, which keeps concurrent orders from deadlocking. No handler does a SELECT followed by an UPDATE to decide stock.

Order creation validates the request, locks and reads the product prices, copies `unit_price` into the order items, and computes the total on the server. Any failure rolls back the whole transaction, including the stock decrements.

Cancelling restores stock atomically and writes no movement rows. The movement ledger records supply changes, not order lifecycle events.

`last_movement_at` is computed at read time as `MAX(stock_movements.created_at)` per product. It is not stored on the product row.

`Idempotency-Key` on `POST /api/orders` is stored on the order. A replay returns the original creation response with `200`, while `GET /api/orders/{id}` stays the source of truth for current status.

Beyond the spec, the API has `is_active` and `low_stock` product filters, `GET /api/summary`, `GET /healthz`, and the idempotency key.

## What I would improve with more time

- Expire and clean up idempotency keys
- Avoid burning a serial id when a keyed order attempt fails
- Check order status before locking product rows in cancel
- Escape LIKE wildcards in product search
- Build the daily sales report endpoint
- Run an end-to-end test pass against the compose stack

## Hours

About 6 hours of focused evening work.
