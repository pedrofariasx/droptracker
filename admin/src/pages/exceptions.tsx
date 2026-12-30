import { AlertTriangle, Clock, MailX, RefreshCw, RotateCcw, WifiOff } from 'lucide-react'
import { Link } from 'react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { DataTable } from '../components/data-table'
import { Badge, Heading, LoadError, Loading, Refresh, ShipmentBadge } from '../components/shared'
import { Button } from '../components/ui/button'
import { useAdminQuery, useFilters, useWrite } from '../hooks/use-admin'
import { date } from '../lib/presentation'
import { api } from '../services/api'
import type { Admin, ExceptionItem, ExceptionKind, ExceptionsResponse } from '../services/api'

const kindMeta: Record<ExceptionKind, { label: string; tone: string }> = {
  delivery_issue: { label: 'Falha / Ocorrência', tone: 'red' },
  stale: { label: 'Sem movimentação', tone: 'amber' },
  provider_error: { label: 'Erro no provedor', tone: 'amber' },
  mail_failed: { label: 'E-mail falhou', tone: 'red' },
}

export default function Exceptions({ user }: { user: Admin }) {
  const { params, set } = useFilters()
  const kind = params.get('kind') ?? ''
  const staleDays = params.get('staleDays') ?? '7'
  const query = useAdminQuery<ExceptionsResponse>(`exceptions?${params}`, { interval: 60_000 })
  const refresh = useWrite((code: string) => api.write(`tracking/${encodeURIComponent(code)}/refresh`, 'POST'), 'Rastreamento atualizado.')
  const retryMail = useWrite((mailId: number) => api.write(`mail/${mailId}/retry`, 'POST'), 'Reenvio agendado na fila.')
  const editable = user.role !== 'viewer'
  const showCustomers = user.role !== 'viewer'

  const columns: ColumnDef<ExceptionItem>[] = [
    {
      header: 'Categoria',
      accessorKey: 'kind',
      cell: ({ row }) => {
        const meta = kindMeta[row.original.kind]
        return <Badge tone={meta.tone}>{meta.label}</Badge>
      },
    },
    {
      header: 'Código',
      accessorKey: 'code',
      cell: ({ row }) => (
        <Link className="table-link mono" to={`/rastreamentos/${encodeURIComponent(row.original.code)}`}>
          {row.original.code}
        </Link>
      ),
    },
    {
      header: 'Status',
      accessorKey: 'status',
      cell: ({ row }) => (row.original.status ? <ShipmentBadge status={row.original.status} /> : <span className="muted">Sem status</span>),
    },
    ...(showCustomers ? [{
      header: 'Cliente',
      accessorKey: 'customerName',
      cell: ({ row }) =>
        row.original.customerId && showCustomers ? (
          <Link className="table-link" to={`/clientes/${row.original.customerId}`}>
            {row.original.customerName || `Cliente #${row.original.customerId}`}
          </Link>
        ) : (
          <span className="muted">{row.original.customerName || 'Sem vínculo'}</span>
        ),
    } satisfies ColumnDef<ExceptionItem>] : []),
    {
      header: 'Detalhe',
      id: 'detail',
      cell: ({ row }) => {
        const it = row.original
        if (it.kind === 'mail_failed') return `Tentativas: ${it.attempts ?? 0}`
        if (it.kind === 'provider_error') return it.checkState === 'limited' ? 'Limite HTTP 429' : 'Provedor indisponível'
        if (it.kind === 'stale') return `Último evento: ${date(it.at)}`
        return `Atualizado em ${date(it.at)}`
      },
    },
    ...(editable
      ? [
          {
            header: 'Ações',
            id: 'actions',
            cell: ({ row }) => {
              const it = row.original
              return (
                <div className="toolbar">
                  {it.kind === 'mail_failed' && it.mailId ? (
                    <Button type="button" disabled={retryMail.isPending} onClick={() => retryMail.mutate(it.mailId!)}>
                      <RotateCcw size={14} /> Reenviar e-mail
                    </Button>
                  ) : (
                    <Button type="button" disabled={refresh.isPending} onClick={() => refresh.mutate(it.code)}>
                      <RefreshCw size={14} /> Atualizar no provedor
                    </Button>
                  )}
                </div>
              )
            },
          } satisfies ColumnDef<ExceptionItem>,
        ]
      : []),
  ]

  const counts = query.data?.counts
  const pageData = query.data
    ? { items: query.data.items, total: query.data.total, page: query.data.page, size: query.data.size }
    : null

  return (
    <>
      <Heading
        title="Caixa de exceções"
        subtitle="Entregas com falha, códigos parados, erros de consulta e avisos SMTP que exigem atenção."
      >
        <Refresh busy={query.isFetching} run={() => void query.refetch()} />
      </Heading>

      <div className="metric-grid">
        <button
          type="button"
          className="panel metric"
          style={{ textAlign: 'left', borderColor: kind === 'delivery_issue' ? 'var(--red)' : undefined }}
          onClick={() => set('kind', kind === 'delivery_issue' ? '' : 'delivery_issue')}
        >
          <div className="metric-top">
            <span>Falha / Ocorrência</span>
            <span className="metric-icon neutral"><AlertTriangle /></span>
          </div>
          <strong>{counts?.deliveryIssue ?? '–'}</strong>
          <span className="metric-detail">Status falha_na_entrega ou ocorrencia</span>
        </button>

        <button
          type="button"
          className="panel metric"
          style={{ textAlign: 'left', borderColor: kind === 'stale' ? 'var(--amber)' : undefined }}
          onClick={() => set('kind', kind === 'stale' ? '' : 'stale')}
        >
          <div className="metric-top">
            <span>Sem movimentação</span>
            <span className="metric-icon amber"><Clock /></span>
          </div>
          <strong>{counts?.stale ?? '–'}</strong>
          <span className="metric-detail">Ativos há {staleDays}+ dias sem avançar</span>
        </button>

        <button
          type="button"
          className="panel metric"
          style={{ textAlign: 'left', borderColor: kind === 'provider_error' ? 'var(--amber)' : undefined }}
          onClick={() => set('kind', kind === 'provider_error' ? '' : 'provider_error')}
        >
          <div className="metric-top">
            <span>Erro no provedor</span>
            <span className="metric-icon blue"><WifiOff /></span>
          </div>
          <strong>{counts?.providerError ?? '–'}</strong>
          <span className="metric-detail">Check em estado limited ou unavailable</span>
        </button>

        <button
          type="button"
          className="panel metric"
          style={{ textAlign: 'left', borderColor: kind === 'mail_failed' ? 'var(--red)' : undefined }}
          onClick={() => set('kind', kind === 'mail_failed' ? '' : 'mail_failed')}
        >
          <div className="metric-top">
            <span>E-mail falhou</span>
            <span className="metric-icon neutral"><MailX /></span>
          </div>
          <strong>{counts?.mailFailed ?? '–'}</strong>
          <span className="metric-detail">Avisos esgotados na fila SMTP</span>
        </button>
      </div>

      <section className="panel">
        <div className="filters">
          <select aria-label="Categoria de exceção" value={kind} onChange={(e) => set('kind', e.target.value)}>
            <option value="">Todas as categorias</option>
            <option value="delivery_issue">Falha / Ocorrência</option>
            <option value="stale">Sem movimentação</option>
            <option value="provider_error">Erro no provedor</option>
            <option value="mail_failed">E-mail falhou</option>
          </select>
          <select aria-label="Dias sem movimentação" value={staleDays} onChange={(e) => set('staleDays', e.target.value)}>
            <option value="3">Parado há 3+ dias</option>
            <option value="7">Parado há 7+ dias</option>
            <option value="14">Parado há 14+ dias</option>
            <option value="30">Parado há 30+ dias</option>
          </select>
        </div>
        {query.isPending ? (
          <Loading />
        ) : query.error ? (
          <LoadError error={query.error} retry={() => void query.refetch()} />
        ) : (
          pageData && (
            <DataTable
              data={pageData}
              columns={columns}
              change={(n) => set('page', String(n))}
              empty="Nenhuma exceção encontrada para os filtros selecionados."
            />
          )
        )}
      </section>
    </>
  )
}
