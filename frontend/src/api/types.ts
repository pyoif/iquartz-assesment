export type Product = {
  id: number
  sku: string
  name: string
  price: number
  stock: number
  is_active: boolean
  created_at: string
  last_movement_at: string | null
}

export type MovementType = 'in' | 'out'

export type Movement = {
  id: number
  product_id: number
  type: MovementType
  qty: number
  note: string | null
  created_at: string
}

export type OrderStatus = 'CREATED' | 'CANCELLED'

export type OrderItem = {
  id: number
  order_id: number
  sku: string
  qty: number
  unit_price: number
}

export type Order = {
  id: number
  customer: string
  status: OrderStatus
  total: number
  created_at: string
  cancelled_at: string | null
  items: OrderItem[]
}

export type ApiError = {
  code: string
  sku?: string
  available?: number
  details?: string[]
}

export type Paginated<T> = {
  data: T[]
  page: number
  limit: number
  total: number
}

export type DataEnvelope<T> = {
  data: T
}

export type Summary = {
  total_products: number
  active_products: number
  total_stock_value: number
  low_stock_count: number
}
