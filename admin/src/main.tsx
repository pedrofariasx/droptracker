import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { QueryCache, QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { Toaster } from 'sonner'
import { App } from './App'
import { APIError } from './services/api'
import appIcon from '../../assets/droptracker-app.svg'
import '@fontsource-variable/manrope'
import './style.css'

const favicon = document.createElement('link')
favicon.rel = 'icon'
favicon.type = 'image/svg+xml'
favicon.href = appIcon
document.head.append(favicon)

const cache = new QueryClient({
  defaultOptions: { queries: { staleTime: 15_000, retry: (n, e) => n < 1 && (!(e instanceof APIError) || e.status === 0 || e.status >= 500) } },
  queryCache: new QueryCache({ onError: (error, query) => {
    if (query.queryKey[0] !== 'session' && error instanceof APIError && error.status === 401) {
      cache.setQueryData(['session'], null)
      void cache.cancelQueries({ queryKey: ['admin'] }).then(() => cache.removeQueries({ queryKey: ['admin'] }))
    }
  } }),
})

createRoot(document.getElementById('root')!).render(<StrictMode><QueryClientProvider client={cache}><BrowserRouter basename="/admin"><App /><Toaster theme="dark" richColors position="bottom-right" /></BrowserRouter></QueryClientProvider></StrictMode>)
