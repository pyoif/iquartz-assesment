import { apiGet, apiSend } from './client'
import type { DataEnvelope, Paginated, Product, Summary } from './types'

export type ProductFilter = 'all' | 'active' | 'inactive' | 'low'

export type ProductQuery = {
  search: string
  filter: ProductFilter
  page: number
  limit: number
}

export type NewProduct = {
  sku: string
  name: string
  price: number
}

export type StockAdjustment = {
  type: 'in' | 'out'
  qty: number
  note?: string
}

function buildProductsPath(query: ProductQuery): string {
  const params = new URLSearchParams()
  const search = query.search.trim()

  if (search !== '') {
    params.set('search', search)
  }
  params.set('page', String(query.page))
  params.set('limit', String(query.limit))

  if (query.filter === 'active') {
    params.set('is_active', 'true')
  } else if (query.filter === 'inactive') {
    params.set('is_active', 'false')
  } else if (query.filter === 'low') {
    params.set('low_stock', '1')
  }

  return `/api/products?${params.toString()}`
}

export function fetchProducts(
  query: ProductQuery,
): Promise<Paginated<Product>> {
  return apiGet<Paginated<Product>>(buildProductsPath(query))
}

export function fetchSummary(): Promise<Summary> {
  return apiGet<DataEnvelope<Summary>>('/api/summary').then(
    (response) => response.data,
  )
}

export function createProduct(input: NewProduct): Promise<Product> {
  return apiSend<DataEnvelope<Product>>('POST', '/api/products', input).then(
    (response) => response.data,
  )
}

export function deleteProduct(id: number): Promise<void> {
  return apiSend<void>('DELETE', `/api/products/${id}`)
}

export function adjustStock(
  id: number,
  input: StockAdjustment,
): Promise<Product> {
  const body: StockAdjustment = { type: input.type, qty: input.qty }
  const note = input.note?.trim()

  if (note) {
    body.note = note
  }

  return apiSend<DataEnvelope<Product>>(
    'POST',
    `/api/products/${id}/stock`,
    body,
  ).then((response) => response.data)
}
