import { describe, expect, it } from 'vitest'
import { formatIDR, relativeTime } from './format'

describe('formatIDR', () => {
  it('formats zero', () => {
    expect(formatIDR(0)).toBe('Rp 0')
  })

  it('groups thousands with dots', () => {
    expect(formatIDR(1234567)).toBe('Rp 1.234.567')
  })

  it('handles millions', () => {
    expect(formatIDR(2500000000)).toBe('Rp 2.500.000.000')
  })

  it('keeps small amounts unchanged', () => {
    expect(formatIDR(999)).toBe('Rp 999')
  })

  it('returns a dash for non-finite input', () => {
    expect(formatIDR(Number.NaN)).toBe('-')
  })
})

describe('relativeTime', () => {
  const now = Date.parse('2026-12-03T12:00:00Z')

  it('shows just now under a minute', () => {
    expect(relativeTime('2026-12-03T11:59:30Z', now)).toBe('just now')
  })

  it('shows minutes', () => {
    expect(relativeTime('2026-12-03T11:55:00Z', now)).toBe('5m ago')
  })

  it('shows hours', () => {
    expect(relativeTime('2026-12-03T09:00:00Z', now)).toBe('3h ago')
  })

  it('shows days', () => {
    expect(relativeTime('2026-12-01T12:00:00Z', now)).toBe('2d ago')
  })

  it('returns a dash for null', () => {
    expect(relativeTime(null, now)).toBe('-')
  })

  it('returns a dash for an invalid date', () => {
    expect(relativeTime('not a date', now)).toBe('-')
  })
})
