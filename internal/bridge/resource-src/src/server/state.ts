// Who is online and what the resource has switched on for them. Keyed by the game's player id (as a string).
import { NET, SPEED_LEVELS, type MePayload, type OnlinePlayer, type SelfState, type WarnCard } from '../shared/protocol'
import { fire, ref, type Origin } from './events'
import { accountOf, caps, emit, identsOf, nameOf, noteAccount, players, playerKey, type GamePlayer } from './game'
import * as panel from './panel'
import * as sync from './sync'

export interface Online {
  p: GamePlayer
  key: string
  accountId: string
  name: string
  since: number
  ready: boolean // the client script is up (its hello, or worldReady)
  joined: boolean // the game's own join event came for them, and was reported
  me: string // last MePayload sent, as JSON, to send only changes
}

export const online = new Map<string, Online>()
export const self = new Map<string, SelfState>()
export const frozen = new Set<string>()
export const menuOpen = new Set<string>()
// self tools a script switched on for a player (by key): a sync never takes these away, only a script, an admin or the
// resource stopping does
export const scriptTools = new Map<string, Set<Tool>>()
export type Tool = 'noclip' | 'godmode' | 'invisible'
// warnings waiting for the player's client, and the ones shown but not acknowledged yet (by accountId)
export const pendingWarns = new Map<string, WarnCard[]>()
export const shownWarns = new Map<string, Set<string>>()

export const HOLD_OWNER = 'latchadmin'

// closeMenu marks a player's menu closed and raises latchadmin:menuClosed, whoever closed it: the admin (menu), rights
// taken away or the resource turned off (panel), the admin leaving or the resource stopping (game). False when it
// wasn't open.
export function closeMenu(o: Online, origin: Origin): boolean {
  if (!menuOpen.delete(o.key)) return false
  fire('menuClosed', origin, ref(o))
  return true
}

export function track(p: GamePlayer): { entry: Online; added: boolean } {
  const key = playerKey(p)
  const known = online.get(key)
  if (known) {
    known.p = p
    return { entry: known, added: false }
  }
  noteAccount(p)
  const entry: Online = { p, key, accountId: accountOf(p), name: nameOf(p), since: Date.now(), ready: false, joined: false, me: '' }
  online.set(key, entry)
  return { entry, added: true }
}

export function untrack(p: GamePlayer): Online | null {
  const key = playerKey(p)
  const entry = online.get(key) ?? null
  if (entry) closeMenu(entry, { source: 'game' })
  online.delete(key)
  self.delete(key)
  frozen.delete(key)
  menuOpen.delete(key)
  scriptTools.delete(key)
  if (entry?.accountId) {
    pendingWarns.delete(entry.accountId)
    shownWarns.delete(entry.accountId)
  }
  return entry
}

// reconcile brings the map in line with the game's own list (players who left without an event, a resource restart).
export function reconcile(): { added: Online[]; removed: Online[] } {
  const all = players()
  const added: Online[] = []
  const removed: Online[] = []
  if (!all) return { added, removed }
  const seen = new Set<string>()
  for (const p of all) {
    const { entry, added: isNew } = track(p)
    seen.add(entry.key)
    if (isNew) added.push(entry)
  }
  for (const [key, entry] of online) {
    if (!seen.has(key)) {
      untrack(entry.p)
      removed.push(entry)
    }
  }
  return { added, removed }
}

export function selfOf(key: string): SelfState {
  let s = self.get(key)
  if (!s) {
    s = { noclip: false, godmode: false, invisible: false, speed: Math.ceil(SPEED_LEVELS / 2) }
    self.set(key, s)
  }
  return s
}

// playerRows is the online list as one admin (viewer, an accountId) sees it: who they can't act on is marked.
export function playerRows(viewer = ''): OnlinePlayer[] {
  return [...online.values()]
    .filter((o) => o.accountId)
    .map((o) => ({
      accountId: o.accountId,
      name: o.name,
      discordName: identsOf(o.p).discordName,
      since: o.since,
      frozen: frozen.has(o.key),
      admin: !!sync.admin(o.accountId),
      protected: sync.shields(viewer, o.accountId),
    }))
    .sort((a, b) => a.name.localeCompare(b.name))
}

export function reportRow(o: Online) {
  const ids = identsOf(o.p)
  return { accountId: o.accountId, name: o.name, discordName: ids.discordName, steamId: ids.steamId, discordId: ids.discordId, hardwareId: ids.hardwareId }
}

export function mePayload(o: Online): MePayload {
  const a = sync.admin(o.accountId)
  const c = caps()
  if (!a || !sync.current || !c.menu || panel.off) return { admin: false }
  const s = sync.current
  const presets = s.presets.filter((p) => a.perms.includes(p.action === 'ban' ? 'players.ban' : 'players.kick'))
  return {
    admin: true,
    user: a.user,
    perms: a.perms,
    menuKey: s.menuKey,
    caps: c,
    ...(a.perms.includes('players.reports') ? { reports: s.reports } : {}),
    ...(presets.length ? { presets } : {}),
  }
}

// sendMe sends the player's admin status when it changed (or always with force).
export function sendMe(o: Online, force = false) {
  if (!o.ready) return
  const me = mePayload(o)
  const json = JSON.stringify(me)
  if (!force && json === o.me) return
  o.me = json
  if (!me.admin) closeMenu(o, { source: 'panel' })
  emit(o.p, NET.me, me)
}

export function deliverWarns(o: Online) {
  if (!o.ready || !o.accountId) return
  const list = pendingWarns.get(o.accountId)
  if (!list?.length) return
  pendingWarns.delete(o.accountId)
  let shown = shownWarns.get(o.accountId)
  if (!shown) shownWarns.set(o.accountId, (shown = new Set()))
  for (const card of list) {
    shown.add(card.warnId)
    emit(o.p, NET.warn, card)
  }
}
