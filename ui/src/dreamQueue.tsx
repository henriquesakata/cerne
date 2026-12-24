import { createContext, useContext, type ReactNode } from 'react'
import { fetchDreamProposals, type DreamQueue } from './api'
import { useProjects } from './live'
import { useLiveLoad, type LiveLoad } from './liveLoad'

// The open dream proposals of the active project (F-0723), read once for every
// place that counts or lists them, so the menu, the Dashboard, the Notes button
// and the Dreaming screen never disagree. It is null with dream.enabled off:
// the screen and every sign go with the switch.
const Ctx = createContext<LiveLoad<DreamQueue> | null>(null)

const nothing = async (): Promise<DreamQueue> => ({ proposals: [], accepted: 0, rejected: 0 })

export function DreamQueueProvider({ children }: { children: ReactNode }) {
  const { projects, activePid } = useProjects()
  const on = projects.find((p) => p.pid === activePid)?.dream === true
  const load = useLiveLoad(on ? fetchDreamProposals : nothing, [activePid, on])
  return <Ctx.Provider value={on ? load : null}>{children}</Ctx.Provider>
}

export const useDreamQueue = () => useContext(Ctx)

// useDreamCount is how many wait for a person, or null until the first read
// lands. A stale one waits for nobody: it can only be cleared (F-0724). A first read that fails counts as none: a server without the route
// shows no sign and no error.
export function useDreamCount(): number | null {
  const load = useDreamQueue()
  if (!load) return 0
  return load.data?.proposals.filter((p) => !p.stale_why).length ?? (load.error !== null ? 0 : null)
}
