import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RouterProvider } from '@tanstack/react-router'
import { QueryClientProvider } from '@tanstack/react-query'
import { queryClient } from './app/query-client'
import { router } from './app/router'
import './styles/app.css'

/** Моки MSW только в dev и пока бэкенд не готов: VITE_ENABLE_MSW=0 выключает. */
async function enableMocking(): Promise<void> {
  if (!import.meta.env.DEV || import.meta.env.VITE_ENABLE_MSW === '0') return
  const { worker } = await import('./api/msw/browser')
  await worker.start()
}

const rootElement = document.getElementById('root')
if (!rootElement) throw new Error('Не найден #root')

void enableMocking().then(() => {
  createRoot(rootElement).render(
    <StrictMode>
      <QueryClientProvider client={queryClient}>
        <RouterProvider router={router} />
      </QueryClientProvider>
    </StrictMode>,
  )
})
