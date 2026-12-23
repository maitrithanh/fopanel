import { useState } from 'react'
import { Play, RotateCw, Square, Upload, UploadCloud, X } from '@/components/icons'
import { toast } from 'sonner'
import { ActionButton, Ago, AppIcon, CopyBox, FormDialog, kindName, siteURL, SiteLink, StatusBadge } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Breadcrumb, BreadcrumbItem, BreadcrumbLink, BreadcrumbList, BreadcrumbPage, BreadcrumbSeparator } from '@/components/ui/breadcrumb'
import { ParamFields } from '@/components/app-form'
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Empty, EmptyContent, EmptyDescription, EmptyHeader, EmptyMedia, EmptyTitle } from '@/components/ui/empty'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableRow } from '@/components/ui/table'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, get, go, pickFile, stream, useAction, usePoll, type Action, type AppDetail } from '@/lib/api'
import { useData } from '@/lib/data'
import { day, say, t, tx } from '@/lib/i18n'
import { Backups, Console, Files, Logs } from './app-tabs'
import { AppSettings } from './app-settings'

export type Ctx = { d: AppDetail; reload: () => Promise<void> }

function PluginAction({ name, action, onClose }: { name: string; action: Action; onClose: () => void }) {
  const [vals, setVals] = useState<Record<string, string>>({})
  const [out, setOut] = useState('')
  return (
    <FormDialog open onClose={onClose} keepOpen title={tx(action.label)} submit={tx(action.label)} onSubmit={async () => { setOut(''); await stream(`apps/${name}/action`, { id: action.id, params: vals }, (s) => setOut((o) => o + s)) }}>
      <ParamFields params={action.params} values={vals} set={setVals} />
      {out && <pre className="max-h-72 overflow-auto rounded-lg bg-muted p-3 text-xs">{out}</pre>}
    </FormDialog>
  )
}

function Setup({ d }: Ctx) {
  const x = d.app, { admin } = useData()
  if (x.current || x.kind === 'proxy') return null
  return <Card><Empty><EmptyHeader><EmptyMedia variant="icon"><UploadCloud /></EmptyMedia><EmptyTitle>{t('Chưa có bản nào chạy', 'Nothing is live yet')}</EmptyTitle><EmptyDescription>{x.repo || x.plugin ? t('Bấm nút xanh ở trên để lấy về và chạy.', 'Press the blue button above to fetch and run it.') : t('Tải lên file zip chứa mã nguồn, hoặc thêm kho git trong Cài đặt.', 'Upload a zip of the source, or add a git repository in Settings.')}</EmptyDescription></EmptyHeader>
    {admin && !x.repo && !x.plugin && <EmptyContent><Button variant="outline" asChild><a href={`#/app/${x.name}/settings`}>{t('Thêm kho git', 'Add a git repository')}</a></Button></EmptyContent>}</Empty></Card>
}

function OverviewTab({ d, reload }: Ctx) {
  const x = d.app, { admin, deployer } = useData()
  const [action, setAction] = useState<Action>()
  const facts: [string, React.ReactNode][] = [[t('Loại', 'Type'), x.plugin ? `Plugin ${d.plugin?.name || x.plugin}` : kindName(x)]]
  if (x.target) facts.push([t('Đích', 'Target'), <code className="text-xs">{x.target}</code>])
  if (x.repo) facts.push([t('Kho git', 'Git repository'), <span className="break-all">{x.repo}{x.branch && ` (${x.branch})`}</span>])
  if (x.curPort) facts.push([t('Địa chỉ trong máy chủ', 'Address on the server'), <code className="text-xs">127.0.0.1:{x.curPort}</code>])
  if (x.since) facts.push([t('Chạy từ', 'Running since'), <Ago at={x.since} />])
  if (d.dataDir && x.kind !== 'proxy') facts.push([t('Dữ liệu lâu dài (DATA_DIR)', 'Persistent data (DATA_DIR)'), <code className="text-xs break-all">{d.dataDir}</code>])
  const hook = x.domains?.length ? siteURL(x, x.domains[0]) + '/.well-known/fopanel/deploy' : `${location.origin}/hook/${x.name}`
  const rows = [...(x.releases || [])].reverse()
  return (
    <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_21rem]">
      <div className="grid gap-4">
        <Setup d={d} reload={reload} />
        {x.kind !== 'worker' && <Card className="gap-0 pb-0"><CardHeader className="pb-3"><CardTitle><h2>{t('Tên miền và HTTPS', 'Domains and HTTPS')}</h2></CardTitle>{admin && <CardAction><Button variant="link" size="sm" className="h-auto px-0" asChild><a href={`#/app/${x.name}/settings`}>{t('Sửa', 'Edit')}</a></Button></CardAction>}</CardHeader>
          {x.domains?.length ? <ul className="divide-y border-t">{x.domains.map((n) => { const c = x.certs.find((y) => y.domain === n); return (
            <li key={n} className="grid gap-1 px-4 py-3"><div className="flex flex-wrap items-center justify-between gap-2"><SiteLink app={x} domain={n} /><span className={c?.error ? 'text-destructive' : 'text-muted-foreground'}>{x.tls === 'off' ? t('Chỉ HTTP', 'HTTP only') : c?.error ? t('Lỗi chứng chỉ', 'Certificate error') : c?.expires ? t('Chứng chỉ tới ', 'Certificate until ') + day(c.expires) : t('Đang chờ chứng chỉ', 'Waiting for a certificate')}</span></div>
              {c?.error && <p className="text-xs break-words text-muted-foreground">{c.error}</p>}</li>) })}</ul>
            : <p className="border-t px-4 py-5 text-muted-foreground">{t('Chưa gắn tên miền.', 'No domain yet.')}{admin && t(' Thêm tên miền để người khác truy cập được.', ' Add one so others can reach it.')}</p>}</Card>}
        {rows.length > 0 && <Card className="gap-0 pb-0"><CardHeader className="pb-3"><CardTitle><h2>{t('Các bản đã deploy', 'Releases')}</h2></CardTitle></CardHeader>
          <div className="border-t"><Table><TableBody>{rows.map((r) => <TableRow key={r.id}>
            <TableCell className="w-full max-w-0 py-3 pl-4"><div className="truncate font-medium">{r.message || r.id}</div><div className="flex gap-2 text-xs text-muted-foreground">{r.commit && <code>{r.commit}</code>}<Ago at={r.at} /></div></TableCell>
            <TableCell className="pr-4 text-right">{r.id === x.current ? <Badge variant="secondary" className="bg-success/10 text-success">{t('Đang dùng', 'Live')}</Badge> : deployer && <ActionButton size="sm" done={t('Đã chuyển bản', 'Switched')} run={async () => { await api('POST', `apps/${x.name}/rollback?id=${r.id}`); await reload() }}>{t('Quay về bản này', 'Go back to this')}</ActionButton>}</TableCell>
          </TableRow>)}</TableBody></Table></div></Card>}
        {admin && x.repo && <Card><CardHeader><CardTitle><h2>{t('Tự deploy khi push', 'Deploy on push')}</h2></CardTitle><CardDescription>{t('Trên GitHub, mở Settings, Webhooks rồi thêm địa chỉ và secret này. GitLab: dán secret vào ô Secret token.', 'On GitHub open Settings, Webhooks, and add this address and secret. GitLab: put the secret in Secret token.')}</CardDescription></CardHeader>
          <CardContent className="grid gap-4">
            <CopyBox label={t('Địa chỉ', 'Address')} text={hook} /><CopyBox label="Secret" secret text={x.hookSecret} />
            {d.deployKey && x.repo.startsWith('git@') && <CopyBox label={t('Khoá deploy, thêm vào Deploy keys của kho với quyền đọc', 'Deploy key, add it under Deploy keys with read access')} text={d.deployKey} />}
          </CardContent></Card>}
      </div>
      <div className="grid gap-4">
        {admin && !!d.plugin?.actions?.length && x.current && <Card><CardHeader><CardTitle><h2>{t('Thao tác', 'Actions')}</h2></CardTitle></CardHeader><CardContent className="grid gap-2">{d.plugin.actions.map((a) => <Button key={a.id} variant="outline" onClick={() => setAction(a)}>{tx(a.label)}</Button>)}</CardContent></Card>}
        <Card><CardHeader><CardTitle><h2>{t('Thông tin', 'Details')}</h2></CardTitle></CardHeader><CardContent><dl className="grid grid-cols-[minmax(0,1fr)] gap-3">{facts.map(([k, v]) => <div key={k}><dt className="text-xs text-muted-foreground">{k}</dt><dd className="mt-0.5 break-words">{v}</dd></div>)}</dl></CardContent></Card>
      </div>
      {action && <PluginAction name={x.name} action={action} onClose={() => setAction(undefined)} />}
    </div>
  )
}

export function AppPage({ name, tab }: { name: string; tab?: string }) {
  const { data: d, error, reload } = usePoll(() => get<AppDetail>('apps/' + name), 2500, name)
  const [busy, act] = useAction()
  const { admin, deployer } = useData()
  if (!d) return error ? <Empty><EmptyHeader><EmptyTitle>{say(error)}</EmptyTitle></EmptyHeader><Button variant="outline" asChild><a href="#/apps">{t('Về danh sách ứng dụng', 'Back to apps')}</a></Button></Empty> : <Skeleton className="h-60 rounded-xl" />
  const x = d.app, base = 'apps/' + name
  const op = (o: string) => async () => { await api('POST', `${base}/${o}`); await reload() }
  const proxy = x.kind === 'proxy'
  const tabs = ([['overview', t('Tổng quan', 'Overview')], ['logs', 'Log'], ['console', t('Chạy lệnh', 'Console')], ['files', t('File', 'Files')], ['backups', t('Sao lưu', 'Backups')], ['settings', t('Cài đặt', 'Settings')]] as const).filter(([k]) => (admin || k === 'overview' || k === 'logs') && (!proxy || k === 'overview' || k === 'settings'))
  const current = tabs.find(([k]) => k === tab)?.[0] || 'overview'
  const upload = () => pickFile('.zip', (f) => act(async () => { await api('POST', base + '/deploy', f, 'application/zip'); await reload(); go(`app/${name}/logs`); toast(t('Đã tải lên, đang deploy', 'Uploaded, deploying')) }))
  return (
    <>
      <div className="grid gap-4">
        <Breadcrumb><BreadcrumbList><BreadcrumbItem><BreadcrumbLink href="#/apps">{t('Ứng dụng', 'Apps')}</BreadcrumbLink></BreadcrumbItem><BreadcrumbSeparator /><BreadcrumbItem><BreadcrumbPage>{name}</BreadcrumbPage></BreadcrumbItem></BreadcrumbList></Breadcrumb>
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex min-w-0 items-center gap-4"><AppIcon size="lg" kind={x.kind} plugin={x.plugin} /><div className="min-w-0"><div className="flex flex-wrap items-center gap-x-3 gap-y-1"><h1 className="text-2xl font-semibold tracking-tight">{name}</h1><StatusBadge app={x} /></div><div className="mt-0.5 text-sm text-muted-foreground">{x.domains?.length ? <SiteLink app={x} domain={x.domains[0]} /> : kindName(x)}</div></div></div>
          <div className="flex flex-wrap gap-2">
        {!deployer ? null : x.deploying ? <ActionButton icon={<X />} run={op('cancel')}>{t('Huỷ deploy', 'Cancel deploy')}</ActionButton> : <>
          {x.status === 'stopped' ? <ActionButton icon={<Play />} run={op('start')} done={t('Đã chạy', 'Started')}>{t('Chạy', 'Start')}</ActionButton>
            : (x.current || proxy) && <ActionButton icon={<Square />} run={op('stop')} done={t('Đã dừng', 'Stopped')}>{t('Dừng', 'Stop')}</ActionButton>}
          {x.current && x.kind !== 'static' && !proxy && x.status !== 'stopped' && <ActionButton icon={<RotateCw />} run={op('restart')} done={t('Đã khởi động lại', 'Restarted')}>{t('Khởi động lại', 'Restart')}</ActionButton>}
          {d.canZip && !proxy && !x.plugin && <Button variant={x.repo ? 'outline' : 'default'} disabled={busy} onClick={upload}><Upload />{t('Tải lên zip', 'Upload zip')}</Button>}
          {!proxy && (x.repo || x.plugin) && <ActionButton variant="default" icon={<UploadCloud />} run={async () => { await op('deploy')(); go(`app/${name}/logs`) }}>{x.plugin ? t('Cập nhật', 'Update') : 'Deploy'}</ActionButton>}
        </>}
          </div>
        </div>
      </div>
      <Tabs value={current} onValueChange={(k) => go(`app/${name}/${k}`)} className="min-w-0 gap-4">
        <div className="overflow-x-auto overflow-y-hidden border-b [scrollbar-width:none]"><TabsList variant="line">{tabs.map(([k, l]) => <TabsTrigger key={k} value={k}>{l}</TabsTrigger>)}</TabsList></div>
        <TabsContent value="overview"><OverviewTab d={d} reload={reload} /></TabsContent>
        <TabsContent value="logs"><Logs d={d} reload={reload} /></TabsContent>
        <TabsContent value="console"><Console d={d} reload={reload} /></TabsContent>
        <TabsContent value="files"><Files d={d} reload={reload} /></TabsContent>
        <TabsContent value="backups"><Backups d={d} reload={reload} /></TabsContent>
        <TabsContent value="settings"><AppSettings d={d} reload={reload} /></TabsContent>
      </Tabs>
    </>
  )
}
