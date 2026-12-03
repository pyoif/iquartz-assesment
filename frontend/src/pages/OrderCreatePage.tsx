import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useRef, useState, type FormEvent } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { createOrder, type NewOrderInput } from '../api/orders'
import { fetchProducts } from '../api/products'
import { errorDetails, isApiError } from '../lib/errors'
import { validateCustomer, validateOrderInput } from '../lib/orderRules'

type ItemRow = {
  id: number
  sku: string
  qty: string
}

type StockError = {
  sku: string
  available: number
}

function parseQty(value: string): number {
  const trimmed = value.trim()
  return trimmed === '' ? Number.NaN : Number(trimmed)
}

export function OrderCreatePage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const nextRowId = useRef(2)
  // A retry after a network error must not create a second order.
  const idempotencyKey = useRef(crypto.randomUUID())

  const [customer, setCustomer] = useState('')
  const [rows, setRows] = useState<ItemRow[]>([{ id: 1, sku: '', qty: '1' }])
  const [details, setDetails] = useState<string[]>([])
  const [stockError, setStockError] = useState<StockError | null>(null)

  const productsQuery = useQuery({
    queryKey: ['products', 'order-picker'],
    queryFn: () =>
      fetchProducts({ search: '', filter: 'all', page: 1, limit: 100 }),
    retry: false,
  })

  const mutation = useMutation({
    mutationFn: (input: NewOrderInput) =>
      createOrder(input, idempotencyKey.current),
    onSuccess: (order) => {
      void queryClient.invalidateQueries({ queryKey: ['products'] })
      void queryClient.invalidateQueries({ queryKey: ['summary'] })
      navigate(`/orders/${order.id}`)
    },
    onError: (error) => {
      if (isApiError(error, 409, 'INSUFFICIENT_STOCK')) {
        setStockError({
          sku: error.error.sku ?? '',
          available: error.error.available ?? 0,
        })
        setDetails([])
        void queryClient.invalidateQueries({ queryKey: ['products'] })
        return
      }

      setStockError(null)
      setDetails(errorDetails(error, 'Could not create the order.'))
    },
  })

  function updateRow(id: number, patch: Partial<Pick<ItemRow, 'sku' | 'qty'>>) {
    setStockError(null)
    setRows((current) =>
      current.map((row) => (row.id === id ? { ...row, ...patch } : row)),
    )
  }

  function addRow() {
    setRows((current) => [
      ...current,
      { id: nextRowId.current, sku: '', qty: '1' },
    ])
    nextRowId.current += 1
  }

  function removeRow(id: number) {
    setStockError(null)
    setRows((current) => current.filter((row) => row.id !== id))
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const items = rows.map((row) => ({
      sku: row.sku.trim(),
      qty: parseQty(row.qty),
    }))
    const nextDetails = [
      ...validateCustomer(customer),
      ...validateOrderInput(items),
    ]

    setStockError(null)
    setDetails(nextDetails)
    if (nextDetails.length > 0) {
      return
    }

    mutation.mutate({ customer: customer.trim(), items })
  }

  return (
    <main className="page">
      <header className="page-header">
        <div>
          <h1>New order</h1>
          <p className="page-subtitle">Pick products and quantities.</p>
        </div>
        <Link className="button" to="/">
          Back to products
        </Link>
      </header>

      <section className="panel">
        {productsQuery.isError ? (
          <div className="notice notice-error" role="alert">
            <span>Could not load the product list. You can still type a SKU.</span>
            <button
              type="button"
              className="button button-small"
              onClick={() => {
                void productsQuery.refetch()
              }}
            >
              Try again
            </button>
          </div>
        ) : null}
        {productsQuery.isPending ? (
          <p className="hint">Loading product list...</p>
        ) : null}

        <form onSubmit={handleSubmit} noValidate>
          <div className="field customer-field">
            <label htmlFor="order-customer">Customer</label>
            <input
              id="order-customer"
              value={customer}
              onChange={(event) => setCustomer(event.target.value)}
              autoComplete="off"
            />
          </div>

          <h2>Items</h2>
          <datalist id="product-options">
            {productsQuery.data?.data.map((product) => (
              <option key={product.id} value={product.sku}>
                {product.name} (stock {product.stock})
              </option>
            ))}
          </datalist>

          <div className="item-list">
            {rows.map((row, index) => {
              const rowStockError =
                stockError && stockError.sku === row.sku.trim()
                  ? stockError
                  : null
              return (
                <div
                  key={row.id}
                  className={`item-row${rowStockError ? ' item-row-error' : ''}`}
                >
                  <div className="field">
                    <label htmlFor={`item-sku-${row.id}`}>
                      Product {index + 1}
                    </label>
                    <input
                      id={`item-sku-${row.id}`}
                      list="product-options"
                      value={row.sku}
                      placeholder="SKU"
                      onChange={(event) =>
                        updateRow(row.id, { sku: event.target.value })
                      }
                    />
                  </div>
                  <div className="field field-narrow">
                    <label htmlFor={`item-qty-${row.id}`}>Quantity</label>
                    <input
                      id={`item-qty-${row.id}`}
                      type="number"
                      min="1"
                      step="1"
                      value={row.qty}
                      onChange={(event) =>
                        updateRow(row.id, { qty: event.target.value })
                      }
                    />
                  </div>
                  <button
                    type="button"
                    className="button button-small button-danger"
                    onClick={() => removeRow(row.id)}
                  >
                    Remove
                  </button>
                  {rowStockError ? (
                    <p className="form-error item-error" role="alert">
                      Only {rowStockError.available} left in stock for{' '}
                      {rowStockError.sku}.
                    </p>
                  ) : null}
                </div>
              )
            })}
          </div>

          {rows.length === 0 ? <p className="hint">No items yet.</p> : null}

          <button type="button" className="button" onClick={addRow}>
            Add item
          </button>

          {details.length > 0 ? (
            <ul className="messages" role="alert">
              {details.map((detail) => (
                <li key={detail}>{detail}</li>
              ))}
            </ul>
          ) : null}

          <div className="form-actions">
            <button
              type="submit"
              className="button button-primary"
              disabled={mutation.isPending}
            >
              {mutation.isPending ? 'Creating...' : 'Create order'}
            </button>
          </div>
        </form>
      </section>
    </main>
  )
}
