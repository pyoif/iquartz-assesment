export type OrderInputItem = {
  sku: string
  qty: number
}

const MAX_QTY = 2147483647

export function validateCustomer(customer: string): string[] {
  return customer.trim() === '' ? ['customer is required'] : []
}

// Mirrors the backend validation messages so the form can fail before a request.
export function validateOrderInput(items: OrderInputItem[]): string[] {
  if (items.length === 0) {
    return ['items are required']
  }

  const details: string[] = []
  const seen = new Set<string>()

  for (const item of items) {
    const sku = item.sku.trim()

    if (sku === '') {
      details.push('sku is required')
      continue
    }
    if (seen.has(sku)) {
      details.push(`duplicate sku: ${sku}`)
      continue
    }
    seen.add(sku)

    if (Number.isNaN(item.qty)) {
      details.push(`qty is required for sku: ${sku}`)
      continue
    }
    if (!Number.isInteger(item.qty)) {
      details.push(`qty must be an integer for sku: ${sku}`)
      continue
    }
    if (item.qty < 1) {
      details.push(`qty must be greater than 0 for sku: ${sku}`)
      continue
    }
    if (item.qty > MAX_QTY) {
      details.push(`qty too large for sku: ${sku}`)
    }
  }

  return details
}
