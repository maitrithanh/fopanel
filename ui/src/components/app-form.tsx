import { useState, type ComponentProps, type ReactNode } from 'react'
import { Checkbox } from '@/components/ui/checkbox'
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { api, go, words, type Config, type Kind, type Param } from '@/lib/api'
import { t, tx } from '@/lib/i18n'
import { AppIcon, F, FormDialog, kinds } from './common'

export const emptyConfig = (kind: Kind): Config => ({ kind, domains: [], tls: 'auto', repo: '', branch: '', build: '', start: '', public: '', spa: false, port: 0, target: '', service: '', env: {}, allowHost: false, crons: [], backupCron: '' })

const code = { spellCheck: false, autoCapitalize: 'none', autoComplete: 'off' } as const

export function HostAccess({ checked, onChange }: { checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <Field orientation="horizontal">
      <Checkbox id="allowHost" checked={checked} onCheckedChange={(v) => onChange(v === true)} />
      <FieldContent><FieldLabel htmlFor="allowHost">{t('Cho phép truy cập máy chủ', 'Allow host access')}</FieldLabel>
        <FieldDescription>{t('Container có thể mở cổng ra internet, đọc file của máy và chiếm quyền root. Chỉ bật với dự án bạn tin tưởng.', 'Containers may open public ports, read host files and take over the server. Only for projects you trust.')}</FieldDescription></FieldContent>
    </Field>
  )
}

/** The values a plugin asks for, at install or for one of its actions. */
export function ParamFields({ params, values, set }: { params?: Param[] | null; values: Record<string, string>; set: (v: Record<string, string>) => void }) {
  return params?.map((p) => {
    const label = tx(p.label) || p.key
    return <F key={p.key} id={p.key} label={label} help={p.generate && t('Để trống, panel sẽ tạo một giá trị mạnh.', 'Leave it empty and the panel creates a strong one.')}>
      <Input id={p.key} {...code} required={!p.generate && !p.default} pattern={p.pattern || undefined} value={values[p.key] || ''} onChange={(e) => set({ ...values, [p.key]: e.target.value })}
        placeholder={p.default || (p.generate ? t('Tự tạo', 'Generated') : t('Nhập ', 'Enter ') + label[0].toLowerCase() + label.slice(1))} /></F>
  })
}

type Part = 'source' | 'domain' | 'more'

/** Fields of one part of an app's configuration; only those its type uses. */
export function ConfigFields({ value: c, set, plugin, parts }: { value: Config; set: (p: Partial<Config>) => void; plugin?: boolean; parts: Part[] }) {
  const has = (...ks: Kind[]) => ks.includes(c.kind)
  // Kept as typed text so a space between two domains is not swallowed while typing.
  const [domains, setDomains] = useState((c.domains || []).join(' '))
  const text = (key: 'repo' | 'branch' | 'build' | 'start' | 'public' | 'target' | 'service', p: ComponentProps<typeof Input>) =>
    <Input id={key} value={c[key]} onChange={(e) => set({ [key]: e.target.value })} {...code} {...p} />
  const git = !has('proxy') && !plugin
  const list: [Part, ReactNode][] = [
    ['source', has('proxy') && <F id="target" label={t('Địa chỉ đích', 'Target')} help={t('Dịch vụ đang chạy mà tên miền sẽ trỏ tới.', 'The running service the domain should reach.')}>{text('target', { placeholder: 'http://127.0.0.1:3000', required: true })}</F>],
    ['source', git && <F id="repo" label={t('Kho git', 'Git repository')} help={t('Để trống nếu bạn tải lên file zip. Kho riêng tư: git@github.com:you/app.git', 'Leave empty to upload a zip. Private repository: git@github.com:you/app.git')}>{text('repo', { placeholder: 'https://github.com/you/app.git' })}</F>],
    ['more', git && <F id="branch" label={t('Nhánh', 'Branch')} help={t('Để trống để dùng nhánh mặc định.', 'Leave empty for the default branch.')}>{text('branch', { placeholder: 'main' })}</F>],
    ['source', has('static', 'process', 'worker') && <F id="build" label={t('Lệnh build', 'Build command')} help={t('Để trống nếu không cần build.', 'Leave empty if there is nothing to build.')}>{text('build', { placeholder: 'npm ci && npm run build' })}</F>],
    ['source', has('static') && <F id="public" label={t('Thư mục xuất bản', 'Folder to publish')} help={t('Để trống nếu index.html nằm ngay ngoài cùng.', 'Leave empty if index.html is at the top.')}>{text('public', { placeholder: 'dist' })}</F>],
    ['source', has('process', 'worker') && <F id="start" label={t('Lệnh chạy', 'Start command')} help={has('process') && t('Ứng dụng phải lắng nghe ở cổng trong biến PORT.', 'The app must listen on the port in the PORT variable.')}>{text('start', { placeholder: 'node server.js', required: true })}</F>],
    ['domain', !has('worker') && <F id="domains" label={t('Tên miền', 'Domains')} help={t('Trỏ bản ghi A về máy chủ này. Nhiều tên miền thì cách nhau bằng dấu cách.', 'Point an A record at this server. Separate several with spaces.')}>
      <Input id="domains" value={domains} placeholder="shop.example.com" {...code} onChange={(e) => { setDomains(e.target.value); set({ domains: words(e.target.value) }) }} /></F>],
    ['domain', !has('worker') && <F id="tls" label="HTTPS">
      <Select value={c.tls || 'auto'} onValueChange={(v) => set({ tls: v as Config['tls'] })}>
        <SelectTrigger id="tls" className="w-full"><SelectValue /></SelectTrigger>
        <SelectContent><SelectItem value="auto">{t("Tự động (Let's Encrypt)", "Automatic (Let's Encrypt)")}</SelectItem><SelectItem value="custom">{t('Chứng chỉ của tôi', 'My own certificate')}</SelectItem><SelectItem value="off">{t('Tắt, chỉ dùng HTTP', 'Off, plain HTTP')}</SelectItem></SelectContent>
      </Select></F>],
    ['more', has('compose') && !plugin && <F id="service" label={t('Service chính', 'Main service')} help={t('Nơi chạy lệnh và lịch định kỳ.', 'Where commands and scheduled jobs run.')}>{text('service', { placeholder: 'web' })}</F>],
    ['more', has('process', 'compose') && <F id="port" label={t('Cổng cố định', 'Fixed port')} help={t('Để trống để panel tự chọn và deploy không gián đoạn.', 'Leave empty: the panel picks one and deploys without downtime.')}>
      <Input id="port" type="number" min={1024} max={65535} placeholder={t('Tự chọn', 'Automatic')} value={c.port || ''} onChange={(e) => set({ port: Number(e.target.value) || 0 })} /></F>],
  ]
  const shown = list.filter(([p, el]) => el && parts.includes(p))
  return (
    <>
      {shown.length > 0 && <div className="grid gap-5 sm:grid-cols-2">{shown.map(([, el], i) => <div key={i} className={shown.length % 2 && i === 0 ? 'sm:col-span-2' : ''}>{el}</div>)}</div>}
      {parts.includes('source') && has('static') && <Field orientation="horizontal"><Checkbox id="spa" checked={c.spa} onCheckedChange={(v) => set({ spa: v === true })} /><FieldLabel htmlFor="spa">{t('Ứng dụng một trang: đường dẫn lạ trả về index.html', 'Single-page app: unknown paths serve index.html')}</FieldLabel></Field>}
      {parts.includes('more') && has('compose') && <HostAccess checked={c.allowHost} onChange={(v) => set({ allowHost: v })} />}
    </>
  )
}

export function CreateApp({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [name, setName] = useState('')
  const [c, setC] = useState(() => emptyConfig('static'))
  const set = (p: Partial<Config>) => setC((o) => ({ ...o, ...p }))
  return (
    <FormDialog open={open} onClose={onClose} wide title={t('Tạo ứng dụng', 'Create app')} description={t('Chọn loại, đặt tên, rồi chỉ nơi lấy mã nguồn. Mọi thứ đều sửa lại được sau.', 'Pick a type, name it, then say where the code is. You can change all of it later.')} submit={t('Tạo ứng dụng', 'Create app')}
      onSubmit={async () => {
        await api('POST', 'apps', { name, config: c })
        go(`app/${name}` + (c.repo ? '/logs' : ''))
      }}>
      <RadioGroup value={c.kind} onValueChange={(k) => setC(emptyConfig(k as Kind))} className="grid gap-2 sm:grid-cols-2" aria-label={t('Loại ứng dụng', 'App type')}>
        {Object.entries(kinds()).map(([k, [title, sub]]) => (
          <FieldLabel key={k} htmlFor={'kind-' + k} className="last:sm:col-span-2"><Field orientation="horizontal"><AppIcon kind={k as Kind} /><FieldContent className="gap-0.5"><FieldTitle>{title}</FieldTitle><FieldDescription className="text-xs">{sub}</FieldDescription></FieldContent><RadioGroupItem value={k} id={'kind-' + k} /></Field></FieldLabel>
        ))}
      </RadioGroup>
      <F id="name" label={t('Tên', 'Name')} help={t('Chữ thường, số và dấu gạch ngang.', 'Lowercase letters, digits and dashes.')}>
        <Input id="name" required value={name} onChange={(e) => setName(e.target.value)} placeholder="shop" pattern="[a-z][a-z0-9\-]{0,30}[a-z0-9]" {...code} /></F>
      <ConfigFields key={c.kind} value={c} set={set} parts={['source', 'domain']} />
      {c.kind !== 'proxy' && /* A browser cannot point at a bad field inside closed details, so open them. */
      <details className="rounded-lg border" onInvalidCapture={(e) => { e.currentTarget.open = true }}><summary className="cursor-pointer px-4 py-3 text-sm font-medium">{t('Tuỳ chọn thêm', 'More options')}</summary>
        <div className="grid gap-5 border-t p-4"><ConfigFields key={c.kind} value={c} set={set} parts={['more']} /></div></details>}
    </FormDialog>
  )
}
