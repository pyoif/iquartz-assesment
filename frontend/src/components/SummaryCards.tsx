import type { Summary } from '../api/types'
import { formatIDR } from '../lib/format'

type SummaryCardsProps = {
  summary: Summary | undefined
  isLoading: boolean
  isError: boolean
  onRetry: () => void
}

export function SummaryCards({
  summary,
  isLoading,
  isError,
  onRetry,
}: SummaryCardsProps) {
  if (isError) {
    return (
      <div className="notice notice-error" role="alert">
        <span>Could not load the summary.</span>
        <button type="button" className="button button-small" onClick={onRetry}>
          Try again
        </button>
      </div>
    )
  }

  const placeholder = isLoading ? 'Loading' : '-'
  const cards = [
    {
      label: 'Total products',
      value: summary ? String(summary.total_products) : placeholder,
    },
    {
      label: 'Active products',
      value: summary ? String(summary.active_products) : placeholder,
    },
    {
      label: 'Total stock value',
      value: summary ? formatIDR(summary.total_stock_value) : placeholder,
    },
    {
      label: 'Low stock count',
      value: summary ? String(summary.low_stock_count) : placeholder,
    },
  ]

  return (
    <section className="summary-grid" aria-label="Inventory summary">
      {cards.map((card) => (
        <div className="summary-card" key={card.label}>
          <p className="summary-label">{card.label}</p>
          <p className="summary-value">{card.value}</p>
        </div>
      ))}
    </section>
  )
}
