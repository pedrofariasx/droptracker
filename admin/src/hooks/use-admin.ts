import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { api, APIError } from '../services/api'
import type { Admin } from '../services/api'

export function useAdminQuery<T>(path: string, options?: { interval?: number; enabled?: boolean }) {
  return useQuery({ queryKey: ['admin', path], queryFn: ({ signal }) => api.read<T>(path, signal), refetchInterval: options?.interval || false, enabled: options?.enabled })
}
export function useSession() {
  return useQuery({ queryKey: ['session'], queryFn: ({ signal }) => api.read<Admin>('session', signal), retry: false })
}
export function useWrite<Input, Output = void>(run: (value: Input) => Promise<Output>, success: string, after?: (result: Output) => void) {
  const cache = useQueryClient()
  return useMutation({ mutationFn: run, onSuccess: async (data) => { after?.(data); toast.success(success); await cache.invalidateQueries({ queryKey: ['admin'] }) },
    onError: (err) => { if (err instanceof APIError && err.status === 401) void cache.invalidateQueries({ queryKey: ['session'] }); toast.error(err.message) },
  })
}
export function useFilters() {
  const [params, setParams] = useSearchParams()
  function set(key: string, value: string, replace = false) {
    setParams((previous) => { const next = new URLSearchParams(previous); if (value) next.set(key, value); else next.delete(key); if (key !== 'page') next.delete('page'); return next }, { replace })
  }
  return { params, set }
}
export function useSearch(value: string, commit: (q: string) => void) {
  const [edit, setEdit] = useState({ basis: value, input: value })
  const input = edit.basis === value ? edit.input : value
  useEffect(() => {
    if (input.trim() === value) return
    const timer = window.setTimeout(() => commit(input.trim()), 320)
    return () => window.clearTimeout(timer)
  }, [input, value, commit])
  return { value: input, onChange: (e: React.ChangeEvent<HTMLInputElement>) => setEdit({ basis: value, input: e.target.value }) }
}
