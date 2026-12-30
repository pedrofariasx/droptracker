import assert from 'node:assert/strict'
import { test } from 'node:test'
import { api, APIError } from '../src/services/api.ts'
import { actionName } from '../src/lib/presentation.ts'

test('admin writes use only same-origin credentials and handle empty responses', async (t) => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => new Response(null, { status: 204 }))
  assert.equal(await api.write('settings', 'PATCH', { refresh: 30 }), undefined)
  const [path, init] = fetch.mock.calls[0].arguments
  assert.equal(path, '/admin/api/settings')
  assert.equal(init.credentials, 'same-origin')
  assert.equal(init.headers['Content-Type'], 'application/json')
  assert.equal(init.body, '{"refresh":30}')
})

test('admin reads propagate auth, protocol and network errors', async (t) => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({ erro: 'Sessão expirada.' }, { status: 401 }))
  await assert.rejects(api.read('session'), { name: 'APIError', status: 401, message: 'Sessão expirada.' })
  fetch.mock.mockImplementation(async () => new Response('<html/>'))
  await assert.rejects(api.read('overview'), APIError)
  fetch.mock.mockImplementation(async () => { throw new TypeError('offline') })
  await assert.rejects(api.read('overview'), { name: 'APIError', status: 0 })
})

test('presentation translates all new audit actions', () => {
  assert.equal(actionName('public_link_create'), 'Link público gerado')
  assert.equal(actionName('public_link_revoke'), 'Link público revogado')
  assert.equal(actionName('customer_import'), 'Importação CSV de clientes')
  assert.equal(actionName('smtp_test'), 'Teste de envio SMTP')
  assert.equal(actionName('mail_retry'), 'Reenvio de aviso agendado')
})

test('admin writes support public links, csv import, smtp test and mail retry', async (t) => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({ createdCustomers: 1, createdWatches: 2, skipped: 0 }))
  const result = await api.write('import/commit', 'POST', { csv: 'email,name,code\na@b.com,Ana,CODE1' })
  assert.equal(result.createdWatches, 2)
  assert.equal(fetch.mock.calls[0].arguments[0], '/admin/api/import/commit')

  fetch.mock.mockImplementation(async () => new Response(null, { status: 204 }))
  await api.write('mail/12/retry', 'POST')
  assert.equal(fetch.mock.calls[1].arguments[0], '/admin/api/mail/12/retry')
})
