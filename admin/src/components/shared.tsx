import { useEffect, useRef } from 'react'
import type { ReactNode } from 'react'
import { AlertCircle, ArrowLeft, ArrowRight, Inbox, RefreshCw, X } from 'lucide-react'
import { Link } from 'react-router'
import { Button } from './ui/button'
import { statusInfo } from '../lib/presentation'
import type { Page } from '../services/api'

export function Heading({ title, subtitle, children, back }: { title: string; subtitle: string; children?: ReactNode; back?: string }) {
  return <div className="page-heading"><div>{back && <Link className="back" to={back}><ArrowLeft size={15} /> Voltar</Link>}<h1>{title}</h1><p>{subtitle}</p></div>{children && <div className="toolbar">{children}</div>}</div>
}
export function Refresh({ busy, run }: { busy: boolean; run: () => void }) { return <Button onClick={run} disabled={busy}><RefreshCw size={15} className={busy ? 'spin' : ''} /> Atualizar</Button> }
export function Period({ value, onChange, all = false }: { value: string; onChange: (s: string) => void; all?: boolean }) {
  return <select aria-label="Período" value={value} onChange={(e) => onChange(e.target.value)}>{all && <option value="">Todo o período</option>}<option value="1">Hoje (UTC)</option><option value="7">Últimos 7 dias</option><option value="30">Últimos 30 dias</option><option value="90">Últimos 90 dias</option></select>
}
export function Badge({ children, tone = 'neutral' }: { children: ReactNode; tone?: string }) { return <span className={`badge ${tone}`}><i />{children}</span> }
export function ShipmentBadge({ status }: { status: string }) { const info = statusInfo(status); return <Badge tone={info.tone}>{info.label}</Badge> }
export function Empty({ title, text, error, retry }: { title: string; text: string; error?: boolean; retry?: () => void }) {
  const Icon = error ? AlertCircle : Inbox
  return <div className="empty" role={error ? 'alert' : undefined}><span className="empty-icon"><Icon size={22} /></span><strong>{title}</strong><p>{text}</p>{retry && <Button onClick={retry}>Tentar novamente</Button>}</div>
}
export function Loading() { return <div className="loading" role="status" aria-label="Carregando"><div /><div /><div /></div> }
export function LoadError({ error, retry }: { error: Error; retry: () => void }) { return <Empty error title="Não foi possível carregar" text={error.message} retry={retry} /> }
export function Pagination<T>({ data, change }: { data: Page<T>; change: (n: number) => void }) {
  const last = Math.max(1, Math.ceil(data.total / data.size))
  return <div className="pagination"><span>{data.total} {data.total === 1 ? 'registro' : 'registros'} · Página {data.page} de {last}</span><div className="toolbar"><Button aria-label="Página anterior" disabled={data.page <= 1} onClick={() => change(Math.min(last, data.page - 1))}><ArrowLeft size={16} /></Button><Button aria-label="Próxima página" disabled={data.page >= last} onClick={() => change(data.page + 1)}><ArrowRight size={16} /></Button></div></div>
}
export function Modal({ title, onClose, children }: { title: string; onClose: () => void; children: ReactNode }) {
  const dialog = useRef<HTMLDialogElement>(null)
  useEffect(() => { const element = dialog.current; element?.showModal(); return () => element?.close() }, [])
  return <dialog ref={dialog} aria-labelledby="modal-title" onCancel={(e) => { e.preventDefault(); onClose() }}><div className="panel-head"><h2 id="modal-title">{title}</h2><Button variant="ghost" aria-label="Fechar" onClick={onClose}><X size={18} /></Button></div><div className="dialog-body">{children}</div></dialog>
}
