import { apiGet, apiSend } from './client'
import type { DataEnvelope, Order } from './types'

export type NewOrderInput = {
  customer: string
  items: Array<{ sku: string; qty: number }>
}

export function createOrder(
  input: NewOrderInput,
  idempotencyKey: string,
): Promise<Order> {
  return apiSend<DataEnvelope<Order>>(
    'POST',
    '/api/orders',
    input,
    idempotencyKey,
  ).then((response) => response.data)
}

export function fetchOrder(id: string | number): Promise<Order> {
  return apiGet<DataEnvelope<Order>>(`/api/orders/${id}`).then(
    (response) => response.data,
  )
}

export function cancelOrder(id: string | number): Promise<Order> {
  return apiSend<DataEnvelope<Order>>(
    'POST',
    `/api/orders/${id}/cancel`,
  ).then((response) => response.data)
}
