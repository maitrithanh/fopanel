import { useState } from 'react'
import { Search } from '@/components/icons'
import { AppTable, CreateButton, NoApps } from '@/components/app-table'
import { kinds, PageHeader, Toolbar } from '@/components/common'
import { Card } from '@/components/ui/card'
import { InputGroup, InputGroupAddon, InputGroupInput } from '@/components/ui/input-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { useData } from '@/lib/data'
import { t } from '@/lib/i18n'

export function SearchBox({ value, onChange, label }: { value: string; onChange: (v: string) => void; label: string }) {
  return <InputGroup className="sm:max-w-xs"><InputGroupInput type="search" value={value} onChange={(e) => onChange(e.target.value)} placeholder={label} aria-label={label} /><InputGroupAddon><Search /></InputGroupAddon></InputGroup>
}

export function Apps() {
  const { o, reload } = useData()
  const [q, setQ] = useState('')
  const [kind, setKind] = useState('all')
  const [state, setState] = useState('all')
  const s = q.trim().toLowerCase()
  const show = o?.apps.filter((a) => (!s || [a.name, ...(a.domains || [])].some((x) => x.includes(s))) && (kind === 'all' || (a.plugin ? 'plugin' : a.kind) === kind) && (state === 'all' || a.status === state)) || []
  const pick = (value: string, set: (v: string) => void, label: string, opts: [string, string][]) => (
    <Select value={value} onValueChange={set}><SelectTrigger aria-label={label} className="flex-1 sm:flex-none"><SelectValue /></SelectTrigger><SelectContent>{opts.map(([v, l]) => <SelectItem key={v} value={v}>{l}</SelectItem>)}</SelectContent></Select>
  )
  return (
    <>
      <PageHeader title={t('Ứng dụng', 'Apps')} description={t('Mọi website, dịch vụ và plugin trên máy chủ này.', 'Every site, service and plugin on this server.')}><CreateButton /></PageHeader>
      <Card className="gap-0 py-0">
        <Toolbar>
          <SearchBox value={q} onChange={setQ} label={t('Tìm theo tên hoặc tên miền', 'Search by name or domain')} />
          {pick(kind, setKind, t('Loại', 'Type'), [['all', t('Mọi loại', 'All types')], ...Object.entries(kinds()).map(([k, [l]]) => [k, l] as [string, string]), ['plugin', 'Plugin']])}
          {pick(state, setState, t('Trạng thái', 'Status'), [['all', t('Mọi trạng thái', 'All statuses')], ['running', t('Đang chạy', 'Running')], ['down', t('Không chạy', 'Not running')], ['stopped', t('Đã dừng', 'Stopped')], ['idle', t('Chưa deploy', 'Not deployed')]])}
          {o && <span className="ml-auto px-1 text-muted-foreground tabular-nums">{show.length} / {o.apps.length}</span>}
        </Toolbar>
        {!o ? <Skeleton className="m-4 h-40" /> : !o.apps.length ? <NoApps /> : show.length ? <AppTable apps={show} reload={reload} /> : <p className="p-10 text-center text-muted-foreground">{t('Không có ứng dụng nào khớp bộ lọc.', 'No app matches these filters.')}</p>}
      </Card>
    </>
  )
}
