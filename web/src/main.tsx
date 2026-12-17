import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { RouterProvider } from '@tanstack/react-router'
import { QueryClientProvider } from '@tanstack/react-query'
import { queryClient } from './app/query-client'
import { router } from './app/router'
import './styles/app.css'

/** По умолчанию работаем с настоящим API; моки MSW только в dev при VITE_ENABLE_MSW=1. */
async function enableMocking(): Promise<void> {
  if (!import.meta.env.DEV || import.meta.env.VITE_ENABLE_MSW !== '1') return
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
