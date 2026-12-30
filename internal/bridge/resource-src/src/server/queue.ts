// The connection queue (Arcane MP): when the server is full, players wait in line at the door instead of being
// refused, and some slots can be kept for admins and the priority list.
// How the game does it: a connecting player holds no slot and isn't counted online until every playerConnecting handler
// has settled; then the game lets them in if a slot is free and refuses them otherwise. So waiting is a promise that
// settles when it's their turn, and a player who was let through but isn't online yet still counts as a slot.
// Every promise given out settles: on their turn, when they leave, when they're turned away, when the queue is turned
// off, when the resource stops, or after MAX_WAIT_MS.
import { fill } from '../shared/protocol'
import { pending, reject, update, type Who } from './conn'
import { fire, offlineRef } from './events'
import { caps, log, players, type Loose } from './game'
import * as panel from './panel'
import * as sync from './sync'

const TICK_MS = 1000
// a status line restarts the game's admission timeout (30 s), so it has to come well before that
export const UPDATE_MS = 4000
// let through but not online yet: counts as a taken slot this long
export const HOLD_MS = 60000
// someone whose connection dropped while waiting finds their place again this long
export const PLACE_MS = 90000
export const MAX_WAIT_MS = 2 * 3600000
export const REPORT_MS = 5000
const REPORT_ROWS = 50

interface Entry {
  key: string // the account; one entry each
  who: Who
  c: Loose
  seq: number // place among equals: first come, first served
  since: number // when they joined the line (kept through a dropped connection)
  asked: number // when this connection came
  updated: number
  told: boolean // latchadmin:queued was raised
  allowed: () => boolean // bans and who can join, checked again when a sync arrives
  settle: () => void
}

let line: Entry[] = []
const admitted = new Map<string, number>()
const places = new Map<string, { seq: number; since: number; told: boolean; until: number }>()
let seq = 0

let clock = () => Date.now()
// for the Node harness only
export function setClock(fn: () => number) {
  clock = fn
}

export function active(): boolean {
  const q = sync.current?.queue
  return !!q && q.on && q.slots > 0 && !panel.off && caps().connecting && players() !== null
}

// Admins and the priority list, by the account the game proved; nothing the client reports counts.
const privileged = (accountId: string) => !!accountId && (!!sync.admin(accountId) || !!sync.current?.queue.priority.has(accountId))

const free = () => (sync.current?.queue.slots ?? 0) - (players()?.length ?? 0) - admitted.size

function sweep(now: number) {
  for (const [key, at] of admitted) if (now - at >= HOLD_MS) admitted.delete(key)
  for (const [key, p] of places) if (now >= p.until) places.delete(key)
}

function sort() {
  const first = new Map(line.map((e) => [e, privileged(e.who.accountId)]))
  line.sort((a, b) => Number(first.get(b)) - Number(first.get(a)) || a.seq - b.seq)
}

function drop(e: Entry) {
  line = line.filter((x) => x !== e)
  e.settle()
}

function refuseFull(c: Loose, w: Who) {
  reject(c, sync.text('queueFull'))
  fire('rejected', { source: 'game' }, offlineRef(w.accountId, w.name), { discordName: w.discordName, why: 'queueFull' })
}

// release lets everyone go to the game's own check (the queue was turned off, or the resource stops).
export function release() {
  const all = line
  line = []
  admitted.clear()
  places.clear()
  for (const e of all) e.settle()
}

// pump takes one turn: drops who left, lets in who fits, tells the others where they are.
function pump() {
  const now = clock()
  sweep(now)
  if (!active()) release()
  for (const e of [...line]) {
    if (!pending(e.c, false)) {
      places.set(e.key, { seq: e.seq, since: e.since, told: e.told, until: now + PLACE_MS })
      drop(e)
    } else if (now - e.asked >= MAX_WAIT_MS) {
      refuseFull(e.c, e.who)
      drop(e)
    }
  }
  sort()
  const reserved = sync.current?.queue.reserved ?? 0
  let room = line.length ? free() : 0
  for (const e of [...line]) {
    if (room <= (privileged(e.who.accountId) ? 0 : reserved)) continue
    room--
    admitted.set(e.key, now)
    drop(e)
    if (e.told) fire('queueAdmitted', { source: 'game' }, offlineRef(e.who.accountId, e.who.name), { waitedSeconds: Math.max(0, Math.round((now - e.since) / 1000)) })
  }
  const total = line.length
  line.forEach((e, i) => {
    const position = i + 1
    if (now - e.updated >= UPDATE_MS) {
      e.updated = now
      update(e.c, fill(sync.text('queueWait'), { position: String(position), total: String(total) }))
    }
  })
  for (const [i, e] of [...line].entries()) {
    if (e.told) continue
    e.told = true
    fire('queued', { source: 'game' }, offlineRef(e.who.accountId, e.who.name), { position: i + 1, total, priority: privileged(e.who.accountId) })
  }
  report(now)
}

// --- Telling LatchAdmin who waits: when the line changes, at most every REPORT_MS ---

let reported = ''
let reportedAt = 0
const lineKey = () => (line.length ? line.map((e) => `${e.key}${privileged(e.who.accountId) ? '+' : ''}`).join() : '')

function report(now: number) {
  const key = lineKey()
  if (key === reported || now - reportedAt < REPORT_MS) return
  reported = key
  reportedAt = now
  panel.report({
    type: 'queue',
    waiting: line.slice(0, REPORT_ROWS).map((e, i) => ({
      accountId: e.who.accountId,
      name: e.who.name,
      position: i + 1,
      priority: privileged(e.who.accountId),
      since: new Date(e.since).toISOString(),
    })),
    total: line.length,
  })
}

// again tells LatchAdmin the whole line once more: it only keeps it in memory, and forgets it on every hello.
export function again() {
  reported = line.length ? '?' : reported
  reportedAt = 0
  tick()
}

let timer: ReturnType<typeof setInterval> | null = null
export function tick() {
  try {
    pump()
  } catch (error) {
    // never leave anyone hanging: the game's own check decides
    log(`The queue failed and let everyone through: ${String(error)}`)
    release()
  }
  const busy = line.length > 0 || (lineKey() !== reported && !panel.off)
  if (busy && !timer) timer = setInterval(tick, TICK_MS)
  if (!busy && timer) {
    clearInterval(timer)
    timer = null
  }
}

// enter holds a connecting player until it's their turn; it resolves at once when there's room or no queue. allowed
// says whether they may still join, and turns them away itself when not.
export function enter(c: Loose, w: Who, allowed: () => boolean): Promise<void> {
  if (!active()) return Promise.resolve()
  const now = clock()
  sweep(now)
  const key = w.accountId || `?${++seq}`
  // let through a moment ago and connecting again: their slot is still held for them
  if (admitted.has(key)) {
    admitted.set(key, now)
    return Promise.resolve()
  }
  const old = line.find((e) => e.key === key)
  const kept = old ?? places.get(key)
  places.delete(key)
  if (old) {
    // the same account from a second game: the newer one waits on, in the same place
    if (pending(old.c, false)) reject(old.c)
    drop(old)
  }
  if (!kept && !privileged(w.accountId) && line.filter((e) => !privileged(e.who.accountId)).length >= sync.current!.queue.max && free() <= sync.current!.queue.reserved) {
    refuseFull(c, w)
    return Promise.resolve()
  }
  return new Promise((resolve) => {
    line.push({ key, who: w, c, seq: kept?.seq ?? ++seq, since: kept?.since ?? now, asked: now, updated: 0, told: kept?.told ?? false, allowed, settle: resolve })
    tick()
  })
}

// refresh follows a new sync: bans and who can join may have changed for those waiting, and so may the queue itself.
export function refresh() {
  for (const e of [...line]) {
    let ok = true
    try {
      ok = !pending(e.c, false) || e.allowed()
    } catch {}
    if (!ok) drop(e)
  }
  tick()
}

// arrived: they're online now and count as such.
export function arrived(accountId: string) {
  if (admitted.delete(accountId)) tick()
}

export function state(): { on: boolean; slots: number; reserved: number; waiting: number } {
  const q = sync.current?.queue
  return { on: active(), slots: q?.slots ?? 0, reserved: q?.reserved ?? 0, waiting: line.length }
}

// position is 1 for the next in line, 0 for someone who isn't waiting.
export const position = (accountId: string) => (accountId ? line.findIndex((e) => e.key === accountId) + 1 : 0)
