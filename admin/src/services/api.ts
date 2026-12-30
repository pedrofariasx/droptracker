export type Role = 'owner' | 'operator' | 'viewer'
export type Admin = { id: number; name: string; email: string; role: Role; active: boolean }
export type Page<T> = { items: T[]; total: number; page: number; size: number }
export type Shipment = { code: string; status: string; firstSeen: number; updated: number }
export type ShipmentDetail = { updated: number; summary: { codigo: string; status: string; descricao_status?: string; origem?: string; destino?: string; transportadora_destino?: string; total_eventos: number; eventos: { data_hora: string | null; descricao?: string; codigo_evento?: string }[] } }
export type Customer = { id: number; name: string; email: string; store: string; active: boolean; created: number }
export type Log = { id: number; at: number; type: string; origin: string; action: string; status: number; target: number; actorId: number; latency: number | null }
export type CustomerDetail = { customer: Customer; activity: Log[] }
export type CustomerTracking = {
  smtpConfigured: boolean
  intervalSeconds: number
  watches: { id: number; code: string; enabled: boolean; status: string; lastCheck: number; checkState: string; link?: Pick<PublicLink, 'id' | 'url' | 'active'> }[]
  messages: { id: number; code: string; status: string; state: string; attempts: number; created: number }[]
}
export type PublicLink = {
  id: number
  code: string
  watchId: number | null
  storeName: string
  createdAt: number
  expiresAt: number
  revokedAt: number | null
  active: boolean
  url?: string
}
export type ImportRow = {
  line: number
  email: string
  name: string
  store: string
  code: string
  status: 'valid' | 'already_linked' | 'duplicate_in_file' | 'error'
  error?: string
}
export type ImportPreview = {
  totalRows: number
  validRows: number
  errorRows: number
  newCustomers: number
  newWatches: number
  alreadyLinked: number
  rows: ImportRow[]
}
export type ImportCommitResult = {
  createdCustomers: number
  createdWatches: number
  skipped: number
}
export type ExceptionKind = 'delivery_issue' | 'stale' | 'provider_error' | 'mail_failed'
export type ExceptionItem = {
  kind: ExceptionKind
  code: string
  status: string
  customerId?: number
  customerName?: string
  watchId?: number
  mailId?: number
  checkState?: string
  attempts?: number
  at: number
}
export type ExceptionsResponse = {
  counts: { deliveryIssue: number; stale: number; providerError: number; mailFailed: number }
  items: ExceptionItem[]
  total: number
  page: number
  size: number
}
export type Settings = {
  refresh: number
  mode: string
  locale: string
  timeout: number
  provider: string
  retention: number
  storeName: string
  autoPublicLink: boolean
  smtpConfigured: boolean
  publicBaseUrlConfigured: boolean
  publicBaseUrl: string
}
export type ChartDay = { day: string; tracked: number; requests: number; errors: number; latency: number | null }
export type Overview = { series: ChartDay[]; statuses: { status: string; count: number }[]; requests: number; errors: number; rateLimits: number; integrationErrors: number; latency: number | null; lastProviderAt: number | null; lastProviderStatus: number | null; dropped: number }

export class APIError extends Error {
  readonly status: number
  constructor(status: number, message: string) { super(message); this.name = 'APIError'; this.status = status }
}

export const api = {
  async read<T>(path: string, signal?: AbortSignal): Promise<T> { return request<T>(path, { signal }) },
  async write<T = void>(path: string, method: 'POST' | 'PATCH' | 'DELETE', value?: object): Promise<T> {
    return request<T>(path, { method, ...(value ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(value) } : {}) })
  },
}

async function request<T>(path: string, init: RequestInit): Promise<T> {
  let res: Response
  try { res = await fetch(`/admin/api/${path}`, { ...init, credentials: 'same-origin', cache: 'no-store' }) }
  catch (error) { if (init.signal?.aborted) throw error; throw new APIError(0, 'Não foi possível conectar ao DropTracker.') }
  if (res.status === 204) return undefined as T
  const value = await res.json().catch(() => null)
  if (!res.ok) throw new APIError(res.status, typeof value?.erro === 'string' ? value.erro : 'O painel não recebeu uma resposta válida.')
  if (value === null) throw new APIError(res.status, 'O painel não recebeu uma resposta válida.')
  return value as T
}
