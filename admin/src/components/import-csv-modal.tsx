import { useState } from 'react'
import { FileSpreadsheet, Upload } from 'lucide-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { Badge, Modal } from './shared'
import { Button } from './ui/button'
import { api, APIError } from '../services/api'
import type { ImportCommitResult, ImportPreview } from '../services/api'

const rowStatus: Record<string, { label: string; tone: string }> = {
  valid: { label: 'Pronta', tone: 'green' },
  already_linked: { label: 'Já vinculada', tone: 'neutral' },
  duplicate_in_file: { label: 'Duplicada no CSV', tone: 'amber' },
  error: { label: 'Erro', tone: 'red' },
}

export function ImportCsvModal({ onClose }: { onClose: () => void }) {
  const cache = useQueryClient()
  const [csv, setCsv] = useState('')
  const [preview, setPreview] = useState<ImportPreview | null>(null)
  const [reading, setReading] = useState(false)

  const runPreview = useMutation({
    mutationFn: (text: string) => api.write<ImportPreview>('import/preview', 'POST', { csv: text }),
    onSuccess: (data) => setPreview(data),
    onError: (err) => {
      if (err instanceof APIError && err.status === 401) void cache.invalidateQueries({ queryKey: ['session'] })
      toast.error(err.message)
    },
  })

  const runCommit = useMutation({
    mutationFn: (text: string) => api.write<ImportCommitResult>('import/commit', 'POST', { csv: text }),
    onSuccess: async (res) => {
      toast.success(`Importação concluída: ${res.createdCustomers} clientes, ${res.createdWatches} vínculos criados.`)
      await cache.invalidateQueries({ queryKey: ['admin'] })
      onClose()
    },
    onError: (err) => {
      if (err instanceof APIError && err.status === 401) void cache.invalidateQueries({ queryKey: ['session'] })
      toast.error(err.message)
    },
  })

  const busy = reading || runPreview.isPending || runCommit.isPending

  const handleFile = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0]
    if (!file) return
    e.target.value = ''
    if (file.size > 1 << 20) { toast.error('O arquivo excede 1 MiB.'); return }
    setReading(true)
    try {
      const text = await file.text()
      setCsv(text)
      setPreview(null)
      runPreview.mutate(text)
    } catch { toast.error('Não foi possível ler o arquivo.') }
    finally { setReading(false) }
  }

  return (
    <Modal title="Importar clientes e códigos via CSV" onClose={() => { if (!busy) onClose() }}>
      <div className="form-stack">
        <p className="note">
          Colunas obrigatórias: <code>email</code>, <code>name</code>, <code>code</code> (opcional: <code>store</code>). Aceita separador vírgula ou ponto-e-vírgula, até 1.000 linhas (1 MiB).
        </p>
        <label className="button button-outline" style={{ width: 'fit-content' }}>
          <Upload size={15} /> Selecionar arquivo .csv
          <input type="file" accept=".csv,text/csv" hidden disabled={busy} onChange={(e) => void handleFile(e)} />
        </label>
        <label htmlFor="csv-text">Ou cole o conteúdo CSV</label>
        <textarea
          id="csv-text"
          rows={6}
          placeholder={'email,name,store,code\nana@exemplo.com,Ana Silva,Loja Sul,CNBR123456789'}
          value={csv}
          disabled={busy}
          onChange={(e) => { setCsv(e.target.value); setPreview(null) }}
          style={{ width: '100%', padding: '10px 11px', borderRadius: 8, border: '1px solid #3a4740', background: '#181d1b', color: 'var(--fg)', fontFamily: 'ui-monospace, monospace', fontSize: 12 }}
        />
        <div className="toolbar">
          <Button type="button" disabled={busy || !csv.trim()} onClick={() => runPreview.mutate(csv)}>
            <FileSpreadsheet size={15} /> {runPreview.isPending ? 'Analisando…' : 'Gerar prévia'}
          </Button>
          {preview && (
            <Button
              type="button"
              variant="default"
              disabled={busy || preview.errorRows > 0 || (preview.newCustomers === 0 && preview.newWatches === 0)}
              onClick={() => runCommit.mutate(csv)}
            >
              {runCommit.isPending ? 'Importando…' : 'Confirmar importação'}
            </Button>
          )}
        </div>
        {preview && (
          <>
            <div className="toolbar" style={{ paddingTop: 6 }}>
              <Badge tone="neutral">{preview.totalRows} linhas</Badge>
              <Badge tone="green">{preview.newCustomers} novos clientes</Badge>
              <Badge tone="blue">{preview.newWatches} novos vínculos</Badge>
              {preview.alreadyLinked > 0 && <Badge tone="neutral">{preview.alreadyLinked} já vinculados</Badge>}
              {preview.errorRows > 0 && <Badge tone="red">{preview.errorRows} com erro</Badge>}
            </div>
            <div className="table-scroll" style={{ maxHeight: 240, border: '1px solid var(--line)', borderRadius: 8 }}>
              <table>
                <thead>
                  <tr>
                    <th>Linha</th>
                    <th>E-mail</th>
                    <th>Código</th>
                    <th>Situação</th>
                  </tr>
                </thead>
                <tbody>
                  {preview.rows.map((row) => {
                    const info = rowStatus[row.status] ?? { label: row.status, tone: 'neutral' }
                    return (
                      <tr key={row.line}>
                        <td>{row.line}</td>
                        <td>{row.email || '—'}</td>
                        <td className="mono">{row.code || '—'}</td>
                        <td>
                          <Badge tone={info.tone}>{info.label}</Badge>
                          {row.error && <div className="field-error" style={{ marginTop: 4 }}>{row.error}</div>}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            </div>
          </>
        )}
      </div>
    </Modal>
  )
}
