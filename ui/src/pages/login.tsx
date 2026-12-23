import { useState, type FormEvent, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { F, PasswordInput } from '@/components/common'
import { Spinner } from '@/components/ui/spinner'
import { api, useAction } from '@/lib/api'
import { say, t } from '@/lib/i18n'
import { usePasswordForm } from './account'

const Frame = ({ children }: { children: ReactNode }) => (
    <main className="grid min-h-svh content-center justify-items-center gap-6 bg-sidebar p-4">
      <div className="flex items-center gap-3 text-white"><img src="/fopanel-icon.png" alt="" width={40} height={40} className="size-10 shrink-0" /><span className="text-2xl font-semibold tracking-tight">fopanel</span></div>
      {children}
    </main>
)

export function Login({ onDone }: { onDone: () => Promise<void> }) {
  const [name, setName] = useState('')
  const [password, setPassword] = useState('')
  const [code, setCode] = useState<string | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const submit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    try {
      await api('POST', 'login', { name, password, code: code || '' })
      await onDone()
    } catch (err) {
      const m = (err as Error).message
      if (m === 'code required' && code === null) { setCode(''); setError('') } else setError(say(m))
      setBusy(false)
    }
  }
  return (
    <Frame>
      <Card className="w-full max-w-sm">
        <CardHeader><CardTitle className="text-lg"><h1>{t('Đăng nhập', 'Sign in')}</h1></CardTitle>
          <CardDescription>{t('Lần đầu cài đặt: tên là admin, mật khẩu in ra ở terminal.', 'First time: the name is admin, the password was shown in the terminal.')}</CardDescription></CardHeader>
        <CardContent>
          <form onSubmit={submit} className="grid gap-4">
            <F id="name" label={t('Tên đăng nhập', 'Account name')}><Input id="name" placeholder="admin" autoComplete="username" autoCapitalize="none" spellCheck={false} autoFocus required value={name} onChange={(e) => setName(e.target.value)} /></F>
            <F id="password" label={t('Mật khẩu', 'Password')}><PasswordInput id="password" placeholder={t('Nhập mật khẩu', 'Enter your password')} autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} /></F>
            {code !== null && <F id="code" label={t('Mã 6 số từ ứng dụng xác thực', '6-digit code from your authenticator')}><Input id="code" placeholder="123456" inputMode="numeric" autoComplete="one-time-code" maxLength={6} autoFocus value={code} onChange={(e) => setCode(e.target.value)} /></F>}
            {error && <p role="alert" className="text-sm text-destructive">{error}</p>}
            <Button type="submit" size="lg" disabled={busy}>{busy && <Spinner />}{t('Đăng nhập', 'Sign in')}</Button>
            <p className="text-xs text-muted-foreground">{t('Quên mật khẩu? Nhờ quản trị viên đặt lại, hoặc chạy trên máy chủ:', 'Forgot it? Ask an administrator to reset it, or run on the server:')} <code>sudo fopanel passwd</code></p>
          </form>
        </CardContent>
      </Card>
    </Frame>
  )
}

/** Shown to someone still on the password an administrator gave them. */
export function FirstPassword() {
  const pw = usePasswordForm()
  const [busy, act] = useAction()
  return (
    <Frame>
      <Card className="w-full max-w-sm">
        <CardHeader><CardTitle className="text-lg"><h1>{t('Đặt mật khẩu của bạn', 'Choose your password')}</h1></CardTitle><CardDescription>{t('Mật khẩu bạn vừa dùng do quản trị viên cấp. Hãy thay bằng mật khẩu chỉ mình bạn biết.', 'An administrator gave you the current one. Replace it with one only you know.')}</CardDescription></CardHeader>
        <CardContent><form className="grid gap-4" onSubmit={(e) => { e.preventDefault(); act(pw.send) }}>{pw.fields}<Button type="submit" size="lg" disabled={busy}>{busy && <Spinner />}{t('Lưu và đăng nhập lại', 'Save and sign in again')}</Button></form></CardContent>
      </Card>
    </Frame>
  )
}
