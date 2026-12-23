import { useRef, useState, type ClipboardEvent, type FormEvent } from 'react'
import { Plus, X } from '@/components/icons'
import { ConfigFields } from '@/components/app-form'
import { F, FormSection, Section } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { api, go, useAction, type Config } from '@/lib/api'
import { t } from '@/lib/i18n'
import type { Ctx } from './app'

type Row = { id: number; a: string; b: string }

/** An editable list of pairs: variables (name, value) or jobs (schedule, command). */
function Pairs({ rows, set, labels, hints, secret, add, onPaste }: { rows: Row[]; set: (r: Row[]) => void; labels: [string, string]; hints: [string, string]; secret?: boolean; add: string; onPaste?: (e: ClipboardEvent, id: number) => void }) {
  const next = useRef(rows.length + 1)
  const edit = (id: number, p: Partial<Row>) => set(rows.map((r) => (r.id === id ? { ...r, ...p } : r)))
  return (
    <div className="grid gap-2">
      {rows.map((r) => (
        <div key={r.id} className="grid grid-cols-[minmax(0,2fr)_minmax(0,3fr)_auto] items-start gap-2">
          <Input value={r.a} onChange={(e) => edit(r.id, { a: e.target.value })} onPaste={(e) => onPaste?.(e, r.id)} placeholder={hints[0]} aria-label={labels[0]} className="font-mono text-xs" spellCheck={false} />
          <Textarea rows={1} value={r.b} onChange={(e) => edit(r.id, { b: e.target.value })} placeholder={hints[1]} aria-label={labels[1]} className={'min-h-8 py-1.5 font-mono text-xs' + (secret ? ' masked' : '')} spellCheck={false} />
          <Button type="button" variant="ghost" size="icon" aria-label={t('Bỏ dòng này', 'Remove this row')} onClick={() => set(rows.filter((x) => x.id !== r.id))}><X /></Button>
        </div>
      ))}
      <div><Button type="button" variant="outline" size="sm" onClick={() => set([...rows, { id: Date.now() + next.current++, a: '', b: '' }])}><Plus />{add}</Button></div>
    </div>
  )
}

export function AppSettings({ d, reload }: Ctx) {
  const x = d.app, base = 'apps/' + x.name, runs = x.kind !== 'proxy'
  const [c, setC] = useState<Config>(() => ({ kind: x.kind, domains: x.domains, tls: x.tls, repo: x.repo, branch: x.branch, build: x.build, start: x.start, public: x.public, spa: x.spa, port: x.port, target: x.target, service: x.service, env: x.env, allowHost: x.allowHost, crons: x.crons, backupCron: x.backupCron }))
  const [env, setEnv] = useState<Row[]>(() => Object.entries(x.env || {}).sort().map(([a, b], id) => ({ id, a, b })))
  const [jobs, setJobs] = useState<Row[]>(() => (x.crons || []).map((j, id) => ({ id, a: j.spec, b: j.command })))
  const [cert, setCert] = useState(''), [key, setKey] = useState(''), [typed, setTyped] = useState('')
  const [busy, act] = useAction()
  const set = (p: Partial<Config>) => setC((o) => ({ ...o, ...p }))

  const now = JSON.stringify([c, env.map((r) => [r.a, r.b]), jobs.map((r) => [r.a, r.b])])
  const [saved, setSaved] = useState(now)
  const dirty = now !== saved

  const save = async () => {
    const used = (r: Row[]) => r.filter((y) => y.a.trim() || y.b.trim())
    await api('PUT', base, { ...c, env: Object.fromEntries(used(env).map((r) => [r.a.trim(), r.b])), crons: used(jobs).map((r) => ({ spec: r.a.trim(), command: r.b })) })
    setSaved(now)
    await reload()
  }
  const paste = (e: ClipboardEvent, id: number) => { // a whole .env file fills the list
    const found = e.clipboardData.getData('text').split(/\r?\n/).map((l) => l.match(/^\s*(?:export\s+)?([A-Za-z_]\w*)\s*=\s*(.*?)\s*$/)).filter((m) => m !== null)
    if (!found.length) return
    e.preventDefault()
    setEnv([...env.filter((r) => r.id !== id || r.a), ...found.map((m, i) => ({ id: Date.now() + i, a: m[1], b: m[2].replace(/^(["'])(.*)\1$/, '$2') }))])
  }
  const isPlugin = !!x.plugin
  return (
    <div className="grid gap-8">
      <form className="grid gap-8" onSubmit={(e: FormEvent) => { e.preventDefault(); act(save, t('Đã lưu', 'Saved')) }}>
        {x.kind !== 'worker' && <Section title={t('Tên miền và HTTPS', 'Domains and HTTPS')} description={t('Chứng chỉ được cấp và gia hạn tự động.', 'Certificates are issued and renewed for you.')}><ConfigFields value={c} set={set} plugin={isPlugin} parts={['domain']} /></Section>}
        {!isPlugin && <Section title={runs ? t('Mã nguồn và lệnh', 'Source and commands') : t('Đích', 'Target')} description={runs ? t('Áp dụng từ lần deploy tới.', 'Used from the next deploy.') : undefined}><ConfigFields value={c} set={set} parts={['source', 'more']} /></Section>}
        {isPlugin && <Section title={t('Nâng cao', 'Advanced')}><ConfigFields value={c} set={set} plugin parts={['more']} /></Section>}
        {runs && <Section title={t('Biến môi trường', 'Environment variables')} description={t('Dán cả file .env vào ô tên để thêm nhiều biến. Khởi động lại hoặc deploy để áp dụng.', 'Paste a whole .env file into a name box to add many at once. Restart or deploy to apply.')}>
          <Pairs secret rows={env} set={setEnv} labels={[t('Tên biến', 'Variable name'), t('Giá trị', 'Value')]} hints={['DATABASE_URL', 'postgres://user:pass@127.0.0.1:5432/shop']} add={t('Thêm biến', 'Add variable')} onPaste={paste} /></Section>}
        {runs && <Section title={t('Lịch chạy', 'Schedule')} description={t('Kiểu cron: phút, giờ, ngày, tháng, thứ. Ví dụ 0 3 * * * là 3 giờ sáng mỗi ngày, theo giờ của máy chủ.', 'Cron style: minute, hour, day, month, weekday. For example 0 3 * * * is 3 am every day, server time.')}>
          <Pairs rows={jobs} set={setJobs} labels={[t('Lịch', 'Schedule'), t('Lệnh định kỳ', 'Scheduled command')]} hints={['0 3 * * *', 'npm run cleanup']} add={t('Thêm lịch', 'Add job')} />
          <F id="backupCron" label={t('Lịch sao lưu tự động', 'Automatic backup schedule')} help={t('Để trống để tắt.', 'Leave empty to turn off.')}><Input id="backupCron" value={c.backupCron} onChange={(e) => set({ backupCron: e.target.value.trimStart() })} placeholder="30 3 * * *" className="max-w-xs font-mono" /></F></Section>}
        <div className="sticky bottom-3 z-5 flex flex-wrap items-center justify-end gap-2 rounded-xl border bg-card p-3 shadow-lg"><span role="status" className={'mr-auto pl-2 text-sm ' + (dirty ? 'font-medium text-warning' : 'text-muted-foreground')}>{dirty ? t('Có thay đổi chưa lưu', 'Unsaved changes') : t('Mọi thay đổi đã được lưu', 'Everything is saved')}</span>
          {runs && x.current && x.kind !== 'static' && <Button type="button" variant="outline" disabled={busy} onClick={(e) => { if (e.currentTarget.form!.reportValidity()) act(async () => { await save(); await api('POST', base + '/restart'); await reload() }, t('Đã lưu và khởi động lại', 'Saved and restarted')) }}>{t('Lưu và khởi động lại', 'Save and restart')}</Button>}
          <Button type="submit" disabled={busy || !dirty}>{t('Lưu', 'Save')}</Button></div>
      </form>
      {x.kind !== 'worker' && <FormSection title={t('Chứng chỉ của tôi', 'My own certificate')} description={t('Dùng cho Cloudflare Origin hoặc chứng chỉ đã mua. Bỏ qua nếu để tự động.', 'For Cloudflare Origin or a purchased certificate. Skip this when HTTPS is automatic.')} submit={t('Cài chứng chỉ', 'Install certificate')} done={t('Đã cài chứng chỉ', 'Certificate installed')}
        onSubmit={async () => { await api('PUT', base + '/cert', { cert, key }); setCert(''); setKey(''); set({ tls: 'custom' }); setSaved((o) => { const v = JSON.parse(o); v[0].tls = 'custom'; return JSON.stringify(v) }); await reload() }}>
        <div className="grid gap-5 sm:grid-cols-2"><F id="cert" label={t('Chứng chỉ (PEM)', 'Certificate (PEM)')}><Textarea id="cert" required rows={4} value={cert} onChange={(e) => setCert(e.target.value)} className="max-h-40 font-mono text-xs" placeholder="-----BEGIN CERTIFICATE-----" /></F>
          <F id="certkey" label={t('Khoá riêng (PEM)', 'Private key (PEM)')}><Textarea id="certkey" required rows={4} value={key} onChange={(e) => setKey(e.target.value)} className="masked max-h-40 font-mono text-xs" placeholder="-----BEGIN PRIVATE KEY-----" /></F></div></FormSection>}
      <FormSection danger title={t('Xoá ứng dụng', 'Delete app')} description={t('Xoá mã nguồn, container và toàn bộ dữ liệu. Các bản sao lưu được giữ lại trên máy chủ.', 'Removes the code, containers and all data. Backups stay on the server.')} submit={t('Xoá ứng dụng', 'Delete app')} done={t('Đã xoá', 'Deleted')}
        onSubmit={async () => { if (typed !== x.name) throw new Error(t('Tên nhập vào không khớp', 'The name does not match')); await api('DELETE', base); go('apps') }}>
        <F id="typed" label={t(`Nhập "${x.name}" để xác nhận`, `Type "${x.name}" to confirm`)}><Input id="typed" value={typed} onChange={(e) => setTyped(e.target.value)} placeholder={x.name} className="max-w-xs" autoComplete="off" spellCheck={false} /></F></FormSection>
    </div>
  )
}
