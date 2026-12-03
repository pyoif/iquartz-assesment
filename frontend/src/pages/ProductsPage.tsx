import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import {
  createProduct,
  deleteProduct,
  fetchProducts,
  fetchSummary,
  type ProductFilter,
} from '../api/products'
import type { Product } from '../api/types'
import { AdjustStockModal } from '../components/AdjustStockModal'
import { SummaryCards } from '../components/SummaryCards'
import { Badge, EmptyState, ErrorState, LoadingState } from '../components/States'
import { useDebounce } from '../hooks/useDebounce'
import { errorDetails, isApiError } from '../lib/errors'
import { formatIDR, relativeTime } from '../lib/format'

const PAGE_LIMIT = 20

const filters: Array<{ value: ProductFilter; label: string }> = [
  { value: 'all', label: 'All' },
  { value: 'active', label: 'Active' },
  { value: 'inactive', label: 'Inactive' },
  { value: 'low', label: 'Low stock' },
]

type Notice = {
  tone: 'success' | 'error'
  text: string
}

type CreateProductFormProps = {
  onCreated: (message: string) => void
}

function CreateProductForm({ onCreated }: CreateProductFormProps) {
  const queryClient = useQueryClient()
  const [sku, setSku] = useState('')
  const [name, setName] = useState('')
  const [price, setPrice] = useState('')
  const [details, setDetails] = useState<string[]>([])

  const mutation = useMutation({
    mutationFn: createProduct,
    onSuccess: (product) => {
      setSku('')
      setName('')
      setPrice('')
      setDetails([])
      void queryClient.invalidateQueries({ queryKey: ['products'] })
      void queryClient.invalidateQueries({ queryKey: ['summary'] })
      onCreated(`Created ${product.sku}.`)
    },
    onError: (error) => {
      if (isApiError(error, 409, 'DUPLICATE_SKU')) {
        setDetails(['A product with this SKU already exists.'])
        return
      }

      setDetails(errorDetails(error, 'Could not create the product.'))
    },
  })

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()

    const nextDetails: string[] = []
    if (sku.trim() === '') {
      nextDetails.push('sku is required')
    }
    if (name.trim() === '') {
      nextDetails.push('name is required')
    }
    if (price.trim() === '') {
      nextDetails.push('price is required')
    } else if (!/^\d+$/.test(price.trim())) {
      nextDetails.push('price must be an integer')
    }

    setDetails(nextDetails)
    if (nextDetails.length > 0) {
      return
    }

    mutation.mutate({
      sku: sku.trim(),
      name: name.trim(),
      price: Number(price.trim()),
    })
  }

  return (
    <section className="panel">
      <h2>Add product</h2>
      <form className="inline-form" onSubmit={handleSubmit} noValidate>
        <div className="field">
          <label htmlFor="new-sku">SKU</label>
          <input
            id="new-sku"
            value={sku}
            onChange={(event) => setSku(event.target.value)}
            autoComplete="off"
          />
        </div>
        <div className="field">
          <label htmlFor="new-name">Name</label>
          <input
            id="new-name"
            value={name}
            onChange={(event) => setName(event.target.value)}
          />
        </div>
        <div className="field field-narrow">
          <label htmlFor="new-price">Price (Rp)</label>
          <input
            id="new-price"
            value={price}
            inputMode="numeric"
            onChange={(event) => setPrice(event.target.value)}
          />
        </div>
        <button
          type="submit"
          className="button button-primary"
          disabled={mutation.isPending}
        >
          {mutation.isPending ? 'Saving...' : 'Add product'}
        </button>
      </form>
      {details.length > 0 ? (
        <ul className="messages" role="alert">
          {details.map((detail) => (
            <li key={detail}>{detail}</li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

export function ProductsPage() {
  const queryClient = useQueryClient()
  const [search, setSearch] = useState('')
  const [filter, setFilter] = useState<ProductFilter>('all')
  const [page, setPage] = useState(1)
  const [notice, setNotice] = useState<Notice | null>(null)
  const [adjustProduct, setAdjustProduct] = useState<Product | null>(null)
  const [pendingDeletes, setPendingDeletes] = useState<Set<number>>(new Set())

  // Wait for typing to pause so the list does not refetch on every keypress.
  const debouncedSearch = useDebounce(search, 300)

  const summaryQuery = useQuery({
    queryKey: ['summary'],
    queryFn: fetchSummary,
    retry: false,
  })

  const productsQuery = useQuery({
    queryKey: ['products', { search: debouncedSearch, filter, page }],
    queryFn: () =>
      fetchProducts({
        search: debouncedSearch,
        filter,
        page,
        limit: PAGE_LIMIT,
      }),
    retry: false,
  })

  const deleteMutation = useMutation({
    mutationFn: deleteProduct,
    onMutate: (id) => {
      setPendingDeletes((current) => new Set(current).add(id))
    },
    onSuccess: () => {
      setNotice({ tone: 'success', text: 'Product deleted.' })
      if ((productsQuery.data?.data.length ?? 0) === 1 && page > 1) {
        setPage(page - 1)
      }
      void queryClient.invalidateQueries({ queryKey: ['products'] })
      void queryClient.invalidateQueries({ queryKey: ['summary'] })
    },
    onError: (error) => {
      if (isApiError(error, 409, 'PRODUCT_HAS_HISTORY')) {
        setNotice({
          tone: 'error',
          text: 'This product has stock history and cannot be deleted.',
        })
        return
      }

      setNotice({ tone: 'error', text: 'Could not delete the product.' })
    },
    onSettled: (_data, _error, id) => {
      setPendingDeletes((current) => {
        const next = new Set(current)
        next.delete(id)
        return next
      })
    },
  })

  function handleDelete(product: Product) {
    const confirmed = window.confirm(
      `Delete ${product.name} (${product.sku})? This cannot be undone.`,
    )
    if (!confirmed) {
      return
    }

    setNotice(null)
    deleteMutation.mutate(product.id)
  }

  const products = productsQuery.data?.data ?? []
  const total = productsQuery.data?.total ?? 0
  const currentPage = productsQuery.data?.page ?? page
  const totalPages = Math.max(1, Math.ceil(total / PAGE_LIMIT))
  const hasFilters = debouncedSearch.trim() !== '' || filter !== 'all'

  function clearFilters() {
    setSearch('')
    setFilter('all')
    setPage(1)
  }

  let emptyMessage = 'No products yet. Add one with the form above.'
  if (debouncedSearch.trim() !== '') {
    emptyMessage = 'No products match your search.'
  } else if (filter !== 'all') {
    emptyMessage = 'No products match this filter.'
  }

  return (
    <main className="page">
      <header className="page-header">
        <div>
          <h1>Products</h1>
          <p className="page-subtitle">Manage products and their stock.</p>
        </div>
        <Link className="button button-primary" to="/orders/new">
          New order
        </Link>
      </header>

      <SummaryCards
        summary={summaryQuery.data}
        isLoading={summaryQuery.isPending}
        isError={summaryQuery.isError}
        onRetry={() => {
          void summaryQuery.refetch()
        }}
      />

      <CreateProductForm
        onCreated={(message) => setNotice({ tone: 'success', text: message })}
      />

      {notice ? (
        <div
          className={`notice notice-${notice.tone}`}
          role={notice.tone === 'error' ? 'alert' : 'status'}
        >
          {notice.text}
        </div>
      ) : null}

      <section className="panel">
        <div className="list-toolbar">
          <div className="field search-field">
            <label htmlFor="product-search">Search</label>
            <input
              id="product-search"
              type="search"
              value={search}
              placeholder="Search by SKU or name"
              onChange={(event) => {
                setSearch(event.target.value)
                setPage(1)
              }}
            />
          </div>
          <div className="tabs" role="group" aria-label="Product filters">
            {filters.map((option) => (
              <button
                key={option.value}
                type="button"
                className="tab"
                aria-pressed={filter === option.value}
                onClick={() => {
                  setFilter(option.value)
                  setPage(1)
                }}
              >
                {option.label}
              </button>
            ))}
          </div>
        </div>

        {productsQuery.isPending ? (
          <LoadingState message="Loading products..." />
        ) : productsQuery.isError ? (
          <ErrorState
            message="Could not load products."
            onRetry={() => {
              void productsQuery.refetch()
            }}
          />
        ) : products.length === 0 ? (
          <EmptyState
            message={emptyMessage}
            actionLabel={hasFilters ? 'Clear filters' : undefined}
            onAction={hasFilters ? clearFilters : undefined}
          />
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th scope="col">SKU</th>
                  <th scope="col">Name</th>
                  <th scope="col" className="numeric">
                    Price
                  </th>
                  <th scope="col" className="numeric">
                    Stock
                  </th>
                  <th scope="col">Status</th>
                  <th scope="col">Last movement</th>
                  <th scope="col">Actions</th>
                </tr>
              </thead>
              <tbody>
                {products.map((product) => (
                  <tr key={product.id}>
                    <td className="mono">{product.sku}</td>
                    <td>{product.name}</td>
                    <td className="numeric">{formatIDR(product.price)}</td>
                    <td className="numeric">
                      <span>{product.stock}</span>
                      {product.stock <= 10 ? (
                        <span className="stock-low">Low stock</span>
                      ) : null}
                    </td>
                    <td>
                      <Badge tone={product.is_active ? 'positive' : 'neutral'}>
                        {product.is_active ? 'Active' : 'Inactive'}
                      </Badge>
                    </td>
                    <td>{relativeTime(product.last_movement_at)}</td>
                    <td>
                      <div className="row-actions">
                        <button
                          type="button"
                          className="button button-small"
                          disabled={pendingDeletes.has(product.id)}
                          onClick={() => setAdjustProduct(product)}
                        >
                          Adjust stock
                        </button>
                        <button
                          type="button"
                          className="button button-small button-danger"
                          disabled={pendingDeletes.has(product.id)}
                          onClick={() => handleDelete(product)}
                        >
                          Delete
                        </button>
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}

        {productsQuery.data && total > 0 ? (
          <div className="pagination">
            <span>
              Page {currentPage} of {totalPages} ({total} products)
            </span>
            <button
              type="button"
              className="button button-small"
              disabled={currentPage <= 1}
              onClick={() => setPage(Math.max(1, currentPage - 1))}
            >
              Previous
            </button>
            <button
              type="button"
              className="button button-small"
              disabled={currentPage >= totalPages}
              onClick={() => setPage(currentPage + 1)}
            >
              Next
            </button>
          </div>
        ) : null}
      </section>

      {adjustProduct ? (
        <AdjustStockModal
          product={adjustProduct}
          onClose={() => setAdjustProduct(null)}
        />
      ) : null}
    </main>
  )
}
