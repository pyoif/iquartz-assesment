import { ApiRequestError } from '../api/client'

export function isApiError(
  error: unknown,
  status: number,
  code?: string,
): error is ApiRequestError {
  return (
    error instanceof ApiRequestError &&
    error.status === status &&
    (code === undefined || error.error.code === code)
  )
}

export function errorDetails(error: unknown, fallback: string): string[] {
  if (error instanceof ApiRequestError) {
    if (error.error.details && error.error.details.length > 0) {
      return error.error.details
    }
  }

  return [fallback]
}
