// Exports for other resources: Imports.get('latchadmin'). Queries answer at once; actions return a Promise of
// { ok: true, ... } or { ok: false, error } and never throw. Everything a script passes in is checked like a menu
// request; actions a script asks for raise the same events as the menu (source 'script') and are logged in
// LatchAdmin as "script <label>". Moderation (kick, warn, ban, ...) goes through LatchAdmin, which treats a script as
// ranking below every panel user. See docs/scripting.md.
import { ACCOUNT_RE, BAN_HOURS_MAX, LIMITS, PERMS, SEASONS, WEATHERS, clip, hasPerm, type Perm } from '../shared/protocol'
import { GUARDABLE, addGuard, offlineRef, ref, removeGuard, type Origin, type PlayerRef } from './events'
import { Exports, byAccount, caps, log, playerKey } from './game'
import * as menu from './menu'
import * as panel from './panel'
import * as queue from './queue'
import { frozen, online, self, type Online, type Tool } from './state'
import * as sync from './sync'

export const LABEL_RE = /^[A-Za-z0-9 _.:-]{1,40}$/
export const UNNAMED = 'unnamed'

// Script actions allowed: game-side ones (godmode, teleports, weather) and the ones that go through LatchAdmin, which
// share its per-server limit with the admins' menu, so scripts get a small share.
export const SCRIPT_LIMITS = { game: { capacity: 30, perSecond: 10 }, panel: { capacity: 5, perSecond: 1 } }

export interface Result {
  ok: boolean
  error?: string
  [key: string]: unknown
}

const fail = (error: string): Result => ({ ok: false, error })

// onlineOf finds an online player from a player handle, a player id or an account id.
export function onlineOf(p: unknown): Online | null {
  try {
    if (typeof p === 'number') return Number.isFinite(p) ? (online.get(String(p)) ?? null) : null
    if (typeof p === 'string') {
      const s = p.trim().toLowerCase()
      if (ACCOUNT_RE.test(s)) {
        const gp = byAccount(s)
        return gp ? (online.get(playerKey(gp)) ?? null) : null
      }
      return online.get(p.trim()) ?? null
    }
    if (p && typeof p === 'object') return online.get(playerKey(p)) ?? null
  } catch {}
  return null
}

// targetOf is an online player, or an account id that isn't online (warn, ban).
function targetOf(p: unknown): PlayerRef | null {
  const o = onlineOf(p)
  if (o) return o.accountId ? ref(o) : null
  if (typeof p !== 'string') return null
  const acc = p.trim().toLowerCase()
  return ACCOUNT_RE.test(acc) ? offlineRef(acc, '') : null
}

const adminRow = (o: Online | null) => (o && !panel.off ? sync.admin(o.accountId) : null)

// --- Running an action ---

const buckets = new Map<string, { tokens: number; at: number }>()
let clock = () => Date.now()
// for the Node harness only: the limits on a clock the test moves
export function setClock(fn: () => number) {
  clock = fn
}

function take(kind: 'game' | 'panel'): boolean {
  const { capacity, perSecond } = SCRIPT_LIMITS[kind]
  const now = clock()
  const b = buckets.get(kind) ?? { tokens: capacity, at: now }
  b.tokens = Math.min(capacity, b.tokens + ((now - b.at) / 1000) * perSecond)
  b.at = now
  buckets.set(kind, b)
  if (b.tokens < 1) return false
  b.tokens -= 1
  return true
}

// resetLimits is for the Node harness only.
export function resetLimits() {
  buckets.clear()
}

async function run(kind: 'game' | 'panel', by: unknown, work: (origin: Origin) => Promise<Record<string, unknown> | void>): Promise<Result> {
  try {
    if (!panel.started) return fail("This server wasn't started by LatchAdmin, so its admin actions are off.")
    if (panel.off) return fail('The latchadmin resource is turned off in LatchAdmin.')
    let script = UNNAMED
    if (by !== undefined && by !== null) {
      if (typeof by !== 'string' || !LABEL_RE.test(by) || by.trim() !== by) return fail('by is a label of 1 to 40 letters, digits, spaces or _ . : -')
      script = by
    }
    if (!take(kind)) return fail('Too many script actions. Slow down.')
    const extra = await work({ source: 'script', script })
    return { ok: true, ...(extra ?? {}) }
  } catch (error) {
    if (error instanceof menu.Refusal) return fail(error.message)
    log(`A script action failed: ${String(error)}`)
    return fail("That didn't work.")
  }
}

const NOT_ONLINE = 'That player is not online.'

function player(p: unknown): Online {
  const o = onlineOf(p)
  if (!o) menu.refuse(NOT_ONLINE)
  return o!
}

function onOff(on: unknown): boolean {
  if (typeof on !== 'boolean') menu.refuse('on must be true or false.')
  return on as boolean
}

function reasonOf(reason: unknown): string {
  const r = clip(reason, LIMITS.reason)
  if (!r) menu.refuse(`Give a reason (up to ${LIMITS.reason} characters).`)
  return r
}

function accountOf(id: unknown): string {
  const acc = typeof id === 'string' ? id.trim().toLowerCase() : ''
  if (!ACCOUNT_RE.test(acc)) menu.refuse('That is not an account id (32 characters, 0-9 and a-f).')
  return acc
}

const tool = (t: Tool) => (p: unknown, on: unknown, by?: unknown) =>
  run('game', by, async (origin) => ({ changed: await menu.setTool(origin, t, player(p), onOff(on)) }))

// --- The exports ---

export function exportsTable(version: string): Record<string, unknown> {
  return {
    // queries
    version: () => version,
    isAdmin: (p: unknown) => {
      const a = adminRow(onlineOf(p))
      return !!a && a.perms.some((perm) => perm.startsWith('ingame.'))
    },
    isNoclip: (p: unknown) => {
      const o = onlineOf(p)
      return !!o && self.get(o.key)?.noclip === true
    },
    isGodmode: (p: unknown) => {
      const o = onlineOf(p)
      return !!o && self.get(o.key)?.godmode === true
    },
    isInvisible: (p: unknown) => {
      const o = onlineOf(p)
      return !!o && self.get(o.key)?.invisible === true
    },
    isFrozen: (p: unknown) => {
      const o = onlineOf(p)
      return !!o && frozen.has(o.key)
    },
    hasPermission: (p: unknown, perm: unknown) => {
      if (typeof perm !== 'string' || !(PERMS as readonly string[]).includes(perm)) return false
      const a = adminRow(onlineOf(p))
      return !!a && hasPerm(a.perms, perm as Perm)
    },
    adminOf: (p: unknown) => {
      const a = adminRow(onlineOf(p))
      return a ? { user: a.user, perms: [...a.perms] } : null
    },
    admins: () =>
      [...online.values()]
        .map((o) => ({ o, a: adminRow(o) }))
        .filter((x) => !!x.a)
        .map(({ o, a }) => ({ ...ref(o), user: a!.user, perms: [...a!.perms] })),
    permissions: () => [...PERMS],
    menuKey: () => sync.current?.menuKey ?? 'F10',
    caps: () => ({ ...caps() }),
    weathers: () => WEATHERS.map((w) => ({ ...w })),
    seasons: () => SEASONS.map((s) => ({ ...s })),
    guardable: () => [...GUARDABLE],
    queue: () => queue.state(),
    queuePosition: (accountId: unknown) => (typeof accountId === 'string' ? queue.position(accountId.trim().toLowerCase()) : 0),

    // game-side actions
    setNoclip: tool('noclip'),
    setGodmode: tool('godmode'),
    setInvisible: tool('invisible'),
    freeze: (p: unknown, on: unknown, by?: unknown) => run('game', by, async (origin) => ({ changed: await menu.freeze(origin, player(p), onOff(on)) })),
    heal: (p: unknown, by?: unknown) => run('game', by, (origin) => menu.heal(origin, player(p))),
    revive: (p: unknown, by?: unknown) => run('game', by, (origin) => menu.revive(origin, player(p))),
    teleport: (p: unknown, x: unknown, y: unknown, z: unknown, by?: unknown) => run('game', by, (origin) => menu.teleportTo(origin, player(p), x, y, z)),
    bring: (target: unknown, to: unknown, by?: unknown) => run('game', by, (origin) => menu.bring(origin, player(target), player(to))),
    setWeather: (name: unknown, by?: unknown) => run('game', by, async (origin) => void (await menu.setWeather(origin, name))),
    setTime: (hour: unknown, minute: unknown, by?: unknown) => run('game', by, async (origin) => void (await menu.setTime(origin, hour, minute))),
    setSeason: (season: unknown, by?: unknown) => run('game', by, async (origin) => void (await menu.setSeason(origin, season))),

    // through LatchAdmin
    kick: (p: unknown, reason: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        const t = player(p)
        await menu.kick(origin, t, reasonOf(reason))
      }),
    warn: (p: unknown, reason: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        const t = targetOf(p)
        if (!t) menu.refuse('Give an online player or an account id.')
        return menu.warn(origin, t!, reasonOf(reason))
      }),
    ban: (p: unknown, opts: unknown) => {
      const o = (opts && typeof opts === 'object' ? opts : {}) as Record<string, unknown>
      return run('panel', o.by, async (origin) => {
        const t = targetOf(p)
        if (!t) menu.refuse('Give an online player or an account id.')
        const reason = reasonOf(o.reason)
        const hours = o.hours
        if (typeof hours !== 'number' || !Number.isInteger(hours) || hours < 0 || hours > BAN_HOURS_MAX) menu.refuse(`hours is 0 for a permanent ban, or 1 to ${BAN_HOURS_MAX}.`)
        await menu.ban(origin, t!, reason, hours as number, [])
      })
    },
    unban: (banId: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        const id = clip(banId, 64)
        if (!id) menu.refuse('Give the ban id.')
        await menu.unban(origin, id)
      }),
    announce: (title: unknown, text: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        const t = clip(title, LIMITS.title)
        const x = clip(text, LIMITS.text)
        if (!t && !x) menu.refuse('Give a title or a text.')
        await menu.announce(origin, t, x)
      }),
    whitelistAdd: (accountId: unknown, name: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        await menu.whitelistAdd(origin, accountOf(accountId), clip(name, LIMITS.name))
      }),
    whitelistRemove: (accountId: unknown, by?: unknown) =>
      run('panel', by, async (origin) => {
        await menu.whitelistRemove(origin, accountOf(accountId))
      }),

    // guards
    addGuard: (actionName: unknown, fn: unknown, resource?: unknown) => addGuard(actionName, fn, resource),
    removeGuard: (id: unknown) => removeGuard(id),
  }
}

export function register(version: string) {
  if (!Exports || typeof Exports.register !== 'function') return
  for (const [name, value] of Object.entries(exportsTable(version))) {
    try {
      Exports.register(name, value)
    } catch {}
  }
}
