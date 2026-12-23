import { useCallback, useEffect, useRef, useState } from 'react'
import { toast } from 'sonner'
import { say } from './i18n'

export type Kind = 'static' | 'process' | 'worker' | 'compose' | 'proxy'
export type Text = Record<string, string>
export type Cron = { spec: string; command: string }
export type Config = {
  kind: Kind; domains: string[] | null; tls: 'auto' | 'custom' | 'off' | ''; repo: string; branch: string; build: string; start: string
  public: string; spa: boolean; port: number; target: string; service: string; env: Record<string, string> | null; allowHost: boolean
  crons: Cron[] | null; backupCron: string
}
export type Release = { id: string; commit: string; message: string; at: string }
export type Cert = { domain: string; expires: string | null; error: string }
export type App = Config & {
  name: string; hookSecret: string; current: string; curPort: number; releases: Release[] | null; plugin: string
  status: 'running' | 'stopped' | 'down' | 'idle'; restarts: number; since: string | null; deploying: boolean; certs: Cert[]
}
export type Param = { key: string; label: Text; default: string; pattern: string; secret: boolean; generate: boolean }
export type Action = { id: string; label: Text; service: string; params: Param[] | null }
export type Plugin = { id: string; name: string; version: string; logo: string; website: string; category: string; description: Text; web: boolean; builtin: boolean; params: Param[] | null; actions: Action[] | null; compose: string }
export type Role = 'admin' | 'deployer' | 'viewer'
export type Me = { name: string; role: Role; allApps: boolean; apps: string[]; totp: boolean; mustChange: boolean }
export type Overview = {
  me: Me; apps: App[]; version: string; warnings: string[]; isolated: boolean; docker: boolean; git: boolean
  host: { os: string; arch: string; hostname: string; cores: number; cpu?: number; memUsed?: number; memTotal?: number; diskUsed?: number; diskTotal?: number; uptime?: number }
}
export type AppDetail = { app: App; canZip: boolean; dataDir?: string; deployKey?: string; plugin?: Plugin }
export type Entry = { name: string; dir: boolean; link: boolean; size: number; at: string }
export type Audit = { at: string; ip: string; user?: string; action: string; detail: string }
export type Sample = { t: number; cpu: number; mem: number }

export const loggedOut = new EventTarget()

export async function api(method: string, path: string, body?: unknown, rawType?: string) {
  const init: RequestInit = { method }
  if (rawType) Object.assign(init, { body, headers: { 'Content-Type': rawType } })
  else if (body !== undefined) Object.assign(init, { body: JSON.stringify(body), headers: { 'Content-Type': 'application/json' } })
  const r = await fetch('/api/' + path, init)
  if (r.ok) return r
  const msg = await r.json().then((j) => j.error as string, () => r.statusText)
  if (r.status === 401) loggedOut.dispatchEvent(new Event('out'))
  throw new Error(msg)
}
export const get = async <T,>(path: string): Promise<T> => (await api('GET', path)).json()

export async function stream(path: string, body: unknown, onText: (s: string) => void) {
  const r = await api('POST', path, body)
  const reader = r.body!.pipeThrough(new TextDecoderStream()).getReader()
  for (;;) {
    const { done, value } = await reader.read()
    if (done) return
    onText(value)
  }
}

/** Loads now, then every ms while the tab is visible. The last answer stays on screen if one load fails. */
export function usePoll<T>(load: () => Promise<T>, ms: number, key = '') {
  const [data, setData] = useState<T>()
  const [error, setError] = useState('')
  const fn = useRef(load)
  fn.current = load
  const run = useRef(0)
  const reload = useCallback(async () => {
    const mine = ++run.current
    try {
      const d = await fn.current()
      if (mine === run.current) { setData(d); setError('') }
    } catch (e) {
      if (mine === run.current) setError((e as Error).message)
    }
  }, [])
  useEffect(() => {
    setData(undefined)
    let timer: number | undefined, live = true
    const loop = async () => {
      if (!document.hidden) await reload()
      if (live && ms) timer = window.setTimeout(loop, ms)
    }
    loop()
    return () => { live = false; run.current++; clearTimeout(timer) }
  }, [reload, ms, key])
  return { data, error, reload }
}

/** Runs one action at a time and reports how it went. */
export function useAction() {
  const [busy, setBusy] = useState(false)
  const run = useCallback(async (fn: () => unknown, done?: string) => {
    setBusy(true)
    try {
      await fn()
      if (done) toast.success(done)
      return true
    } catch (e) {
      const m = (e as Error).message
      if (m !== 'login required') toast.error(say(m))
      return false
    } finally {
      setBusy(false)
    }
  }, [])
  return [busy, run] as const
}

export const go = (path: string) => { location.hash = '#/' + path }
export function useHash() {
  const [h, set] = useState(location.hash)
  useEffect(() => {
    const f = () => set(location.hash)
    addEventListener('hashchange', f)
    return () => removeEventListener('hashchange', f)
  }, [])
  return h.slice(2).split('/')
}
export const words = (s: string) => s.split(/[\s,]+/).filter(Boolean)
export function pickFile(accept: string, fn: (f: File) => void) {
  const i = Object.assign(document.createElement('input'), { type: 'file', accept })
  i.onchange = () => i.files?.[0] && fn(i.files[0])
  i.click()
}
