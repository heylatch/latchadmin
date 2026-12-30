// Messages between the latchadmin server script, its client script and the page. Shared by all three builds; keep it
// free of game globals so the page (a plain browser bundle) can import it too.

export const RESOURCE = 'latchadmin'

// Server <-> client script (Events.emitServer / player.emit). Every payload is a JSON string.
export const NET = {
  // server -> client
  notice: 'latchadmin:notice', // a notice (announcement, restart warning); same name as 1.x
  me: 'latchadmin:me', // MePayload: admin or not, perms, menu key
  data: 'latchadmin:data', // MenuData (partial): players, self, world
  result: 'latchadmin:result', // ActResult for an act request
  warn: 'latchadmin:warn', // WarnCard
  alert: 'latchadmin:alert', // Alert: something an admin should see now, menu open or not
  self: 'latchadmin:self', // SelfState (noclip, godmode, invisible, speed)
  // client -> server
  hello: 'latchadmin:hello', // the client script is up: { caps: ClientCaps }
  act: 'latchadmin:act', // ActRequest
  warnSeen: 'latchadmin:warnSeen', // { warnId }
} as const

// Client script <-> page (Web.emit as CustomEvent; callEvent from the page)
export const PAGE = {
  state: 'latchadmin:state', // PageState
  notice: 'latchadmin:notice',
  warn: 'latchadmin:warn',
  alert: 'latchadmin:alert',
  result: 'latchadmin:result',
  toast: 'latchadmin:toast',
  action: 'latchadmin:page', // page -> client: { action, payload }
} as const

export const PERMS = [
  'players.view',
  'players.whitelist',
  'players.kick',
  'players.ban',
  'players.reports',
  'ingame.self',
  'ingame.players',
  'ingame.world',
  'console.write',
] as const
export type Perm = (typeof PERMS)[number]

export interface Caps {
  connecting: boolean
  kick: boolean
  teleport: boolean
  godmode: boolean
  noclip: boolean
  freeze: boolean
  invisible: boolean
  heal: boolean
  revive: boolean
  weather: boolean
  time: boolean
  season: boolean
  waypoint: boolean
  menu: boolean
}

export interface ClientCaps {
  view: boolean
  noclip: boolean
  waypoint: boolean
}

export interface MePayload {
  admin: boolean
  user?: string
  perms?: Perm[]
  menuKey?: string
  caps?: Caps
  reports?: ReportsInfo // only with players.reports
  presets?: Preset[] // only the ones whose action this admin may do
}

export interface ReportsInfo {
  on: boolean
  command: string
}

// A reason the panel keeps ready: picking one fills the form, the admin still presses the button.
export type PresetAction = 'warn' | 'kick' | 'ban'
export interface Preset {
  id: string
  label: string
  reason: string
  action: PresetAction
  hours: number // bans: 0 = permanent
}

export interface Alert {
  kind: 'report' | string
  id: string
  title: string
  text: string
}

export interface OnlinePlayer {
  accountId: string
  name: string
  discordName: string
  since: number // epoch ms the server saw them join (or the resource start)
  frozen: boolean
  admin: boolean
  // linked to a panel user the viewing admin doesn't outrank: no moving, freezing, healing, kicking or banning them
  protected: boolean
}

// Identifiers besides accountId a ban can cover. All are reported by the player's client, so they can be faked.
export const IDENT_KINDS = ['steamId', 'discordId', 'hardwareId'] as const
export type IdentKind = (typeof IDENT_KINDS)[number]

// A known identifier of a player as LatchAdmin sees it: trusted once reported in 3 sessions in a row by this account
// and by no other.
export interface Ident {
  kind: IdentKind
  value: string
  sessions: number
  trusted: boolean
  sharedWithOthers: boolean
}

export interface SelfState {
  noclip: boolean
  godmode: boolean
  invisible: boolean
  speed: number // noclip speed level 1..SPEED_LEVELS
  frozen?: boolean // held in place by an admin or a script (sent to the player's own client only)
}

// Local events the client script raises on a player's own client when their state changes, for other client scripts
// (Events.on). Never sent over the network; each carries { on } (warned: the card).
export const CLIENT_EVENTS = {
  godmode: 'latchadmin:godmode',
  noclip: 'latchadmin:noclip',
  invisible: 'latchadmin:invisible',
  frozen: 'latchadmin:frozen',
  warned: 'latchadmin:warned',
} as const

export interface WorldState {
  weather: string
  hour: number
  minute: number
  season: number // 0 spring, 1 summer, 2 autumn, 3 winter; -1 when the game doesn't say
}

export interface MenuData {
  players?: OnlinePlayer[]
  self?: SelfState
  world?: WorldState | null
}

export interface ActRequest {
  req: number
  op: string
  args?: Record<string, unknown>
}

export interface ActResult {
  req: number
  ok: boolean
  error?: string
  message?: string
  data?: unknown
}

export interface WarnCard {
  warnId: string
  label: string
  title: string
  reason: string
  ack: string
}

// Notice as LatchAdmin sends it (bridge.Notice in Go)
export interface Notice {
  id?: string
  kind: 'announce' | 'restart' | string
  label: string
  title?: string
  text?: string
  seconds?: number
  now?: string
}

// Everything the panel part of the page renders, pushed whole by the client script.
export interface PageState {
  open: boolean
  user: string
  perms: Perm[]
  caps: Caps
  client: ClientCaps
  keys: { menu: string; close: string }
  players: OnlinePlayer[]
  self: SelfState
  world: WorldState | null
  reports: ReportsInfo
  presets: Preset[]
  me: string // the local player's accountId (to mark "you" in the list)
}

export const SPEED_LEVELS = 10

// Weather templates Arcane MP's game ships (World.setWeather takes the name; membership isn't validated there).
// Arcane MP's World.setSeason order.
export const SEASONS: Array<{ id: number; label: string }> = [
  { id: 0, label: 'Spring' },
  { id: 1, label: 'Summer' },
  { id: 2, label: 'Autumn' },
  { id: 3, label: 'Winter' },
]

export const WEATHERS: Array<{ id: string; label: string }> = [
  { id: 'Clear', label: 'Clear' },
  { id: 'LightClouds_01', label: 'Light clouds' },
  { id: 'Overcast_01', label: 'Overcast' },
  { id: 'Overcast_Windy_01', label: 'Windy' },
  { id: 'LightRain_01', label: 'Drizzle' },
  { id: 'Rainy', label: 'Rain' },
  { id: 'Stormy_01', label: 'Storm' },
  { id: 'StormyLarge_01', label: 'Heavy storm' },
  { id: 'Misty_01', label: 'Mist' },
  { id: 'SnowLight_01', label: 'Light snow' },
  { id: 'Snow_01', label: 'Snow' },
]

// Which permission each in-game operation needs. The server checks this again for every request; the page only uses
// it to decide what to show. "self" variants (heal/revive without a target) need ingame.self. history needs
// players.view, or players.ban for the identifiers alone (the ban form). A note goes with players.kick (your own) or
// players.ban (anyone's); LatchAdmin knows whose it is.
export type Need = Perm | 'players.any' | 'players.history' | 'players.moderate' | null
export const OP_PERM: Record<string, Need> = {
  open: null,
  close: null,
  players: null,
  noclip: 'ingame.self',
  speed: 'ingame.self',
  godmode: 'ingame.self',
  invisible: 'ingame.self',
  waypoint: 'ingame.self',
  heal: 'ingame.self',
  revive: 'ingame.self',
  goto: 'ingame.players',
  bring: 'ingame.players',
  freeze: 'ingame.players',
  weather: 'ingame.world',
  time: 'ingame.world',
  season: 'ingame.world',
  announce: 'console.write',
  kick: 'players.kick',
  warn: 'players.kick',
  ban: 'players.ban',
  unban: 'players.ban',
  'whitelist.set': 'players.whitelist',
  'whitelist.add': 'players.whitelist',
  'whitelist.remove': 'players.whitelist',
  'request.approve': 'players.whitelist',
  'request.deny': 'players.whitelist',
  lists: 'players.any',
  history: 'players.history',
  reports: 'players.reports',
  'report.claim': 'players.reports',
  'report.close': 'players.reports',
  'report.reopen': 'players.reports',
  'note.add': 'players.kick',
  'note.remove': 'players.moderate',
}

export const ACCOUNT_RE = /^[0-9a-f]{32}$/
export const BAN_HOURS_MAX = 8760
// reportsOpen: how many reports of one player may wait at a time (LatchAdmin's rule, players.MaxOpenReports).
export const LIMITS = { reason: 200, name: 64, title: 100, text: 500, note: 500, outcome: 200, reportMin: 5, reportMax: 300, reportsOpen: 5 }
export const PRESETS_MAX = 50

export function hasPerm(perms: readonly string[], need: Need): boolean {
  if (need === null) return perms.length > 0
  if (need === 'players.any') return perms.some((p) => p.startsWith('players.'))
  if (need === 'players.history') return perms.includes('players.view') || perms.includes('players.ban')
  if (need === 'players.moderate') return perms.includes('players.kick') || perms.includes('players.ban')
  if (perms.includes(need)) return true
  // ingame.players implies ingame.self (the panel already expands this; kept here so an older panel still works)
  return need === 'ingame.self' && perms.includes('ingame.players')
}

// Cuts a string to at most `max` characters after trimming; anything else becomes ''.
export function clip(value: unknown, max: number): string {
  return typeof value === 'string' ? value.trim().slice(0, max) : ''
}

// What a client may send is small; what the server sends its own client (a long whitelist, a full player list) isn't.
export const FROM_CLIENT_MAX = 16384
export const FROM_SERVER_MAX = 8 << 20

export function parse<T>(raw: unknown, max = FROM_CLIENT_MAX): T | undefined {
  try {
    if (typeof raw === 'string') {
      // a hostile client can send anything; nothing we expect is this big
      if (raw.length > max) return undefined
      return JSON.parse(raw) as T
    }
    return raw === null || raw === undefined ? undefined : (raw as T)
  } catch {
    return undefined
  }
}

export function fill(template: string, values: Record<string, string>): string {
  return template.replace(/\{(\w+)\}/g, (m, k: string) => (k in values ? values[k]! : m))
}
