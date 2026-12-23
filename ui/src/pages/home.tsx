import type { ComponentType, ReactNode } from 'react'
import { AppWindow, Cpu, Disk, Memory } from '@/components/icons'
import { AppTable, CreateButton, NoApps } from '@/components/app-table'
import { Ago, Notice, PageHeader } from '@/components/common'
import { UsageChart } from '@/components/usage-chart'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Progress } from '@/components/ui/progress'
import { Skeleton } from '@/components/ui/skeleton'
import { get, usePoll, type Audit, type Sample } from '@/lib/api'
import { useData } from '@/lib/data'
import { actionName, duration, size, t } from '@/lib/i18n'

const pct = (a = 0, b = 0) => (b ? Math.round((a / b) * 100) : 0)
const osName = (s: string) => ({ linux: 'Linux', darwin: 'macOS', windows: 'Windows' })[s] || s

function Stat({ icon: Icon, label, value, sub, percent }: { icon: ComponentType<{ className?: string }>; label: string; value: string; sub: string; percent?: number }) {
  const high = percent == null ? 0 : percent >= 90 ? 2 : percent >= 75 ? 1 : 0
  return (
    <Card className="gap-3">
      <CardContent className="grid gap-3">
        <div className="flex items-center gap-2 text-muted-foreground"><Icon className="size-5" />{label}</div>
        <div className="flex flex-wrap items-baseline justify-between gap-x-3"><span className="text-3xl font-semibold tracking-tight tabular-nums">{value}</span><span className="text-xs text-muted-foreground">{high ? <b className={high > 1 ? 'text-destructive' : 'text-warning'}>{high > 1 ? t('Gần đầy', 'Nearly full') : t('Hơi cao', 'Getting high')}</b> : sub}</span></div>
        {percent != null && <Progress value={percent} aria-label={label} className={high > 1 ? '[&_[data-slot=progress-indicator]]:bg-destructive' : high ? '[&_[data-slot=progress-indicator]]:bg-warning' : ''} />}
      </CardContent>
    </Card>
  )
}

export function Home() {
  const { o, me, admin, reload } = useData()
  const { data: samples } = usePoll(() => get<Sample[]>('metrics'), 10000)
  const { data: audit } = usePoll(async () => (admin ? get<Audit[]>('audit') : []), 15000, me.role)
  const h = o?.host
  const link = (href: string, label: string) => <Button variant="outline" size="sm" asChild><a href={href}>{label}</a></Button>
  const todo: ReactNode[] = !o ? [] : [
    ...o.warnings.map((w) => <Notice key={w}>{t('Cổng website không mở được: ', 'A site port could not be opened: ')}<code>{w}</code></Notice>),
    ...o.apps.filter((a) => a.status === 'down').map((a) => <Notice key={a.name} action={link(`#/app/${a.name}/logs`, t('Xem log', 'View log'))}><b className="font-medium">{a.name}</b> {t('đang không chạy.', 'is not running.')}</Notice>),
    ...o.apps.filter((a) => a.certs.some((c) => c.error)).map((a) => <Notice key={a.name + '-tls'} action={link(`#/app/${a.name}`, t('Xem lỗi', 'View error'))}>{t('Chưa lấy được chứng chỉ HTTPS cho ', 'Could not get an HTTPS certificate for ')}<b className="font-medium">{a.name}</b>.</Notice>),
    !me.totp && <Notice key="totp" action={link('#/account', t('Bật ngay', 'Turn it on'))}>{t('Tài khoản của bạn chưa bật xác thực hai bước. Ai biết mật khẩu là vào được.', 'Two-step login is off for your account. Anyone with your password can sign in.')}</Notice>,
    admin && !o.isolated && h?.os === 'linux' && <Notice key="iso">{t('Các ứng dụng đang dùng chung một user. Cài bằng ', 'Apps currently share one user. Install with ')}<code className="rounded bg-muted px-1 py-0.5 text-xs">sudo fopanel install</code>{t(' để tách riêng từng ứng dụng.', ' to isolate each one.')}</Notice>,
  ].filter(Boolean)
  const has = (ok: boolean) => ok ? t('Đã cài', 'Installed') : <span className="text-warning">{t('Chưa cài', 'Not installed')}</span>
  const facts: [string, ReactNode][] = !o || !h ? [] : [
    [t('Tên máy', 'Hostname'), h.hostname], [t('Hệ điều hành', 'System'), `${osName(h.os)} ${h.arch}`], [t('Đã chạy', 'Uptime'), h.uptime ? duration(h.uptime) : '?'],
    ['Docker', has(o.docker)], ['Git', has(o.git)], [t('Bản fopanel', 'fopanel version'), o.version],
  ]
  return (
    <>
      <PageHeader title={t('Tổng quan', 'Dashboard')} description={t('Tình trạng máy chủ và các ứng dụng đang chạy.', 'How the server and its apps are doing.')}><CreateButton /></PageHeader>
      {todo.length > 0 && <section aria-label={t('Cần chú ý', 'Needs attention')} className="divide-y divide-warning/20 rounded-xl border border-warning/30 bg-notice">{todo}</section>}
      <div className="grid grid-cols-2 gap-3 sm:gap-4 xl:grid-cols-4">
        {!o || !h ? [0, 1, 2, 3].map((i) => <Skeleton key={i} className="h-32 rounded-xl" />) : <>
          <Stat icon={AppWindow} label={t('Ứng dụng đang chạy', 'Apps running')} value={`${o.apps.filter((a) => a.status === 'running').length} / ${o.apps.length}`} sub={(n => n ? t(`${n} chưa chạy`, `${n} not running`) : t('Tất cả đang chạy', 'All running'))(o.apps.filter((a) => a.status !== 'running').length)} />
          <Stat icon={Cpu} label="CPU" value={Math.round(h.cpu || 0) + '%'} sub={t(`${h.cores} nhân`, `${h.cores} cores`)} percent={Math.round(h.cpu || 0)} />
          <Stat icon={Memory} label="RAM" value={pct(h.memUsed, h.memTotal) + '%'} sub={`${size(h.memUsed)} / ${size(h.memTotal)}`} percent={pct(h.memUsed, h.memTotal)} />
          <Stat icon={Disk} label={t('Ổ đĩa', 'Disk')} value={pct(h.diskUsed, h.diskTotal) + '%'} sub={`${size(h.diskUsed)} / ${size(h.diskTotal)}`} percent={pct(h.diskUsed, h.diskTotal)} />
        </>}
      </div>
      <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_21rem]">
        <div className="grid content-start gap-4">
          <Card className="gap-0 pb-0">
            <CardHeader className="pb-3"><CardTitle><h2>{t('Ứng dụng', 'Apps')}</h2></CardTitle><CardAction><Button variant="link" size="sm" className="h-auto px-0" asChild><a href="#/apps">{t('Xem tất cả', 'View all')}</a></Button></CardAction></CardHeader>
            {!o ? <Skeleton className="m-4 h-24" /> : o.apps.length ? <AppTable compact apps={o.apps.slice(0, 6)} reload={reload} /> : <NoApps />}
          </Card>
          <Card><CardHeader><CardTitle><h2>{t('CPU và RAM', 'CPU and memory')}</h2></CardTitle></CardHeader><CardContent>{samples ? <UsageChart points={samples} /> : <Skeleton className="h-52" />}</CardContent></Card>
        </div>
        <div className="grid content-start gap-4">
          <Card><CardHeader><CardTitle><h2>{t('Máy chủ', 'Server')}</h2></CardTitle></CardHeader><CardContent><dl className="grid gap-2.5">{facts.map(([k, v]) => <div key={k} className="flex justify-between gap-4"><dt className="shrink-0 text-muted-foreground">{k}</dt><dd className="min-w-0 truncate">{v}</dd></div>)}</dl></CardContent></Card>
          {admin && <Card>
            <CardHeader><CardTitle><h2>{t('Hoạt động gần đây', 'Recent activity')}</h2></CardTitle><CardAction><Button variant="link" size="sm" className="h-auto px-0" asChild><a href="#/activity">{t('Mở nhật ký', 'Open activity')}</a></Button></CardAction></CardHeader>
            <CardContent><ul className="grid gap-3">{audit?.slice(0, 8).map((e, i) => <li key={i} className="flex min-w-0 items-baseline justify-between gap-3"><span className="min-w-0 truncate"><span className={/ failed$/.test(e.action) ? 'font-medium text-destructive' : 'font-medium'}>{actionName(e.action)}</span> <span className="text-muted-foreground">{e.detail || e.user}</span></span><Ago at={e.at} className="text-xs text-muted-foreground" /></li>)}</ul></CardContent>
          </Card>}
        </div>
      </div>
    </>
  )
}
