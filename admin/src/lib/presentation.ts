import { format } from 'date-fns'
import { ptBR } from 'date-fns/locale'
import type { Role } from '../services/api'

export function date(value: number | string | null, pattern = 'dd/MM/yyyy HH:mm') {
  if (value == null) return 'Não registrado'
  return format(new Date(typeof value === 'number' ? value * 1000 : value), pattern, { locale: ptBR })
}
export const number = new Intl.NumberFormat('pt-BR', { maximumFractionDigits: 1 })
export const percent = new Intl.NumberFormat('pt-BR', { style: 'percent', maximumFractionDigits: 1 })
export const roles: Record<Role, string> = { owner: 'Administrador', operator: 'Operador', viewer: 'Leitor' }

export const statuses: Record<string, { label: string; tone: string; color: string }> = {
  em_transito: { label: 'Em trânsito', tone: 'blue', color: '#7dabee' },
  coletado: { label: 'Coletado', tone: 'blue', color: '#8fbde1' },
  saiu_para_entrega: { label: 'Saiu para entrega', tone: 'blue', color: '#a5b1fb' },
  entregue: { label: 'Entregue', tone: 'green', color: '#52d9a3' },
  falha_na_entrega: { label: 'Falha na entrega', tone: 'red', color: '#f39190' },
  ocorrencia: { label: 'Ocorrência', tone: 'amber', color: '#e8bc72' },
  sem_informacoes: { label: 'Sem informações', tone: 'neutral', color: '#99a8a2' },
  desconhecido: { label: 'Desconhecido', tone: 'neutral', color: '#79877f' },
}
export const statusInfo = (status: string) => statuses[status] ?? statuses.desconhecido

const actions: Record<string, string> = {
  admin_setup: 'Primeiro administrador configurado',
  watch_add: 'Rastreamento vinculado', watch_pause: 'Avisos pausados', watch_resume: 'Avisos reativados', watch_remove: 'Rastreamento desvinculado',
  login: 'Sessão iniciada', login_denied: 'Login recusado', logout: 'Sessão encerrada', tracking_lookup: 'Consulta de rastreamento', tracking_refresh: 'Atualização manual',
  customer_create: 'Cliente cadastrado', customer_activate: 'Cliente ativado', customer_deactivate: 'Cliente desativado', customer_import: 'Importação CSV de clientes',
  settings_update: 'Preferências alteradas', smtp_test: 'Teste de envio SMTP', mail_retry: 'Reenvio de aviso agendado',
  public_link_create: 'Link público gerado', public_link_revoke: 'Link público revogado',
}
export function actionName(action: string) {
  if (action.startsWith('admin_create_') || action.startsWith('admin_update_')) {
    const [, verb, role] = action.split('_')
    return `${verb === 'create' ? 'Administrador cadastrado' : 'Administrador atualizado'} · ${roles[role as Role] ?? role}${action.includes('_disabled') ? ' · Inativo' : ''}${action.endsWith('_password_reset') ? ' · Senha redefinida' : ''}`
  }
  return actions[action] ?? action
}
