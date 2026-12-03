import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { adjustStock, type StockAdjustment } from '../api/products'
import type { Product } from '../api/types'
import { errorDetails, isApiError } from '../lib/errors'

type AdjustStockModalProps = {
  product: Product
  onClose: () => void
}

export function AdjustStockModal({ product, onClose }: AdjustStockModalProps) {
  const queryClient = useQueryClient()
  const [type, setType] = useState<StockAdjustment['type']>('in')
  const [qty, setQty] = useState('')
  const [note, setNote] = useState('')
  const [details, setDetails] = useState<string[]>([])
  const [stockError, setStockError] = useState<string | null>(null)

  const mutation = useMutation({
    mutationFn: (input: StockAdjustment) => adjustStock(product.id, input),
    onSuccess: () => {
      void queryClient.invalidateQueries({ queryKey: ['products'] })
      void queryClient.invalidateQueries({ queryKey: ['summary'] })
      onClose()
    },
    onError: (error) => {
      if (isApiError(error, 409, 'INSUFFICIENT_STOCK')) {
        const available = error.error.available ?? 0
        const sku = error.error.sku ?? product.sku
        setStockError(`Only ${available} left in stock for ${sku}.`)
        setDetails([])
        return
      }

      setStockError(null)
      setDetails(errorDetails(error, 'Could not adjust stock.'))
    },
  })

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const parsedQty = Number(qty)
    if (qty.trim() === '' || !Number.isInteger(parsedQty) || parsedQty < 1) {
      setDetails(['qty must be greater than 0'])
      setStockError(null)
      return
    }

    setDetails([])
    setStockError(null)
    mutation.mutate({ type, qty: parsedQty, note: note.trim() || undefined })
  }

  return (
    <div className="modal-backdrop">
      <div
        className="modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby="adjust-stock-title"
        onKeyDown={(event) => {
          if (event.key === 'Escape') {
            onClose()
          }
        }}
      >
        <h2 id="adjust-stock-title">Adjust stock for {product.sku}</h2>
        <p className="modal-subtitle">
          {product.name}. Current stock: {product.stock}.
        </p>
        <form onSubmit={handleSubmit} noValidate>
          <div className="modal-fields">
            <div className="field">
              <label htmlFor="adjust-type">Direction</label>
              <select
                id="adjust-type"
                value={type}
                onChange={(event) =>
                  setType(event.target.value as StockAdjustment['type'])
                }
              >
                <option value="in">Stock in</option>
                <option value="out">Stock out</option>
              </select>
            </div>
            <div className="field">
              <label htmlFor="adjust-qty">Quantity</label>
              <input
                id="adjust-qty"
                type="number"
                min="1"
                step="1"
                value={qty}
                autoFocus
                onChange={(event) => setQty(event.target.value)}
              />
            </div>
          </div>
          <div className="field">
            <label htmlFor="adjust-note">Note (optional)</label>
            <input
              id="adjust-note"
              value={note}
              onChange={(event) => setNote(event.target.value)}
            />
          </div>

          {stockError ? (
            <p className="form-error" role="alert">
              {stockError}
            </p>
          ) : null}
          {details.length > 0 ? (
            <ul className="messages" role="alert">
              {details.map((detail) => (
                <li key={detail}>{detail}</li>
              ))}
            </ul>
          ) : null}

          <div className="modal-actions">
            <button type="button" className="button" onClick={onClose}>
              Cancel
            </button>
            <button
              type="submit"
              className="button button-primary"
              disabled={mutation.isPending}
            >
              {mutation.isPending ? 'Saving...' : 'Save adjustment'}
            </button>
          </div>
        </form>
      </div>
    </div>
  )
}
