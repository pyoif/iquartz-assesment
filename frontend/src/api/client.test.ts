import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiRequestError, apiGet, apiSend } from './client'

function stubResponse(status: number, body: unknown) {
  const response = {
    ok: status >= 200 && status < 300,
    status,
    text: () => Promise.resolve(body === undefined ? '' : JSON.stringify(body)),
  } as Response
  const fetchMock = vi.fn(() => Promise.resolve(response))

  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function captureError(promise: Promise<unknown>): Promise<ApiRequestError> {
  try {
    await promise
  } catch (error) {
    return error as ApiRequestError
  }

  throw new Error('expected the request to fail')
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api client error envelopes', () => {
  it('parses INSUFFICIENT_STOCK with sku and available', async () => {
    stubResponse(409, {
      error: { code: 'INSUFFICIENT_STOCK', sku: 'SKU-1', available: 3 },
    })

    const error = await captureError(
      apiSend('POST', '/api/orders', { customer: 'Dewi', items: [] }),
    )

    expect(error).toBeInstanceOf(ApiRequestError)
    expect(error.status).toBe(409)
    expect(error.error).toEqual({
      code: 'INSUFFICIENT_STOCK',
      sku: 'SKU-1',
      available: 3,
    })
  })

  it('parses VALIDATION with details', async () => {
    stubResponse(400, {
      error: {
        code: 'VALIDATION',
        details: ['customer is required', 'items are required'],
      },
    })

    const error = await captureError(
      apiSend('POST', '/api/orders', { customer: '', items: [] }),
    )

    expect(error.status).toBe(400)
    expect(error.error).toEqual({
      code: 'VALIDATION',
      details: ['customer is required', 'items are required'],
    })
  })

  it('parses DUPLICATE_SKU without extra fields', async () => {
    stubResponse(409, { error: { code: 'DUPLICATE_SKU' } })

    const error = await captureError(
      apiSend('POST', '/api/products', { sku: 'SKU-1' }),
    )

    expect(error.status).toBe(409)
    expect(error.error).toEqual({ code: 'DUPLICATE_SKU' })
  })

  it('parses PRODUCT_HAS_HISTORY without extra fields', async () => {
    stubResponse(409, { error: { code: 'PRODUCT_HAS_HISTORY' } })

    const error = await captureError(apiSend('DELETE', '/api/products/1'))

    expect(error.status).toBe(409)
    expect(error.error).toEqual({ code: 'PRODUCT_HAS_HISTORY' })
  })

  it('parses ORDER_ALREADY_CANCELLED without extra fields', async () => {
    stubResponse(409, { error: { code: 'ORDER_ALREADY_CANCELLED' } })

    const error = await captureError(apiSend('POST', '/api/orders/1/cancel'))

    expect(error.status).toBe(409)
    expect(error.error).toEqual({ code: 'ORDER_ALREADY_CANCELLED' })
  })

  it('falls back to HTTP_ERROR for an unknown error body', async () => {
    stubResponse(500, { message: 'boom' })

    const error = await captureError(apiGet('/api/products'))

    expect(error.status).toBe(500)
    expect(error.error.code).toBe('HTTP_ERROR')
  })
})

describe('api client success paths', () => {
  it('returns the parsed body without unwrapping data', async () => {
    stubResponse(200, { data: { id: 1, sku: 'SKU-1' }, total: 1 })

    const result = await apiGet<{ data: { id: number }; total: number }>(
      '/api/products',
    )

    expect(result).toEqual({ data: { id: 1, sku: 'SKU-1' }, total: 1 })
  })

  it('resolves to undefined for a 204 response', async () => {
    const fetchMock = stubResponse(204, undefined)

    await expect(apiSend('DELETE', '/api/products/1')).resolves.toBeUndefined()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
