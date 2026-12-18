import { useCallback, useEffect, useRef, useState } from 'react'
import { hasPerm, type PageState } from '../../src/shared/protocol'
import { act, initial, send } from '../bridge'
import type { Obj } from '../format'
import { BansTab } from './BansTab'
import { LogTab } from './LogTab'
import { MeTab } from './MeTab'
import { PlayersTab } from './PlayersTab'
import { ServerTab } from './ServerTab'
import { WhitelistTab } from './WhitelistTab'
import { Avatar, Empty, Icon, IconButton } from './ui'

export type Tab = 'players' | 'me' | 'server' | 'whitelist' | 'bans' | 'log'

export function tabsFor(s: PageState): Array<{ id: Tab; label: string; icon: string }> {
  const p = s.perms
  const c = s.caps
  const out: Array<{ id: Tab; label: string; icon: string }> = []
  if (p.some((x) => x.startsWith('players.')) || hasPerm(p, 'ingame.players')) out.push({ id: 'players', label: 'Players', icon: 'users' })
  if (hasPerm(p, 'ingame.self') && (c.noclip || c.godmode || c.invisible || c.heal || c.revive || c.waypoint)) out.push({ id: 'me', label: 'Me', icon: 'user' })
  if (hasPerm(p, 'console.write') || (hasPerm(p, 'ingame.world') && (c.weather || c.time || c.season))) out.push({ id: 'server', label: 'Server', icon: 'server' })
  if (hasPerm(p, 'players.whitelist')) out.push({ id: 'whitelist', label: 'Whitelist', icon: 'user-check' })
  if (hasPerm(p, 'players.ban')) out.push({ id: 'bans', label: 'Bans', icon: 'ban' })
  if (hasPerm(p, 'players.view')) out.push({ id: 'log', label: 'Log', icon: 'list' })
  return out
}

// The panel's lists (whitelist, requests, bans, log) come from LatchAdmin in one call; tabs share it.
export interface Lists {
  data: Obj | null
  loading: boolean
  error: string
  load: () => void
}
function useLists(): Lists {
  const [data, setData] = useState<Obj | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const busy = useRef(false)
  const load = useCallback(() => {
    if (busy.current) return
    busy.current = true
    setLoading(true)
    void act('lists').then((r) => {
      busy.current = false
      setLoading(false)
      if (!r.ok) return setError(r.error || "LatchAdmin didn't answer.")
      setError('')
      setData(r.data && typeof r.data === 'object' ? (r.data as Obj) : {})
    })
  }, [])
  return { data, loading, error, load }
}

export function Panel({ state }: { state: PageState }) {
  const tabs = tabsFor(state)
  const [tab, setTab] = useState<Tab>((initial.tab as Tab) || (tabs[0]?.id ?? 'players'))
  const [detail, setDetail] = useState<string | null>(initial.detail)
  const lists = useLists()
  const current = tabs.some((t) => t.id === tab) ? tab : (tabs[0]?.id ?? 'players')

  // the lists refresh each time a tab that shows them opens
  useEffect(() => {
    if (state.open && (current === 'whitelist' || current === 'bans' || current === 'log')) lists.load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current, state.open])

  // Esc: leave a player's page first, then close; typing in a field only leaves the field
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const key = String(e.key || '').toLowerCase()
      const target = e.target as HTMLElement | null
      const typing = !!target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT')
      if (key === 'escape') {
        e.preventDefault()
        if (typing) return target!.blur()
        if (detail) return setDetail(null)
        return send('close')
      }
      if (key === state.keys.menu.toLowerCase()) {
        e.preventDefault()
        send('close')
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [detail, state.keys.menu])

  if (!state.open) return null
  const flying = state.self.noclip
  const at = Math.max(0, tabs.findIndex((t) => t.id === current))
  const online = state.players.length
  return (
    <aside className="panel" aria-label="LatchAdmin admin menu">
      <header className="panel-head">
        <span className="brand" aria-hidden="true">
          <Icon name="shield-check" />
        </span>
        <div className="brand-text">
          <h1>LatchAdmin</h1>
          <div className="brand-sub">
            <span className={online ? 'live-dot' : 'live-dot off'} />
            {online === 1 ? '1 player online' : `${online} players online`}
          </div>
        </div>
        {state.user ? (
          <span className="user-chip" title={`Signed in as ${state.user}`}>
            <Avatar name={state.user} size="sm" />
            <span className="user-name">{state.user}</span>
          </span>
        ) : null}
        <IconButton icon="close" label="Close the admin menu" className="close" onClick={() => send('close')} />
      </header>
      {tabs.length > 1 ? (
        <nav className="tabs" role="tablist" aria-label="Sections" style={{ ['--n' as string]: tabs.length, ['--i' as string]: at }}>
          <span className="tab-ink" aria-hidden="true" />
          {tabs.map((t) => (
            <button
              key={t.id}
              type="button"
              role="tab"
              aria-selected={current === t.id}
              className={current === t.id ? 'tab on' : 'tab'}
              onClick={() => {
                setTab(t.id)
                setDetail(null)
              }}
            >
              <Icon name={t.icon} />
              <span>{t.label}</span>
            </button>
          ))}
        </nav>
      ) : null}
      <main className="body" key={current}>
        {tabs.length === 0 ? (
          <Empty icon="lock" title="No in-game rights">
            Your LatchAdmin role has no in-game rights on this server. Ask an owner to add some in the panel.
          </Empty>
        ) : null}
        {current === 'players' && tabs.length ? <PlayersTab state={state} detail={detail} setDetail={setDetail} /> : null}
        {current === 'me' ? <MeTab state={state} /> : null}
        {current === 'server' ? <ServerTab state={state} /> : null}
        {current === 'whitelist' ? <WhitelistTab lists={lists} /> : null}
        {current === 'bans' ? <BansTab lists={lists} /> : null}
        {current === 'log' ? <LogTab lists={lists} /> : null}
      </main>
      <footer className="keys">
        {detail ? (
          <>
            <span>
              <kbd>{state.keys.close}</kbd> back
            </span>
            <span>
              <kbd>{state.keys.menu}</kbd> close
            </span>
          </>
        ) : (
          <span>
            <kbd>{state.keys.menu}</kbd>
            <kbd>{state.keys.close}</kbd> close
          </span>
        )}
        {flying ? (
          <>
            <span>
              <kbd>W</kbd>
              <kbd>A</kbd>
              <kbd>S</kbd>
              <kbd>D</kbd> fly
            </span>
            <span>
              <kbd>Space</kbd>
              <kbd>Ctrl</kbd> up, down
            </span>
            <span>
              <kbd>Shift</kbd> faster
            </span>
            <span>
              <kbd>Wheel</kbd> speed
            </span>
          </>
        ) : null}
      </footer>
    </aside>
  )
}
