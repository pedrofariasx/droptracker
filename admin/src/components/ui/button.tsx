import type { ComponentProps } from 'react'
import { cva } from 'class-variance-authority'
import { clsx } from 'clsx'
import { twMerge } from 'tailwind-merge'

// Source-owned shadcn/ui button with DropTracker variants.
const variants = cva('button', { variants: { variant: { default: 'button-primary', outline: 'button-outline', ghost: 'button-ghost', danger: 'button-danger' } }, defaultVariants: { variant: 'outline' } })

export function Button({ className, variant, type = 'button', ...props }: ComponentProps<'button'> & { variant?: 'default' | 'outline' | 'ghost' | 'danger' }) {
  return <button type={type} className={twMerge(clsx(variants({ variant }), className))} {...props} />
}
