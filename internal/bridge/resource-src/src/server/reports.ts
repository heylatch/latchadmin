// Player reports: any player types /<command> and what happened. Everything a report says besides its text comes from
// the server's own view: who sent it, and who was near them. LatchAdmin keeps the reports and has its own limits.
import { LIMITS, NET, fill, hasPerm, type Alert } from '../shared/protocol'
import { fire, offlineRef, ref } from './events'
import { accountOf, areaOf, emit, playerKey, position, tell, type GamePlayer, type Loose } from './game'
import * as panel from './panel'
import { online, type Online } from './state'
import * as sync from './sync'

export const WINDOW_MS = 10 * 60000
export const PER_WINDOW = 3
// tries that LatchAdmin didn't take don't use up a report, but they aren't free either: calls share a limit with the
// admins' menu
const TRIES_PER_WINDOW = 6
const NEAR_CM = 5000
const NEAR_MAX = 5

// reports per account in the last WINDOW_MS, by account: reconnecting doesn't give new ones
interface Try {
  at: number
  failed: boolean
}
const sent = new Map<string, Try[]>()

function recent(accountId: string, now: number): Try[] {
  for (const [k, list] of sent) if (!list.some((t) => now - t.at < WINDOW_MS)) sent.delete(k)
  return (sent.get(accountId) ?? []).filter((t) => now - t.at < WINDOW_MS)
}

// for the Node harness only
export function resetLimits() {
  sent.clear()
}

export function isCommand(cmd: string): boolean {
  const r = sync.current?.reports
  return !!r && r.on && !panel.off && cmd === r.command
}

// textOf is what the player wrote after the command, on one line. Control characters and the ones that turn text
// around are taken out: admins read this next to other people's names.
export function textOf(message: unknown, args: unknown): string {
  const whole = typeof message === 'string' ? message.trim().replace(/^\S+\s*/, '') : ''
  const raw = whole || (Array.isArray(args) ? args.map((a) => String(a)).join(' ') : '')
  const clean = raw
    .replace(/[\u202a-\u202e\u2066-\u2069]/g, '')
    .replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029\s]+/g, ' ')
    .trim()
  return Array.from(clean).slice(0, LIMITS.reportMax).join('').trim()
}

// nearby lists who is within 50 m in the same area and virtual world, nearest first.
export function nearby(me: Online): Array<{ accountId: string; name: string; distance: number }> {
  const at = position(me.p)
  if (!at) return []
  const area = areaOf(me.p)
  const out: Array<{ accountId: string; name: string; cm: number }> = []
  for (const o of online.values()) {
    if (o.key === me.key || !o.accountId || o.accountId === me.accountId) continue
    const pos = position(o.p)
    if (!pos || areaOf(o.p) !== area || o.p.virtualWorld !== me.p.virtualWorld) continue
    const cm = Math.hypot(pos.x - at.x, pos.y - at.y, pos.z - at.z)
    if (cm <= NEAR_CM) out.push({ accountId: o.accountId, name: o.name, cm })
  }
  return out
    .sort((a, b) => a.cm - b.cm)
    .slice(0, NEAR_MAX)
    .map(({ accountId, name, cm }) => ({ accountId, name, distance: Math.round(cm / 100) }))
}

// --- Who sent which report, for the events when one is claimed or closed from the menu ---

const reporters = new Map<string, { accountId: string; name: string }>()
export function remember(id: unknown, accountId: unknown, name: unknown) {
  if (typeof id !== 'string' || !id || typeof accountId !== 'string' || !accountId) return
  reporters.delete(id)
  reporters.set(id, { accountId, name: typeof name === 'string' ? name.slice(0, LIMITS.name) : '' })
  if (reporters.size > 500) reporters.delete(reporters.keys().next().value as string)
}
// When each report was last claimed, as LatchAdmin says it: claiming one you already have changes nothing there, and
// raises nothing here.
const claims = new Map<string, string>()
export function newClaim(id: string, claimedAt: unknown): boolean {
  if (typeof claimedAt !== 'string' || !claimedAt) return true
  const known = claims.get(id) === claimedAt
  claims.delete(id)
  claims.set(id, claimedAt)
  if (claims.size > 500) claims.delete(claims.keys().next().value as string)
  return !known
}
export const reporterOf = (id: string) => reporters.get(id) ?? null

// alertAdmins shows a card to every online admin who handles reports, whether their menu is open or not.
export function alertAdmins(alert: Alert) {
  for (const o of online.values()) {
    const a = sync.admin(o.accountId)
    if (a && hasPerm(a.perms, 'players.reports')) emit(o.p, NET.alert, alert)
  }
}

export async function report(p: GamePlayer, message: unknown, args: unknown): Promise<void> {
  const accountId = accountOf(p)
  const me = online.get(playerKey(p))
  if (!accountId || !me) return
  const text = textOf(message, args)
  if (!text) return tell(p, fill(sync.text('reportUsage'), { command: sync.current?.reports.command ?? 'report' }))
  if (Array.from(text).length < LIMITS.reportMin) return tell(p, sync.text('reportTooShort'))
  const now = Date.now()
  const mine = recent(accountId, now)
  if (mine.filter((t) => !t.failed).length >= PER_WINDOW || mine.length >= TRIES_PER_WINDOW) return tell(p, sync.text('reportTooMany'))
  const attempt: Try = { at: now, failed: false }
  sent.set(accountId, [...mine, attempt])
  const r = await panel.call('report', { accountId, name: me.name }, { text, nearby: nearby(me) })
  if (!r.ok) {
    attempt.failed = true
    const known: Record<string, string> = { rateLimited: 'reportTooMany', tooShort: 'reportTooShort' }
    return tell(p, known[r.code ?? ''] ? sync.text(known[r.code!]!) : r.error || "That didn't work.")
  }
  tell(p, sync.text('reportSent'))
  const id = String((r.data as Loose | undefined)?.reportId ?? '').slice(0, 64)
  remember(id, accountId, me.name)
  const still = online.get(me.key) === me
  fire('reported', { source: 'game' }, still ? ref(me) : offlineRef(accountId, me.name), { reportId: id, text })
  alertAdmins({ kind: 'report', id, title: fill(sync.text('reportAlert'), { name: me.name }), text })
}

