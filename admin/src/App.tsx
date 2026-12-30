import { lazy, Suspense, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Activity, AlertTriangle, Box, ChevronRight, ClipboardList, LayoutDashboard, LogOut, Menu, PanelLeftClose, PanelLeftOpen, Settings, Users, X } from 'lucide-react'
import { Link, Navigate, NavLink, Outlet, Route, Routes, useLocation } from 'react-router'
import { toast } from 'sonner'
import { useSession } from './hooks/use-admin'
import { api, APIError } from './services/api'
import type { Admin } from './services/api'
import { roles } from './lib/presentation'
import { Button } from './components/ui/button'
import { Empty, Loading, LoadError } from './components/shared'
import { Brand } from './components/brand'

const Overview = lazy(() => import('./pages/overview'))
const Tracking = lazy(() => import('./pages/tracking'))
const Exceptions = lazy(() => import('./pages/exceptions'))
const Customers = lazy(() => import('./pages/customers'))
const Logs = lazy(() => import('./pages/logs'))
const Preferences = lazy(() => import('./pages/settings'))
const Login = lazy(() => import('./pages/login'))

const links = [
  { to: '/', title: 'Visão geral', icon: LayoutDashboard, group: 'op' },
  { to: '/rastreamentos', title: 'Rastreamentos', icon: Box, group: 'op' },
  { to: '/excecoes', title: 'Exceções', icon: AlertTriangle, group: 'op' },
  { to: '/clientes', title: 'Clientes e contas', icon: Users, restricted: true, group: 'op' },
  { to: '/monitoramento', title: 'Monitoramento', icon: Activity, group: 'sys' },
  { to: '/logs', title: 'Logs e auditoria', icon: ClipboardList, restricted: true, group: 'sys' },
  { to: '/configuracoes', title: 'Configurações', icon: Settings, group: 'sys' },
]

function Layout({ user }: { user: Admin }) {
  const [collapsed, setCollapsed] = useState(false)
  const [mobile, setMobile] = useState(false)
  const cache = useQueryClient()
  const location = useLocation()
  const page = links.find((link) => link.to === '/' ? location.pathname === '/' : location.pathname.startsWith(link.to))
  const endSession = async () => {
    await cache.cancelQueries({ queryKey: ['session'] })
    cache.setQueryData(['session'], null)
    await cache.cancelQueries({ queryKey: ['admin'] })
    cache.removeQueries({ queryKey: ['admin'] })
  }
  const logout = useMutation({ mutationFn: () => api.write('logout', 'POST'), onSuccess: endSession,
    onError: (error) => { if (error instanceof APIError && error.status === 401) return endSession(); toast.error(error.message) },
  })
  return <div className={`shell ${collapsed ? 'collapsed' : ''} ${mobile ? 'mobile-open' : ''}`} onKeyDown={(e) => { if (e.key === 'Escape') setMobile(false) }}>
    <a className="skip" href="#main">Ir para conteúdo</a>
    {mobile && <button className="scrim" aria-label="Fechar navegação" onClick={() => setMobile(false)} />}
    <aside className="sidebar" id="sidebar"><Link to="/" onClick={() => setMobile(false)} aria-label="DropTracker: visão geral"><Brand /></Link>
      <nav aria-label="Menu principal"><div className="nav-label">OPERAÇÃO</div>{links.filter((link) => link.group === 'op' && (!link.restricted || user.role !== 'viewer')).map((link) => <NavItem key={link.to} link={link} close={() => setMobile(false)} />)}
        <div className="nav-label">SISTEMA</div>{links.filter((link) => link.group === 'sys' && (!link.restricted || user.role !== 'viewer')).map((link) => <NavItem key={link.to} link={link} close={() => setMobile(false)} />)}
      </nav>
      <div className="sidebar-foot"><div className="avatar" aria-hidden="true">{user.name.slice(0, 2).toUpperCase()}</div><div className="profile"><strong>{user.name}</strong><span>{roles[user.role]}</span></div><Button variant="ghost" aria-label="Sair da sessão" title="Sair da sessão" disabled={logout.isPending} onClick={() => logout.mutate()}><LogOut size={16} /></Button></div>
    </aside>
    <div className="workspace"><header className="topbar"><div className="topbar-left"><Button variant="ghost" className="desktop-toggle" aria-label={collapsed ? 'Expandir menu' : 'Recolher menu'} aria-controls="sidebar" aria-expanded={!collapsed} onClick={() => setCollapsed(!collapsed)}>{collapsed ? <PanelLeftOpen size={18} /> : <PanelLeftClose size={18} />}</Button><Button variant="ghost" className="mobile-toggle" aria-label={mobile ? 'Fechar menu' : 'Abrir menu'} aria-expanded={mobile} aria-controls="sidebar" onClick={() => setMobile(!mobile)}>{mobile ? <X size={19} /> : <Menu size={19} />}</Button><span className="breadcrumb">Operações <ChevronRight size={13} /></span><strong>{page?.title ?? 'Página não encontrada'}</strong></div><span className="environment"><i /> Sessão administrativa</span></header>
      <main id="main" tabIndex={-1}><Suspense fallback={<Loading />}><Outlet /></Suspense></main></div></div>
}

function NavItem({ link, close }: { link: typeof links[number]; close: () => void }) { return <NavLink to={link.to} end={link.to === '/'} onClick={close} title={link.title} aria-label={link.title}><link.icon size={18} strokeWidth={1.65} /><span>{link.title}</span></NavLink> }

export function App() {
  const session = useSession()
  const signedOut = session.data === null || (session.error instanceof APIError && session.error.status === 401)
  const setup = useQuery({ queryKey: ['setup'], queryFn: ({ signal }) => api.read<{ required: boolean; expired: boolean }>('setup', signal), enabled: signedOut })
  if (session.isPending) return <div className="full-state"><Loading /></div>
  if (session.error && !(session.error instanceof APIError && session.error.status === 401)) return <div className="full-state"><LoadError error={session.error} retry={() => void session.refetch()} /></div>
  const user = session.error ? null : session.data
  if (!user) {
    if (setup.isPending) return <div className="full-state"><Loading /></div>
    if (setup.error) return <div className="full-state"><LoadError error={setup.error} retry={() => void setup.refetch()} /></div>
    const path = setup.data.required ? '/configurar' : '/login'
    return <Suspense fallback={<div className="full-state"><Loading /></div>}><Routes><Route path={path} element={<Login key={path} setup={setup.data.required} expired={setup.data.expired} />} /><Route path="*" element={<Navigate to={path} replace />} /></Routes></Suspense>
  }
  const allow = (element: React.ReactNode) => user.role === 'viewer' ? <Empty title="Acesso restrito" text="Seu perfil não permite acessar esta área." /> : element
  return <Routes><Route element={<Layout user={user} />}>
    <Route index element={<Overview />} /><Route path="monitoramento" element={<Overview monitoring />} />
    <Route path="rastreamentos" element={<Tracking user={user} />} /><Route path="rastreamentos/:code" element={<Tracking user={user} />} />
    <Route path="excecoes" element={<Exceptions user={user} />} />
    <Route path="clientes" element={allow(<Customers />)} /><Route path="clientes/:id" element={allow(<Customers />)} />
    <Route path="logs" element={allow(<Logs />)} /><Route path="configuracoes" element={<Preferences user={user} />} />
    <Route path="login" element={<Navigate to="/" replace />} /><Route path="configurar" element={<Navigate to="/" replace />} /><Route path="*" element={<><Empty title="Página não encontrada" text="O endereço não faz parte da central de operações." /><Link className="back" to="/">Voltar à visão geral</Link></>} />
  </Route></Routes>
}
