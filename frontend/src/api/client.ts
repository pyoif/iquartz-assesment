import type { ApiError } from './types'

export class ApiRequestError extends Error {
  status: number
  error: ApiError

  constructor(status: number, error: ApiError) {
    super(error.code)
    this.name = 'ApiRequestError'
    this.status = status
    this.error = error
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function parseJson(text: string): unknown {
  if (text.length === 0) {
    return undefined
  }

  try {
    return JSON.parse(text)
  } catch {
    return undefined
  }
}

function readError(status: number, body: unknown): ApiError {
  if (
    isRecord(body) &&
    isRecord(body.error) &&
    typeof body.error.code === 'string'
  ) {
    const error: ApiError = { code: body.error.code }

    if (typeof body.error.sku === 'string') {
      error.sku = body.error.sku
    }
    if (typeof body.error.available === 'number') {
      error.available = body.error.available
    }
    if (Array.isArray(body.error.details)) {
      error.details = body.error.details.filter(
        (detail): detail is string => typeof detail === 'string',
      )
    }

    return error
  }

  return {
    code: 'HTTP_ERROR',
    details: [`Request failed with status ${status}`],
  }
}

async function request<T>(
  method: string,
  path: string,
  body?: unknown,
  idempotencyKey?: string,
): Promise<T> {
  const headers = new Headers({ Accept: 'application/json' })

  if (body !== undefined) {
    headers.set('Content-Type', 'application/json')
  }
  if (idempotencyKey !== undefined && idempotencyKey !== '') {
    headers.set('Idempotency-Key', idempotencyKey)
  }

  const response = await fetch(path, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const payload = parseJson(await response.text())

  if (!response.ok) {
    throw new ApiRequestError(response.status, readError(response.status, payload))
  }

  return payload as T
}

export function apiGet<T>(path: string): Promise<T> {
  return request<T>('GET', path)
}

export function apiSend<T>(
  method: string,
  path: string,
  body?: unknown,
  idempotencyKey?: string,
): Promise<T> {
  return request<T>(method, path, body, idempotencyKey)
}
