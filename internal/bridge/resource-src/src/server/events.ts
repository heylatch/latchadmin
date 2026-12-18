// Server events for other resources (Events.on('latchadmin:<name>', fn)) and guards they can add to refuse an admin
// action before it happens. Every event goes out twice: as latchadmin:<name> and as latchadmin:action with
// `action: '<name>'`. Payloads are frozen plain objects; the player handle in them is the game's own.
// Anything another resource hands in (guards) is untrusted code: it's caught, bounded in time and never trusted with
// more than a yes or no.
import { clip } from '../shared/protocol'
import { Events, log, type GamePlayer, type Loose } from './game'
import type { Online } from './state'
import * as sync from './sync'

export const PREFIX = 'latchadmin:'

// menu: an admin in the in-game menu; panel: LatchAdmin's web panel; script: another resource through the exports;
// game: the player or the game itself (joining, being turned away, acknowledging a warning, linking).
export type Source = 'menu' | 'panel' | 'script' | 'game'

export type Origin =
  | { source: 'menu'; admin: Online }
  | { source: 'panel'; user?: string }
  | { source: 'script'; script: string }
  | { source: 'game' }

export interface PlayerRef {
  player: GamePlayer | null
  playerId: number | string | null
  accountId: string
  name: string
}

export function ref(o: Online): PlayerRef {
  let id: unknown
  try {
    id = o.p ? o.p.id : undefined
  } catch {}
  return { player: o.p ?? null, playerId: typeof id === 'number' || typeof id === 'string' ? id : o.key, accountId: o.accountId, name: o.name }
}

// offlineRef names an account that isn't (or no longer) online.
export function offlineRef(accountId: string, name: string): PlayerRef {
  return { player: null, playerId: null, accountId, name }
}

function byOf(origin: Origin): (PlayerRef & { user: string }) | null {
  if (origin.source !== 'menu') return null
  const a = sync.admin(origin.admin.accountId)
  return Object.freeze({ ...ref(origin.admin), user: a?.user ?? '' })
}

export function payload(origin: Origin, target: PlayerRef | null, fields: Record<string, unknown>): Record<string, unknown> {
  return {
    ...(target ?? {}),
    by: byOf(origin),
    source: origin.source,
    ...(origin.source === 'script' ? { script: origin.script } : {}),
    ...(origin.source === 'panel' && origin.user ? { user: origin.user } : {}),
    ...fields,
  }
}

// --- Emitting ---

const failedAt = new Map<string, number>()
function listenerFailed(event: string, error: unknown) {
  // one line a minute per event: a broken listener mustn't flood the console
  const now = Date.now()
  if (now - (failedAt.get(event) ?? 0) < 60000) return
  failedAt.set(event, now)
  const e = error as Loose | null
  const first = e && Array.isArray(e.errors) && e.errors.length ? e.errors[0] : error
  log(`A listener of ${event} failed: ${String(first)}`)
}

function send(event: string, e: Readonly<Record<string, unknown>>) {
  if (!Events || typeof Events.emit !== 'function') return
  try {
    const r = Events.emit(event, e)
    if (r && typeof (r as Loose).then === 'function') (r as Promise<unknown>).then(undefined, (error) => listenerFailed(event, error))
  } catch (error) {
    listenerFailed(event, error)
  }
}

// fire raises latchadmin:<name> and latchadmin:action for something that already happened.
export function fire(name: string, origin: Origin, target: PlayerRef | null, fields: Record<string, unknown> = {}) {
  const e = payload(origin, target, fields)
  send(PREFIX + name, Object.freeze(e))
  send(PREFIX + 'action', Object.freeze({ ...e, action: name }))
}

// --- Guards ---

// The actions a guard can refuse: what an admin does in the menu, or a script through the exports.
export const GUARDABLE = [
  'noclip',
  'godmode',
  'invisible',
  'heal',
  'revive',
  'freeze',
  'goto',
  'bring',
  'waypoint',
  'teleport',
  'weather',
  'time',
  'season',
  'announce',
  'kick',
  'warn',
  'ban',
  'unban',
  'whitelistAdded',
  'whitelistRemoved',
  'requestApproved',
] as const

export const GUARD_MAX = 64
export const GUARD_TIMEOUT_MS = 1000
export const REFUSED = 'A server script refused that.'

interface Guard {
  id: string
  action: string
  fn: (e: unknown) => unknown
  resource: string
}
const guards: Guard[] = []
let seq = 0

// addGuard returns the guard's id, or null when the input isn't usable or there are too many guards.
export function addGuard(action: unknown, fn: unknown, resource?: unknown): string | null {
  const a = typeof action === 'string' ? action : ''
  if (a !== '*' && !(GUARDABLE as readonly string[]).includes(a)) return null
  if (typeof fn !== 'function') return null
  if (guards.length >= GUARD_MAX) {
    log(`Too many guards (${GUARD_MAX}); one more for ${a} was not added.`)
    return null
  }
  const id = `g${++seq}`
  guards.push({ id, action: a, fn: fn as (e: unknown) => unknown, resource: clip(resource, 64) })
  return id
}

export function removeGuard(id: unknown): boolean {
  const i = guards.findIndex((g) => g.id === id)
  if (i < 0) return false
  guards.splice(i, 1)
  return true
}

// dropGuardsOf removes the guards a resource added with its name, when it stops.
export function dropGuardsOf(resource: string) {
  for (let i = guards.length - 1; i >= 0; i--) if (guards[i]!.resource && guards[i]!.resource === resource) guards.splice(i, 1)
}

export const guardCount = () => guards.length

function bounded(p: PromiseLike<unknown>): Promise<unknown> {
  return new Promise((resolve) => {
    const timer = setTimeout(() => {
      log(`A guard took longer than ${GUARD_TIMEOUT_MS} ms and was skipped.`)
      resolve(undefined)
    }, GUARD_TIMEOUT_MS)
    p.then(
      (v) => {
        clearTimeout(timer)
        resolve(v)
      },
      (error) => {
        clearTimeout(timer)
        log(`A guard failed and was skipped: ${String(error)}`)
        resolve(undefined)
      },
    )
  })
}

// check asks every guard of an action; the first refusal wins. Returns the reason, or null to go ahead. A guard that
// throws, rejects or takes too long is skipped (logged): a broken script must not lock admins out.
export async function check(name: string, origin: Origin, target: PlayerRef | null, fields: Record<string, unknown> = {}): Promise<string | null> {
  const list = guards.filter((g) => g.action === name || g.action === '*')
  if (!list.length) return null
  const e = Object.freeze({ ...payload(origin, target, fields), action: name })
  for (const g of list) {
    let verdict: unknown
    try {
      verdict = g.fn(e)
      if (verdict && typeof (verdict as Loose).then === 'function') verdict = await bounded(verdict as PromiseLike<unknown>)
    } catch (error) {
      log(`A guard for ${name} failed and was skipped: ${String(error)}`)
      continue
    }
    if (verdict === false) return REFUSED
    if (typeof verdict === 'string' && verdict.trim()) return verdict.trim().slice(0, 200)
  }
  return null
}
