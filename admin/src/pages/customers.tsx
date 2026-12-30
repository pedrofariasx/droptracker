import { useState } from 'react'
import { ArrowUpRight, FileSpreadsheet, Search, UserPlus } from 'lucide-react'
import { Link, useLocation, useParams } from 'react-router'
import type { ColumnDef } from '@tanstack/react-table'
import { CustomerForm } from '../components/account-form'
import { CustomerTrackingPanel } from '../components/customer-tracking'
import { DataTable } from '../components/data-table'
import { ImportCsvModal } from '../components/import-csv-modal'
import { Badge, Heading, Loading, LoadError, Modal, Refresh } from '../components/shared'
import { Button } from '../components/ui/button'
import { useAdminQuery, useFilters, useSearch, useWrite } from '../hooks/use-admin'
import { actionName, date } from '../lib/presentation'
import { api } from '../services/api'
import type { Customer, CustomerDetail, Page } from '../services/api'

export default function Customers() { const { id } = useParams(); return id ? <Detail id={id} key={id} /> : <List /> }

function State({ active }: { active: boolean }) { return <Badge tone={active ? 'green' : 'neutral'}>{active ? 'Ativa' : 'Inativa'}</Badge> }

const columns: ColumnDef<Customer>[] = [
  { header: 'Cliente', accessorKey: 'name', cell: ({ row }) => <Link className="table-link" to={{ pathname: String(row.original.id), search: window.location.search }}>{row.original.name}<ArrowUpRight size={14} /></Link> },
  { header: 'E-mail', accessorKey: 'email' }, { header: 'Loja', accessorKey: 'store', cell: ({ row }) => row.original.store || 'Não informada' },
  { header: 'Conta', accessorKey: 'active', cell: ({ row }) => <State active={row.original.active} /> }, { header: 'Cadastro', accessorKey: 'created', cell: ({ row }) => date(row.original.created) },
]

function List() {
  const { params, set } = useFilters()
  const input = useSearch(params.get('q') ?? '', (v) => set('q', v, true))
  const query = useAdminQuery<Page<Customer>>(`customers?${params}`)
  const [show, setShow] = useState(false)
  const [showImport, setShowImport] = useState(false)
  const create = useWrite((v: { name: string; email: string; store: string }) => api.write('customers', 'POST', v), 'Cliente cadastrado.', () => setShow(false))
  return <>
    <Heading title="Clientes e contas" subtitle="Cadastre clientes, vincule entregas e acompanhe os avisos por e-mail.">
      <Refresh busy={query.isFetching} run={() => void query.refetch()} />
      <Button type="button" onClick={() => setShowImport(true)}><FileSpreadsheet size={17} /> Importar CSV</Button>
      <Button variant="default" onClick={() => { create.reset(); setShow(true) }}><UserPlus size={17} /> Novo cliente</Button>
    </Heading>
    <section className="panel"><div className="filters"><label className="search"><Search size={17} /><input aria-label="Pesquisar clientes" placeholder="Pesquisar nome, e-mail ou loja" maxLength={254} {...input} /></label></div>
      {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : <DataTable columns={columns} data={query.data} change={(n) => set('page', String(n))} empty="Cadastre um cliente ou altere sua pesquisa." />}
    </section>
    <p className="note">O cadastro não concede acesso à API. Abra um cliente para vincular códigos e gerenciar avisos.</p>
    {show && <Modal title="Cadastrar cliente" onClose={() => { if (!create.isPending) setShow(false) }}><CustomerForm busy={create.isPending} save={create.mutate} />{create.error && <p className="field-error" role="alert">{create.error.message}</p>}</Modal>}
    {showImport && <ImportCsvModal onClose={() => setShowImport(false)} />}
  </>
}

function Detail({ id }: { id: string }) {
  const { search } = useLocation()
  const query = useAdminQuery<CustomerDetail>(`customers/${encodeURIComponent(id)}`)
  const [confirm, setConfirm] = useState<boolean | null>(null)
  const toggle = useWrite((active: boolean) => api.write(`customers/${encodeURIComponent(id)}`, 'PATCH', { active }), 'Status do cliente atualizado.', () => setConfirm(null))
  const data = query.data
  return <><Heading title={data?.customer.name ?? 'Detalhes do cliente'} subtitle="Dados cadastrais e alterações administrativas." back={`/clientes${search}`}>{data && <Button variant={data.customer.active ? 'danger' : 'default'} onClick={() => setConfirm(!data.customer.active)}>{data.customer.active ? 'Desativar cliente' : 'Ativar cliente'}</Button>}</Heading>
    {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : data && <><section className="panel"><div className="panel-head"><h2>Conta</h2><State active={data.customer.active} /></div><dl className="facts"><div><dt>E-mail</dt><dd>{data.customer.email}</dd></div><div><dt>Loja</dt><dd>{data.customer.store || 'Não informada'}</dd></div><div><dt>Cadastro</dt><dd>{date(data.customer.created)}</dd></div><div><dt>Permissões</dt><dd>Sem credenciais de acesso</dd></div></dl></section><section className="panel"><div className="panel-head"><div><h2>Atividade</h2><p>Últimas alterações administrativas desta conta.</p></div></div><ol className="timeline">{data.activity.map((event) => <li key={event.id}><time>{date(event.at)}</time><strong>{actionName(event.action)}</strong></li>)}</ol></section></>}
    {data && !query.error && <CustomerTrackingPanel id={id} active={data.customer.active} email={data.customer.email} />}
    {confirm !== null && <Modal title={confirm ? 'Ativar cliente' : 'Desativar cliente'} onClose={() => { if (!toggle.isPending) setConfirm(null) }}><p>{confirm ? 'Retoma o monitoramento dos vínculos ativos, sem reenviar avisos cancelados.' : 'Suspende o monitoramento e cancela avisos pendentes. Consultas públicas continuam disponíveis.'}</p><div className="dialog-actions"><Button disabled={toggle.isPending} onClick={() => setConfirm(null)}>Cancelar</Button><Button disabled={toggle.isPending} variant={confirm ? 'default' : 'danger'} onClick={() => toggle.mutate(confirm)}>Confirmar</Button></div></Modal>}</>
}
