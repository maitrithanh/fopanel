import { useState } from 'react'
import { AppWindow, MoreHorizontal, Play, Plus, RotateCw, FileText, Settings, Square, UploadCloud } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, go, useAction, type App } from '@/lib/api'
import { useData } from '@/lib/data'
import { day, t } from '@/lib/i18n'
import { Ago, AppIcon, kindName, SiteLink, StatusBadge } from './common'
import { CreateApp } from './app-form'

export function CreateButton() {
  const [open, setOpen] = useState(false)
  if (!useData().admin) return null
  return <><Button onClick={() => setOpen(true)}><Plus />{t('Tạo ứng dụng', 'Create app')}</Button>{open && <CreateApp open onClose={() => setOpen(false)} />}</>
}

export const NoApps = () => useData().admin ? (
  <Empty><EmptyHeader><EmptyMedia variant="icon"><AppWindow /></EmptyMedia><EmptyTitle>{t('Chưa có ứng dụng nào', 'No apps yet')}</EmptyTitle>
    <EmptyDescription>{t('Tạo từ kho git, file zip, hoặc cài sẵn WordPress và MySQL từ Kho plugin.', 'Create one from a git repository or a zip, or install WordPress or MySQL from Plugins.')}</EmptyDescription></EmptyHeader>
    <EmptyContent className="flex-row justify-center"><CreateButton /><Button variant="outline" asChild><a href="#/plugins">{t('Mở Kho plugin', 'Open Plugins')}</a></Button></EmptyContent></Empty>
) : (
  <Empty><EmptyHeader><EmptyMedia variant="icon"><AppWindow /></EmptyMedia><EmptyTitle>{t('Bạn chưa được giao ứng dụng nào', 'No apps are assigned to you yet')}</EmptyTitle><EmptyDescription>{t('Hãy nhờ quản trị viên thêm ứng dụng vào tài khoản của bạn.', 'Ask an administrator to add apps to your account.')}</EmptyDescription></EmptyHeader></Empty>
)

function Https({ app }: { app: App }) {
  if (app.kind === 'worker' || !app.domains?.length) return null
  if (app.tls === 'off') return <span className="text-muted-foreground">{t('Tắt', 'Off')}</span>
  const c = app.certs.find((x) => x.error) || app.certs[0]
  if (c?.error) return <span className="text-destructive" title={c.error}>{t('Lỗi', 'Error')}</span>
  return c?.expires ? <>{t('Tới', 'Until')} {day(c.expires)}</> : <span className="text-muted-foreground">{t('Đang chờ', 'Pending')}</span>
}

function RowMenu({ app: a, reload }: { app: App; reload: () => Promise<void> }) {
  const [busy, act] = useAction()
  const { admin, deployer } = useData()
  const op = (o: string, done: string) => () => act(async () => { await api('POST', `apps/${a.name}/${o}`); await reload() }, done)
  const live = a.current && a.kind !== 'static' && a.kind !== 'proxy'
  if (!deployer) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild><Button variant="ghost" size="icon" disabled={busy || a.deploying} aria-label={`${t('Thao tác', 'Actions')} ${a.name}`}><MoreHorizontal /></Button></DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-44">
        {(a.repo || a.plugin) && <DropdownMenuItem onSelect={() => act(async () => { await api('POST', `apps/${a.name}/deploy`); go(`app/${a.name}/logs`) })}><UploadCloud />Deploy</DropdownMenuItem>}
        {live && a.status !== 'stopped' && <DropdownMenuItem onSelect={op('restart', t('Đã khởi động lại', 'Restarted'))}><RotateCw />{t('Khởi động lại', 'Restart')}</DropdownMenuItem>}
        {a.status === 'stopped' ? <DropdownMenuItem onSelect={op('start', t('Đã chạy', 'Started'))}><Play />{t('Chạy', 'Start')}</DropdownMenuItem>
          : (a.current || a.kind === 'proxy') && <DropdownMenuItem onSelect={op('stop', t('Đã dừng', 'Stopped'))}><Square />{t('Dừng', 'Stop')}</DropdownMenuItem>}
        {!admin && <DropdownMenuItem onSelect={() => go(`app/${a.name}/logs`)}><FileText />Log</DropdownMenuItem>}
        {admin && <DropdownMenuItem onSelect={() => go(`app/${a.name}/settings`)}><Settings />{t('Cài đặt', 'Settings')}</DropdownMenuItem>}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** On a phone only name, status and the menu stay; the domain moves under the name. */
export function AppTable({ apps, reload, compact }: { apps: App[]; reload: () => Promise<void>; compact?: boolean }) {
  const none = <span className="text-muted-foreground">{t('Chưa gắn', 'None')}</span>
  const wide = 'hidden lg:table-cell'
  const last = (a: App) => a.releases?.find((r) => r.id === a.current)
  return (
    <Table>
      <TableHeader><TableRow className="bg-muted/50 hover:bg-muted/50 [&_th]:text-muted-foreground"><TableHead className="pl-4">{t('Tên', 'Name')}</TableHead><TableHead>{t('Trạng thái', 'Status')}</TableHead><TableHead className="hidden sm:table-cell">{t('Tên miền', 'Domain')}</TableHead>
        {!compact && <><TableHead className={wide}>HTTPS</TableHead><TableHead className={wide}>{t('Cổng', 'Port')}</TableHead><TableHead className={wide}>{t('Deploy gần nhất', 'Last deploy')}</TableHead></>}
        <TableHead className="w-12 pr-4"><span className="sr-only">{t('Thao tác', 'Actions')}</span></TableHead></TableRow></TableHeader>
      <TableBody>
        {apps.map((a) => (
          <TableRow key={a.name}>
            <TableCell className="pl-4"><div className="flex items-center gap-3 py-1"><AppIcon kind={a.kind} plugin={a.plugin} /><div className="min-w-0"><a href={'#/app/' + a.name} className="font-medium hover:underline">{a.name}</a><div className="max-w-40 truncate text-xs text-muted-foreground">{kindName(a)}</div></div></div></TableCell>
            <TableCell><StatusBadge app={a} />{a.restarts > 0 && <div className="mt-1 text-xs text-muted-foreground">{t(`Tự khởi động lại ${a.restarts} lần`, `Restarted ${a.restarts} times`)}</div>}</TableCell>
            <TableCell className="hidden max-w-60 sm:table-cell">{a.domains?.length ? a.domains.map((d) => <div key={d}><SiteLink app={a} domain={d} /></div>) : a.kind !== 'worker' && none}</TableCell>
            {!compact && <><TableCell className={wide}><Https app={a} /></TableCell><TableCell className={wide + ' tabular-nums'}>{a.curPort || ''}</TableCell><TableCell className={wide + ' text-muted-foreground'}>{last(a) && <Ago at={last(a)!.at} />}</TableCell></>}
            <TableCell className="pr-4 text-right"><RowMenu app={a} reload={reload} /></TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}
