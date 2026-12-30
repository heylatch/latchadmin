// The connecting gate (Arcane MP's playerConnecting): bans and who can join (everyone, admins only or the whitelist)
// from the last sync. A handler that throws or takes longer than the admission timeout turns the player away, so
// everything here is caught and bounded. A check that fails turns the player away too while bans or a join mode are in
// force: an error must never open the door to someone who isn't let in.
// Once LatchAdmin turned the resource off (410), the gate keeps the last sync's bans and whitelist for the rest of
// this run instead of letting everyone in; it only stops reporting.
import { fill } from '../shared/protocol'
import { fire, offlineRef } from './events'
import { Events, log, str, type Loose } from './game'
import * as panel from './panel'
import * as sync from './sync'

const FIRST_SYNC_WAIT_MS = 20000

// Connection attempts allowed per window, per account and per address. Past them the attempt is turned away at once
// and not reported, so a flood of attempts reaches neither the panel nor the request list. Addresses stay in this
// process's memory only; they're never sent anywhere.
export const TRIES_WINDOW_MS = 60000
export const TRIES_PER_ACCOUNT = 6
export const TRIES_PER_ADDRESS = 20
const tries = new Map<string, number[]>()

function tooFast(key: string, max: number, now: number): boolean {
  if (!key) return false
  const list = (tries.get(key) ?? []).filter((t) => now - t < TRIES_WINDOW_MS)
  list.push(now)
  tries.set(key, list)
  return list.length > max
}

// forget old entries now and then, so the map doesn't grow with every address ever seen
let swept = 0
function sweep(now: number) {
  if (now - swept < TRIES_WINDOW_MS) return
  swept = now
  for (const [k, list] of tries) if (!list.some((t) => now - t < TRIES_WINDOW_MS)) tries.delete(k)
}

function pending(c: Loose): boolean {
  try {
    return typeof c.isPending === 'function' ? c.isPending() !== false : true
  } catch {
    return true
  }
}

// reject cuts the reason to what the game shows (512 bytes).
function reject(c: Loose, reason: string) {
  let r = reason
  try {
    const enc = new TextEncoder()
    while (enc.encode(r).length > 500) r = r.slice(0, -8)
  } catch {
    r = r.slice(0, 160)
  }
  try {
    c.reject(r)
  } catch {}
}

function who(c: Loose) {
  return {
    accountId: str(c, 'accountId', 64).toLowerCase(),
    name: str(c, 'nickname', 64),
    discordName: str(c, 'discordName', 64),
    steamId: str(c, 'steamId', 128),
    discordId: str(c, 'discordId', 128),
    hardwareId: str(c, 'hardwareId', 256),
  }
}

// turnedAway raises latchadmin:rejected (the game turned them away: no admin did it).
function turnedAway(p: ReturnType<typeof who>, fields: Record<string, unknown>) {
  fire('rejected', { source: 'game' }, offlineRef(p.accountId, p.name), { discordName: p.discordName, ...fields })
}

export async function check(c: Loose): Promise<void> {
  // off before any sync arrived: nothing to go by
  if (panel.off && !sync.current) return
  const now = Date.now()
  sweep(now)
  const account = str(c, 'accountId', 64).toLowerCase()
  const address = str(c, 'ip', 64)
  const fromAccount = tooFast(account && `a:${account}`, TRIES_PER_ACCOUNT, now)
  const fromAddress = tooFast(address && `i:${address}`, TRIES_PER_ADDRESS, now)
  if (fromAccount || fromAddress) {
    reject(c, sync.text('tooFast'))
    return
  }
  if (!sync.current) {
    try {
      c.update(sync.text('checking'))
    } catch {}
    const got = await sync.waitFor(FIRST_SYNC_WAIT_MS, () => !pending(c) || panel.off)
    if (!pending(c) || (panel.off && !sync.current)) return
    if (!got) {
      reject(c, sync.text('starting'))
      const p = who(c)
      panel.report({ type: 'rejected', ...p, why: 'starting' })
      turnedAway(p, { why: 'starting' })
      return
    }
  }
  const p = who(c)
  const hit = sync.matchBan(p)
  if (hit) {
    const reason = hit.ban.reason || '-'
    const msg = hit.ban.until ? fill(sync.text('bannedUntil'), { reason, until: sync.formatUntil(hit.ban.until) }) : fill(sync.text('banned'), { reason })
    reject(c, msg)
    panel.report({ type: 'rejected', ...p, why: 'ban', ...(hit.by !== 'accountId' ? { banId: hit.ban.id, matchedBy: hit.by } : {}) })
    turnedAway(p, { why: 'ban', banId: hit.ban.id, matchedBy: hit.by })
    return
  }
  const s = sync.current!
  // the whitelist and admin rights go by the proven accountId only; linked admins always get in
  if (!s.whitelistOn || sync.admin(p.accountId)) return
  if (!s.adminsOnly && s.whitelist.has(p.accountId)) return
  const why = s.adminsOnly ? 'adminsOnly' : 'whitelist'
  reject(c, sync.text(s.adminsOnly ? 'adminsOnly' : 'notWhitelisted'))
  panel.report({ type: 'rejected', ...p, why })
  turnedAway(p, { why })
}

// inForce reports whether the gate turns anyone away right now. It reads only plain fields, so it still answers when the
// check itself failed. Before the first sync nobody knows yet, and the gate holds players then.
function inForce(): boolean {
  const s = sync.current
  return s ? s.whitelistOn || s.bans.length > 0 : !panel.off
}

export function install() {
  if (!Events || typeof Events.on !== 'function') return
  try {
    Events.on('playerConnecting', async (c: Loose) => {
      try {
        await check(c)
      } catch (error) {
        log(`Access check failed: ${String(error)}`)
        if (inForce() && pending(c)) reject(c, sync.text('starting'))
      }
    })
  } catch {}
}
