import { useState } from 'react'
import { Copy, ExternalLink, Link2, RefreshCw, ShieldOff } from 'lucide-react'
import { toast } from 'sonner'
import { Badge, Empty, LoadError, Loading } from './shared'
import { Button } from './ui/button'
import { useAdminQuery, useWrite } from '../hooks/use-admin'
import { date } from '../lib/presentation'
import { api } from '../services/api'
import type { Page, PublicLink } from '../services/api'

export function PublicLinksPanel({ code, editable }: { code: string; editable: boolean }) {
  const normalized = code.toUpperCase()
  const query = useAdminQuery<Page<PublicLink>>(`public-links?scope=standalone&code=${encodeURIComponent(normalized)}`)
  const [ttlDays, setTtlDays] = useState(90)
  const create = useWrite(
    (rotate: boolean) => api.write<PublicLink>('public-links', 'POST', { code: normalized, ttlDays, rotate }),
    'Link público gerado.',
  )
  const revoke = useWrite(
    (id: number) => api.write(`public-links/${id}/revoke`, 'POST'),
    'Link público revogado.',
  )
  const items = query.data?.items ?? []
  const active = items.find((item) => item.active && item.url)

  const copy = async (url: string) => {
    try {
      await navigator.clipboard.writeText(url)
      toast.success('Link público copiado.')
    } catch {
      toast.error('Não foi possível copiar o link.')
    }
  }

  return (
    <section className="panel" aria-label="Link público">
      <div className="panel-head">
        <div>
          <h2>Link público de acompanhamento</h2>
          <p>Página isolada para o cliente final com eventos sanitizados e sem exposição de dados pessoais.</p>
        </div>
        {active ? <Badge tone="green">Ativo</Badge> : <Badge tone="neutral">Sem link ativo</Badge>}
      </div>
      {query.isPending ? (
        <Loading />
      ) : query.error ? (
        <LoadError error={query.error} retry={() => void query.refetch()} />
      ) : (
        <div className="preference-row">
          <div style={{ flex: '1 1 320px', minWidth: 0 }}>
            {active?.url ? (
              <>
                <p className="mono" style={{ overflowWrap: 'anywhere', color: 'var(--fg)' }}>{active.url}</p>
                <p>Expira em {date(active.expiresAt)}{active.storeName ? ` · Loja: ${active.storeName}` : ''}</p>
              </>
            ) : (
              <p>Gere um link público para compartilhar este rastreamento com o cliente final.</p>
            )}
          </div>
          {editable && (
            <div className="toolbar">
              {!active && (
                <select
                  aria-label="Validade do link público"
                  value={ttlDays}
                  onChange={(e) => setTtlDays(Number(e.target.value))}
                  disabled={create.isPending}
                >
                  <option value={30}>30 dias</option>
                  <option value={60}>60 dias</option>
                  <option value={90}>90 dias</option>
                </select>
              )}
              {active?.url ? (
                <>
                  <Button type="button" onClick={() => void copy(active.url!)}>
                    <Copy size={15} /> Copiar link
                  </Button>
                  <a className="button button-outline" href={active.url} target="_blank" rel="noreferrer">
                    <ExternalLink size={15} /> Abrir
                  </a>
                  <Button type="button" disabled={create.isPending} onClick={() => create.mutate(true)}>
                    <RefreshCw size={15} /> Rotacionar
                  </Button>
                  <Button type="button" variant="danger" disabled={revoke.isPending} onClick={() => revoke.mutate(active.id)}>
                    <ShieldOff size={15} /> Revogar
                  </Button>
                </>
              ) : (
                <Button type="button" variant="default" disabled={create.isPending} onClick={() => create.mutate(false)}>
                  <Link2 size={15} /> Gerar link
                </Button>
              )}
            </div>
          )}
        </div>
      )}
      {items.length > 0 && (
        <div className="table-scroll" tabIndex={0} role="region" aria-label="Histórico de links públicos">
          <table>
            <thead>
              <tr>
                <th>Criado em</th>
                <th>Loja</th>
                <th>Validade</th>
                <th>Status</th>
              </tr>
            </thead>
            <tbody>
              {items.map((item) => (
                <tr key={item.id}>
                  <td>{date(item.createdAt)}</td>
                  <td>{item.storeName || 'Padrão'}</td>
                  <td>{date(item.expiresAt)}</td>
                  <td>
                    <Badge tone={item.active ? 'green' : 'neutral'}>
                      {item.active ? 'Ativo' : item.revokedAt ? 'Revogado' : 'Expirado'}
                    </Badge>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {!query.isPending && !query.error && items.length === 0 && !editable && (
        <Empty title="Nenhum link público gerado" text="Peça a um operador para gerar um link para este código." />
      )}
    </section>
  )
}
