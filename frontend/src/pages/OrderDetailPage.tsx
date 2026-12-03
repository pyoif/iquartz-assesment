import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { cancelOrder, fetchOrder } from '../api/orders'
import { Badge, ErrorState, LoadingState } from '../components/States'
import { isApiError } from '../lib/errors'
import { formatIDR, relativeTime } from '../lib/format'

export function OrderDetailPage() {
  const { id = '' } = useParams()
  const queryClient = useQueryClient()
  const [cancelMessage, setCancelMessage] = useState<string | null>(null)

  const orderQuery = useQuery({
    queryKey: ['order', id],
    queryFn: () => fetchOrder(id),
    enabled: id !== '',
    retry: false,
  })

  const cancelMutation = useMutation({
    mutationFn: () => cancelOrder(id),
    onSuccess: () => {
      setCancelMessage(null)
      void queryClient.invalidateQueries({ queryKey: ['order', id] })
      void queryClient.invalidateQueries({ queryKey: ['products'] })
      void queryClient.invalidateQueries({ queryKey: ['summary'] })
    },
    onError: (error) => {
      if (isApiError(error, 409, 'ORDER_ALREADY_CANCELLED')) {
        setCancelMessage('This order is already cancelled.')
        void queryClient.invalidateQueries({ queryKey: ['order', id] })
        return
      }

      setCancelMessage('Could not cancel the order.')
    },
  })

  if (orderQuery.isPending) {
    return (
      <main className="page">
        <LoadingState message="Loading order..." />
      </main>
    )
  }

  if (orderQuery.isError) {
    if (isApiError(orderQuery.error, 404)) {
      return (
        <main className="page">
          <h1>Order not found</h1>
          <p>No order exists with this id.</p>
          <Link className="button" to="/">
            Back to products
          </Link>
        </main>
      )
    }

    return (
      <main className="page">
        <ErrorState
          message="Could not load the order."
          onRetry={() => {
            void orderQuery.refetch()
          }}
        />
      </main>
    )
  }

  const order = orderQuery.data

  function handleCancel() {
    const confirmed = window.confirm(
      'Cancel this order? The stock goes back to the products.',
    )
    if (!confirmed) {
      return
    }

    setCancelMessage(null)
    cancelMutation.mutate()
  }

  return (
    <main className="page">
      <header className="page-header">
        <div>
          <h1>Order #{order.id}</h1>
          <p className="page-subtitle">
            {order.customer}. Placed {relativeTime(order.created_at)}.
          </p>
        </div>
        <div className="row-actions">
          <Link className="button" to="/">
            Back to products
          </Link>
          {order.status === 'CREATED' ? (
            <button
              type="button"
              className="button button-danger"
              disabled={cancelMutation.isPending}
              onClick={handleCancel}
            >
              {cancelMutation.isPending ? 'Cancelling...' : 'Cancel order'}
            </button>
          ) : null}
        </div>
      </header>

      <section className="panel">
        <div className="order-meta">
          <Badge tone={order.status === 'CREATED' ? 'positive' : 'neutral'}>
            {order.status === 'CREATED' ? 'Created' : 'Cancelled'}
          </Badge>
          {order.status === 'CANCELLED' && order.cancelled_at ? (
            <span className="hint">
              Cancelled {relativeTime(order.cancelled_at)}.
            </span>
          ) : null}
        </div>

        {cancelMessage ? (
          <div className="notice notice-error" role="alert">
            {cancelMessage}
          </div>
        ) : null}

        <div className="table-wrap">
          <table>
            <thead>
              <tr>
                <th scope="col">SKU</th>
                <th scope="col" className="numeric">
                  Quantity
                </th>
                <th scope="col" className="numeric">
                  Unit price
                </th>
                <th scope="col" className="numeric">
                  Line total
                </th>
              </tr>
            </thead>
            <tbody>
              {order.items.map((item) => (
                <tr key={item.id}>
                  <td className="mono">{item.sku}</td>
                  <td className="numeric">{item.qty}</td>
                  <td className="numeric">{formatIDR(item.unit_price)}</td>
                  <td className="numeric">
                    {formatIDR(item.unit_price * item.qty)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <p className="order-total">
          Total: <strong>{formatIDR(order.total)}</strong>
        </p>
      </section>
    </main>
  )
}
