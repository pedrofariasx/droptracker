import { useState } from 'react'
import { ArrowRight, Eye, EyeOff, LockKeyhole } from 'lucide-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { z } from 'zod'
import { toast } from 'sonner'
import { Brand } from '../components/brand'
import { email, password } from '../lib/validation'
import { Button } from '../components/ui/button'
import { api, APIError } from '../services/api'
import type { Admin } from '../services/api'

const credentials = z.object({ email, password, name: z.string().optional(), code: z.string().optional() })
const firstAccount = credentials.extend({
  name: z.string().trim().min(2, 'Informe o nome.').max(120),
  code: z.string().trim().regex(/^[\w-]{32}$/, 'Cole o código exibido no terminal ou nos logs privados.'),
})

export default function Login({ setup, expired }: { setup: boolean; expired: boolean }) {
  const [visible, setVisible] = useState(false)
  const cache = useQueryClient()
  const form = useForm({ resolver: zodResolver(setup ? firstAccount : credentials) })
  const login = useMutation({ mutationFn: async (values: z.infer<typeof credentials>) => {
    if (setup) return { setup: await api.write<{ required: boolean; expired: boolean }>('setup', 'POST', values) }
    return { user: await api.write<Admin>('login', 'POST', { email: values.email, password: values.password }) }
  }, onSuccess: (result) => {
    if (result.setup) { cache.setQueryData(['setup'], result.setup); toast.success('Administrador criado. Entre com sua nova conta.'); return }
    cache.removeQueries({ queryKey: ['admin'] }); cache.setQueryData(['session'], result.user)
  }, onError: (err) => {
    if (setup && err instanceof APIError && (err.status === 409 || err.status === 410)) void cache.invalidateQueries({ queryKey: ['setup'] })
  } })
  return <div className="login-shell"><section className="login-art"><Brand /><div className="field-map" aria-hidden="true"><svg viewBox="0 0 580 380" fill="none"><path d="M-40 310h155l92-92h101l94-94h215M-40 350h172l92-92h106l94-94h191M-40 270H96l91-91h100l94-94h240" /><path className="map-main" d="M-40 310h155l92-92h101l94-94h215" /><circle cx="207" cy="218" r="8" /><circle cx="402" cy="124" r="8" /><circle cx="115" cy="310" r="5" /></svg></div><div className="login-caption"><span>Rastreamentos em um só lugar</span><p>Acompanhe entregas, consultas e a saúde da operação.</p></div></section>
    <main className="login-main"><div className="login-form"><div className="login-mobile-brand"><Brand /></div><span className="empty-icon"><LockKeyhole size={22} /></span><h1>{setup ? 'Configurar primeiro administrador' : 'Acesso administrativo'}</h1><p>{setup ? 'Use o código temporário exibido no terminal ou nos logs privados do serviço.' : 'Entre com sua conta para acessar a central de operações.'}</p>
      {expired ? <div className="form-error" role="alert" style={{ marginTop: 16 }}>Código expirado. Reinicie o serviço para gerar outro e recarregue a página.</div> : <form onSubmit={form.handleSubmit((values) => login.mutate(values))} noValidate>
      {setup && <><label htmlFor="setup-name">Nome</label><input id="setup-name" autoComplete="name" maxLength={120} {...form.register('name')} aria-invalid={!!form.formState.errors.name} />{form.formState.errors.name && <span className="field-error">{form.formState.errors.name.message}</span>}</>}
      <label htmlFor="email">E-mail</label><input id="email" type="email" autoComplete="username" placeholder="nome@empresa.com" {...form.register('email')} aria-invalid={!!form.formState.errors.email} />{form.formState.errors.email && <span className="field-error">{form.formState.errors.email.message}</span>}
      <label htmlFor="password">Senha</label><div className="password-field"><input id="password" type={visible ? 'text' : 'password'} autoComplete={setup ? 'new-password' : 'current-password'} {...form.register('password')} aria-invalid={!!form.formState.errors.password} /><Button variant="ghost" aria-label={visible ? 'Ocultar senha' : 'Mostrar senha'} onClick={() => setVisible(!visible)}>{visible ? <EyeOff size={17} /> : <Eye size={17} />}</Button></div>{form.formState.errors.password && <span className="field-error">{form.formState.errors.password.message}</span>}
      {setup && <><label htmlFor="setup-code">Código de configuração</label><input id="setup-code" type="password" autoComplete="off" spellCheck={false} {...form.register('code')} aria-invalid={!!form.formState.errors.code} />{form.formState.errors.code && <span className="field-error">{form.formState.errors.code.message}</span>}</>}
      {login.error && <div className="form-error" role="alert">{login.error.message}</div>}<Button variant="default" type="submit" disabled={login.isPending}>{setup ? (login.isPending ? 'Criando…' : 'Criar administrador') : (login.isPending ? 'Entrando…' : 'Entrar')}<ArrowRight size={16} /></Button></form>}</div></main></div>
}
