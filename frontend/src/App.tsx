import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrowserRouter, Route, Routes } from 'react-router-dom'
import { ProductsPage } from './pages/ProductsPage'

const queryClient = new QueryClient()

type PlaceholderProps = {
  title: string
  description: string
}

function Placeholder({ title, description }: PlaceholderProps) {
  return (
    <main className="page">
      <h1>{title}</h1>
      <p>{description}</p>
    </main>
  )
}

function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        <Routes>
          <Route path="/" element={<ProductsPage />} />
          <Route
            path="/orders/new"
            element={
              <Placeholder
                title="New order"
                description="Order form placeholder."
              />
            }
          />
          <Route
            path="/orders/:id"
            element={
              <Placeholder
                title="Order details"
                description="Order detail placeholder."
              />
            }
          />
        </Routes>
      </BrowserRouter>
    </QueryClientProvider>
  )
}

export default App
