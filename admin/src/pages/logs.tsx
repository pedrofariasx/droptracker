import type { ColumnDef } from '@tanstack/react-table'
import { DataTable } from '../components/data-table'
import { Badge, Heading, Loading, LoadError, Period, Refresh } from '../components/shared'
import { useAdminQuery, useFilters } from '../hooks/use-admin'
import { actionName, date, number } from '../lib/presentation'
import type { Log, Page } from '../services/api'

export const logColumns: ColumnDef<Log>[] = [
  { header: 'Data e hora', accessorKey: 'at', cell: ({ row }) => date(row.original.at) },
  { header: 'Evento', accessorKey: 'action', cell: ({ row }) => <strong>{actionName(row.original.action)}{row.original.target ? ` #${row.original.target}` : ''}</strong> },
  { header: 'Tipo', accessorKey: 'type', cell: ({ row }) => row.original.type === 'audit' ? 'Auditoria' : 'Requisição' },
  { header: 'Origem', accessorKey: 'origin', cell: ({ row }) => row.original.origin === 'public' ? 'API pública' : row.original.origin === 'automation' ? 'Monitoramento' : 'Painel' },
  { header: 'Responsável', accessorKey: 'actorId', cell: ({ row }) => row.original.actorId ? `Conta #${row.original.actorId}` : '—' },
  { header: 'HTTP', accessorKey: 'status', cell: ({ row }) => <Badge tone={row.original.status >= 500 ? 'red' : row.original.status >= 400 ? 'amber' : 'green'}>{row.original.status}</Badge> },
  { header: 'Latência', accessorKey: 'latency', cell: ({ row }) => row.original.latency == null ? '—' : `${number.format(row.original.latency)} ms` },
]

export default function Logs() {
  const { params, set } = useFilters()
  const query = useAdminQuery<Page<Log>>(`logs?${params}`)
  return <><Heading title="Logs e auditoria" subtitle="Consultas e eventos administrativos, sem corpos de requisição ou credenciais."><Refresh busy={query.isFetching} run={() => void query.refetch()} /></Heading><section className="panel"><div className="filters"><Period all value={params.get('days') ?? ''} onChange={(v) => set('days', v)} /><select aria-label="Tipo de evento" value={params.get('type') ?? ''} onChange={(e) => set('type', e.target.value)}><option value="">Todos os tipos</option><option value="request">Requisições</option><option value="audit">Auditoria</option><option value="error">Erros</option></select><select aria-label="Origem" value={params.get('origin') ?? ''} onChange={(e) => set('origin', e.target.value)}><option value="">Todas as origens</option><option value="admin">Painel</option><option value="public">API pública</option></select><select aria-label="Status HTTP" value={params.get('status') ?? ''} onChange={(e) => set('status', e.target.value)}><option value="">Qualquer HTTP</option>{[200, 201, 204, 400, 401, 405, 429, 502, 504].map((s) => <option key={s}>{s}</option>)}</select></div>
    {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : <DataTable data={query.data} columns={logColumns} change={(n) => set('page', String(n))} empty="Nenhum evento corresponde aos filtros selecionados." />}</section><p className="note">A saída do processo Go permanece nos logs do servidor. Esta área exibe apenas eventos estruturados coletados pelo DropTracker.</p></>
}
