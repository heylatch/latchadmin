// Reading what LatchAdmin sends back (JSON from Go: camelCase expected, PascalCase accepted) and formatting it.

// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type Obj = Record<string, any>

export function f(o: unknown, name: string): unknown {
  if (!o || typeof o !== 'object') return undefined
  const r = o as Obj
  if (name in r) return r[name]
  const pascal = name.charAt(0).toUpperCase() + name.slice(1)
  if (pascal in r) return r[pascal]
  // Go style initialisms: accountId -> AccountID
  const go = pascal.replace(/Id$/, 'ID')
  return go in r ? r[go] : undefined
}
export const fs = (o: unknown, name: string) => {
  const v = f(o, name)
  return typeof v === 'string' ? v : typeof v === 'number' ? String(v) : ''
}
export const fn = (o: unknown, name: string) => {
  const v = Number(f(o, name))
  return Number.isFinite(v) ? v : 0
}
export const fa = (o: unknown, name: string): unknown[] => {
  const v = f(o, name)
  return Array.isArray(v) ? v : []
}

// Go's zero time (0001-01-01) and empty strings are "never".
export function when(value: unknown): number | null {
  if (typeof value === 'number') return value > 0 ? value : null
  if (typeof value !== 'string' || !value) return null
  const t = Date.parse(value)
  return Number.isFinite(t) && t > Date.parse('1971-01-01') ? t : null
}

const pad = (n: number) => String(n).padStart(2, '0')

export function dateTime(t: number | null): string {
  if (t === null) return ''
  const d = new Date(t)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function clock(t: number | null): string {
  if (t === null) return ''
  const d = new Date(t)
  const today = new Date()
  const same = d.toDateString() === today.toDateString()
  return same ? `${pad(d.getHours())}:${pad(d.getMinutes())}` : `${pad(d.getDate())}.${pad(d.getMonth() + 1)} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function ago(t: number | null, now = Date.now()): string {
  if (t === null) return ''
  const s = Math.max(0, Math.round((now - t) / 1000))
  if (s < 60) return 'just now'
  const m = Math.round(s / 60)
  if (m < 60) return `${m} min ago`
  const h = Math.round(m / 60)
  if (h < 48) return `${h} h ago`
  return `${Math.round(h / 24)} days ago`
}

export function duration(sec: number): string {
  if (sec < 60) return `${Math.round(sec)} s`
  const m = Math.round(sec / 60)
  if (m < 60) return `${m} min`
  const h = Math.floor(m / 60)
  return `${h} h ${m % 60} min`
}

export const shortId = (id: string) => (id.length > 12 ? `${id.slice(0, 6)}…${id.slice(-4)}` : id)

// Compact span for badges and status lines: 45s, 12m, 1h 32m, 3d.
export function span(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  if (s < 60) return `${s}s`
  const m = Math.floor(s / 60)
  if (m < 60) return `${m}m`
  const h = Math.floor(m / 60)
  if (h < 48) return m % 60 ? `${h}h ${m % 60}m` : `${h}h`
  return `${Math.floor(h / 24)}d`
}

// A time still ahead, in words: "in 5 h", "in 2 days".
export function ahead(t: number | null, now = Date.now()): string {
  if (t === null) return ''
  const m = Math.max(1, Math.round((t - now) / 60000))
  if (m < 60) return `in ${m} min`
  const h = Math.round(m / 60)
  if (h < 48) return `in ${h} h`
  return `in ${Math.round(h / 24)} days`
}

// Ban lengths offered as chips; "Custom" takes any number of hours.
export const BAN_LENGTHS: Array<{ hours: number; label: string }> = [
  { hours: 1, label: '1 h' },
  { hours: 24, label: '1 day' },
  { hours: 168, label: '7 days' },
  { hours: 720, label: '30 days' },
  { hours: 0, label: 'Permanent' },
]
export const MAX_BAN_HOURS = 24 * 365

export function hoursText(h: number): string {
  if (h <= 0) return 'permanently'
  if (h % 24 === 0) return h === 24 ? '1 day' : `${h / 24} days`
  return h === 1 ? '1 hour' : `${h} hours`
}

// Log action names from the panel's player log, in words.
const ACTIONS: Record<string, string> = {
  join: 'joined',
  leave: 'left',
  rejected: 'was turned away',
  kick: 'kicked',
  warn: 'warned',
  ban: 'banned',
  unban: 'lifted a ban on',
  'ban.evade': 'tried to get around a ban',
  'join.everyone': 'let everyone join',
  'join.admins': 'let only admins join',
  'join.whitelist': 'let only the whitelist join',
  'whitelist.on': 'turned the whitelist on',
  'whitelist.off': 'turned the whitelist off',
  'whitelist.add': 'whitelisted',
  'whitelist.remove': 'removed from the whitelist',
  'request.approve': 'approved the request of',
  'request.deny': 'denied the request of',
  announce: 'made an announcement',
  'noclip.on': 'turned noclip on',
  'noclip.off': 'turned noclip off',
  'godmode.on': 'turned godmode on',
  'godmode.off': 'turned godmode off',
  'invisible.on': 'went invisible',
  'invisible.off': 'became visible',
  heal: 'healed',
  revive: 'revived',
  freeze: 'froze',
  unfreeze: 'unfroze',
  goto: 'went to',
  bring: 'brought',
  waypoint: 'teleported to a waypoint',
  weather: 'changed the weather',
  season: 'changed the season',
  time: 'changed the time',
  report: 'sent a report',
  'report.claim': 'took the report from',
  'report.close': 'closed the report from',
  'report.reopen': 'opened again the report from',
  'note.add': 'wrote a note about',
  'note.remove': 'deleted a note about',
  'priority.add': 'gave queue priority to',
  'priority.remove': 'took queue priority from',
  link: 'linked their game account',
}
export const actionWords = (a: string) => ACTIONS[a] ?? a
