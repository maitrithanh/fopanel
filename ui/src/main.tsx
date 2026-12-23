import './lib/nonce'
import './index.css'
import { StrictMode, useEffect, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { Layout } from '@/components/layout'
import { Toaster } from '@/components/ui/sonner'
import { TooltipProvider } from '@/components/ui/tooltip'
import { get, loggedOut, useHash, type Me } from '@/lib/api'
import { DataProvider } from '@/lib/data'
import { lang, setLang } from '@/lib/i18n'
import { Activity } from '@/pages/activity'
import { AppPage } from '@/pages/app'
import { Apps } from '@/pages/apps'
import { Home } from '@/pages/home'
import { Account } from '@/pages/account'
import { FirstPassword, Login } from '@/pages/login'
import { Plugins } from '@/pages/plugins'
import { PanelSettings } from '@/pages/settings'
import { Users } from '@/pages/users'

function Root() {
  const [page, a, b] = useHash()
  const [me, setMe] = useState<Me | null>()
  const [l, setL] = useState(lang)
  useEffect(() => {
    const out = () => setMe(null)
    loggedOut.addEventListener('out', out)
    get<Me>('me').then(setMe, out)
    return () => loggedOut.removeEventListener('out', out)
  }, [])
  if (me === undefined) return null
  if (!me) return <Login onDone={async () => setMe(await get<Me>('me'))} />
  if (me.mustChange) return <FirstPassword />
  const known = ['apps', 'plugins', 'activity', 'settings', 'users', 'account'].includes(page) ? page : page === 'app' && a ? 'app' : ''
  return (
    <DataProvider me={me}><Layout key={l} page={known} app={known === 'app' ? a : undefined} onLang={() => { setLang(l === 'vi' ? 'en' : 'vi'); setL(lang) }}>
      {known === 'app' ? <AppPage key={a} name={a} tab={b} /> : known === 'apps' ? <Apps /> : known === 'plugins' ? <Plugins pick={a} /> : known === 'activity' ? <Activity /> : known === 'settings' ? <PanelSettings /> : known === 'users' ? <Users /> : known === 'account' ? <Account /> : <Home />}
    </Layout></DataProvider>
  )
}

createRoot(document.getElementById('root')!).render(<StrictMode><TooltipProvider><Root /><Toaster position="bottom-right" duration={2500} /></TooltipProvider></StrictMode>)
