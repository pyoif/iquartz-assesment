import { describe, expect, it } from 'vitest'
import { validateCustomer, validateOrderInput } from './orderRules'

describe('validateOrderInput', () => {
  it('requires at least one item', () => {
    expect(validateOrderInput([])).toEqual(['items are required'])
  })

  it('rejects a quantity of zero', () => {
    expect(validateOrderInput([{ sku: 'SKU-1', qty: 0 }])).toEqual([
      'qty must be greater than 0 for sku: SKU-1',
    ])
  })

  it('rejects a negative quantity', () => {
    expect(validateOrderInput([{ sku: 'SKU-1', qty: -2 }])).toEqual([
      'qty must be greater than 0 for sku: SKU-1',
    ])
  })

  it('rejects a non-integer quantity', () => {
    expect(validateOrderInput([{ sku: 'SKU-1', qty: 1.5 }])).toEqual([
      'qty must be an integer for sku: SKU-1',
    ])
  })

  it('rejects duplicate skus', () => {
    expect(
      validateOrderInput([
        { sku: 'SKU-1', qty: 1 },
        { sku: 'SKU-1', qty: 2 },
      ]),
    ).toEqual(['duplicate sku: SKU-1'])
  })

  it('rejects empty rows', () => {
    expect(validateOrderInput([{ sku: '', qty: Number.NaN }])).toEqual([
      'sku is required',
    ])
  })

  it('does not reject an unknown sku on the client', () => {
    // The client has no catalog rule for unknown skus, so the backend returns a 400.
    expect(validateOrderInput([{ sku: 'NOT-IN-LIST', qty: 1 }])).toEqual([])
  })

  it('accepts a valid item list', () => {
    expect(
      validateOrderInput([
        { sku: 'SKU-1', qty: 2 },
        { sku: 'SKU-2', qty: 1 },
      ]),
    ).toEqual([])
  })
})

describe('validateCustomer', () => {
  it('requires a customer name', () => {
    expect(validateCustomer('   ')).toEqual(['customer is required'])
  })

  it('accepts a customer name', () => {
    expect(validateCustomer('Dewi')).toEqual([])
  })
})
