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

let seq = 0
export function toast(tone: string, text: string) {
  if (!text) return
  const t: Toast['tone'] = tone === 'error' || tone === 'success' ? tone : 'info'
  const list = toasts.get()
  const same = list.find((x) => !x.leaving && x.tone === t && x.text === text)
  if (same) {
    toasts.set(list.map((x) => (x === same ? { ...x, count: x.count + 1, stamp: ++seq } : x)))
    return
  }
  // at most three: the oldest makes room, newest at the bottom
  const kept = list.filter((x) => !x.leaving)
  toasts.set([...kept.slice(-2), { id: ++seq, tone: t, text, count: 1, stamp: seq, leaving: false }])
}
// alerts: each one is its own card, and counts as news for the reports list.
export const reportNews = store(0)
export function pushAlert(a: Alert) {
  const kept = toasts.get().filter((x) => !x.leaving)
  toasts.set([...kept.slice(-2), { id: ++seq, tone: 'alert', title: a.title, text: a.text, count: 1, stamp: seq, leaving: false }])
  if (a.kind === 'report') reportNews.set(reportNews.get() + 1)
}
// dismissToast plays the exit first, then drops the toast.
export function dismissToast(id: number) {
  const list = toasts.get()
  if (!list.some((x) => x.id === id && !x.leaving)) return
  toasts.set(list.map((x) => (x.id === id ? { ...x, leaving: true } : x)))
  setTimeout(() => toasts.set(toasts.get().filter((x) => x.id !== id)), 140)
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

export function listen() {
  window.addEventListener(PAGE.state, (e) => {
    const s = detail<PageState>(e)
    if (s) panelState.set(s)
  })
  window.addEventListener(PAGE.notice, (e) => {
    const n = detail<Notice>(e)
    if (n) pushNotice(n)
  })
  window.addEventListener(PAGE.warn, (e) => {
    const c = detail<WarnCard>(e)
    if (c && typeof c.warnId === 'string') pushCard(c)
  })
  window.addEventListener(PAGE.result, (e) => {
    const r = detail<ActResult>(e)
    if (r && typeof r.req === 'number') resolveResult(r)
  })
  window.addEventListener(PAGE.alert, (e) => {
    const a = detail<Alert>(e)
    if (a && typeof a.title === 'string') pushAlert({ kind: String(a.kind), id: String(a.id), title: a.title, text: String(a.text ?? '') })
  })
  window.addEventListener(PAGE.toast, (e) => {
    const t = detail<{ tone?: string; text?: string }>(e)
    if (t && typeof t.text === 'string') toast(t.tone || 'info', t.text)
  })
}
