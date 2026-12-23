import { useState } from 'react'
import { Download, ExternalLink, Trash2, Upload } from '@/components/icons'
import { AppIcon, F, FormDialog, Notice, PageHeader, Section } from '@/components/common'
import { HostAccess, ParamFields } from '@/components/app-form'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { api, go, pickFile, useAction, words, type Plugin } from '@/lib/api'
import { useData } from '@/lib/data'
import { t, tx } from '@/lib/i18n'
import { SearchBox } from './apps'

function Install({ pl, onClose }: { pl: Plugin; onClose: () => void }) {
  const [name, setName] = useState(pl.id)
  const [domains, setDomains] = useState('')
  const [host, setHost] = useState(false)
  const [vals, setVals] = useState<Record<string, string>>(() => Object.fromEntries((pl.params || []).map((p) => [p.key, p.default || ''])))
  return (
    <FormDialog open onClose={onClose} icon={<AppIcon size="lg" plugin={pl.id} />} title={t('Cài ', 'Install ') + pl.name} description={tx(pl.description)} submit={t('Cài đặt', 'Install')}
      onSubmit={async () => { await api('POST', 'apps', { name, plugin: pl.id, params: vals, config: { domains: words(domains), allowHost: host } }); go(`app/${name}/logs`) }}>
      <F id="name" label={t('Tên', 'Name')}><Input id="name" required placeholder={pl.id} value={name} onChange={(e) => setName(e.target.value)} spellCheck={false} /></F>
      {pl.web && <F id="domain" label={t('Tên miền', 'Domain')} help={t('Có thể thêm sau.', 'You can add it later.')}><Input id="domain" value={domains} onChange={(e) => setDomains(e.target.value)} placeholder="blog.example.com" spellCheck={false} /></F>}
      <ParamFields params={pl.params} values={vals} set={setVals} />
      {!pl.builtin && <HostAccess checked={host} onChange={setHost} />}
      <details className="min-w-0 text-sm"><summary className="cursor-pointer text-muted-foreground">{t('Xem plugin sẽ chạy gì', 'See what this runs')}</summary><pre className="mt-2 max-h-60 overflow-auto rounded-lg bg-muted p-3 text-xs">{pl.compose}</pre></details>
    </FormDialog>
  )
}

const categories = () => [['all', t('Tất cả', 'All')], ['database', t('Cơ sở dữ liệu', 'Databases')], ['website', 'Website'], ['tool', t('Công cụ', 'Tools')], ['mine', t('Tự thêm', 'Added by you')]] as const

/** `pick` comes from the address: #/plugins/mysql opens the MySQL install form. */
export function Plugins({ pick }: { pick?: string }) {
  const { o, plugins: list, reloadPlugins: reload } = useData()
  const [q, setQ] = useState('')
  const [cat, setCat] = useState('all')
  const [repo, setRepo] = useState('')
  const [remove, setRemove] = useState<Plugin>()
  const [busy, act] = useAction()
  const added = t('Đã thêm plugin', 'Plugin added')
  const inCat = (p: Plugin, c: string) => c === 'all' || (c === 'mine' ? !p.builtin : p.category === c)
  const s = q.trim().toLowerCase()
  const show = list?.filter((p) => inCat(p, cat) && (!s || `${p.name} ${tx(p.description)}`.toLowerCase().includes(s)))
  const chosen = list?.find((p) => p.id === pick)
  return (
    <>
      <PageHeader title={t('Kho plugin', 'Plugins')} description={t('Cài database, website và công cụ bằng một nút. Mỗi plugin chạy trong container riêng.', 'Install databases, sites and tools with one click. Each plugin runs in its own containers.')} />
      {o && !o.docker && <div className="rounded-xl border border-warning/30 bg-notice"><Notice action={<Button variant="outline" size="sm" asChild><a href="https://docs.docker.com/engine/install/" target="_blank" rel="noopener noreferrer">{t('Cách cài Docker', 'How to install Docker')}</a></Button>}>{t('Máy này chưa có Docker nên chưa cài được plugin.', 'Docker is missing on this server, so plugins cannot be installed yet.')}</Notice></div>}
      <div className="flex flex-wrap items-center gap-3">
        <div role="group" aria-label={t('Nhóm', 'Category')} className="flex flex-wrap gap-1.5">{categories().filter(([c]) => list?.some((p) => inCat(p, c))).map(([c, l]) => <Button key={c} size="sm" variant={cat === c ? 'default' : 'outline'} aria-pressed={cat === c} onClick={() => setCat(c)}>{l}</Button>)}</div>
        <div className="w-full sm:ml-auto sm:w-72"><SearchBox value={q} onChange={setQ} label={t('Tìm plugin', 'Search plugins')} /></div>
      </div>
      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {!show && [0, 1, 2].map((i) => <Skeleton key={i} className="h-44 rounded-xl" />)}
        {show?.map((pl) => {
          const used = o?.apps.filter((a) => a.plugin === pl.id) || []
          return (
            <Card key={pl.id} role="article" className="gap-3">
              <CardHeader><div className="flex items-center gap-3"><AppIcon size="lg" plugin={pl.id} /><div className="min-w-0"><CardTitle><h2>{pl.name}</h2></CardTitle><CardDescription className="text-xs">{t('Bản', 'Version')} {pl.version}</CardDescription></div></div></CardHeader>
              <CardContent className="grid flex-1 content-between gap-3"><p className="text-muted-foreground">{tx(pl.description)}</p>
                {pl.website && <a href={pl.website} target="_blank" rel="noopener noreferrer" className="inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground hover:underline">{new URL(pl.website).host.replace(/^www\./, '')}<ExternalLink className="size-3.5" /></a>}</CardContent>
              <CardFooter className="justify-between gap-3 py-3">
                <span className="min-w-0 truncate text-muted-foreground">{used.length ? <>{t('Đang dùng: ', 'In use: ')}{used.map((a, i) => <span key={a.name}>{i > 0 && ', '}<a className="text-primary hover:underline" href={'#/app/' + a.name}>{a.name}</a></span>)}</> : t('Chưa cài', 'Not installed')}</span>
                <div className="flex gap-2">
                  {!pl.builtin && <Button variant="ghost" size="icon" aria-label={`${t('Gỡ', 'Remove')} ${pl.name}`} onClick={() => setRemove(pl)}><Trash2 /></Button>}
                  <Button variant={used.length ? 'outline' : 'default'} disabled={o && !o.docker} onClick={() => go('plugins/' + pl.id)}><Download />{used.length ? t('Cài thêm', 'Install another') : t('Cài đặt', 'Install')}</Button>
                </div>
              </CardFooter>
            </Card>
          )
        })}
      </div>
      {show && !show.length && <p className="p-10 text-center text-muted-foreground">{t('Không có plugin nào khớp.', 'No plugin matches.')}</p>}
      <Section title={t('Thêm plugin khác', 'Add another plugin')} description={t('Plugin là một thư mục có plugin.json và compose.yaml. Nó chỉ chạy trong container, không chạy mã trên máy chủ.', 'A plugin is a folder with plugin.json and compose.yaml. It runs in containers only, never as code on the server.')}>
        <form className="flex flex-wrap gap-2" onSubmit={(e) => { e.preventDefault(); act(async () => { await api('POST', 'plugins', { repo }); setRepo(''); await reload() }, added) }}>
          <Input className="min-w-0 flex-1 basis-64" required value={repo} onChange={(e) => setRepo(e.target.value)} placeholder="https://github.com/you/my-plugin.git" aria-label={t('Kho git của plugin', 'Plugin git repository')} />
          <Button type="submit" disabled={busy}>{t('Thêm từ git', 'Add from git')}</Button>
          <Button type="button" variant="outline" disabled={busy} onClick={() => pickFile('.zip', (f) => act(async () => { await api('POST', 'plugins', f, 'application/zip'); await reload() }, added))}><Upload />{t('Tải lên zip', 'Upload zip')}</Button>
        </form>
      </Section>
      {chosen && <Install key={chosen.id} pl={chosen} onClose={() => { if (location.hash.startsWith('#/plugins/')) go('plugins') }} />}
      {remove && <FormDialog open danger onClose={() => setRemove(undefined)} title={t(`Gỡ ${remove.name} khỏi kho?`, `Remove ${remove.name} from the catalogue?`)} description={t('Nếu còn ứng dụng đang dùng plugin này, hãy xoá ứng dụng đó trước.', 'If an app still uses it, delete that app first.')} submit={t('Gỡ', 'Remove')} onSubmit={async () => { await api('DELETE', 'plugins/' + remove.id); await reload() }} />}
    </>
  )
}
