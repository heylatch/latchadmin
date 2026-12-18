import { useEffect, useSyncExternalStore } from 'react'
import { cards, notices, panelState, send, toasts } from '../bridge'
import { Notices, Toasts, WarnCards } from './Overlay'
import { Panel } from './Panel'

// One page for everything latchadmin draws: notices (top centre), a warning card (centre) and the admin menu (right).
export function App() {
  const state = useSyncExternalStore(panelState.subscribe, panelState.get)
  const n = useSyncExternalStore(notices.subscribe, notices.get)
  const c = useSyncExternalStore(cards.subscribe, cards.get)
  const t = useSyncExternalStore(toasts.subscribe, toasts.get)
  const open = !!state?.open
  // nothing left on screen: the client hides the view (it takes no input while hidden)
  useEffect(() => {
    if (!open && n.length === 0 && c.length === 0 && t.length === 0) send('idle')
  }, [open, n.length, c.length, t.length])
  return (
    <>
      <Notices />
      {state ? <Panel state={state} /> : null}
      <WarnCards />
      <Toasts beside={open} />
    </>
  )
}
