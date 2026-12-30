import { useId } from 'react'
import type { ReactNode } from 'react'
import { Activity, AlertTriangle, Box, CheckCircle2, Clock3, Gauge, Globe, Radio, Route, Zap } from 'lucide-react'
import { Area, AreaChart, CartesianGrid, Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { Badge, Empty, Heading, Loading, LoadError, Period, Refresh } from '../components/shared'
import { useAdminQuery, useFilters } from '../hooks/use-admin'
import { date, number, percent, statusInfo } from '../lib/presentation'
import type { ChartDay, Overview as Report, Settings } from '../services/api'

export default function Overview({ monitoring = false }: { monitoring?: boolean }) {
  const { params, set } = useFilters()
  const days = ['1', '7', '30', '90'].includes(params.get('days') ?? '') ? params.get('days')! : '7'
  const settings = useAdminQuery<Settings>('settings')
  const query = useAdminQuery<Report>(`overview?days=${days}`, { interval: (settings.data?.refresh ?? 0) * 1000 })
  const data = query.data
  return <>
    <Heading title={monitoring ? 'Monitoramento' : 'Visão geral'} subtitle={monitoring ? 'Consultas, respostas HTTP e integração com a Cainiao.' : 'Acompanhe rastreamentos e a saúde da sua operação.'}><Period value={days} onChange={(v) => set('days', v)} /><Refresh busy={query.isFetching} run={() => void query.refetch()} /></Heading>
    {query.isPending && <Loading />}{query.error && <LoadError error={query.error} retry={() => void query.refetch()} />}
    {data && <ReportContent data={data} monitoring={monitoring} />}
  </>
}

function ReportContent({ data, monitoring }: { data: Report; monitoring: boolean }) {
  const counts = new Map(data.statuses.map(({ status, count }) => [status, count]))
  const total = data.statuses.reduce((sum, item) => sum + item.count, 0)
  const fmt = (n: number) => number.format(n)
  const count = (...keys: string[]) => fmt(keys.reduce((sum, key) => sum + (counts.get(key) ?? 0), 0))
  const dash = '–'
  const ratio = (n: number) => data.requests ? percent.format(n / data.requests) : dash
  const chartData = data.series.map((d) => ({ ...d, errorRate: d.requests ? 100 * d.errors / d.requests : null }))
  const providerStatus = data.lastProviderStatus
  return <>
    <div className="signal-strip"><span className="signal-icon"><Radio size={17} /></span><div><strong>{monitoring ? 'Telemetria de rastreamento' : 'Dados desta instalação'}</strong><span>{data.dropped ? `${fmt(data.dropped)} observações descartadas desde o início do processo.` : 'A coleta começa quando o painel é habilitado. Os períodos usam UTC.'}</span></div><span className="signal-tag"><i /> Fonte: API DropTracker</span></div>
    {!monitoring && <section className="metric-grid" aria-label="Rastreamentos"><Metric icon={<Box />} label="Rastreamentos observados" value={fmt(total)} detail="Códigos consultados no período" /><Metric icon={<Route />} label="Ativos" value={count('coletado', 'em_transito', 'saiu_para_entrega')} detail="Coletados, em trânsito ou em entrega" tone="blue" /><Metric icon={<CheckCircle2 />} label="Concluídos" value={count('entregue')} detail="Entregas confirmadas" /><Metric icon={<AlertTriangle />} label="Com problemas" value={count('ocorrencia', 'falha_na_entrega')} detail="Ocorrências ou falhas de entrega" tone="amber" /></section>}
    {monitoring && <section className="panel service-panel"><div className="panel-head"><div><h2>Serviços</h2><p>Estado observado, não uma garantia de disponibilidade.</p></div></div><div className="service-row"><span><Globe size={18} /> API administrativa</span><Badge tone="green">Respondendo</Badge></div><div className="service-row"><span><Zap size={18} /> Provedor Cainiao</span><Badge tone={providerStatus === 200 ? 'green' : providerStatus == null ? 'neutral' : 'amber'}>{providerStatus == null ? 'Sem observações' : `${date(data.lastProviderAt)} · HTTP ${providerStatus}`}</Badge></div><div className="service-row"><span><Activity size={18} /> Histórico de incidentes</span><span className="muted">Sem integração de incidentes</span></div></section>}
    {!monitoring && <section className="overview-charts"><Trend title="Novos códigos observados" subtitle="Primeira consulta registrada por dia" data={chartData} field="tracked" color="#54daa4" empty={!data.series.some((d) => d.tracked)} /><Distribution statuses={data.statuses} total={total} /></section>}
    <section className="section-stack"><div className="section-title"><h2>Desempenho da API</h2><span>Consultas registradas no período</span></div><div className="metric-grid"><Metric icon={<Activity />} label="Requisições" value={fmt(data.requests)} detail="Consultas públicas e manuais" /><Metric icon={<Gauge />} label="Taxa de sucesso" value={ratio(data.requests - data.errors)} detail="Respostas HTTP abaixo de 400" /><Metric icon={<Clock3 />} label="Latência média" value={data.latency == null ? dash : `${fmt(data.latency)} ms`} detail="Tempo de processamento" tone="blue" /><Metric icon={<Globe />} label="Disponibilidade" value="Não medida" detail="Requer sonda externa de uptime" tone="neutral" /></div></section>
    {monitoring && <section className="metric-grid two"><Metric icon={<AlertTriangle />} label="Falhas de integração" value={fmt(data.integrationErrors)} detail="Limites, falhas e timeouts" tone="amber" /><Metric icon={<Zap />} label="Limites acionados" value={fmt(data.rateLimits)} detail="HTTP 429 · Cota total não informada" tone="amber" /></section>}
    <section className="trend-grid"><Trend title="Volume de requisições" subtitle="Respostas por dia" data={chartData} field="requests" color="#54daa4" empty={!data.requests} /><Trend title="Taxa de erros" subtitle="Proporção de respostas HTTP 4xx e 5xx" data={chartData} field="errorRate" color="#eeab71" suffix="%" empty={!data.requests} /><Trend title="Histórico de latência" subtitle="Média registrada por dia" data={chartData} field="latency" color="#91b6fa" suffix=" ms" empty={!data.requests} /></section>
  </>
}

function Metric({ icon, label, value, detail, tone = 'green' }: { icon: ReactNode; label: string; value: string; detail: string; tone?: string }) {
  return <article className="metric panel"><div className="metric-top"><span>{label}</span><span className={`metric-icon ${tone}`}>{icon}</span></div><strong className={value.length > 10 ? 'long-value' : ''}>{value}</strong><span className="metric-detail">{detail}</span></article>
}

function Trend({ title, subtitle, data, field, color, empty, suffix = '' }: { title: string; subtitle: string; data: (ChartDay & { errorRate: number | null })[]; field: 'tracked' | 'requests' | 'errorRate' | 'latency'; color: string; empty: boolean; suffix?: string }) {
  const id = useId()
  return <article className="panel chart-panel"><div className="panel-head"><div><h2>{title}</h2><p>{subtitle}</p></div></div>{empty ? <Empty title="Sem amostras no período" text="O gráfico será preenchido quando houver registros." /> : <div className="chart-area"><ResponsiveContainer width="100%" height="100%" minWidth={0}><AreaChart data={data} margin={{ top: 9, right: 14, bottom: 0, left: 0 }}><defs><linearGradient id={id} x1="0" x2="0" y1="0" y2="1"><stop offset="0%" stopColor={color} stopOpacity={0.25} /><stop offset="100%" stopColor={color} stopOpacity={0.015} /></linearGradient></defs><CartesianGrid vertical={false} stroke="#343c38" strokeDasharray="3 5" /><XAxis dataKey="day" tickFormatter={(d: string) => `${d.slice(8)}/${d.slice(5, 7)}`} tick={{ fill: '#b5c0ba', fontSize: 11 }} tickLine={false} axisLine={false} minTickGap={20} /><YAxis width={46} tick={{ fill: '#b5c0ba', fontSize: 11 }} tickLine={false} axisLine={false} allowDecimals={field === 'latency' || field === 'errorRate'} /><Tooltip formatter={(v) => [`${number.format(Number(v))}${suffix}`, title]} contentStyle={{ background: '#202723', borderColor: '#3c4841', borderRadius: 8 }} itemStyle={{ color }} labelStyle={{ color: '#edf3ef' }} /><Area dataKey={field} stroke={color} strokeWidth={2} fill={`url(#${id})`} isAnimationActive={false} dot={data.length === 1} /></AreaChart></ResponsiveContainer></div>}</article>
}

function Distribution({ statuses, total }: { statuses: Report['statuses']; total: number }) {
  const data = statuses.map(({ status, count }) => ({ name: statusInfo(status).label, value: count, fill: statusInfo(status).color }))
  return <article className="panel chart-panel distribution"><div className="panel-head"><div><h2>Distribuição por status</h2><p>Último estado registrado por código</p></div></div>{!total ? <Empty title="Sem status para exibir" text="A distribuição usa os rastreamentos observados." /> : <div className="distribution-content"><div className="donut"><ResponsiveContainer width="100%" height="100%"><PieChart><Pie data={data} dataKey="value" innerRadius="67%" outerRadius="94%" stroke="none" paddingAngle={data.length > 1 ? 3 : 0} isAnimationActive={false} /></PieChart></ResponsiveContainer><div><strong>{number.format(total)}</strong><span>Códigos</span></div></div><ul>{data.map((s) => <li key={s.name}><i style={{ background: s.fill }} /><span>{s.name}</span><strong>{number.format(s.value)}</strong></li>)}</ul></div>}</article>
}
