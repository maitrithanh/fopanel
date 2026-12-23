import { Fragment, useState } from 'react'
import { PageHeader, Toolbar } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { get, usePoll, type Audit } from '@/lib/api'
import { actionName, clock, day, t } from '@/lib/i18n'
import { SearchBox } from './apps'

const failed = (e: Audit) => / failed$/.test(e.action)

export function Activity() {
  const { data } = usePoll(() => get<Audit[]>('audit'), 10000)
  const [q, setQ] = useState('')
  const [bad, setBad] = useState(false)
  const s = q.trim().toLowerCase()
  const show = data?.filter((e) => (!bad || failed(e)) && (!s || `${actionName(e.action)} ${e.detail} ${e.ip} ${e.user}`.toLowerCase().includes(s))) || []
  return (
    <>
      <PageHeader title={t('Nhật ký', 'Activity')} description={t('Ai đã làm gì trên panel, 200 việc gần nhất.', 'Who did what on the panel, the latest 200 entries.')} />
      <Card className="gap-0 py-0">
        <Toolbar><div className="min-w-48 flex-1 sm:max-w-xs"><SearchBox value={q} onChange={setQ} label={t('Tìm trong nhật ký', 'Search activity')} /></div>
          <Button variant={bad ? 'default' : 'outline'} aria-pressed={bad} onClick={() => setBad(!bad)}>{t('Chỉ xem lỗi', 'Failures only')}</Button>
          {data && <span className="ml-auto px-1 text-muted-foreground tabular-nums">{show.length} / {data.length}</span>}</Toolbar>
        {!data ? <Skeleton className="m-4 h-40" /> : <Table>
          <TableHeader><TableRow className="[&_th]:text-muted-foreground"><TableHead className="w-24 pl-4">{t('Giờ', 'Time')}</TableHead><TableHead>{t('Người làm', 'Who')}</TableHead><TableHead>{t('Việc', 'Action')}</TableHead><TableHead>{t('Chi tiết', 'Detail')}</TableHead><TableHead className="hidden pr-4 sm:table-cell">{t('Địa chỉ IP', 'IP address')}</TableHead></TableRow></TableHeader>
          <TableBody>{show.map((e, i) => (
            <Fragment key={i}>
              {(!i || day(show[i - 1].at) !== day(e.at)) && <TableRow className="bg-muted/50 hover:bg-muted/50"><TableHead scope="colgroup" colSpan={5} className="h-9 pl-4 text-xs">{day(e.at)}</TableHead></TableRow>}
              <TableRow><TableCell className="pl-4 text-muted-foreground tabular-nums">{clock(+new Date(e.at) / 1000)}</TableCell><TableCell>{e.user || <span className="text-muted-foreground">{t('Hệ thống', 'System')}</span>}</TableCell><TableCell className={failed(e) ? 'font-medium text-destructive' : 'font-medium'}>{actionName(e.action)}</TableCell><TableCell className="min-w-40 break-words whitespace-normal">{e.detail}</TableCell><TableCell className="hidden pr-4 text-muted-foreground tabular-nums sm:table-cell">{e.ip}</TableCell></TableRow>
            </Fragment>
          ))}</TableBody>
        </Table>}
        {data && !show.length && <p className="p-10 text-center text-muted-foreground">{t('Không có mục nào khớp.', 'Nothing matches.')}</p>}
      </Card>
    </>
  )
}
