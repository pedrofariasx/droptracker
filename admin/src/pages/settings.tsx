import { useState } from 'react'
import { LockKeyhole, Mail, Send, UserPlus } from 'lucide-react'
import type { ColumnDef } from '@tanstack/react-table'
import { EditAdminForm, NewAdminForm } from '../components/account-form'
import { DataTable } from '../components/data-table'
import { Badge, Heading, Loading, LoadError, Modal, Refresh } from '../components/shared'
import { Button } from '../components/ui/button'
import { useAdminQuery, useWrite } from '../hooks/use-admin'
import { roles } from '../lib/presentation'
import { api } from '../services/api'
import type { Admin, Page, Role, Settings } from '../services/api'

export default function Preferences({ user }: { user: Admin }) {
  const query = useAdminQuery<Settings>('settings')
  return <><Heading title="Configurações" subtitle="Preferências do painel, parâmetros da API e permissões de acesso."><Refresh busy={query.isFetching} run={() => void query.refetch()} /></Heading>
    {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : <>
      <Runtime settings={query.data} editable={user.role === 'owner'} />
      {user.role === 'owner' && <SmtpTestPanel settings={query.data} />}
    </>}
    <section className="panel"><div className="panel-head"><div><h2>Permissões</h2><p>Os perfis são aplicados também no backend.</p></div><LockKeyhole size={18} /></div><dl className="permission-list"><div><dt>Leitor</dt><dd>Consulta rastreamentos, exceções, monitoramento e parâmetros em leitura.</dd></div><div><dt>Operador</dt><dd>Também atualiza rastreamentos, importa CSV, gerencia clientes, links públicos e reenvia e-mails.</dd></div><div><dt>Administrador</dt><dd>Também altera preferências, marca da loja, testa SMTP e gerencia contas administrativas.</dd></div></dl></section>
    {user.role === 'owner' && <Administrators user={user} />}
  </>
}

function Runtime({ settings, editable }: { settings: Settings; editable: boolean }) {
  const [draft, setDraft] = useState<{ refresh?: number; storeName?: string; autoPublicLink?: boolean }>({})
  const refresh = draft.refresh ?? settings.refresh
  const storeName = draft.storeName ?? settings.storeName
  const autoPublicLink = draft.autoPublicLink ?? settings.autoPublicLink
  const dirty = refresh !== settings.refresh || storeName.trim() !== settings.storeName || autoPublicLink !== settings.autoPublicLink

  const save = useWrite(
    (body: { refresh: number; storeName: string; autoPublicLink: boolean }) => api.write('settings', 'PATCH', body),
    'Preferências salvas.',
    () => setDraft({}),
  )

  return <section className="panel"><div className="panel-head"><div><h2>API e rastreamento</h2><p>Parâmetros carregados pelo servidor. Alterações de infraestrutura exigem reinício.</p></div><Badge>Somente leitura</Badge></div><dl className="facts"><div><dt>Provedor</dt><dd>{settings.provider}</dd></div><div><dt>Modo de rastreamento</dt><dd>{settings.mode}</dd></div><div><dt>Idioma da API</dt><dd>{settings.locale}</dd></div><div><dt>Timeout da integração</dt><dd>{settings.timeout} segundos</dd></div><div><dt>Retenção operacional</dt><dd>{settings.retention} dias</dd></div><div><dt>URL pública base</dt><dd className="mono">{settings.publicBaseUrl}</dd></div></dl>
    <form onSubmit={(e) => { e.preventDefault(); if (dirty) save.mutate({ refresh, storeName: storeName.trim(), autoPublicLink }) }}>
      <div className="preference-row">
        <div><h3>Atualização do painel</h3><p>Controla a frequência de leitura dos indicadores, não de consultas à Cainiao.</p></div>
        <select aria-label="Atualização automática" disabled={!editable || save.isPending} value={refresh} onChange={(e) => setDraft((d) => ({ ...d, refresh: Number(e.target.value) }))}>
          <option value={0}>Somente manual</option><option value={30}>A cada 30 segundos</option><option value={60}>A cada minuto</option><option value={300}>A cada 5 minutos</option>
        </select>
      </div>
      <div className="preference-row">
        <div><h3>Nome padrão da loja</h3><p>Exibido na página pública de acompanhamento e nos e-mails quando o cliente não tem loja específica.</p></div>
        <input aria-label="Nome da loja" placeholder="Ex.: Minha Loja" maxLength={80} disabled={!editable || save.isPending} value={storeName} onChange={(e) => setDraft((d) => ({ ...d, storeName: e.target.value }))} />
      </div>
      <div className="preference-row">
        <div><h3>Incluir link público nos e-mails</h3><p>Cria automaticamente um link público (90 dias) por código ao enviar avisos SMTP.</p></div>
        <div className="toolbar">
          <label className="inline-field"><input type="checkbox" disabled={!editable || save.isPending} checked={autoPublicLink} onChange={(e) => setDraft((d) => ({ ...d, autoPublicLink: e.target.checked }))} /> Ativar link automático</label>
          {editable && <Button variant="default" type="submit" disabled={!dirty || save.isPending}>{save.isPending ? 'Salvando…' : 'Salvar'}</Button>}
        </div>
      </div>
    </form>
  </section>
}

function SmtpTestPanel({ settings }: { settings: Settings }) {
  const [to, setTo] = useState('')
  const send = useWrite((email: string) => api.write<{ sent: boolean }>('settings/smtp-test', 'POST', { to: email }), 'E-mail de teste aceito pelo relay SMTP.', () => setTo(''))
  return (
    <section className="panel" aria-label="Teste de envio SMTP">
      <div className="panel-head">
        <div>
          <h2>Teste de envio SMTP</h2>
          <p>Verifica a conexão TLS e autenticação com o servidor configurado por variáveis de ambiente.</p>
        </div>
        {settings.smtpConfigured ? <Badge tone="green">SMTP configurado</Badge> : <Badge tone="amber">SMTP não configurado</Badge>}
      </div>
      <div className="preference-row">
        <div>
          <h3>{settings.smtpConfigured ? 'Enviar mensagem de diagnóstico' : 'Configuração pendente'}</h3>
          <p>{settings.smtpConfigured ? 'As credenciais permanecem apenas no processo Go.' : 'Defina SMTP_HOST, SMTP_FROM, SMTP_TLS e opcionalmente SMTP_USERNAME/SMTP_PASSWORD e reinicie o serviço.'}</p>
        </div>
        {settings.smtpConfigured && (
          <form className="toolbar" onSubmit={(e) => { e.preventDefault(); send.mutate(to.trim()) }}>
            <Mail size={16} aria-hidden="true" />
            <input aria-label="Destinatário do teste SMTP" type="email" required maxLength={254} placeholder="destino@exemplo.com" value={to} onChange={(e) => setTo(e.target.value)} disabled={send.isPending} />
            <Button variant="default" type="submit" disabled={send.isPending || !to.trim()}>
              <Send size={15} /> {send.isPending ? 'Enviando…' : 'Enviar teste'}
            </Button>
          </form>
        )}
      </div>
    </section>
  )
}

function Administrators({ user }: { user: Admin }) {
  const [page, setPage] = useState(1)
  const [modal, setModal] = useState<Admin | 'create' | null>(null)
  const query = useAdminQuery<Page<Admin>>(`administrators?page=${page}`)
  const add = useWrite((value: { name: string; email: string; role: Role; password: string }) => api.write('administrators', 'POST', value), 'Conta administrativa criada.', () => setModal(null))
  const edit = useWrite((value: { id: number; role: Role; active: boolean; password?: string }) => { const { id, ...body } = value; return api.write(`administrators/${id}`, 'PATCH', body) }, 'Conta administrativa atualizada.', () => setModal(null))
  const columns: ColumnDef<Admin>[] = [
    { header: 'Nome', accessorKey: 'name' }, { header: 'E-mail', accessorKey: 'email' }, { header: 'Perfil', accessorKey: 'role', cell: ({ row }) => roles[row.original.role] },
    { header: 'Status', accessorKey: 'active', cell: ({ row }) => <Badge tone={row.original.active ? 'green' : 'neutral'}>{row.original.active ? 'Ativa' : 'Inativa'}</Badge> },
    { header: 'Ações', id: 'action', cell: ({ row }) => row.original.id === user.id ? <span className="muted">Sua conta</span> : <Button onClick={() => { edit.reset(); setModal(row.original) }}>Editar</Button> },
  ]
  return <section className="panel"><div className="panel-head"><div><h2>Administradores</h2><p>Crie contas e gerencie perfis e status.</p></div><Button variant="default" onClick={() => { add.reset(); setModal('create') }}><UserPlus size={16} /> Nova conta</Button></div>
    {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : <DataTable columns={columns} data={query.data} change={setPage} empty="Não há contas nesta página." />}
    {modal && <Modal title={modal === 'create' ? 'Nova conta administrativa' : 'Editar conta administrativa'} onClose={() => { if (!edit.isPending && !add.isPending) setModal(null) }}>{modal === 'create' ? <NewAdminForm busy={add.isPending} save={add.mutate} /> : <EditAdminForm busy={edit.isPending} current={modal} save={(value) => edit.mutate({ ...value, id: modal.id })} />}{(add.error || edit.error) && <p className="field-error" role="alert">{(modal === 'create' ? add.error : edit.error)?.message}</p>}</Modal>}
  </section>
}
