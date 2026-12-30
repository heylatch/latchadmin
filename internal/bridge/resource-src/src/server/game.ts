// What this game offers. MafiaHub games share the resource format but not the API: Arcane MP is fully typed and
// tested by hand; Kingdoms Connected and Mafia 2 Online are only feature-detected. Nothing here may throw.
import { ACCOUNT_RE, NET, type Caps } from '../shared/protocol'

// Loose view of a game object: every member is checked before use.
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type Loose = Record<string, any>
// The player handle each game passes around. Arcane MP's Player, or whatever KC / M2O hand over.
export type GamePlayer = Loose

const G = globalThis as unknown as Loose

export const log = (text: string) => {
  try {
    console.log(text)
  } catch {}
}

export function has(obj: unknown, method: string): boolean {
  try {
    return !!obj && typeof (obj as Loose)[method] === 'function'
  } catch {
    return false
  }
}

function read(obj: unknown, key: string): unknown {
  try {
    return obj ? (obj as Loose)[key] : undefined
  } catch {
    return undefined
  }
}

export type GameName = 'arcane-mp' | 'kingdoms-connected' | 'mafia2-online' | 'unknown'

export function detectGame(): GameName {
  if (has(G.PlayerManager, 'getAll')) return 'arcane-mp'
  if (G.Player !== undefined && read(G.Player, 'all') !== undefined) return 'kingdoms-connected'
  if (G.World !== undefined && read(G.World, 'players') !== undefined) return 'mafia2-online'
  return 'unknown'
}
export const game: GameName = detectGame()

// list turns what a game hands back (an array, a collection with forEach, or anything iterable) into an array.
function list(all: unknown): GamePlayer[] {
  if (!all) return []
  if (Array.isArray(all)) return all
  const out: GamePlayer[] = []
  const a = all as Loose
  if (typeof a.forEach === 'function') a.forEach((p: GamePlayer) => out.push(p))
  else if (typeof (all as { [Symbol.iterator]?: unknown })[Symbol.iterator] === 'function') for (const p of a as Iterable<GamePlayer>) out.push(p)
  return out
}

// The connected players, or null when this game offers no way to list them.
export function players(): GamePlayer[] | null {
  const ways: Array<() => unknown> = [
    () => (has(G.PlayerManager, 'getAll') ? G.PlayerManager.getAll() : undefined), // Arcane MP
    () => {
      const all = read(G.Player, 'all') // Kingdoms Connected
      return typeof all === 'function' ? (all as () => unknown).call(G.Player) : all
    },
    () => read(G.World, 'players'), // Mafia 2 Online
  ]
  for (const way of ways) {
    try {
      const all = way()
      if (all !== undefined && all !== null) return list(all).filter((p) => !!p)
    } catch {}
  }
  return null
}

export function str(obj: unknown, key: string, max = 256): string {
  const v = read(obj, key)
  return typeof v === 'string' ? v.slice(0, max) : typeof v === 'number' && Number.isFinite(v) ? String(v) : ''
}

// The proven account (32 lowercase hex), or '' when this game has none.
export function accountOf(p: unknown): string {
  const id = str(p, 'accountId').trim().toLowerCase()
  return ACCOUNT_RE.test(id) ? id : ''
}

export function nameOf(p: unknown): string {
  const n = str(p, 'nickname', 64) || str(p, 'name', 64)
  if (n) return n
  const id = read(p, 'id')
  return typeof id === 'number' ? `Player ${id}` : 'Player'
}

// Client-reported identifiers: shown and used for ban matching only, never for rights. Never the IP.
export interface Idents {
  steamId: string
  discordId: string
  hardwareId: string
  discordName: string
}
export function identsOf(p: unknown): Idents {
  return {
    steamId: str(p, 'steamId', 128),
    discordId: str(p, 'discordId', 128),
    hardwareId: str(p, 'hardwareId', 256),
    discordName: str(p, 'discordName', 64),
  }
}

export function playerKey(p: unknown): string {
  const id = read(p, 'id')
  return typeof id === 'number' || typeof id === 'string' ? String(id) : accountOf(p)
}

export function byAccount(accountId: string): GamePlayer | null {
  if (!accountId) return null
  for (const p of players() ?? []) if (accountOf(p) === accountId) return p
  return null
}

export function emit(p: GamePlayer, event: string, payload: unknown): boolean {
  try {
    p.emit(event, JSON.stringify(payload))
    return true
  } catch {
    return false
  }
}

// tell shows a player one line in chat; a game without chat lines gets a toast on the page.
export function tell(p: GamePlayer, line: string) {
  try {
    if (has(p, 'sendChat')) return void p.sendChat(line)
    if (has(G.Chat, 'sendToPlayer')) return void G.Chat.sendToPlayer(p, line)
  } catch {}
  emit(p, NET.result, { req: 0, ok: true, message: line })
}

export function position(p: GamePlayer): { x: number; y: number; z: number } | null {
  const pos = read(p, 'position') as Loose | undefined
  if (!pos) return null
  const x = Number(read(pos, 'x'))
  const y = Number(read(pos, 'y'))
  const z = Number(read(pos, 'z'))
  return [x, y, z].every(Number.isFinite) ? { x, y, z } : null
}

export function areaOf(p: GamePlayer): string | null {
  try {
    if (!has(p, 'location')) return null
    const loc = p.location() as Loose | null
    const area = loc ? read(loc, 'areaId') : null
    return typeof area === 'string' ? area.toLowerCase() : null
  } catch {
    return null
  }
}

// A sample player (the first online one) is the most reliable source for method checks; the Player prototype stands
// in before anyone joins.
function sample(): unknown {
  const first = (players() ?? [])[0]
  if (first) return first
  try {
    const proto = read(G.Player, 'prototype')
    if (proto) return proto
  } catch {}
  return null
}

// Whether players carry a proven accountId. Arcane MP does; for other games it's known once someone joins.
let accountsSeen = false
export function noteAccount(p: unknown) {
  if (!accountsSeen && accountOf(p)) accountsSeen = true
}
const hasAccounts = () => game === 'arcane-mp' || accountsSeen

export function caps(): Caps {
  const p = sample()
  const onClient = has(G.Events, 'onClient')
  const arcane = game === 'arcane-mp'
  // Before anyone joins only the Player prototype can be checked, and on Arcane MP part of the player API lives
  // elsewhere on the instance, so the prototype says "no" to methods every player has. Arcane MP's API is known: until a
  // real player can be checked, it counts as there. Other games wait for a player.
  const online = (players() ?? []).length > 0
  const can = (m: string) => has(p, m) || (arcane && !online)
  const teleport = can('teleport') || can('teleportAsync')
  return {
    // playerConnecting with PendingConnection.accountId is only known on Arcane MP
    connecting: arcane && has(G.Events, 'on'),
    kick: can('kick'),
    teleport,
    godmode: can('setInvulnerable'),
    // noclip and the waypoint run in the client script on Arcane MP's client API
    noclip: arcane && onClient,
    freeze: can('hold') && can('release'),
    invisible: can('setVisible'),
    heal: can('setHealth'),
    revive: can('revive'),
    weather: has(G.World, 'setWeather'),
    time: has(G.World, 'setTime'),
    season: has(G.World, 'setSeason'),
    waypoint: arcane && onClient && teleport,
    menu: onClient && can('emit') && hasAccounts(),
  }
}

export function worldState(): { weather: string; hour: number; minute: number; season: number } | null {
  const W = G.World as Loose | undefined
  if (!W) return null
  const weather = read(W, 'weather')
  const hour = Number(read(W, 'hour'))
  const minute = Number(read(W, 'minute'))
  const season = Number(read(W, 'season'))
  if (typeof weather !== 'string' && !Number.isFinite(hour)) return null
  return {
    weather: typeof weather === 'string' ? weather : '',
    hour: Number.isFinite(hour) ? hour : -1,
    minute: Number.isFinite(minute) ? minute : -1,
    season: Number.isInteger(season) && season >= 0 && season <= 3 ? season : -1,
  }
}

export const Events = G.Events as Loose | undefined
export const World = G.World as Loose | undefined
export const Exports = G.Exports as Loose | undefined
