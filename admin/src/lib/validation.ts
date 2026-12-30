import { z } from 'zod'

export const password = z.string().refine((value) => { const n = new TextEncoder().encode(value).length; return n >= 12 && n <= 72 }, 'Use uma senha de 12 a 72 bytes.')
export const email = z.email('Informe um e-mail válido.').max(254)
