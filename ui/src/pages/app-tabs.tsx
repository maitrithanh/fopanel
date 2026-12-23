import { Fragment, useEffect, useRef, useState, type FormEvent, type KeyboardEvent } from 'react'
import { Archive, Copy, Download, File, FilePlus, Folder, FolderPlus, History, Pencil, Save, Trash2, Upload } from '@/components/icons'
import { ActionButton, Ago, F, FormDialog, IconAction } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { Textarea } from '@/components/ui/textarea'
import { api, get, pickFile, stream, useAction, usePoll, type Entry } from '@/lib/api'
import { size, t, when } from '@/lib/i18n'
import type { Ctx } from './app'
import { SearchBox } from './apps'

/** Output box that follows new lines unless the reader has scrolled up. */
function Output({ text, empty }: { text: string; empty: string }) {
  const ref = useRef<HTMLPreElement>(null)
  const stick = useRef(true)
  useEffect(() => { const e = ref.current; if (e && stick.current) e.scrollTop = e.scrollHeight }, [text])
  return <pre ref={ref} tabIndex={0} data-output onScroll={(e) => { const x = e.currentTarget; stick.current = x.scrollTop + x.clientHeight > x.scrollHeight - 30 }} className="h-[min(60svh,34rem)] overflow-auto rounded-xl bg-zinc-950 p-4 font-mono text-xs leading-relaxed break-words whitespace-pre-wrap text-zinc-100">{text || <span className="text-zinc-400">{empty}</span>}</pre>
}

function saveText(name: string, text: string) {
  const href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
  Object.assign(document.createElement('a'), { href, download: name }).click()
  setTimeout(() => URL.revokeObjectURL(href), 1000)
}

export function Logs({ d }: Ctx) {
  const x = d.app, compose = x.kind === 'compose'
  const [which, setWhich] = useState(() => (x.deploying || !x.current || x.kind === 'static' ? 'deploy' : compose ? 'containers' : 'app'))
  const [text, setText] = useState('')
  const [q, setQ] = useState('')
  const touched = useRef(false)
  // Someone who arrives right after pressing Deploy wants the deploy log.
  useEffect(() => { if (x.deploying && !touched.current) setWhich('deploy') }, [x.deploying])
  useEffect(() => {
    let live = true, off = -1, timer: number
    setText('')
    const pull = async () => {
      try {
        const r = await get<{ text: string; offset: number }>(`apps/${x.name}/log?which=${which}&offset=${off}`)
        if (!live) return
        const fresh = which === 'containers' || off < 0 || r.offset < off // a new deploy starts the file again
        off = r.offset
        if (fresh || r.text) setText((o) => (fresh ? r.text : (o + r.text).slice(-300000)))
      } catch { /* the next round tries again */ }
      if (live) timer = window.setTimeout(pull, which === 'containers' ? 4000 : 1000)
    }
    pull()
    return () => { live = false; clearTimeout(timer) }
  }, [which, x.name])
  const f = q.trim().toLowerCase()
  const shown = f ? text.split('\n').filter((l) => l.toLowerCase().includes(f)).join('\n') : text
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center gap-2"><Select value={which} onValueChange={(v) => { touched.current = true; setWhich(v) }}><SelectTrigger aria-label={t('Nguồn', 'Source')} className="w-60"><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem value="deploy">{t('Lần deploy gần nhất', 'Latest deploy')}</SelectItem><SelectItem value="app">{t('Ứng dụng', 'App')}</SelectItem>{compose && <SelectItem value="containers">Containers</SelectItem>}</SelectContent></Select>
        <div className="min-w-48 flex-1"><SearchBox value={q} onChange={setQ} label={t('Lọc dòng log', 'Filter log lines')} /></div>
        <ActionButton icon={<Copy />} disabled={!shown} done={t('Đã chép log', 'Log copied')} run={() => navigator.clipboard.writeText(shown)}>{t('Chép', 'Copy')}</ActionButton>
        <Button variant="outline" disabled={!shown} onClick={() => saveText(`${x.name}-${which}.log`, shown)}><Download />{t('Tải về', 'Download')}</Button></div>
      <Output text={shown} empty={f && text ? t('Không có dòng nào khớp.', 'No line matches.') : t('Chưa có gì ở đây.', 'Nothing here yet.')} />
    </div>
  )
}

export function Console({ d }: Ctx) {
  const [cmd, setCmd] = useState('')
  const [out, setOut] = useState('')
  const [busy, act] = useAction()
  const past = useRef<string[]>([]), back = useRef(0)
  const recall = (e: KeyboardEvent) => { // up and down walk through earlier commands
    const step = { ArrowUp: 1, ArrowDown: -1 }[e.key]
    if (!step || !past.current.length) return
    e.preventDefault()
    back.current = Math.min(past.current.length, Math.max(0, back.current + step))
    setCmd(back.current ? past.current[past.current.length - back.current] : '')
  }
  const run = (e: FormEvent) => {
    e.preventDefault()
    const c = cmd
    past.current.push(c)
    back.current = 0
    setCmd('')
    setOut((o) => o + `$ ${c}\n`)
    act(() => stream(`apps/${d.app.name}/exec`, { command: c }, (s) => setOut((o) => (o + s).slice(-300000))))
  }
  return (
    <div className="grid gap-3">
      <form onSubmit={run} className="flex gap-2"><Input value={cmd} onChange={(e) => setCmd(e.target.value)} onKeyDown={recall} required autoFocus spellCheck={false} autoCapitalize="none" autoComplete="off" className="font-mono" placeholder="npm run migrate" aria-label={t('Lệnh', 'Command')} /><Button type="submit" disabled={busy}>{t('Chạy lệnh', 'Run')}</Button></form>
      <Output text={out} empty={d.app.kind === 'compose' ? t('Lệnh chạy bên trong container.', 'Commands run inside the container.') : t('Lệnh chạy trong thư mục của bản đang dùng, bằng user riêng của ứng dụng.', "Commands run in the live release folder, as the app's own user.")} />
    </div>
  )
}

type Ask = { title: string; hint?: string; value: string; danger?: string; run: (v: string) => unknown }

export function Files({ d }: Ctx) {
  const x = d.app, base = `apps/${x.name}`
  const [path, setPath] = useState(x.current ? 'releases/' + x.current : '')
  const { data: list, reload } = usePoll(() => get<Entry[]>(`${base}/files?path=${encodeURIComponent(path)}`), 0, path)
  const [ask, setAsk] = useState<Ask>()
  const [input, setInput] = useState('')
  const [edit, setEdit] = useState<{ path: string; text: string; crlf: boolean }>()
  const at = (n: string) => (path ? path + '/' : '') + n
  const file = (p: string) => `${base}/file?path=${encodeURIComponent(p)}`
  const put = (p: string, body: BodyInit) => api('PUT', file(p), body, 'application/octet-stream')
  const op = (o: string, p: string, to = '') => api('POST', base + '/files', { op: o, path: p, to })
  const [, act] = useAction()
  const prompt = (a: Ask) => { setInput(a.value); setAsk(a) }
  const open = async (e: Entry) => {
    const p = at(e.name)
    if (e.dir) return setPath(p)
    const download = () => { location.href = '/api/' + file(p) }
    if (e.size > 1 << 20) return download()
    const buf = await (await api('GET', file(p))).arrayBuffer()
    try {
      const text = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true }).decode(buf)
      if (text.includes('\0')) return download()
      setEdit({ path: p, text: text.replace(/\r\n/g, '\n'), crlf: text.includes('\r\n') })
    } catch { download() } // not text
  }
  if (edit) return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2"><code className="text-xs break-all">{edit.path}</code><div className="flex gap-2">
        <Button variant="outline" onClick={() => { setEdit(undefined); reload() }}>{t('Đóng', 'Close')}</Button>
        <Button variant="outline" asChild><a href={'/api/' + file(edit.path)}><Download />{t('Tải về', 'Download')}</a></Button>
        <ActionButton variant="default" icon={<Save />} done={t('Đã lưu', 'Saved')} run={() => put(edit.path, edit.crlf ? edit.text.replace(/\n/g, '\r\n') : edit.text)}>{t('Lưu', 'Save')}</ActionButton></div></div>
      <Textarea placeholder={t('File trống', 'Empty file')} value={edit.text} onChange={(e) => setEdit({ ...edit, text: e.target.value })} spellCheck={false} aria-label={edit.path} className="h-[min(65svh,40rem)] font-mono text-xs [field-sizing:fixed]" />
    </div>
  )
  const parts = path.split('/').filter(Boolean)
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center font-mono text-xs">{[x.name, ...parts].map((s, i) => <Fragment key={i}>{i > 0 && '/'}<Button variant="link" size="sm" className="px-1.5" onClick={() => setPath(parts.slice(0, i).join('/'))}>{s}</Button></Fragment>)}</div>
        {path && <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={() => pickFile('', (f) => act(async () => { await put(at(f.name), f); await reload() }, t('Đã tải lên', 'Uploaded')))}><Upload />{t('Tải file lên', 'Upload file')}</Button>
          <Button variant="outline" onClick={() => prompt({ title: t('Tạo file', 'New file'), hint: 'config.json', value: '', run: (n) => put(at(n), '') })}><FilePlus />{t('Tạo file', 'New file')}</Button>
          <Button variant="outline" onClick={() => prompt({ title: t('Tạo thư mục', 'New folder'), hint: 'uploads', value: '', run: (n) => op('mkdir', at(n)) })}><FolderPlus />{t('Tạo thư mục', 'New folder')}</Button></div>}
      </div>
      <Card className="py-0">{!list ? <Skeleton className="m-4 h-24" /> : !list.length ? <p className="p-10 text-center text-muted-foreground">{t('Thư mục trống', 'Empty folder')}</p> : (
        <Table><TableHeader><TableRow className="bg-muted/50 hover:bg-muted/50 [&_th]:text-muted-foreground"><TableHead className="pl-4">{t('Tên', 'Name')}</TableHead><TableHead className="text-right">{t('Cỡ', 'Size')}</TableHead><TableHead className="hidden sm:table-cell">{t('Sửa lúc', 'Changed')}</TableHead><TableHead><span className="sr-only">{t('Thao tác', 'Actions')}</span></TableHead></TableRow></TableHeader><TableBody>{list.map((e) => <TableRow key={e.name}>
          <TableCell className="pl-4"><Button variant="link" className="gap-2 px-0 text-foreground" onClick={() => act(() => open(e))}>{e.dir ? <Folder className="text-primary" /> : <File className="text-muted-foreground" />}{e.name}</Button></TableCell>
          <TableCell className="text-right text-muted-foreground tabular-nums">{e.dir ? '' : size(e.size)}</TableCell><TableCell className="hidden text-muted-foreground sm:table-cell"><Ago at={e.at} /></TableCell>
          <TableCell className="w-24 pr-4 text-right">{path && <><IconAction label={t('Đổi tên', 'Rename')} icon={<Pencil />} run={() => prompt({ title: t('Đổi tên', 'Rename'), hint: e.name, value: e.name, run: (n) => op('rename', at(e.name), at(n)) })} /><IconAction label={t('Xoá', 'Delete')} icon={<Trash2 />} run={() => prompt({ title: t('Xoá?', 'Delete?'), value: '', danger: at(e.name), run: () => op('delete', at(e.name)) })} /></>}</TableCell>
        </TableRow>)}</TableBody></Table>)}</Card>
      {ask && <FormDialog open onClose={() => setAsk(undefined)} title={ask.title} description={ask.danger} danger={!!ask.danger} submit={ask.danger ? t('Xoá', 'Delete') : ask.title} onSubmit={async () => { await ask.run(input); await reload() }}>
        {!ask.danger && <F id="ask" label={t('Tên', 'Name')}><Input id="ask" required autoFocus placeholder={ask.hint} value={input} onChange={(e) => setInput(e.target.value)} /></F>}</FormDialog>}
    </div>
  )
}

export function Backups({ d }: Ctx) {
  const base = `apps/${d.app.name}`
  const { data: list, reload } = usePoll(() => get<Entry[]>(base + '/backups'), 0)
  const [pick, setPick] = useState<string>()
  return (
    <div className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3"><p className="max-w-prose text-sm text-muted-foreground">{t('Sao lưu thư mục DATA_DIR. Ứng dụng tạm dừng trong lúc chép để dữ liệu nhất quán. Giữ 7 bản mới nhất. ', 'Backs up the DATA_DIR folder. The app pauses while files are copied so the data stays consistent. The 7 newest are kept. ')}{d.app.backupCron ? <>{t('Lịch tự động: ', 'Automatic: ')}<code>{d.app.backupCron}</code></> : <a className="text-primary hover:underline" href={`#/app/${d.app.name}/settings`}>{t('Đặt lịch tự động', 'Set a schedule')}</a>}</p>
        <ActionButton variant="default" icon={<Archive />} done={t('Đã sao lưu', 'Backed up')} run={async () => { await api('POST', base + '/backup'); await reload() }}>{t('Sao lưu ngay', 'Back up now')}</ActionButton></div>
      <Card className={list?.length ? 'py-0' : ''}>{!list ? <CardContent><Skeleton className="h-16" /></CardContent> : !list.length ? <p className="p-6 text-center text-muted-foreground">{t('Chưa có bản sao lưu nào. Đặt lịch tự động trong tab Cài đặt.', 'No backups yet. Set a schedule in the Settings tab.')}</p> : (
        <Table><TableHeader><TableRow className="bg-muted/50 hover:bg-muted/50 [&_th]:text-muted-foreground"><TableHead className="pl-4">{t('Lúc', 'Time')}</TableHead><TableHead>{t('Cỡ', 'Size')}</TableHead><TableHead><span className="sr-only">{t('Thao tác', 'Actions')}</span></TableHead></TableRow></TableHeader><TableBody>{list.map((b) => <TableRow key={b.name}><TableCell className="pl-4 tabular-nums">{when(b.at)}</TableCell><TableCell className="text-muted-foreground tabular-nums">{size(b.size)}</TableCell>
          <TableCell className="pr-4"><div className="flex justify-end gap-2"><Button variant="outline" size="sm" asChild><a href={`/api/${base}/backups/${b.name}`}><Download />{t('Tải về', 'Download')}</a></Button><Button variant="outline" size="sm" onClick={() => setPick(b.name)}><History />{t('Khôi phục', 'Restore')}</Button></div></TableCell></TableRow>)}</TableBody></Table>)}</Card>
      {pick && <FormDialog open danger onClose={() => setPick(undefined)} title={t('Khôi phục bản này?', 'Restore this backup?')} description={t('Dữ liệu hiện tại của ứng dụng sẽ bị thay thế.', "The app's current data will be replaced.")} submit={t('Khôi phục', 'Restore')} onSubmit={() => api('POST', `${base}/restore?id=${pick}`)} />}
    </div>
  )
}
