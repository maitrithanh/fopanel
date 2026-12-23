import { createContext, useContext, type ReactNode } from 'react'
import { get, usePoll, type Me, type Overview, type Plugin } from './api'

type Data = { me: Me; admin: boolean; deployer: boolean; o?: Overview; error: string; reload: () => Promise<void>; plugins?: Plugin[]; reloadPlugins: () => Promise<void> }
const Ctx = createContext<Data>(null!)
export const useData = () => useContext(Ctx)

/** One poll of the server feeds the sidebar, the search and every page. */
export function DataProvider({ me: first, children }: { me: Me; children: ReactNode }) {
  const { data: o, error, reload } = usePoll(() => get<Overview>('overview'), 4000)
  const { data: plugins, reload: reloadPlugins } = usePoll(() => get<Plugin[]>('plugins'), 0)
  const me = o?.me || first // the server may change someone's rights while the page is open
  return <Ctx.Provider value={{ me, admin: me.role === 'admin', deployer: me.role !== 'viewer', o, error, reload, plugins, reloadPlugins }}>{children}</Ctx.Provider>
}
