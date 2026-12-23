import { useEffect, type ReactNode } from 'react'
import activityIcon from '@/assets/navigation/activity.png'
import appsIcon from '@/assets/navigation/apps.png'
import dashboardIcon from '@/assets/navigation/dashboard.png'
import pluginsIcon from '@/assets/navigation/plugins.png'
import settingsIcon from '@/assets/navigation/settings.png'
import usersIcon from '@/assets/navigation/users.svg'
import { Languages, LogOut, Moon, Sun, User } from '@/components/icons'
import { Button } from '@/components/ui/button'
import { Sidebar, SidebarContent, SidebarFooter, SidebarGroup, SidebarGroupContent, SidebarGroupLabel, SidebarHeader, SidebarInset, SidebarMenu, SidebarMenuButton, SidebarMenuItem, SidebarProvider, SidebarTrigger, useSidebar } from '@/components/ui/sidebar'
import { Empty, EmptyHeader, EmptyTitle } from '@/components/ui/empty'
import { api, loggedOut, type App, type Me } from '@/lib/api'
import { useData } from '@/lib/data'
import { t } from '@/lib/i18n'
import { cn } from '@/lib/utils'
import { AppIcon, Notice, roles, statusOf } from './common'
import { QuickSearch } from './quick-search'

/** Pages of the menu; the last value marks those only administrators see. */
const all = () => [
  ['', dashboardIcon, t('Tổng quan', 'Dashboard'), false],
  ['apps', appsIcon, t('Ứng dụng', 'Apps'), false],
  ['plugins', pluginsIcon, t('Kho plugin', 'Plugins'), true],
  ['activity', activityIcon, t('Nhật ký', 'Activity'), true],
  ['users', usersIcon, t('Người dùng', 'People'), true],
  ['settings', settingsIcon, t('Cài đặt', 'Settings'), true],
] as const
export const pages = (admin: boolean) => all().filter(([, , , only]) => admin || !only)

function AppLink({ a, active }: { a: App; active: boolean }) {
  const { setOpenMobile } = useSidebar()
  const [label, tone] = statusOf(a)
  return (
    <SidebarMenuItem>
      <SidebarMenuButton asChild isActive={active} className="h-9"><a href={'#/app/' + a.name} onClick={() => setOpenMobile(false)}>
        <AppIcon size="sm" kind={a.kind} plugin={a.plugin} /><span className="min-w-0 flex-1 truncate">{a.name}</span>
        <i role="img" aria-label={label} title={label} className={cn('size-2 shrink-0 rounded-full', { ok: 'bg-sidebar-primary', bad: 'bg-red-400', busy: 'animate-pulse bg-sky-400', off: 'bg-white/25' }[tone])} /></a></SidebarMenuButton>
    </SidebarMenuItem>
  )
}

function Nav({ page, app }: { page: string; app?: string }) {
  const { setOpenMobile } = useSidebar()
  const { o, admin } = useData()
  const apps = o?.apps || []
  return (
    <SidebarContent>
      <SidebarGroup><SidebarGroupContent><SidebarMenu className="gap-0.5">
        {pages(admin).map(([id, icon, label]) => (
          <SidebarMenuItem key={id}>
            <SidebarMenuButton asChild className="h-10 group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:p-1!" isActive={page === id || (page === 'app' && id === 'apps')} tooltip={label}>
              <a href={'#/' + id} aria-current={page === id ? 'page' : undefined} onClick={() => setOpenMobile(false)}>
                <img src={icon} alt="" width={24} height={24} className="size-6 shrink-0" />
                <span className="group-data-[collapsible=icon]:sr-only">{label}</span>
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
        ))}
      </SidebarMenu></SidebarGroupContent></SidebarGroup>
      {apps.length > 0 && <SidebarGroup className="group-data-[collapsible=icon]:hidden"><SidebarGroupLabel className="text-sidebar-foreground/70">{t('Mở nhanh', 'Quick access')}</SidebarGroupLabel><SidebarGroupContent><SidebarMenu className="gap-0.5">
        {apps.slice(0, 8).map((a) => <AppLink key={a.name} a={a} active={a.name === app} />)}
      </SidebarMenu></SidebarGroupContent></SidebarGroup>}
    </SidebarContent>
  )
}

function AccountLink({ me, active }: { me: Me; active: boolean }) {
  const { setOpenMobile } = useSidebar()
  return (
    <SidebarMenuButton asChild size="lg" isActive={active} tooltip={t('Tài khoản của tôi', 'My account')}><a href="#/account" onClick={() => setOpenMobile(false)}>
      <span className="grid size-8 shrink-0 place-content-center rounded-full bg-white/10"><User /></span>
      <span className="grid leading-tight group-data-[collapsible=icon]:sr-only"><span className="truncate font-medium text-white">{me.name}</span><span className="truncate text-xs text-sidebar-foreground/70">{roles()[me.role][0]}</span></span></a></SidebarMenuButton>
  )
}

function toggleTheme() {
  const dark = document.documentElement.classList.toggle('dark')
  localStorage.theme = dark ? 'dark' : 'light'
}

export function Layout({ page, app, onLang, children }: { page: string; app?: string; onLang: () => void; children: ReactNode }) {
  const { o, me, admin, error, reload } = useData()
  const title = app || (page === 'account' ? t('Tài khoản của tôi', 'My account') : all().find(([id]) => id === page)?.[2])
  const allowed = admin || !all().some(([id, , , only]) => id === page && only)
  useEffect(() => { document.title = `${title} | fopanel`; reload() }, [title, reload])
  const signOut = () => api('POST', 'logout').finally(() => loggedOut.dispatchEvent(new Event('out')))
  return (
    <SidebarProvider>
      <Sidebar collapsible="icon">
        <SidebarHeader className="h-14 justify-center border-b border-sidebar-border">
          <SidebarMenu><SidebarMenuItem><SidebarMenuButton size="lg" asChild className="hover:bg-transparent"><a href="#/"><img src="/fopanel-icon.png" alt="" width={32} height={32} className="size-8 shrink-0" /><span className="grid leading-tight group-data-[collapsible=icon]:sr-only"><b className="text-base font-semibold text-white">fopanel</b><span className="truncate text-xs text-sidebar-foreground/70">{o?.host.hostname}</span></span></a></SidebarMenuButton></SidebarMenuItem></SidebarMenu>
        </SidebarHeader>
        <Nav page={page} app={app} />
        <SidebarFooter className="border-t border-sidebar-border">
          <SidebarMenu className="gap-0.5"><SidebarMenuItem><AccountLink me={me} active={page === 'account'} /></SidebarMenuItem><SidebarMenuItem><SidebarMenuButton className="h-10" tooltip={t('Đăng xuất', 'Sign out')} onClick={signOut}><LogOut /><span>{t('Đăng xuất', 'Sign out')}</span></SidebarMenuButton></SidebarMenuItem></SidebarMenu>
        </SidebarFooter>
      </Sidebar>
      <SidebarInset className="min-w-0">
        <header className="sticky top-0 z-10 flex h-14 items-center gap-2 border-b bg-card px-3 md:px-4">
          <SidebarTrigger aria-label={t('Thu gọn menu', 'Toggle menu')} />
          <div className="flex-1"><QuickSearch /></div>
          <Button variant="ghost" onClick={onLang}><Languages />{t('English', 'Tiếng Việt')}</Button>
          <Button variant="ghost" size="icon" onClick={toggleTheme} aria-label={t('Đổi giao diện sáng, tối', 'Switch light and dark')}><Sun className="dark:hidden" /><Moon className="hidden dark:block" /></Button>
        </header>
        {error && <div className="border-b border-warning/30 bg-notice"><Notice>{t('Mất kết nối tới panel, đang thử lại. ', 'Lost contact with the panel, trying again. ')}<span className="text-muted-foreground">{error}</span></Notice></div>}
        <div className="mx-auto grid w-full max-w-7xl grid-cols-[minmax(0,1fr)] content-start gap-6 p-4 md:p-6">{allowed ? children : <Empty><EmptyHeader><EmptyTitle>{t('Trang này chỉ dành cho quản trị viên', 'This page is for administrators')}</EmptyTitle></EmptyHeader><Button variant="outline" asChild><a href="#/">{t('Về Tổng quan', 'Back to the dashboard')}</a></Button></Empty>}</div>
      </SidebarInset>
    </SidebarProvider>
  )
}
