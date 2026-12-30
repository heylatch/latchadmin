import { useEffect, useRef, useState, useSyncExternalStore } from 'react'
import { ackCard, alertsMore, cards, cardsShown, dismissToast, dropNotice, notices, panelState, toastMs, toasts, type NoticeItem, type Toast } from '../bridge'
import { Icon } from './ui'

const mmss = (s: number) => {
  const v = Math.max(0, Math.ceil(s))
  return `${Math.floor(v / 60)}:${String(v % 60).padStart(2, '0')}`
}

// Top-centre stack: announcements fade after a time that grows with their length; a restart warning counts down.
export function Notices() {
  const list = useSyncExternalStore(notices.subscribe, notices.get)
  return (
    <div className="notices" role="status" aria-live="polite">
      {list.map((n) => (
        <NoticeCard key={n.key} n={n} />
      ))}
    </div>
  )
}

function NoticeCard({ n }: { n: NoticeItem }) {
  const restart = n.kind === 'restart'
  const total = restart ? Math.max(1, Number(n.seconds) || 60) * 1000 : Math.min(16000, Math.max(6000, 2500 + (String(n.title || '') + String(n.text || '')).length * 60))
  const [left, setLeft] = useState(total)
  const [leaving, setLeaving] = useState(false)
  const frame = useRef(0)
  useEffect(() => {
    const tick = () => {
      const l = total - (performance.now() - n.at)
      setLeft(l)
      if (l <= 0) {
        // a finished countdown stays a few seconds with its "now" line
        setTimeout(() => setLeaving(true), restart ? 5000 : 0)
        return
      }
      frame.current = requestAnimationFrame(tick)
    }
    tick()
    return () => cancelAnimationFrame(frame.current)
  }, [n.at, total, restart])
  useEffect(() => {
    if (!leaving) return
    const t = setTimeout(() => dropNotice(n.key), 180)
    return () => clearTimeout(t)
  }, [leaving, n.key])
  const done = left <= 0
  return (
    <div className={`notice ${restart ? 'restart' : 'announce'}${leaving ? ' leaving' : ''}`}>
      <div className="notice-icon">
        <Icon name={restart ? 'restart' : 'announce'} />
      </div>
      <div className="notice-body">
        <div className="notice-label">{n.label}</div>
        {n.title || (done && n.now) ? <div className="notice-title">{done && restart && n.now ? n.now : n.title}</div> : null}
        {n.text ? <div className="notice-text">{n.text}</div> : null}
      </div>
      {restart && !done ? <div className="notice-count">{mmss(left / 1000)}</div> : <div />}
      <div className="notice-bar">
        <i style={{ transform: `scaleX(${Math.max(0, left / total)})` }} />
      </div>
    </div>
  )
}

// Centre card for a warning: stays until the player acknowledges it.
export function WarnCards() {
  const list = useSyncExternalStore(cards.subscribe, cards.get)
  const c = list[0]
  const button = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    button.current?.focus()
  }, [c?.warnId])
  // drawn: the client script may hold the controls for them now
  useEffect(() => {
    cardsShown(list)
  }, [list])
  if (!c) return null
  return (
    <div className="scrim">
      <div className="warn-card" role="alertdialog" aria-modal="true" aria-labelledby="warn-title" aria-describedby="warn-reason">
        <div className="warn-head">
          <span className="warn-icon">
            <Icon name="alert" />
          </span>
          <span className="warn-label">{c.label}</span>
          {list.length > 1 ? <span className="warn-more">1 of {list.length}</span> : null}
        </div>
        <h2 id="warn-title" className="warn-title">
          {c.title}
        </h2>
        <p id="warn-reason" className="warn-reason">
          {c.reason}
        </p>
        <button ref={button} type="button" className="primary wide lg" onClick={() => ackCard(c.warnId)}>
          <Icon name="check" />
          {c.ack}
        </button>
      </div>
    </div>
  )
}

// Bottom right, newest at the bottom. With the menu open they sit to its left so they never cover it. With it closed
// they lie over the game with no cursor to send them away: alerts are shorter then (style.css), and the ones that came
// while two were up are a line under the cards.
export function Toasts({ beside }: { beside: boolean }) {
  const list = useSyncExternalStore(toasts.subscribe, toasts.get)
  const more = useSyncExternalStore(alertsMore.subscribe, alertsMore.get)
  return (
    <div className={beside ? 'toasts beside' : 'toasts'} role="status" aria-live="polite">
      {list.map((t) => (
        <ToastCard key={t.id} t={t} />
      ))}
      {more > 0 && list.some((t) => t.tone === 'alert' && !t.leaving) ? <div className="toast-more">+{more > 99 ? '99' : more} more</div> : null}
    </div>
  )
}

const TONE_ICON: Record<Toast['tone'], string> = { success: 'check', error: 'x', info: 'info', alert: 'flag' }

function ToastCard({ t }: { t: Toast }) {
  const close = () => dismissToast(t.id)
  const state = useSyncExternalStore(panelState.subscribe, panelState.get)
  return (
    <div className={`toast ${t.tone}${t.leaving ? ' leaving' : ''}`}>
      <span className="toast-icon">
        <Icon name={TONE_ICON[t.tone]} />
      </span>
      <div className="toast-text">
        {t.title ? (
          <span className="toast-title" title={t.title}>
            {t.title}
          </span>
        ) : null}
        {t.title ? <span className="toast-body">{t.text}</span> : t.text}
        {t.tone === 'alert' && state && !state.open ? (
          <span className="toast-key">
            <kbd>{state.keys.menu}</kbd> opens the menu
          </span>
        ) : null}
        {t.count > 1 ? (
          <span key={t.stamp} className="toast-count" aria-label={`${t.count} times`}>
            ×{t.count}
          </span>
        ) : null}
      </div>
      <button type="button" className="toast-close" aria-label="Dismiss" onClick={close}>
        <Icon name="x" />
      </button>
      {/* the bar is the timer: when its animation ends the toast goes; hovering pauses it, a bump restarts it */}
      <div className="toast-bar" aria-hidden="true">
        <i key={t.stamp} className="timer" style={{ animationDuration: `${toastMs(t.tone)}ms` }} onAnimationEnd={close} />
      </div>
    </div>
  )
}
