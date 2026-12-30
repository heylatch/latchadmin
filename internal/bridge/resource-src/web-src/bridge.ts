// Messages between the page and the client script. The client pushes the whole panel state, notices, warning cards,
// request results and toasts as CustomEvents; the page answers through callEvent("latchadmin:page", json).
import { PAGE, type ActResult, type Alert, type Notice, type PageState, type WarnCard } from '../src/shared/protocol'

declare global {
  interface Window {
    callEvent?: (name: string, payload: string) => void
  }
}

export const inGame = typeof window.callEvent === 'function'

export function send(action: string, payload?: Record<string, unknown>) {
  const msg = JSON.stringify({ action, payload: payload || {} })
  if (inGame) window.callEvent!(PAGE.action, msg)
  else if (demoHandler) demoHandler(action, payload || {})
}

// crashed tells the client script that a part of the page failed to draw ('menu', 'cards', 'notices', 'toasts', or
// 'page' for all of it), so it gives back what that part held: the menu closes, a warning card lets go of the controls.
export function crashed(part: string, error: unknown) {
  try {
    send('crashed', { part, error: String(error).slice(0, 200) })
  } catch {}
}

// Where the panel starts (the demo opens a given tab or player page).
export const initial: { tab: string; detail: string | null; closing: string | null } = { tab: '', detail: null, closing: null }

// In a plain browser the demo answers instead of the game.
let demoHandler: ((action: string, payload: Record<string, unknown>) => void) | null = null
export function setDemoHandler(fn: (action: string, payload: Record<string, unknown>) => void) {
  demoHandler = fn
}

// --- A tiny store per stream, read with useSyncExternalStore ---

function store<T>(initial: T) {
  let value = initial
  const listeners = new Set<() => void>()
  return {
    get: () => value,
    set(next: T) {
      value = next
      listeners.forEach((fn) => fn())
    },
    subscribe(fn: () => void) {
      listeners.add(fn)
      return () => {
        listeners.delete(fn)
      }
    },
  }
}

export const panelState = store<PageState | null>(null)

export interface NoticeItem extends Notice {
  key: number
  at: number
}
export const notices = store<NoticeItem[]>([])
export const cards = store<WarnCard[]>([])

export interface Toast {
  id: number
  tone: 'success' | 'error' | 'info' | 'alert'
  title?: string // alerts only
  text: string
  count: number // the same message again bumps this instead of stacking a copy
  stamp: number // changes on each bump, which restarts the countdown
  leaving: boolean
}
export const toasts = store<Toast[]>([])

// How long a toast stays: errors longer, so there's time to read them. The countdown runs in CSS and pauses on hover.
// An alert comes on its own while the admin does something else, with a player's own words to read.
export const toastMs = (tone: string) => (tone === 'alert' ? 12000 : tone === 'error' ? 6000 : 3500)

// Alerts that came while as many cards as fit were up already (ALERTS_CLOSED with the menu closed): counted in a line
// under the cards, not stacked. The count goes with the last alert card.
export const alertsMore = store(0)
export const ALERTS_CLOSED = 2

function setToasts(list: Toast[]) {
  toasts.set(list)
  if (alertsMore.get() && !list.some((x) => x.tone === 'alert')) alertsMore.set(0)
}

let seq = 0
export function toast(tone: string, text: string) {
  if (!text) return
  const t: Toast['tone'] = tone === 'error' || tone === 'success' ? tone : 'info'
  const list = toasts.get()
  const same = list.find((x) => !x.leaving && x.tone === t && x.text === text)
  if (same) {
    setToasts(list.map((x) => (x === same ? { ...x, count: x.count + 1, stamp: ++seq } : x)))
    return
  }
  // at most three: the oldest makes room, newest at the bottom
  const kept = list.filter((x) => !x.leaving)
  setToasts([...kept.slice(-2), { id: ++seq, tone: t, text, count: 1, stamp: seq, leaving: false }])
}
// alerts: each one is its own card, and counts as news for the reports list.
export const reportNews = store(0)
export function pushAlert(a: Alert) {
  if (a.kind === 'report') reportNews.set(reportNews.get() + 1)
  const kept = toasts.get().filter((x) => !x.leaving)
  // With the menu closed there's no cursor to send a card away with, and each one stays 12 s: two cards at most, and a
  // count of the ones that came on top. The Reports tab has them all.
  if (!panelState.get()?.open && kept.filter((x) => x.tone === 'alert').length >= ALERTS_CLOSED) return alertsMore.set(alertsMore.get() + 1)
  setToasts([...kept.slice(-2), { id: ++seq, tone: 'alert', title: a.title, text: a.text, count: 1, stamp: seq, leaving: false }])
}
// dismissToast plays the exit first, then drops the toast.
export function dismissToast(id: number) {
  const list = toasts.get()
  if (!list.some((x) => x.id === id && !x.leaving)) return
  setToasts(list.map((x) => (x.id === id ? { ...x, leaving: true } : x)))
  setTimeout(() => setToasts(toasts.get().filter((x) => x.id !== id)), 140)
}

// --- Requests: act() resolves with the server's answer ---

let nextReq = 1
const waiting = new Map<number, (r: ActResult) => void>()

export function act(op: string, args?: Record<string, unknown>): Promise<ActResult> {
  const req = nextReq++
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      waiting.delete(req)
      resolve({ req, ok: false, error: 'No answer from the server. Try again.' })
    }, 20000)
    waiting.set(req, (r) => {
      clearTimeout(timer)
      resolve(r)
    })
    send('act', { req, op, args: args || {} })
  })
}

export function resolveResult(r: ActResult) {
  const done = waiting.get(r.req)
  if (!done) return
  waiting.delete(r.req)
  done(r)
}

// act with a toast for the outcome; returns the result for callers that need its data
export async function run(op: string, args?: Record<string, unknown>): Promise<ActResult> {
  const r = await act(op, args)
  if (!r.ok) toast('error', r.error || "That didn't work.")
  else if (r.message) toast('success', r.message)
  return r
}

function detail<T>(e: Event): T | undefined {
  let d = (e as CustomEvent<unknown>).detail
  if (typeof d === 'string') {
    try {
      d = JSON.parse(d)
    } catch {
      return undefined
    }
  }
  return d && typeof d === 'object' ? (d as T) : undefined
}

let noticeKey = 0
export function pushNotice(n: Notice) {
  const list = notices.get()
  const item: NoticeItem = { ...n, key: ++noticeKey, at: performance.now() }
  // a newer restart warning replaces the one on screen; the oldest make room past three
  const kept = n.kind === 'restart' ? list.filter((x) => x.kind !== 'restart') : list
  notices.set([...kept, item].slice(-3))
}
export function dropNotice(key: number) {
  notices.set(notices.get().filter((n) => n.key !== key))
}

export function pushCard(c: WarnCard) {
  if (cards.get().some((x) => x.warnId === c.warnId)) return
  cards.set([...cards.get(), c])
}
// cardsShown tells the client script which cards are on screen, once each, so it holds the controls only for a card
// the player can actually see and acknowledge.
const told = new Set<string>()
export function cardsShown(list: WarnCard[]) {
  for (const c of list) {
    if (told.has(c.warnId)) continue
    told.add(c.warnId)
    send('cardShown', { warnId: c.warnId })
  }
}

export function ackCard(warnId: string) {
  told.delete(warnId)
  cards.set(cards.get().filter((c) => c.warnId !== warnId))
  send('warnAck', { warnId })
}

// --- Idle: nothing left on screen, so the client script can hide the view (it takes no input while hidden) ---

// What the client script sent to put on screen, counted as it arrives (it counts what it sent). An idle says how many
// that was: one that left before the newest notice or alert got here is then known to be old, and the view stays.
let contentSeen = 0

export function reportIdle() {
  if (panelState.get()?.open || notices.get().length || cards.get().length || toasts.get().length) return
  send('idle', { seen: contentSeen })
}

// content wraps a listener for something to show. Whatever it did with it (a card it has already, a line it couldn't
// read), the page says again whether it's idle: the client script held its last idle back for this one.
function content(event: string, handle: (e: Event) => void) {
  window.addEventListener(event, (e) => {
    contentSeen++
    try {
      handle(e)
    } finally {
      reportIdle()
    }
  })
}

export function listen() {
  window.addEventListener(PAGE.state, (e) => {
    const s = detail<PageState>(e)
    if (s) panelState.set(s)
  })
  content(PAGE.notice, (e) => {
    const n = detail<Notice>(e)
    if (n) pushNotice(n)
  })
  content(PAGE.warn, (e) => {
    const c = detail<WarnCard>(e)
    if (c && typeof c.warnId === 'string') pushCard(c)
  })
  window.addEventListener(PAGE.result, (e) => {
    const r = detail<ActResult>(e)
    if (r && typeof r.req === 'number') resolveResult(r)
  })
  content(PAGE.alert, (e) => {
    const a = detail<Alert>(e)
    if (a && typeof a.title === 'string') pushAlert({ kind: String(a.kind), id: String(a.id), title: a.title, text: String(a.text ?? '') })
  })
  content(PAGE.toast, (e) => {
    const t = detail<{ tone?: string; text?: string }>(e)
    if (t && typeof t.text === 'string') toast(t.tone || 'info', t.text)
  })
}
