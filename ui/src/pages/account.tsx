import { useState } from 'react'
import { toast } from 'sonner'
import { ActionButton, F, FormSection, PageHeader, PasswordInput, roles, Section } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import { Input } from '@/components/ui/input'
import { api, loggedOut } from '@/lib/api'
import { useData } from '@/lib/data'
import { t } from '@/lib/i18n'

function TwoStep({ on, reload }: { on: boolean; reload: () => Promise<void> }) {
  const [setup, setSetup] = useState<{ secret: string; qr: string }>()
  const [value, setValue] = useState('')
  const title = t('Xác thực hai bước', 'Two-step login')
  const badge = <Badge variant="secondary" className={on ? 'bg-success/10 text-success' : ''}>{on ? t('Đang bật', 'On') : t('Đang tắt', 'Off')}</Badge>
  if (on) return (
    <FormSection title={title} badge={badge} danger submit={t('Tắt', 'Turn off')} done={t('Đã tắt', 'Turned off')} onSubmit={async () => { await api('POST', 'totp', { off: true, password: value }); setValue(''); setSetup(undefined); await reload() }}>
      <F id="totp-pw" label={t('Mật khẩu', 'Password')}><PasswordInput id="totp-pw" placeholder={t('Nhập mật khẩu để xác nhận', 'Enter your password to confirm')} autoComplete="current-password" required value={value} onChange={(e) => setValue(e.target.value)} /></F>
    </FormSection>
  )
  if (setup) return (
    <FormSection title={title} badge={badge} submit={t('Bật', 'Turn on')} done={t('Đã bật', 'Turned on')} onSubmit={async () => { await api('POST', 'totp', { secret: setup.secret, code: value }); setValue(''); await reload() }}>
      <div className="flex flex-wrap items-center gap-5"><img src={setup.qr} alt={t('Mã QR', 'QR code')} data-qr className="size-44 rounded-lg border bg-white p-2 [image-rendering:pixelated]" /><p className="max-w-xs text-sm break-words">{t('Quét mã, hoặc nhập khoá:', 'Scan the code, or enter this key:')} <code className="break-all">{setup.secret}</code></p></div>
      <F id="totp-code" label={t('Mã 6 số', '6-digit code')}><Input id="totp-code" placeholder="123456" className="max-w-40 tracking-widest tabular-nums" inputMode="numeric" autoComplete="one-time-code" maxLength={6} required value={value} onChange={(e) => setValue(e.target.value)} /></F>
    </FormSection>
  )
  return (
    <Section title={title} badge={badge} description={t('Mật khẩu bị lộ vẫn chưa đủ để vào panel.', 'A leaked password alone will not open the panel.')}>
      <div className="flex flex-wrap items-center justify-between gap-4"><p className="max-w-md text-sm">{t('Cần một ứng dụng xác thực trên điện thoại, như Google Authenticator, Aegis hoặc 1Password.', 'You need an authenticator app on your phone, such as Google Authenticator, Aegis or 1Password.')}</p>
        <ActionButton variant="default" run={async () => setSetup(await (await api('POST', 'totp', {})).json())}>{t('Bật xác thực hai bước', 'Set up two-step login')}</ActionButton></div></Section>
  )
}

/** The two boxes for a new password, and sending them; also used at first sign-in. */
export function usePasswordForm() {
  const [cur, setCur] = useState('')
  const [next, setNext] = useState('')
  const send = async () => {
    await api('POST', 'password', { current: cur, next })
    toast.success(t('Đã đổi mật khẩu, hãy đăng nhập lại', 'Password changed, sign in again'))
    loggedOut.dispatchEvent(new Event('out'))
  }
  const fields = <>
    <F id="cur" label={t('Mật khẩu hiện tại', 'Current password')}><PasswordInput id="cur" placeholder={t('Mật khẩu đang dùng', 'The one you use now')} autoComplete="current-password" required value={cur} onChange={(e) => setCur(e.target.value)} /></F>
    <F id="next" label={t('Mật khẩu mới', 'New password')} help={t('Ít nhất 12 ký tự.', 'At least 12 characters.')}><PasswordInput id="next" placeholder={t('Mật khẩu mới, từ 12 ký tự', 'New password, 12 or more characters')} autoComplete="new-password" minLength={12} required value={next} onChange={(e) => setNext(e.target.value)} /></F>
  </>
  return { fields, send }
}

export function Account() {
  const { me, reload } = useData()
  const pw = usePasswordForm()
  const [role, what] = roles()[me.role]
  return (
    <>
      <PageHeader title={t('Tài khoản của tôi', 'My account')} description={t('Đăng nhập và bảo mật của riêng bạn.', 'Your own sign-in and security.')} />
      <div className="grid gap-8">
        <Section title={t('Quyền của bạn', 'Your access')} description={t('Quản trị viên quyết định phần này.', 'An administrator decides this.')}>
          <dl className="grid gap-4 text-sm sm:grid-cols-2"><div><dt className="text-muted-foreground">{t('Tên đăng nhập', 'Account name')}</dt><dd className="mt-0.5 font-medium">{me.name}</dd></div>
            <div><dt className="text-muted-foreground">{t('Ứng dụng', 'Apps')}</dt><dd className="mt-0.5 font-medium">{me.allApps ? t('Tất cả', 'All') : me.apps.join(', ') || t('Chưa có', 'None')}</dd></div>
            <div className="sm:col-span-2"><dt className="text-muted-foreground">{t('Vai trò', 'Role')}</dt><dd className="mt-0.5"><b className="font-medium">{role}.</b> {what}</dd></div></dl>
        </Section>
        <TwoStep on={me.totp} reload={reload} />
        <FormSection title={t('Đổi mật khẩu', 'Change password')} description={t('Mọi phiên đăng nhập của bạn sẽ bị đăng xuất.', 'All your sessions are signed out.')} submit={t('Đổi mật khẩu', 'Change password')} onSubmit={pw.send}>{pw.fields}</FormSection>
      </div>
    </>
  )
}
