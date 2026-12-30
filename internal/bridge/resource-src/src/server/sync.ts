// The panel's last sync: menu key, whitelist, bans, linked admins with their in-game permissions, and texts in the
// server's notice language. Everything in-game is decided from this copy; it survives a panel that's briefly away.
import { ACCOUNT_RE, BAN_HOURS_MAX, LIMITS, PERMS, PRESETS_MAX, clip, type Perm, type Preset, type PresetAction, type ReportsInfo } from '../shared/protocol'

export interface SyncBan {
  id: string
  accountId: string
  steamId: string
  discordId: string
  hardwareId: string
  reason: string
  until: string // '' = permanent
  exempt: Set<string> // game accounts this ban only reaches by accountId
}
export interface Admin {
  accountId: string
  user: string
  perms: Perm[]
  // game accounts of panel users this admin doesn't outrank: nothing in the menu works on them
  protected: Set<string>
}

export const DEFAULT_TEXTS: Record<string, string> = {
  notWhitelisted: "You're not on this server's whitelist. Your request was sent to the admins.",
  adminsOnly: 'Only admins can join this server right now.',
  tooFast: 'Too many tries. Wait a minute and connect again.',
  banned: "You're banned from this server: {reason}",
  bannedUntil: "You're banned from this server until {until}: {reason}",
  starting: 'The server is starting. Try again in a moment.',
  checking: 'Checking access',
  kicked: 'Kicked: {reason}',
  warnLabel: 'Warning',
  warnFrom: 'Warning from {by}',
  warnAck: 'I understand',
  queueWait: "You're {position} of {total} in line. Keep this window open.",
  queueFull: 'The server and its queue are full. Try again in a few minutes.',
  reportSent: 'Your report was sent to the admins.',
  reportClaimed: '{by} is looking at your report.',
  reportClosed: 'Your report was closed. Thanks for telling us.',
  reportTooShort: 'Write a little more, so the admins know what happened.',
  reportTooMany: 'Too many reports. Wait a few minutes.',
  reportTooManyOpen: 'You already have {count} reports waiting. You can send another when one is closed.',
  reportFailed: "Your report couldn't be sent. Try again in a moment.",
  reportUsage: 'Use /{command} and what happened, for example who and where.',
  reportAlert: 'New report from {name}',
}

// The connection queue: how many slots the server has, how many are kept for admins and the priority list.
export interface QueueSync {
  on: boolean
  slots: number // 0 = unknown: no queue
  reserved: number
  max: number // waiting at most (admins and the priority list don't count)
  priority: Set<string>
}

export interface Sync {
  rev: string
  menuKey: string
  whitelistOn: boolean
  adminsOnly: boolean // on top of whitelistOn: the list doesn't count, only linked admins get in
  whitelist: Set<string>
  bans: SyncBan[]
  admins: Map<string, Admin>
  queue: QueueSync
  reports: ReportsInfo
  presets: Preset[]
  texts: Record<string, string>
}

export let current: Sync | null = null

const s = (v: unknown, max = 256) => (typeof v === 'string' ? v.slice(0, max) : '')
const MENU_KEY_RE = /^F([1-9]|1[0-2])$/i

function ids(v: unknown): Set<string> {
  const out = new Set<string>()
  if (Array.isArray(v)) for (const id of v) if (typeof id === 'string' && ACCOUNT_RE.test(id.toLowerCase())) out.add(id.toLowerCase())
  return out
}

const obj = (v: unknown) => (v && typeof v === 'object' ? v : {}) as Record<string, unknown>
const whole = (v: unknown, min: number, max: number, otherwise: number) => (typeof v === 'number' && Number.isInteger(v) && v >= min && v <= max ? v : otherwise)

export const QUEUE_MAX_DEFAULT = 300
function parseQueue(v: unknown): QueueSync {
  const q = obj(v)
  const slots = whole(q.slots, 0, 100000, 0)
  return {
    on: q.on === true,
    slots,
    // at least one slot stays open to everyone, whatever the settings say
    reserved: Math.min(whole(q.reserved, 0, 100000, 0), Math.max(0, slots - 1)),
    max: whole(q.max, 1, 100000, QUEUE_MAX_DEFAULT),
    priority: ids(q.priority),
  }
}

export const REPORT_COMMAND_RE = /^[a-z0-9_-]{2,20}$/
function parseReports(v: unknown): ReportsInfo {
  const r = obj(v)
  const command = s(r.command, 32).toLowerCase()
  return { on: r.on === true, command: REPORT_COMMAND_RE.test(command) && command !== 'latchadmin' ? command : 'report' }
}

function parsePresets(v: unknown): Preset[] {
  const out: Preset[] = []
  for (const x of Array.isArray(v) ? v : []) {
    const p = obj(x)
    const label = clip(p.label, 40)
    const reason = clip(p.reason, LIMITS.reason)
    if (!label || !reason || !['warn', 'kick', 'ban'].includes(p.action as string)) continue
    out.push({ id: clip(p.id, 64), label, reason, action: p.action as PresetAction, hours: p.action === 'ban' ? whole(p.hours, 0, BAN_HOURS_MAX, 0) : 0 })
    if (out.length >= PRESETS_MAX) break
  }
  return out
}

export function parseSync(raw: unknown): Sync | null {
  if (!raw || typeof raw !== 'object') return null
  const r = raw as Record<string, unknown>
  const rev = s(r.rev, 64)
  if (!rev) return null
  const wl = (r.whitelist && typeof r.whitelist === 'object' ? r.whitelist : {}) as Record<string, unknown>
  const whitelist = new Set<string>()
  if (Array.isArray(wl.ids)) for (const id of wl.ids) if (typeof id === 'string' && ACCOUNT_RE.test(id.toLowerCase())) whitelist.add(id.toLowerCase())
  const bans: SyncBan[] = []
  if (Array.isArray(r.bans))
    for (const b of r.bans as Array<Record<string, unknown>>) {
      if (!b || typeof b !== 'object') continue
      bans.push({
        id: s(b.id, 64),
        accountId: s(b.accountId, 64).toLowerCase(),
        steamId: s(b.steamId, 128),
        discordId: s(b.discordId, 128),
        hardwareId: s(b.hardwareId, 256),
        reason: s(b.reason, 300),
        until: s(b.until, 64),
        exempt: ids(b.exempt),
      })
    }
  const admins = new Map<string, Admin>()
  if (Array.isArray(r.admins))
    for (const a of r.admins as Array<Record<string, unknown>>) {
      if (!a || typeof a !== 'object') continue
      const accountId = s(a.accountId, 64).toLowerCase()
      if (!ACCOUNT_RE.test(accountId)) continue
      const perms = Array.isArray(a.perms) ? (a.perms.filter((p) => (PERMS as readonly unknown[]).includes(p)) as Perm[]) : []
      const prot = new Set<string>()
      if (Array.isArray(a.protected)) for (const id of a.protected) if (typeof id === 'string' && ACCOUNT_RE.test(id.toLowerCase())) prot.add(id.toLowerCase())
      if (perms.length) admins.set(accountId, { accountId, user: s(a.user, 64), perms, protected: prot })
    }
  const texts: Record<string, string> = { ...DEFAULT_TEXTS }
  if (r.texts && typeof r.texts === 'object')
    for (const [k, v] of Object.entries(r.texts as Record<string, unknown>)) if (typeof v === 'string' && v) texts[k] = v.slice(0, 400)
  const menuKey = s(r.menuKey, 8)
  return {
    rev,
    menuKey: MENU_KEY_RE.test(menuKey) ? menuKey.toUpperCase() : 'F10',
    whitelistOn: wl.on === true,
    adminsOnly: wl.on === true && wl.adminsOnly === true,
    whitelist,
    bans,
    admins,
    queue: parseQueue(r.queue),
    reports: parseReports(r.reports),
    presets: parsePresets(r.presets),
    texts,
  }
}

const waiters = new Set<() => void>()

export function apply(raw: unknown): Sync | null {
  const next = parseSync(raw)
  if (!next) return null
  current = next
  for (const w of [...waiters]) w()
  return next
}

// Resolves true once a sync is there, false after ms (or when stop() says so).
export function waitFor(ms: number, stop?: () => boolean): Promise<boolean> {
  if (current) return Promise.resolve(true)
  return new Promise((resolve) => {
    const done = (v: boolean) => {
      waiters.delete(ready)
      clearTimeout(timer)
      clearInterval(check)
      resolve(v)
    }
    const ready = () => done(true)
    waiters.add(ready)
    const timer = setTimeout(() => done(!!current), ms)
    const check = setInterval(() => {
      if (stop && stop()) done(!!current)
    }, 500)
  })
}

// inForce reports whether the gate turns anyone away right now (bans or a join mode). It reads only plain fields, so
// it still answers when a check itself failed. Before the first sync nobody knows yet, and the gate holds players then
// unless the resource is off.
export const inForce = (off: boolean) => (current ? current.whitelistOn || current.bans.length > 0 : !off)

export const text = (key: string) => (current ? current.texts[key] : undefined) ?? DEFAULT_TEXTS[key] ?? key

export function admin(accountId: string): Admin | null {
  return (accountId && current?.admins.get(accountId)) || null
}

// shields reports whether a target is out of an admin's reach: linked to a panel user the admin doesn't outrank.
// Acting on yourself is always fine.
export function shields(actor: string, target: string): boolean {
  if (!actor || !target || actor === target) return false
  return !!admin(actor)?.protected.has(target)
}

// --- Bans: accountId, or any client-reported identifier of the same kind ---

// Empty and placeholder values never match (a client without Steam reports '' or '0').
export function usable(id: string): boolean {
  const v = id.trim().toLowerCase()
  return v !== '' && !/^0+$/.test(v) && v !== 'null' && v !== 'undefined' && v !== 'none' && v !== 'unknown'
}

export function activeBan(b: SyncBan, now = Date.now()): boolean {
  if (!b.until) return true
  const t = Date.parse(b.until)
  return !Number.isFinite(t) || t > now
}

export type MatchedBy = 'accountId' | 'steamId' | 'discordId' | 'hardwareId'

export function matchBan(ids: { accountId: string; steamId: string; discordId: string; hardwareId: string }): { ban: SyncBan; by: MatchedBy } | null {
  if (!current) return null
  const account = ids.accountId.trim().toLowerCase()
  const all: MatchedBy[] = ['accountId', 'steamId', 'discordId', 'hardwareId']
  let found: { ban: SyncBan; by: MatchedBy } | null = null
  for (const b of current.bans) {
    if (!activeBan(b)) continue
    // A panel user the ban's author doesn't outrank is only reached by accountId: anyone can report someone else's
    // Steam, Discord or hardware ID, so those must not lock such a user out.
    const kinds: MatchedBy[] = b.exempt.has(account) ? ['accountId'] : all
    for (const kind of kinds) {
      const mine = ids[kind]
      const theirs = b[kind]
      if (!usable(mine) || !usable(theirs)) continue
      if (mine.trim().toLowerCase() !== theirs.trim().toLowerCase()) continue
      // an accountId match wins: it's the proven one
      if (kind === 'accountId') return { ban: b, by: kind }
      found = found ?? { ban: b, by: kind }
    }
  }
  return found
}

export function formatUntil(until: string): string {
  const t = Date.parse(until)
  if (!Number.isFinite(t)) return until
  return new Date(t).toISOString().slice(0, 16).replace('T', ' ') + ' UTC'
}
