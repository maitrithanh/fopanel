import { useState } from 'react'
import { Key, Pencil, Plus, Trash2, User } from '@/components/icons'
import { AppIcon, CopyBox, F, FormDialog, IconAction, PageHeader, roles } from '@/components/common'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from '@/components/ui/dialog'
import { Field, FieldContent, FieldDescription, FieldLabel, FieldTitle } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { api, get, usePoll, type Me, type Role } from '@/lib/api'
import { useData } from '@/lib/data'
import { t } from '@/lib/i18n'

type Given = { name: string; password: string }

function Edit({ user, onClose, onSaved }: { user?: Me; onClose: () => void; onSaved: (g?: Given) => Promise<void> }) {
  const { o } = useData()
  const [name, setName] = useState('')
  const [role, setRole] = useState<Role>(user?.role || 'deployer')
  const [all, setAll] = useState(user && user.role !== 'admin' ? user.allApps : false)
  const [apps, setApps] = useState<string[]>(user?.apps || [])
  const save = async () => {
    const access = { role, allApps: all, apps: all ? [] : apps }
    if (user) { await api('PUT', 'users/' + user.name, access); return onSaved() }
    const { password } = await (await api('POST', 'users', { name, ...access })).json()
    await onSaved({ name: name.trim().toLowerCase(), password })
  }
  return (
    <FormDialog open onClose={onClose} title={user ? t(`Quyền của ${user.name}`, `Access of ${user.name}`) : t('Thêm người dùng', 'Add a person')} description={user ? t('Có hiệu lực ngay, kể cả khi họ đang đăng nhập.', 'Takes effect at once, even while they are signed in.') : t('Panel tạo mật khẩu tạm để bạn gửi cho họ.', 'The panel creates a temporary password for you to pass on.')} submit={user ? t('Lưu quyền', 'Save access') : t('Thêm người dùng', 'Add person')} onSubmit={save}>
      {!user && <F id="user-name" label={t('Tên đăng nhập', 'Account name')} help={t('Chữ thường, số, dấu chấm, gạch ngang hoặc gạch dưới.', 'Lowercase letters, digits, dots, dashes or underscores.')}><Input id="user-name" required placeholder="lan.nguyen" value={name} onChange={(e) => setName(e.target.value)} autoCapitalize="none" autoComplete="off" spellCheck={false} /></F>}
      <RadioGroup value={role} onValueChange={(v) => setRole(v as Role)} className="grid gap-2" aria-label={t('Vai trò', 'Role')}>
        {Object.entries(roles()).map(([k, [title, what]]) => <FieldLabel key={k} htmlFor={'role-' + k}><Field orientation="horizontal"><FieldContent className="gap-0.5"><FieldTitle>{title}</FieldTitle><FieldDescription className="text-xs">{what}</FieldDescription></FieldContent><RadioGroupItem value={k} id={'role-' + k} /></Field></FieldLabel>)}
      </RadioGroup>
      {role !== 'admin' && <fieldset className="grid gap-3"><legend className="mb-3 text-sm font-medium">{t('Ứng dụng được giao', 'Assigned apps')}</legend>
        <Field orientation="horizontal"><Checkbox id="all-apps" checked={all} onCheckedChange={(v) => setAll(v === true)} /><FieldLabel htmlFor="all-apps">{t('Tất cả, kể cả ứng dụng tạo sau này', 'All, including apps created later')}</FieldLabel></Field>
        {!all && <div className="grid max-h-48 gap-1 overflow-y-auto rounded-lg border p-2">
          {o?.apps.map((a) => <Field key={a.name} orientation="horizontal" className="px-1 py-1"><Checkbox id={'app-' + a.name} checked={apps.includes(a.name)} onCheckedChange={(v) => setApps((x) => (v === true ? [...x, a.name] : x.filter((n) => n !== a.name)))} /><FieldLabel htmlFor={'app-' + a.name}><AppIcon size="xs" kind={a.kind} plugin={a.plugin} />{a.name}</FieldLabel></Field>)}
          {!o?.apps.length && <p className="p-3 text-center text-sm text-muted-foreground">{t('Chưa có ứng dụng nào để giao.', 'There are no apps to assign yet.')}</p>}</div>}
      </fieldset>}
    </FormDialog>
  )
}

function Handover({ given, onClose }: { given: Given; onClose: () => void }) {
  return (
    <Dialog open onOpenChange={(v) => !v && onClose()}><DialogContent>
      <DialogHeader><DialogTitle>{t('Gửi thông tin đăng nhập cho ', 'Pass these on to ')}{given.name}</DialogTitle><DialogDescription>{t('Mật khẩu chỉ hiện một lần này. Người nhận sẽ phải đổi mật khẩu khi đăng nhập lần đầu.', 'The password is shown only this once. They must replace it when they first sign in.')}</DialogDescription></DialogHeader>
      <CopyBox label={t('Địa chỉ', 'Address')} text={location.origin} /><CopyBox label={t('Tên đăng nhập', 'Account name')} text={given.name} /><CopyBox label={t('Mật khẩu tạm', 'Temporary password')} text={given.password} />
      <DialogFooter><Button onClick={onClose}>{t('Đã chép xong', 'I have copied it')}</Button></DialogFooter>
    </DialogContent></Dialog>
  )
}

export function Users() {
  const { me } = useData()
  const { data: list, reload } = usePoll(() => get<Me[]>('users'), 0)
  const [edit, setEdit] = useState<Me | 'new'>()
  const [ask, setAsk] = useState<{ user: Me; what: 'reset' | 'remove' }>()
  const [given, setGiven] = useState<Given>()
  return (
    <>
      <PageHeader title={t('Người dùng', 'People')} description={t('Mỗi người một tài khoản riêng. Nhật ký ghi rõ ai đã làm gì.', 'One account per person. The activity log shows who did what.')}><Button onClick={() => setEdit('new')}><Plus />{t('Thêm người dùng', 'Add person')}</Button></PageHeader>
      <Card className="py-0">{!list ? <Skeleton className="m-4 h-24" /> : <Table>
        <TableHeader><TableRow className="bg-muted/50 hover:bg-muted/50 [&_th]:text-muted-foreground"><TableHead className="pl-4">{t('Tên', 'Name')}</TableHead><TableHead>{t('Vai trò', 'Role')}</TableHead><TableHead className="hidden sm:table-cell">{t('Ứng dụng', 'Apps')}</TableHead><TableHead className="hidden md:table-cell">{t('Xác thực hai bước', 'Two-step login')}</TableHead><TableHead><span className="sr-only">{t('Thao tác', 'Actions')}</span></TableHead></TableRow></TableHeader>
        <TableBody>{list.map((u) => (
          <TableRow key={u.name}>
            <TableCell className="pl-4"><div className="flex items-center gap-3 py-1"><span className="grid size-9 shrink-0 place-content-center rounded-full bg-primary/10 text-primary max-sm:hidden"><User className="size-5" /></span><div><div className="font-medium">{u.name}{u.name === me.name && <span className="font-normal text-muted-foreground"> {t('(bạn)', '(you)')}</span>}</div>{u.mustChange && <div className="text-xs text-warning">{t('Chưa đổi mật khẩu tạm', 'Still on the temporary password')}</div>}</div></div></TableCell>
            <TableCell><Badge variant="secondary" className={u.role === 'admin' ? 'bg-primary/10 text-primary' : ''}>{roles()[u.role][0]}</Badge></TableCell>
            <TableCell className="hidden max-w-60 truncate sm:table-cell">{u.allApps ? t('Tất cả', 'All') : u.apps.join(', ') || <span className="text-warning">{t('Chưa giao', 'None')}</span>}</TableCell>
            <TableCell className="hidden md:table-cell">{u.totp ? <span className="text-success">{t('Đang bật', 'On')}</span> : <span className="text-muted-foreground">{t('Đang tắt', 'Off')}</span>}</TableCell>
            <TableCell className="pr-4 text-right whitespace-nowrap">{u.name === me.name ? <Button variant="link" size="sm" asChild><a href="#/account">{t('Mở tài khoản', 'Open account')}</a></Button> : <>
              <IconAction label={t(`Đổi quyền ${u.name}`, `Change access of ${u.name}`)} icon={<Pencil />} run={() => setEdit(u)} />
              <IconAction label={t(`Đặt lại mật khẩu ${u.name}`, `Reset password of ${u.name}`)} icon={<Key />} run={() => setAsk({ user: u, what: 'reset' })} />
              <IconAction label={t(`Xoá ${u.name}`, `Remove ${u.name}`)} icon={<Trash2 />} run={() => setAsk({ user: u, what: 'remove' })} /></>}</TableCell>
          </TableRow>))}</TableBody></Table>}</Card>
      {edit && <Edit user={edit === 'new' ? undefined : edit} onClose={() => setEdit(undefined)} onSaved={async (g) => { setGiven(g); await reload() }} />}
      {ask?.what === 'reset' && <FormDialog open danger onClose={() => setAsk(undefined)} title={t(`Đặt lại mật khẩu của ${ask.user.name}?`, `Reset the password of ${ask.user.name}?`)} description={t('Họ bị đăng xuất, xác thực hai bước bị tắt, và bạn nhận một mật khẩu tạm mới để gửi cho họ.', 'They are signed out, their two-step login is turned off, and you get a new temporary password to pass on.')} submit={t('Đặt lại', 'Reset')} onSubmit={async () => { const { password } = await (await api('POST', `users/${ask.user.name}/reset`)).json(); setGiven({ name: ask.user.name, password }); await reload() }} />}
      {ask?.what === 'remove' && <FormDialog open danger onClose={() => setAsk(undefined)} title={t(`Xoá tài khoản ${ask.user.name}?`, `Remove the account ${ask.user.name}?`)} description={t('Họ bị đăng xuất ngay. Ứng dụng và nhật ký vẫn còn.', 'They are signed out at once. Apps and the activity log stay.')} submit={t('Xoá', 'Remove')} onSubmit={async () => { await api('DELETE', 'users/' + ask.user.name); await reload() }} />}
      {given && <Handover given={given} onClose={() => setGiven(undefined)} />}
    </>
  )
}
