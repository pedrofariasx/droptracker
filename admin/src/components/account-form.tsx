import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { roles } from '../lib/presentation'
import type { Admin } from '../services/api'
import { Button } from './ui/button'
import { email, password } from '../lib/validation'

const identity = z.object({ name: z.string().trim().min(2, 'Informe o nome.').max(120), email })
const customerSchema = identity.extend({ store: z.string().trim().max(120) })
const role = z.enum(['owner', 'operator', 'viewer'])
const adminSchema = identity.extend({ role, password })
const editSchema = z.object({ role, active: z.boolean(), password: z.union([z.literal(''), password]) })

export function CustomerForm({ save, busy }: { save: (value: z.infer<typeof customerSchema>) => void; busy: boolean }) {
  const form = useForm({ resolver: zodResolver(customerSchema), defaultValues: { name: '', email: '', store: '' } })
  return <form className="form-stack" noValidate onSubmit={form.handleSubmit(save)}><label htmlFor="customer-name">Nome</label><input id="customer-name" {...form.register('name')} autoFocus /><FieldError text={form.formState.errors.name?.message} /><label htmlFor="customer-email">E-mail</label><input type="email" id="customer-email" {...form.register('email')} /><FieldError text={form.formState.errors.email?.message} /><label htmlFor="customer-store">Loja (opcional)</label><input id="customer-store" {...form.register('store')} /><FieldError text={form.formState.errors.store?.message} /><Button variant="default" type="submit" disabled={busy}>{busy ? 'Salvando…' : 'Cadastrar cliente'}</Button></form>
}

const roleOptions = Object.entries(roles).map(([key, label]) => <option key={key} value={key}>{label}</option>)

export function NewAdminForm({ save, busy }: { save: (value: z.infer<typeof adminSchema>) => void; busy: boolean }) {
  const form = useForm<z.infer<typeof adminSchema>>({ resolver: zodResolver(adminSchema), defaultValues: { name: '', email: '', role: 'viewer', password: '' } })
  return <form className="form-stack" noValidate onSubmit={form.handleSubmit(save)}><label htmlFor="admin-name">Nome</label><input autoFocus id="admin-name" {...form.register('name')} /><FieldError text={form.formState.errors.name?.message} /><label htmlFor="admin-email">E-mail</label><input type="email" id="admin-email" {...form.register('email')} /><FieldError text={form.formState.errors.email?.message} /><label htmlFor="admin-role">Perfil</label><select id="admin-role" {...form.register('role')}>{roleOptions}</select><label htmlFor="admin-password">Senha inicial</label><input id="admin-password" type="password" autoComplete="new-password" {...form.register('password')} /><FieldError text={form.formState.errors.password?.message} /><Button variant="default" type="submit" disabled={busy}>{busy ? 'Salvando…' : 'Criar conta'}</Button></form>
}

export function EditAdminForm({ current, save, busy }: { current: Admin; save: (value: Omit<z.infer<typeof editSchema>, 'password'> & { password?: string }) => void; busy: boolean }) {
  const form = useForm({ resolver: zodResolver(editSchema), defaultValues: { role: current.role, active: current.active, password: '' } })
  return <form className="form-stack" noValidate onSubmit={form.handleSubmit(({ password, ...values }) => save({ ...values, ...(password ? { password } : {}) }))}><p>As sessões de {current.name} serão encerradas ao confirmar.</p><label htmlFor="edit-role">Perfil</label><select id="edit-role" {...form.register('role')}>{roleOptions}</select><label className="inline-field"><input type="checkbox" {...form.register('active')} /> Conta ativa</label><label htmlFor="edit-password">Nova senha (opcional)</label><input id="edit-password" type="password" autoComplete="new-password" {...form.register('password')} /><FieldError text={form.formState.errors.password?.message} /><Button variant="default" type="submit" disabled={busy}>{busy ? 'Salvando…' : 'Confirmar alterações'}</Button></form>
}

function FieldError({ text }: { text?: string }) { return text && <span className="field-error" role="alert">{text}</span> }
