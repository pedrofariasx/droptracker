import { useState } from 'react'
import { Link } from 'react-router'
import { Copy, Link2, Plus, RefreshCw, RotateCcw, ShieldOff } from 'lucide-react'
import { toast } from 'sonner'
import { Badge, Empty, LoadError, Loading, Modal, Refresh, ShipmentBadge } from './shared'
import { Button } from './ui/button'
import { useAdminQuery, useWrite } from '../hooks/use-admin'
import { date, number } from '../lib/presentation'
import { api } from '../services/api'
import type { CustomerTracking, PublicLink } from '../services/api'

const delivery: Record<string, [string, string]> = {
  queued: ['Na fila', 'amber'], sent: ['Aceito pelo SMTP', 'green'], failed: ['Falhou', 'red'], cancelled: ['Cancelado', 'neutral'],
}

export function CustomerTrackingPanel({ id, active, email }: { id: string; active: boolean; email: string }) {
  const path = `customers/${encodeURIComponent(id)}/tracking`
  const query = useAdminQuery<CustomerTracking>(path, { interval: 30_000 })
  const [code, setCode] = useState('')
  const [remove, setRemove] = useState('')
  const add = useWrite((code: string) => api.write(path, 'POST', { code }), 'Rastreamento vinculado.', () => setCode(''))
  const toggle = useWrite(({ code, enabled }: { code: string; enabled: boolean }) => api.write(`${path}/${encodeURIComponent(code)}`, 'PATCH', { enabled }), 'Preferência de aviso atualizada.')
  const unlink = useWrite((code: string) => api.write(`${path}/${encodeURIComponent(code)}`, 'DELETE'), 'Rastreamento desvinculado.', () => setRemove(''))
  const createLink = useWrite(
    ({ code, watchId, rotate }: { code: string; watchId: number; rotate: boolean }) =>
      api.write<PublicLink>('public-links', 'POST', { code, watchId, rotate }),
    'Link público atualizado.',
  )
  const revokeLink = useWrite((linkId: number) => api.write(`public-links/${linkId}/revoke`, 'POST'), 'Link público revogado.')
  const retryMail = useWrite((mailId: number) => api.write(`mail/${mailId}/retry`, 'POST'), 'Reenvio agendado na fila.')

  const data = query.data
  const activeLinks = new Map(data?.watches.map((watch) => [watch.id, watch.link]))
  const copy = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      toast.success('Link público copiado.')
    } catch {
      toast.error('Não foi possível copiar o link.')
    }
  }

  return <>
    <section className="panel" aria-label="Rastreamentos vinculados"><div className="panel-head"><div><h2>Rastreamentos vinculados</h2><p>Avisos de mudança de status para {email}.</p></div><Refresh busy={query.isFetching} run={() => void query.refetch()} /></div>
      {query.isPending ? <Loading /> : query.error ? <LoadError error={query.error} retry={() => void query.refetch()} /> : data && <>
        <div className="preference-row"><div>{!data.smtpConfigured ? <Badge tone="amber">SMTP não configurado</Badge> : !active ? <Badge tone="amber">Cliente inativo</Badge> : <Badge tone="green">SMTP configurado</Badge>}
          <p>{!data.smtpConfigured ? 'Os vínculos são salvos. Configure o SMTP no servidor para iniciar o monitoramento e os avisos.' : !active ? 'Os avisos ficam suspensos até reativar o cadastro.' : `Intervalo por código: ${number.format(data.intervalSeconds / 60)} min. A primeira leitura não envia aviso.`}</p></div>
          <form className="toolbar" onSubmit={(e) => { e.preventDefault(); add.mutate(code.trim()) }}><input aria-label="Código para vincular" placeholder="Código de rastreamento" maxLength={50} required pattern={'[A-Za-z0-9][A-Za-z0-9\\-]{4,49}'} value={code} onChange={(e) => setCode(e.target.value)} /><Button variant="default" type="submit" disabled={add.isPending}><Plus size={16} /> Vincular</Button></form></div>
        {data.watches.length === 0 ? <Empty title="Nenhum código vinculado" text="Vincule um código para acompanhar a entrega deste cliente." /> : <div className="table-scroll" tabIndex={0} role="region" aria-label="Códigos vinculados"><table><thead><tr>{['Código', 'Status', 'Última verificação', 'Avisos', 'Link público', 'Ações'].map((h) => <th scope="col" key={h}>{h}</th>)}</tr></thead><tbody>{data.watches.map((watch) => { const link = activeLinks.get(watch.id); return <tr key={watch.code}><td>{watch.status ? <Link className="table-link mono" to={`/rastreamentos/${watch.code}`}>{watch.code}</Link> : <span className="mono">{watch.code}</span>}</td><td>{watch.status ? <ShipmentBadge status={watch.status} /> : 'Aguardando status'}</td><td>{watch.lastCheck ? date(watch.lastCheck) : 'Ainda não consultado'} {watch.checkState === 'limited' && <Badge tone="amber">Limite do provedor</Badge>} {watch.checkState === 'unavailable' && <Badge tone="red">Falha na consulta</Badge>}</td><td><Badge tone={watch.enabled && active && data.smtpConfigured ? 'green' : 'neutral'}>{!watch.enabled ? 'Pausados' : !active ? 'Cliente inativo' : !data.smtpConfigured ? 'Sem SMTP' : watch.status === 'entregue' ? 'Entrega concluída' : 'Ativos'}</Badge></td><td>{link?.url ? <div className="toolbar"><Badge tone="green">Ativo</Badge><Button type="button" onClick={() => void copy(link.url!)}><Copy size={14} /> Copiar link</Button><Button type="button" disabled={createLink.isPending} onClick={() => createLink.mutate({ code: watch.code, watchId: watch.id, rotate: true })}><RefreshCw size={14} /> Novo link</Button><Button type="button" variant="ghost" disabled={revokeLink.isPending} onClick={() => revokeLink.mutate(link.id)}><ShieldOff size={14} /> Revogar</Button></div> : <Button type="button" disabled={createLink.isPending} onClick={() => createLink.mutate({ code: watch.code, watchId: watch.id, rotate: false })}><Link2 size={14} /> Gerar link</Button>}</td><td><div className="toolbar"><Button disabled={toggle.isPending} onClick={() => toggle.mutate({ code: watch.code, enabled: !watch.enabled })}>{watch.enabled ? 'Pausar' : 'Retomar'}</Button><Button variant="ghost" onClick={() => setRemove(watch.code)}>Desvincular</Button></div></td></tr> })}</tbody></table></div>}
      </>}
    </section>
    {data && <section className="panel"><div className="panel-head"><div><h2>Histórico de avisos</h2><p>Últimos 30 avisos. A aceitação pelo SMTP não confirma a entrega na caixa de entrada.</p></div></div>{data.messages.length === 0 ? <Empty title="Nenhum aviso registrado" text="O histórico aparecerá quando o status de um código monitorado mudar." /> : <div className="table-scroll" tabIndex={0} role="region" aria-label="Histórico de e-mails"><table><thead><tr>{['Criado em', 'Código', 'Mudança de status', 'Envio', 'Tentativas', 'Ação'].map((h) => <th scope="col" key={h}>{h}</th>)}</tr></thead><tbody>{data.messages.map((msg) => { const [label, tone] = delivery[msg.state] ?? [msg.state, 'neutral']; return <tr key={msg.id}><td>{date(msg.created)}</td><td className="mono">{msg.code}</td><td><ShipmentBadge status={msg.status} /></td><td><Badge tone={tone}>{label}</Badge></td><td>{msg.attempts}</td><td>{msg.state === 'failed' ? <Button type="button" disabled={retryMail.isPending || !active} onClick={() => retryMail.mutate(msg.id)}><RotateCcw size={14} /> Reenviar</Button> : <span className="muted">—</span>}</td></tr> })}</tbody></table></div>}</section>}
    {remove && <Modal title="Desvincular rastreamento" onClose={() => { if (!unlink.isPending) setRemove('') }}><p>Os próximos avisos para {remove} serão cancelados. O histórico existente será mantido.</p><div className="dialog-actions"><Button onClick={() => setRemove('')} disabled={unlink.isPending}>Cancelar</Button><Button variant="danger" disabled={unlink.isPending} onClick={() => unlink.mutate(remove)}>Desvincular</Button></div></Modal>}
  </>
}
