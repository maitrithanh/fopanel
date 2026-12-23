import { useState, type ComponentProps, type FormEvent, type ReactNode } from 'react'
import uptimeKumaIcon from '@/assets/uptime-kuma-icon-liquid-glass-red.png'
import { Boxes, Check, Copy, Database, ExternalLink, Eye, EyeOff, Globe, Link2, Code, Timer, TriangleAlert } from '@/components/icons'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { InputGroup, InputGroupAddon, InputGroupButton, InputGroupInput } from '@/components/ui/input-group'
import { Spinner } from '@/components/ui/spinner'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { useAction, type App, type Kind, type Role } from '@/lib/api'
import { useData } from '@/lib/data'
import { ago, t, when } from '@/lib/i18n'

export const kinds = (): Record<Kind, [string, string]> => ({
  static: [t('Trang tĩnh', 'Static site'), t('HTML, hoặc React, Vue, Astro sau khi build', 'HTML, or a React, Vue or Astro build')],
  process: [t('Ứng dụng web', 'Web app'), t('Node, Python, Go, Ruby, lắng nghe trên một cổng', 'Node, Python, Go, Ruby, listening on a port')],
  compose: ['Docker Compose', t('Dự án có compose.yaml', 'A project with compose.yaml')],
  proxy: [t('Trỏ tới cổng có sẵn', 'Proxy to a port'), t('Gắn tên miền cho dịch vụ đang chạy', 'Give a running service a domain')],
  worker: [t('Tác vụ nền', 'Background worker'), t('Bot, hàng đợi, không có trang web', 'Bots and queues, no web page')],
})
export const kindName = (a: Pick<App, 'kind' | 'plugin'>) => (a.plugin ? 'Plugin' : kinds()[a.kind][0])

/** Role name, and what it may do. */
export const roles = (): Record<Role, [string, string]> => ({
  admin: [t('Quản trị', 'Administrator'), t('Toàn quyền trên panel và máy chủ.', 'Full control of the panel and the server.')],
  deployer: [t('Deploy', 'Deployer'), t('Deploy, chạy, dừng, quay về bản cũ và xem log của app được giao. Không thấy biến môi trường, file hay dòng lệnh.', 'Deploys, starts, stops, rolls back and reads logs of their apps. No variables, files or commands.')],
  viewer: [t('Chỉ xem', 'Viewer'), t('Chỉ xem trạng thái và log của app được giao.', 'Sees only the status and logs of their apps.')],
})

const kindIcons = { static: Globe, process: Code, compose: Boxes, proxy: Link2, worker: Timer }
const categoryIcons: Record<string, typeof Globe> = { database: Database, website: Globe }

/** Prefer custom plugin artwork, then the official logo and a category fallback. */
export function AppIcon({ kind, plugin, size = 'md' }: { kind?: Kind; plugin?: string; size?: 'xs' | 'sm' | 'md' | 'lg' }) {
  const pl = useData().plugins?.find((p) => p.id === plugin)
  const [failed, setFailed] = useState('')
  const box = { xs: 'size-6 rounded-sm', sm: 'size-6 rounded-sm', md: 'size-9 rounded-lg', lg: 'size-12 rounded-xl' }[size]
  const inner = { xs: 'size-4!', sm: 'size-4!', md: 'size-6!', lg: 'size-8!' }[size]
  if (plugin === 'uptime-kuma') return <img src={uptimeKumaIcon} alt="" className={cn('shrink-0', box)} />
  if (pl?.logo && failed !== pl.logo) return <span className={cn('grid shrink-0 place-content-center border bg-white', box)}><img src={pl.logo} alt="" referrerPolicy="no-referrer" onError={() => setFailed(pl.logo)} className={cn('object-contain', inner)} /></span>
  const Icon = plugin ? categoryIcons[pl?.category || ''] || Boxes : kindIcons[kind || 'static']
  return <span className={cn('grid shrink-0 place-content-center', size === 'sm' ? 'bg-white/10 text-current' : 'bg-primary/10 text-primary', box)}><Icon className={{ xs: 'size-4!', sm: 'size-4!', md: 'size-5!', lg: 'size-7!' }[size]} /></span>
}

/** Status in words, and the tone used for its colour. */
export const statusOf = (app: App): [string, 'ok' | 'bad' | 'off' | 'busy'] =>
  app.deploying ? [t('Đang deploy', 'Deploying'), 'busy']
    : app.kind === 'proxy' && app.status === 'running' ? [t('Đang bật', 'On'), 'ok']
      : ({
          running: [t('Đang chạy', 'Running'), 'ok'], stopped: [t('Đã dừng', 'Stopped'), 'off'],
          down: [t('Không chạy', 'Not running'), 'bad'], idle: [t('Chưa deploy', 'Not deployed'), 'off'],
        } as const)[app.status] as [string, 'ok' | 'bad' | 'off']

export function StatusBadge({ app }: { app: App }) {
  const [text, tone] = statusOf(app)
  return <Badge variant="secondary" className={{ ok: 'bg-success/10 text-success', bad: 'bg-destructive/10 text-destructive', off: 'bg-muted text-muted-foreground', busy: 'bg-primary/10 text-primary' }[tone]}>{app.deploying ? <Spinner /> : <span className="size-1.5 rounded-full bg-current" />}{text}</Badge>
}

export const siteURL = (a: Pick<App, 'tls'>, d: string) => (a.tls === 'off' ? 'http://' : 'https://') + d
export const SiteLink = ({ app, domain }: { app: App; domain: string }) =>
  <a className="inline-flex max-w-full items-center gap-1 text-primary underline-offset-4 hover:underline" href={siteURL(app, domain)} target="_blank" rel="noopener noreferrer"><span className="truncate">{domain}</span><ExternalLink className="size-3.5 shrink-0" /></a>

export const Ago = ({ at, className }: { at: string; className?: string }) => <time dateTime={at} title={when(at)} className={cn('whitespace-nowrap tabular-nums', className)}>{ago(at)}</time>

export function PageHeader({ title, description, children }: { title: string; description?: ReactNode; children?: ReactNode }) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-x-6 gap-y-3">
      <div className="min-w-0"><h1 className="text-2xl font-semibold tracking-tight">{title}</h1>{description && <p className="mt-1 max-w-prose text-sm text-muted-foreground">{description}</p>}</div>
      {children && <div className="flex flex-wrap gap-2">{children}</div>}
    </div>
  )
}

export const Notice = ({ children, action }: { children: ReactNode; action?: ReactNode }) => (
  <div role="status" className="flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-3 text-sm"><TriangleAlert className="size-5 shrink-0 text-warning" /><p className="min-w-0 flex-1 basis-56">{children}</p>{action}</div>
)

/** A settings block: what it is on the left, its controls on the right. */
export function Section({ title, description, badge, footer, danger, children }: { title: string; description?: ReactNode; badge?: ReactNode; footer?: ReactNode; danger?: boolean; children: ReactNode }) {
  return (
    <section className="grid gap-x-10 items-start gap-y-3 lg:grid-cols-[17rem_minmax(0,1fr)]">
      <div><div className="flex items-center gap-2"><h2 className="font-semibold">{title}</h2>{badge}</div>{description && <p className="mt-1 max-w-prose text-sm text-muted-foreground">{description}</p>}</div>
      <div className={cn('min-w-0 overflow-hidden rounded-xl border bg-card', danger && 'border-destructive/40')}>
        <div className="grid min-w-0 gap-5 p-5">{children}</div>
        {footer && <div className="flex flex-wrap justify-end gap-2 border-t bg-muted/50 px-5 py-3">{footer}</div>}
      </div>
    </section>
  )
}

export function FormSection({ submit, danger, done, onSubmit, ...props }: Omit<ComponentProps<typeof Section>, 'footer'> & { submit: string; done?: string; onSubmit: () => unknown }) {
  const [busy, act] = useAction()
  return <form onSubmit={(e: FormEvent) => { e.preventDefault(); act(onSubmit, done) }}><Section {...props} danger={danger} footer={<Button type="submit" variant={danger ? 'destructive' : 'default'} disabled={busy}>{busy && <Spinner />}{submit}</Button>} /></form>
}

/** The row above a table or list: search, filters, count. */
export const Toolbar = ({ children }: { children: ReactNode }) => <div className="flex flex-wrap items-center gap-2 border-b p-3">{children}</div>

type ActionProps = ComponentProps<typeof Button> & { run: () => unknown; done?: string; icon?: ReactNode }
// onClick comes from a surrounding tooltip trigger; it must not replace run.
export function ActionButton({ run, done, icon, children, disabled, onClick, ...props }: ActionProps) {
  const [busy, act] = useAction()
  return <Button type="button" variant="outline" disabled={disabled || busy} {...props} onClick={(e) => { onClick?.(e); act(run, done) }}>{busy ? <Spinner /> : icon}{children}</Button>
}
export function IconAction({ label, ...props }: ActionProps & { label: string }) {
  return <Tooltip><TooltipTrigger asChild><ActionButton variant="ghost" size="icon" aria-label={label} {...props} /></TooltipTrigger><TooltipContent>{label}</TooltipContent></Tooltip>
}

export function F({ label, help, children, id }: { label: string; help?: ReactNode; children: ReactNode; id: string }) {
  return <Field><FieldLabel htmlFor={id}>{label}</FieldLabel>{children}{help && <FieldDescription>{help}</FieldDescription>}</Field>
}

export function CopyBox({ text, label, secret }: { text: string; label: string; secret?: boolean }) {
  const [ok, setOk] = useState(false)
  const [show, setShow] = useState(!secret)
  return (
    <div className="grid gap-1.5">
      <span className="text-sm font-medium">{label}</span>
      <div className="flex items-start gap-1 rounded-lg border bg-muted/60 p-1 pl-3">
        <code className="min-w-0 flex-1 py-1.5 text-xs break-all">{show ? text : '•'.repeat(24)}</code>
        {secret && <Button type="button" variant="ghost" size="icon-sm" aria-pressed={show} aria-label={t('Hiện ', 'Show ') + label} onClick={() => setShow(!show)}>{show ? <EyeOff /> : <Eye />}</Button>}
        <ActionButton variant="ghost" size="icon-sm" aria-label={t('Chép ', 'Copy ') + label} icon={ok ? <Check /> : <Copy />}
          run={async () => { await navigator.clipboard.writeText(text); setOk(true); setTimeout(() => setOk(false), 1500) }} />
      </div>
    </div>
  )
}

/** A password box with a button to show what was typed. */
export function PasswordInput(props: Omit<ComponentProps<typeof InputGroupInput>, 'type'>) {
  const [show, setShow] = useState(false)
  return <InputGroup><InputGroupInput {...props} type={show ? 'text' : 'password'} /><InputGroupAddon align="inline-end"><InputGroupButton size="icon-xs" aria-pressed={show} aria-label={t('Hiện mật khẩu', 'Show password')} onClick={() => setShow(!show)}>{show ? <EyeOff /> : <Eye />}</InputGroupButton></InputGroupAddon></InputGroup>
}

/** A dialog around one form; it closes itself when submit succeeds. */
export function FormDialog({ open, onClose, title, description, icon, submit, danger, wide, onSubmit, children, keepOpen }: {
  open: boolean; onClose: () => void; title: string; description?: string; icon?: ReactNode; submit: string; danger?: boolean; wide?: boolean; keepOpen?: boolean
  onSubmit: () => unknown; children?: ReactNode
}) {
  const [busy, act] = useAction()
  const send = async (e: FormEvent) => {
    e.preventDefault()
    e.stopPropagation()
    if ((await act(onSubmit)) && !keepOpen) onClose()
  }
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={cn('max-h-[90svh] overflow-y-auto', wide && 'sm:max-w-2xl')} {...(description ? {} : { 'aria-describedby': undefined })}>
        <form onSubmit={send} className="grid min-w-0 gap-5">
          <div className="flex items-center gap-3 pr-8">{icon}<DialogHeader><DialogTitle>{title}</DialogTitle>{description && <DialogDescription>{description}</DialogDescription>}</DialogHeader></div>
          {children}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>{keepOpen ? t('Đóng', 'Close') : t('Huỷ', 'Cancel')}</Button>
            <Button type="submit" variant={danger ? 'destructive' : 'default'} disabled={busy}>{busy && <Spinner />}{submit}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
