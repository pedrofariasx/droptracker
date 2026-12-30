import { useState } from 'react'
import { ArrowUpRight, PackageSearch, RefreshCw, Search } from 'lucide-react'
import { Link, useLocation, useNavigate, useParams } from 'react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { DataTable } from '../components/data-table'
import { PublicLinksPanel } from '../components/public-links'
import { Empty, Heading, Loading, LoadError, Modal, Period, Refresh, ShipmentBadge } from '../components/shared'
import { Button } from '../components/ui/button'
import { useAdminQuery, useFilters, useSearch, useWrite } from '../hooks/use-admin'
import { date, statuses } from '../lib/presentation'
import { api } from '../services/api'
import type { Admin, Page, Shipment, ShipmentDetail } from '../services/api'

export default function Tracking({ user }: { user: Admin }) {
  const { code } = useParams()
  return code ? <Detail key={code} code={code} editable={user.role !== 'viewer'} /> : <List editable={user.role !== 'viewer'} />
}

const columns: ColumnDef<Shipment>[] = [
  { header: 'Código', accessorKey: 'code', cell: ({ row }) => <Link className="table-link mono" to={{ pathname: row.original.code, search: window.location.search }}>{row.original.code}<ArrowUpRight size={14} /></Link> },
  { header: 'Status', accessorKey: 'status', cell: ({ row }) => <ShipmentBadge status={row.original.status} /> },
  { header: 'Primeira consulta', accessorKey: 'firstSeen', cell: ({ row }) => date(row.original.firstSeen) },
  { header: 'Última atualização', accessorKey: 'updated', cell: ({ row }) => date(row.original.updated) },
]

function List({ editable }: { editable: boolean }) {
  const { params, set } = useFilters()
  const input = useSearch(params.get('q') ?? '', (v) => set('q', v, true))
  const query = useAdminQuery<Page<Shipment>>(`tracking?${params}`)
  const [show, setShow] = useState(false)
  const [code, setCode] = useState('')
  const navigate = useNavigate()
  const lookup = useWrite<string, ShipmentDetail>((value) => api.write(`tracking/${encodeURIComponent(value)}/refresh`, 'POST'), 'Rastreamento consultado.', (detail) => { setShow(false); void navigate(detail.summary.codigo) })
  return <><Heading title="Rastreamentos" subtitle="Consulte os códigos observados nesta instalação e acompanhe seus eventos."><Refresh busy={query.isFetching} run={() => void query.refetch()} />{editable && <Button variant="default" onClick={() => { lookup.reset(); setCode(''); setShow(true) }}><PackageSearch size={17} /> Consultar código</Button>}</Heading>
    <section className="panel"><div className="filters"><label className="search"><Search size={16} /><input aria-label="Pesquisar código" placeholder="Pesquisar código de rastreamento" maxLength={50} {...input} /></label><select aria-label="Status do rastreamento" value={params.get('status') ?? ''} onChange={(e) => set('status', e.target.value)}><option value="">Todos os status</option>{Object.entries(statuses).map(([key, info]) => <option key={key} value={key}>{info.label}</option>)}</select><Period all value={params.get('days') ?? ''} onChange={(v) => set('days', v)} /><select aria-label="Ordenação" value={params.get('sort') ?? ''} onChange={(e) => set('sort', e.target.value)}><option value="">Mais recentes</option><option value="oldest">Mais antigos</option><option value="code">Código (A–Z)</option></select></div>
      {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : <DataTable data={query.data} columns={columns} change={(n) => set('page', String(n))} empty="Tente mudar os filtros ou consulte um novo código." />}</section>
    {show && <Modal title="Consultar rastreamento" onClose={() => { if (!lookup.isPending) setShow(false) }}><form className="form-stack" onSubmit={(e) => { e.preventDefault(); lookup.mutate(code.trim().toUpperCase()) }}><p>Consulta o provedor e registra o resultado nesta instalação.</p><label htmlFor="code">Código</label><input autoFocus id="code" value={code} onChange={(e) => setCode(e.target.value)} required pattern={'[A-Za-z0-9][A-Za-z0-9\\-]{4,49}'} maxLength={50} />{lookup.error && <p className="field-error" role="alert">{lookup.error.message}</p>}<Button variant="default" type="submit" disabled={lookup.isPending}>{lookup.isPending ? 'Consultando…' : 'Consultar'}</Button></form></Modal>}
  </>
}

function Detail({ code, editable }: { code: string; editable: boolean }) {
  const { search } = useLocation()
  const path = `tracking/${encodeURIComponent(code)}`
  const query = useAdminQuery<ShipmentDetail>(path)
  const refresh = useWrite(() => api.write(`${path}/refresh`, 'POST'), 'Rastreamento atualizado.')
  const data = query.data
  return <><Heading title={code} subtitle="Último resumo armazenado e histórico de eventos do provedor." back={`/rastreamentos${search}`}>{editable && <Button variant="default" disabled={refresh.isPending} onClick={() => refresh.mutate(undefined)}><RefreshCw className={refresh.isPending ? 'spin' : undefined} size={16} /> Atualizar no provedor</Button>}</Heading>
    {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : data && <>
      <section className="panel"><div className="panel-head"><div><h2>Resumo</h2><p>{data.summary.descricao_status || 'Estado registrado'}</p></div><ShipmentBadge status={data.summary.status} /></div><dl className="facts"><div><dt>Atualizado em</dt><dd>{date(data.updated)}</dd></div><div><dt>Origem</dt><dd>{data.summary.origem ?? 'Não informada'}</dd></div><div><dt>Destino</dt><dd>{data.summary.destino ?? 'Não informado'}</dd></div><div><dt>Transportadora</dt><dd>{data.summary.transportadora_destino ?? 'Não informada'}</dd></div></dl></section>
      <PublicLinksPanel code={code} editable={editable} />
      <section className="panel"><div className="panel-head"><div><h2>Histórico de eventos</h2><p>{data.summary.total_eventos} eventos</p></div></div>{data.summary.eventos.length ? <ol className="timeline">{data.summary.eventos.map((event, i) => <li key={`${event.data_hora}-${i}`}><time dateTime={event.data_hora ?? undefined}>{date(event.data_hora)}</time><strong>{event.descricao || 'Status atualizado'}</strong>{event.codigo_evento && <small className="mono">{event.codigo_evento}</small>}</li>)}</ol> : <Empty title="Nenhum evento informado" text="O provedor ainda não registrou eventos para este código." />}</section>
    </>}</>
}
