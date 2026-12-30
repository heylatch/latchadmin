import { useEffect, useSyncExternalStore } from 'react'
import { cards, notices, panelState, reportIdle, toasts } from '../bridge'
import { Notices, Toasts, WarnCards } from './Overlay'
import { Panel } from './Panel'
import { Boundary } from './ui'

// One page for everything latchadmin draws: notices (top centre), a warning card (centre) and the admin menu (right).
export function App() {
  const state = useSyncExternalStore(panelState.subscribe, panelState.get)
  const n = useSyncExternalStore(notices.subscribe, notices.get)
  const c = useSyncExternalStore(cards.subscribe, cards.get)
  const t = useSyncExternalStore(toasts.subscribe, toasts.get)
  const open = !!state?.open
  // nothing left on screen: the client hides the view (it takes no input while hidden)
  useEffect(reportIdle, [open, n.length, c.length, t.length])
  // each part on its own: a menu that fails to draw closes, and the notices, cards and toasts stay
  return (
    <>
      <Boundary part="notices">
        <Notices />
      </Boundary>
      <Boundary part="menu" retry={open}>
        {state ? <Panel state={state} /> : null}
      </Boundary>
      <Boundary part="cards">
        <WarnCards />
      </Boundary>
      <Boundary part="toasts">
        <Toasts beside={open} />
      </Boundary>
    </>
  )
}
