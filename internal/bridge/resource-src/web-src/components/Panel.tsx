import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { hasPerm, type PageState } from '../../src/shared/protocol'
import { act, initial, reportNews, send } from '../bridge'
import { fa, fn, type Obj } from '../format'
import { BansTab } from './BansTab'
import { LogTab } from './LogTab'
import { MeTab } from './MeTab'
import { PlayersTab } from './PlayersTab'
import { ReportsTab, isClosed } from './ReportsTab'
import { ServerTab } from './ServerTab'
import { WhitelistTab } from './WhitelistTab'
import { Avatar, Empty, Icon, IconButton } from './ui'

export type Tab = 'players' | 'reports' | 'me' | 'server' | 'whitelist' | 'bans' | 'log'

export function tabsFor(s: PageState): Array<{ id: Tab; label: string; icon: string }> {
  const p = s.perms
  const c = s.caps
  const out: Array<{ id: Tab; label: string; icon: string }> = []
  if (p.some((x) => x.startsWith('players.')) || hasPerm(p, 'ingame.players')) out.push({ id: 'players', label: 'Players', icon: 'users' })
  // off until an owner turns reports on for the server
  if (hasPerm(p, 'players.reports') && s.reports.on) out.push({ id: 'reports', label: 'Reports', icon: 'flag' })
  if (hasPerm(p, 'ingame.self') && (c.noclip || c.godmode || c.invisible || c.heal || c.revive || c.waypoint)) out.push({ id: 'me', label: 'Me', icon: 'user' })
  if (hasPerm(p, 'console.write') || (hasPerm(p, 'ingame.world') && (c.weather || c.time || c.season))) out.push({ id: 'server', label: 'Server', icon: 'server' })
  if (hasPerm(p, 'players.whitelist')) out.push({ id: 'whitelist', label: 'Access', icon: 'user-check' })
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
  poll: () => void // the same without the spinning button, for reloads nobody asked for
}
function useLists(op = 'lists'): Lists {
  const [data, setData] = useState<Obj | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const busy = useRef(false)
  const again = useRef(false)
  const fetch = useCallback((quiet: boolean) => {
    // asked while an answer is on its way: that answer may be older than what changed, so ask once more after it
    if (busy.current) {
      again.current = true
      return
    }
    busy.current = true
    if (!quiet) setLoading(true)
    void act(op).then((r) => {
      busy.current = false
      setLoading(false)
      if (again.current) {
        again.current = false
        fetch(true)
      }
      if (!r.ok) return setError(r.error || "LatchAdmin didn't answer.")
      setError('')
      setData(r.data && typeof r.data === 'object' ? (r.data as Obj) : {})
    })
  }, [op])
  const load = useCallback(() => fetch(false), [fetch])
  const poll = useCallback(() => fetch(true), [fetch])
  return { data, loading, error, load, poll }
}

export interface Reports extends Lists {
  list: Obj[]
  open: number // not closed yet: the tab's badge
  more: number // older ones the game couldn't send along
}
// While the menu is open, what other admins did shows up by itself: often with the reports on screen, now and then
// for the tab's badge alone.
const REPORTS_MS = 15000
const BADGE_MS = 30000

// The reports load when the menu opens (for the badge), when their tab opens, when a new one comes in, and on a timer
// while the menu stays open.
function useReports(wanted: boolean, onScreen: boolean): Reports {
  const lists = useLists('reports')
  const news = useSyncExternalStore(reportNews.subscribe, reportNews.get)
  const { poll } = lists
  useEffect(() => {
    if (wanted) poll()
  }, [wanted, news, onScreen, poll])
  useEffect(() => {
    if (!wanted) return
    const t = setInterval(poll, onScreen ? REPORTS_MS : BADGE_MS)
    return () => clearInterval(t)
  }, [wanted, onScreen, poll])
  const list = (Array.isArray(lists.data) ? lists.data : fa(lists.data, 'reports')) as Obj[]
  return { ...lists, list, open: list.filter((r) => !isClosed(r)).length, more: Math.max(0, Math.trunc(fn(lists.data, 'more'))) }
}

export function Panel({ state }: { state: PageState }) {
  const tabs = tabsFor(state)
  const [tab, setTab] = useState<Tab>((initial.tab as Tab) || (tabs[0]?.id ?? 'players'))
  const [detail, setDetail] = useState<string | null>(initial.detail)
  const lists = useLists()
  // a player's page opened from a report goes back to the reports
  const [from, setFrom] = useState<Tab | null>(null)
  const current = tabs.some((t) => t.id === tab) ? tab : (tabs[0]?.id ?? 'players')
  const reports = useReports(state.open && tabs.some((t) => t.id === 'reports'), current === 'reports')

  // the lists refresh each time a tab that shows them opens
  useEffect(() => {
    if (state.open && (current === 'whitelist' || current === 'bans' || current === 'log')) lists.load()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [current, state.open])

  const back = () => {
    setDetail(null)
    if (from) setTab(from)
    setFrom(null)
  }

  // Esc: leave a player's page first, then close; typing in a field only leaves the field
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const key = String(e.key || '').toLowerCase()
      const target = e.target as HTMLElement | null
      const typing = !!target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT')
      if (key === 'escape') {
        e.preventDefault()
        if (typing) return target!.blur()
        if (detail) return back()
        return send('close')
      }
      if (key === state.keys.menu.toLowerCase()) {
        e.preventDefault()
        send('close')
      }
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [detail, from, state.keys.menu])

  if (!state.open) return null
  const flying = state.self.noclip
  const at = Math.max(0, tabs.findIndex((t) => t.id === current))
  const online = state.players.length
  // the list only goes to admins who may act on players (the Players tab); for the others there's no count to show
  const counted = tabs.some((t) => t.id === 'players')
  return (
    <aside className="panel" aria-label="LatchAdmin admin menu">
      <header className="panel-head">
        <span className="brand" aria-hidden="true">
          <Icon name="shield-check" />
        </span>
        <div className="brand-text">
          <h1>LatchAdmin</h1>
          {counted ? (
            <div className="brand-sub">
              <span className={online ? 'live-dot' : 'live-dot off'} />
              {online === 1 ? '1 player online' : `${online} players online`}
            </div>
          ) : null}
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
                setFrom(null)
              }}
              aria-label={t.id === 'reports' && reports.open ? `Reports, ${reports.open} to handle` : undefined}
            >
              <Icon name={t.icon} />
              {t.id === 'reports' && reports.open ? <span className="tab-badge">{reports.open > 99 ? '99+' : reports.open}</span> : null}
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
        {current === 'players' && tabs.length ? <PlayersTab state={state} detail={detail} setDetail={(id) => (id ? setDetail(id) : back())} backLabel={from === 'reports' ? 'Reports' : 'All players'} /> : null}
        {current === 'reports' ? (
          <ReportsTab
            state={state}
            reports={reports}
            openPlayer={(id) => {
              setFrom('reports')
              setTab('players')
              setDetail(id)
            }}
          />
        ) : null}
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
