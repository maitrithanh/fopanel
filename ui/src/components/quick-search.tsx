import { useEffect, useState, type KeyboardEvent, type ReactNode } from 'react'
import { Search } from '@/components/icons'
import { AppIcon, kindName } from '@/components/common'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogTitle } from '@/components/ui/dialog'
import { useData } from '@/lib/data'
import { t, tx } from '@/lib/i18n'
import { pages } from './layout'

type Hit = { href: string; label: string; note: string; icon: ReactNode; words: string }

const plain = (s: string) => s.toLowerCase().normalize('NFD').replace(/[\u0300-\u036f]/g, '').replace(/đ/g, 'd')

/** Ctrl+K: jump to any app, page or plugin by typing part of its name, with or without accents. */
export function QuickSearch() {
  const [open, setOpen] = useState(false)
  const [q, setQ] = useState('')
  const [at, setAt] = useState(0)
  const { o, plugins, admin } = useData()
  useEffect(() => {
    const key = (e: globalThis.KeyboardEvent) => { if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); setOpen(true) } }
    addEventListener('keydown', key)
    return () => removeEventListener('keydown', key)
  }, [])
  useEffect(() => { setQ(''); setAt(0) }, [open])
  const all: Hit[] = !open ? [] : [
    ...(o?.apps || []).map((a) => ({ href: '#/app/' + a.name, label: a.name, note: a.domains?.[0] || kindName(a), icon: <AppIcon kind={a.kind} plugin={a.plugin} />, words: [a.name, ...(a.domains || [])].join(' ') })),
    ...pages(admin).map(([id, icon, label]) => ({ href: '#/' + id, label, note: t('Trang', 'Page'), icon: <img src={icon} alt="" width={36} height={36} className="size-9 shrink-0" />, words: label })),
    ...(admin && plugins || []).map((p) => ({ href: '#/plugins/' + p.id, label: t('Cài ', 'Install ') + p.name, note: tx(p.description), icon: <AppIcon plugin={p.id} />, words: 'cài install ' + p.name })),
  ]
  const hits = all.filter((h) => plain(q).split(/\s+/).every((w) => plain(h.words).includes(w))).slice(0, 8)
  const go = (h?: Hit) => { if (h) { location.hash = h.href; setOpen(false) } }
  const key = (e: KeyboardEvent) => {
    const step = { ArrowDown: 1, ArrowUp: -1 }[e.key]
    if (step && hits.length) { e.preventDefault(); setAt((i) => (i + step + hits.length) % hits.length) } else if (e.key === 'Enter') { e.preventDefault(); go(hits[at]) }
  }
  return (
    <>
      <Button variant="outline" className="text-muted-foreground max-sm:size-8 max-sm:px-0 sm:w-72 sm:justify-start sm:font-normal" onClick={() => setOpen(true)} aria-label={t('Tìm nhanh', 'Quick search')}>
        <Search /><span className="flex-1 text-left max-sm:hidden">{t('Tìm app, trang, plugin', 'Find an app, page or plugin')}</span><kbd className="rounded border bg-muted px-1.5 font-sans text-xs max-sm:hidden">Ctrl K</kbd>
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent aria-describedby={undefined} showCloseButton={false} className="top-[12svh] translate-y-0 gap-0 overflow-hidden p-0 sm:max-w-lg">
          <DialogTitle className="sr-only">{t('Tìm nhanh', 'Quick search')}</DialogTitle>
          <label className="flex items-center gap-3 border-b px-4"><Search className="size-5 text-muted-foreground" />
            <input autoFocus value={q} onChange={(e) => { setQ(e.target.value); setAt(0) }} onKeyDown={key} role="combobox" aria-expanded aria-controls="hits" aria-activedescendant={hits.length ? 'hit-' + at : undefined} aria-label={t('Tìm nhanh', 'Quick search')} placeholder={t('Tìm app, trang, plugin', 'Find an app, page or plugin')} className="h-13 min-w-0 flex-1 bg-transparent text-base outline-none" /></label>
          <ul id="hits" role="listbox" className="max-h-[60svh] overflow-y-auto p-2">
            {hits.map((h, i) => <li key={h.href} id={'hit-' + i} role="option" aria-selected={i === at} onMouseMove={() => setAt(i)} onClick={() => go(h)} className="flex cursor-pointer items-center gap-3 rounded-lg p-2 aria-selected:bg-accent">{h.icon}<span className="min-w-0"><span className="block truncate font-medium">{h.label}</span><span className="block truncate text-xs text-muted-foreground">{h.note}</span></span></li>)}
            {!hits.length && <li className="p-6 text-center text-sm text-muted-foreground">{t('Không tìm thấy. Thử tên app hoặc tên miền.', 'Nothing found. Try an app name or a domain.')}</li>}
          </ul>
        </DialogContent>
      </Dialog>
    </>
  )
}
