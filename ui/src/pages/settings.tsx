import { useEffect, useState } from 'react'
import { F, FormSection, PageHeader } from '@/components/common'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { api, get, usePoll, words } from '@/lib/api'
import { t } from '@/lib/i18n'

type S = { settings: { panelDomain: string; allowIPs: string[] | null }; yourIP: string }

export function PanelSettings() {
  const { data: s, reload } = usePoll(() => get<S>('settings'), 0)
  const [domain, setDomain] = useState('')
  const [ips, setIps] = useState('')
  useEffect(() => { if (s) { setDomain(s.settings.panelDomain); setIps((s.settings.allowIPs || []).join('\n')) } }, [s])
  return (
    <>
      <PageHeader title={t('Cài đặt', 'Settings')} description={t('Địa chỉ của panel và những ai được mở nó.', 'Where the panel lives and who may open it.')} />
      {!s ? <Skeleton className="h-60 rounded-xl" /> : (
        <div className="grid gap-8">
          <FormSection title={t('Truy cập panel', 'Panel access')} submit={t('Lưu', 'Save')} done={t('Đã lưu', 'Saved')} onSubmit={async () => { await api('PUT', 'settings', { panelDomain: domain, allowIPs: words(ips) }); await reload() }}>
            <F id="panel-domain" label={t('Tên miền của panel', 'Panel domain')} help={t('Panel sẽ có chứng chỉ thật, trình duyệt không còn cảnh báo.', 'Gives the panel a real certificate, so the browser stops warning.')}><Input id="panel-domain" value={domain} onChange={(e) => setDomain(e.target.value)} placeholder="panel.example.com" spellCheck={false} /></F>
            <F id="ips" label={t('Chỉ cho phép các IP này', 'Only allow these IPs')} help={t(`Mỗi dòng một IP hoặc dải mạng, ví dụ 203.0.113.0/24. Để trống là cho phép tất cả. IP của bạn: ${s.yourIP}`, `One address or range per line, for example 203.0.113.0/24. Empty allows everyone. Yours: ${s.yourIP}`)}><Textarea id="ips" rows={3} placeholder={'203.0.113.7\n198.51.100.0/24'} value={ips} onChange={(e) => setIps(e.target.value)} className="font-mono" /></F>
          </FormSection>
        </div>
      )}
    </>
  )
}
