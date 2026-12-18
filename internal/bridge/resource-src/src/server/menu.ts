// In-game admin actions. The client is hostile: every request is only an intent. The actor is the player the game
// says sent it, the permissions are the actor's from the last sync, targets are looked up here by accountId, and every
// argument is checked. Game actions run here; moderation goes to LatchAdmin, which checks the permissions again.
import {
  ACCOUNT_RE,
  BAN_HOURS_MAX,
  IDENT_KINDS,
  LIMITS,
  NET,
  OP_PERM,
  SPEED_LEVELS,
  SEASONS,
  WEATHERS,
  clip,
  hasPerm,
  parse,
  type ActRequest,
  type ActResult,
  type MenuData,
  type Perm,
} from '../shared/protocol'
import { World, areaOf, byAccount, caps, emit, has, log, playerKey, position, worldState, type GamePlayer, type Loose } from './game'
import * as panel from './panel'
import { HOLD_OWNER, frozen, menuOpen, online, playerRows, selfOf, type Online } from './state'
import * as sync from './sync'

class Refusal extends Error {}
const refuse = (msg: string): never => {
  throw new Refusal(msg)
}

// --- Per-player rate limit (token bucket) ---

const buckets = new Map<string, { tokens: number; at: number }>()
export function allow(key: string, capacity = 10, perSecond = 3): boolean {
  const now = Date.now()
  const b = buckets.get(key) ?? { tokens: capacity, at: now }
  b.tokens = Math.min(capacity, b.tokens + ((now - b.at) / 1000) * perSecond)
  b.at = now
  buckets.set(key, b)
  if (b.tokens < 1) return false
  b.tokens -= 1
  return true
}
export function forget(key: string) {
  for (const k of [...buckets.keys()]) if (k === key || k.startsWith(`${key}:`)) buckets.delete(k)
}

// --- Helpers ---

interface Ctx {
  o: Online
  p: GamePlayer
  perms: Perm[]
  args: Record<string, unknown>
}

const actorOf = (o: Online): panel.Actor => ({ accountId: o.accountId, name: o.name })

export function action(o: Online, name: string, target?: Online | null, detail?: string) {
  panel.report({
    type: 'action',
    actor: actorOf(o),
    action: name,
    ...(target ? { target: actorOf(target) } : {}),
    ...(detail ? { detail: detail.slice(0, 200) } : {}),
  })
}

function accountArg(ctx: Ctx, key = 'accountId'): string {
  const id = clip(ctx.args[key], 64).toLowerCase()
  if (!ACCOUNT_RE.test(id)) refuse('Pick a player first.')
  return id
}

export const PROTECTED_MSG = "They're a panel user with rights you don't have, so you can't do that to them."

// onlineTarget finds the target among the players online. Someone linked to a panel user the actor doesn't outrank
// is out of reach (the panel checks kick, warn and ban again; the rest only happens here).
function onlineTarget(ctx: Ctx): Online {
  const id = accountArg(ctx)
  const p = byAccount(id)
  const o = p ? online.get(playerKey(p)) : undefined
  if (!o) refuse('That player is not online any more.')
  if (sync.shields(ctx.o.accountId, o!.accountId)) refuse(PROTECTED_MSG)
  return o!
}

// heal / revive: on yourself with ingame.self, on someone else with ingame.players
function selfOrTarget(ctx: Ctx): Online {
  if (ctx.args.accountId === undefined || ctx.args.accountId === ctx.o.accountId) return ctx.o
  if (!hasPerm(ctx.perms, 'ingame.players')) refuse("You don't have permission for that.")
  return onlineTarget(ctx)
}

// banIdents checks the identifiers the admin ticked for a ban: known kinds, usable values, one per kind. Only these
// are sent; nothing is added from what the target's game reports.
function banIdents(raw: unknown): Array<{ kind: string; value: string }> {
  if (raw === undefined || raw === null) return []
  if (!Array.isArray(raw) || raw.length > IDENT_KINDS.length) refuse('Pick the identifiers again.')
  const out: Array<{ kind: string; value: string }> = []
  for (const item of raw as unknown[]) {
    const r = (item && typeof item === 'object' ? item : {}) as Record<string, unknown>
    const kind = clip(r.kind, 16)
    const value = clip(r.value, 128)
    if (!(IDENT_KINDS as readonly string[]).includes(kind) || !sync.usable(value) || out.some((x) => x.kind === kind)) refuse('Pick the identifiers again.')
    out.push({ kind, value })
  }
  return out
}

function notSelf(ctx: Ctx, t: Online) {
  if (t.key === ctx.o.key) refuse("You can't do that to yourself.")
}

function need(cap: keyof ReturnType<typeof caps>) {
  if (!caps()[cap]) refuse("This game doesn't support that.")
}

function sameArea(a: Online, b: Online) {
  const left = areaOf(a.p)
  const right = areaOf(b.p)
  if (left !== null && right !== null && left !== right) refuse('Both players need to be in the same area.')
}

const TELEPORT_TIMEOUT_MS = 60000

async function teleport(p: GamePlayer, x: number, y: number, z: number, snap: boolean, snapCm = 2000) {
  const opts = snap ? { snapToGround: true, groundSnapDistance: snapCm } : { snapToGround: false }
  if (has(p, 'teleportAsync')) {
    let timer: ReturnType<typeof setTimeout> | undefined
    const done = (await Promise.race([
      p.teleportAsync(x, y, z, opts),
      new Promise((resolve) => {
        timer = setTimeout(() => resolve({ status: -1 }), TELEPORT_TIMEOUT_MS)
      }),
    ])) as Loose | null
    clearTimeout(timer)
    const status = Number(done?.status ?? 0)
    if (status === -1) refuse('The teleport took too long.')
    if (status !== 0) refuse(`The game couldn't finish the teleport (status ${status}).`)
    return
  }
  if (has(p, 'teleport')) {
    p.teleport(x, y, z, opts)
    return
  }
  refuse("This game can't teleport players.")
}

function setWorld(p: GamePlayer, world: unknown) {
  try {
    if (typeof world === 'number' && p.virtualWorld !== world && has(p, 'setVirtualWorld')) p.setVirtualWorld(world)
  } catch {}
}

function sendSelf(o: Online) {
  emit(o.p, NET.self, selfOf(o.key))
}

// The online list goes to admins who may act on players; the rest of the menu doesn't need it.
function seesPlayers(perms: Perm[]) {
  return perms.some((p) => p.startsWith('players.')) || hasPerm(perms, 'ingame.players')
}

export function menuData(o: Online, perms: Perm[]): MenuData {
  return {
    players: seesPlayers(perms) ? playerRows(o.accountId) : [],
    self: selfOf(o.key),
    world: hasPerm(perms, 'ingame.world') ? worldState() : null,
  }
}

// pushPlayers sends the fresh online list to every admin with the menu open.
export function pushPlayers() {
  for (const key of menuOpen) {
    const o = online.get(key)
    const a = o ? sync.admin(o.accountId) : null
    if (!o || !a) continue
    emit(o.p, NET.data, { players: seesPlayers(a.perms) ? playerRows(o.accountId) : [] })
  }
}

async function viaPanel(op: string, o: Online, args: Record<string, unknown>, message: string): Promise<Partial<ActResult>> {
  const r = await panel.call(op, actorOf(o), args)
  if (!r.ok) refuse(r.error || 'LatchAdmin refused that.')
  return { message, data: r.data }
}

// --- Self tools: kept server-side so isNoclip() and cleanup know about them ---

export function setNoclip(o: Online, on: boolean, report = true) {
  const s = selfOf(o.key)
  if (s.noclip === on) return
  s.noclip = on
  sendSelf(o)
  if (report) action(o, on ? 'noclip.on' : 'noclip.off')
}

export function setGodmode(o: Online, on: boolean, report = true) {
  const s = selfOf(o.key)
  if (s.godmode === on) return
  try {
    o.p.setInvulnerable(on)
  } catch {}
  s.godmode = on
  sendSelf(o)
  if (report) action(o, on ? 'godmode.on' : 'godmode.off')
}

export function setInvisible(o: Online, on: boolean, report = true) {
  const s = selfOf(o.key)
  if (s.invisible === on) return
  try {
    o.p.setVisible(!on)
  } catch {}
  s.invisible = on
  sendSelf(o)
  if (report) action(o, on ? 'invisible.on' : 'invisible.off')
}

// dropSelfTools turns everything off for someone who lost the right (or when the resource stops).
export function dropSelfTools(o: Online, report = true) {
  setNoclip(o, false, report)
  setGodmode(o, false, report)
  setInvisible(o, false, report)
}

export function unfreeze(o: Online) {
  if (!frozen.delete(o.key)) return false
  try {
    o.p.release(HOLD_OWNER)
  } catch {}
  return true
}

// --- Operations ---

type Op = (ctx: Ctx) => Promise<Partial<ActResult>> | Partial<ActResult>

const finite = (v: unknown, lim: number) => typeof v === 'number' && Number.isFinite(v) && Math.abs(v) <= lim

const ops: Record<string, Op> = {
  open: (ctx) => {
    menuOpen.add(ctx.o.key)
    return { data: menuData(ctx.o, ctx.perms) }
  },
  close: (ctx) => {
    menuOpen.delete(ctx.o.key)
    return {}
  },
  players: (ctx) => ({ data: menuData(ctx.o, ctx.perms) }),

  noclip: (ctx) => {
    need('noclip')
    const on = ctx.args.on === true
    setNoclip(ctx.o, on)
    return { message: on ? 'Noclip on.' : 'Noclip off.' }
  },
  speed: (ctx) => {
    const v = Number(ctx.args.speed)
    if (!Number.isInteger(v) || v < 1 || v > SPEED_LEVELS) refuse(`Speed goes from 1 to ${SPEED_LEVELS}.`)
    selfOf(ctx.o.key).speed = v
    sendSelf(ctx.o)
    return {}
  },
  godmode: (ctx) => {
    need('godmode')
    const on = ctx.args.on === true
    setGodmode(ctx.o, on)
    return { message: on ? 'Godmode on: you take no damage.' : 'Godmode off.' }
  },
  invisible: (ctx) => {
    need('invisible')
    const on = ctx.args.on === true
    setInvisible(ctx.o, on)
    return { message: on ? "You're invisible to other players." : "You're visible again." }
  },
  waypoint: async (ctx) => {
    need('waypoint')
    const { x, y, z } = ctx.args
    if (!finite(x, 1e8) || !finite(y, 1e8) || !finite(z, 1e7)) refuse('Place a waypoint on the map first.')
    // on open ground the waypoint's height is the map model's, near the terrain: start above it and drop to the ground
    const exact = typeof ctx.args.target === 'string' && ctx.args.target !== ''
    await teleport(ctx.p, x as number, y as number, (z as number) + (exact ? 100 : 1500), true, exact ? 2000 : 20000)
    action(ctx.o, 'waypoint', null, `${Math.round(x as number)}, ${Math.round(y as number)}, ${Math.round(z as number)}`)
    return { message: 'Teleported to your waypoint.' }
  },
  heal: (ctx) => {
    need('heal')
    const t = selfOrTarget(ctx)
    try {
      t.p.setHealth('max')
    } catch {
      refuse("The game didn't take that.")
    }
    action(ctx.o, 'heal', t === ctx.o ? null : t)
    return { message: t === ctx.o ? 'Healed.' : `${t.name} healed.` }
  },
  revive: (ctx) => {
    need('revive')
    const t = selfOrTarget(ctx)
    let dead = true
    try {
      if (has(t.p, 'isDead')) dead = !!t.p.isDead()
    } catch {}
    if (!dead) refuse(t === ctx.o ? "You're not down." : `${t.name} is not down.`)
    let ok = false
    try {
      ok = t.p.revive({ health: 'max' }) !== false
    } catch {}
    if (!ok) refuse("The game didn't revive them.")
    action(ctx.o, 'revive', t === ctx.o ? null : t)
    return { message: t === ctx.o ? 'Revived.' : `${t.name} revived.` }
  },
  goto: async (ctx) => {
    need('teleport')
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    sameArea(ctx.o, t)
    const at = position(t.p)
    if (!at) refuse("Can't find where they are.")
    await teleport(ctx.p, at!.x + 80, at!.y, at!.z + 50, true)
    setWorld(ctx.p, t.p.virtualWorld)
    action(ctx.o, 'goto', t)
    return { message: `You went to ${t.name}.` }
  },
  bring: async (ctx) => {
    need('teleport')
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    sameArea(ctx.o, t)
    const at = position(ctx.p)
    if (!at) refuse("Can't find where you are.")
    await teleport(t.p, at!.x + 80, at!.y, at!.z + 50, true)
    setWorld(t.p, ctx.p.virtualWorld)
    action(ctx.o, 'bring', t)
    return { message: `${t.name} brought to you.` }
  },
  freeze: (ctx) => {
    need('freeze')
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    if (ctx.args.on === false) {
      unfreeze(t)
      action(ctx.o, 'unfreeze', t)
      pushPlayers()
      return { message: `${t.name} can move again.` }
    }
    const at = position(t.p)
    if (!at) refuse("Can't find where they are.")
    let held = false
    try {
      held = !!t.p.hold({ owner: HOLD_OWNER, x: at!.x, y: at!.y, z: at!.z, radius: 25, radiusZ: 100, mode: 'clamp' })
    } catch {}
    if (!held) refuse("The game didn't freeze them.")
    frozen.add(t.key)
    action(ctx.o, 'freeze', t)
    pushPlayers()
    return { message: `${t.name} frozen.` }
  },
  weather: (ctx) => {
    need('weather')
    const name = clip(ctx.args.name, 64)
    const w = WEATHERS.find((x) => x.id === name)
    if (!w) refuse('Pick a weather.')
    let ok = false
    try {
      ok = World!.setWeather(w!.id) !== false
    } catch {}
    if (!ok) refuse("The game didn't change the weather.")
    action(ctx.o, 'weather', null, w!.id)
    return { message: `Weather: ${w!.label}.`, data: { world: worldState() } }
  },
  time: (ctx) => {
    need('time')
    const h = Number(ctx.args.hour)
    const m = Number(ctx.args.minute)
    if (!Number.isInteger(h) || h < 0 || h > 23 || !Number.isInteger(m) || m < 0 || m > 59) refuse('Use a time between 00:00 and 23:59.')
    let ok = false
    try {
      ok = World!.setTime(h, m, 0) !== false
    } catch {}
    if (!ok) refuse("The game didn't change the time.")
    const hhmm = `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`
    action(ctx.o, 'time', null, hhmm)
    return { message: `Time set to ${hhmm}.`, data: { world: worldState() } }
  },
  season: (ctx) => {
    need('season')
    const s = SEASONS.find((x) => x.id === Number(ctx.args.season))
    if (!s) refuse('Pick a season.')
    let ok = false
    try {
      ok = World!.setSeason(s!.id) !== false
    } catch {}
    if (!ok) refuse("The game didn't change the season.")
    action(ctx.o, 'season', null, s!.label)
    return { message: `Season: ${s!.label}.`, data: { world: worldState() } }
  },

  // --- through LatchAdmin ---
  announce: (ctx) => {
    const title = clip(ctx.args.title, LIMITS.title)
    const text = clip(ctx.args.text, LIMITS.text)
    if (!title && !text) refuse('Write a title or a message.')
    return viaPanel('announce', ctx.o, { title, text }, 'Announcement sent.')
  },
  kick: (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    const reason = clip(ctx.args.reason, LIMITS.reason)
    if (!reason) refuse('Write a reason.')
    return viaPanel('kick', ctx.o, { accountId: t.accountId, reason }, `${t.name} kicked.`)
  },
  warn: (ctx) => {
    const t = onlineTarget(ctx)
    const reason = clip(ctx.args.reason, LIMITS.reason)
    if (!reason) refuse('Write a reason.')
    return viaPanel('warn', ctx.o, { accountId: t.accountId, reason }, `${t.name} warned.`)
  },
  ban: (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    const reason = clip(ctx.args.reason, LIMITS.reason)
    if (!reason) refuse('Write a reason.')
    const hours = Number(ctx.args.hours)
    if (!Number.isInteger(hours) || hours < 0 || hours > BAN_HOURS_MAX) refuse('Pick a ban length.')
    const idents = banIdents(ctx.args.idents)
    return viaPanel('ban', ctx.o, { accountId: t.accountId, name: t.name, reason, hours, idents }, `${t.name} banned.`)
  },
  unban: (ctx) => {
    const banId = clip(ctx.args.banId, 64)
    if (!banId) refuse('Pick a ban.')
    return viaPanel('unban', ctx.o, { banId }, 'Ban lifted.')
  },
  'whitelist.set': (ctx) => {
    if (typeof ctx.args.on !== 'boolean') refuse('On or off?')
    return viaPanel('whitelist.set', ctx.o, { on: ctx.args.on }, ctx.args.on ? 'Whitelist on.' : 'Whitelist off.')
  },
  'whitelist.add': (ctx) => {
    const id = accountArg(ctx)
    const p = byAccount(id)
    const o = p ? online.get(playerKey(p)) : undefined
    // an online player's name comes from the game; an offline one's is only a label
    const name = o ? o.name : clip(ctx.args.name, LIMITS.name)
    return viaPanel('whitelist.add', ctx.o, { accountId: id, name }, `${name || 'Player'} added to the whitelist.`)
  },
  'whitelist.remove': (ctx) => viaPanel('whitelist.remove', ctx.o, { accountId: accountArg(ctx) }, 'Removed from the whitelist.'),
  'request.approve': (ctx) => viaPanel('request.approve', ctx.o, { accountId: accountArg(ctx) }, 'Request approved.'),
  'request.deny': (ctx) => viaPanel('request.deny', ctx.o, { accountId: accountArg(ctx) }, 'Request denied.'),
  lists: (ctx) => viaPanel('lists', ctx.o, {}, ''),
  history: (ctx) => viaPanel('history', ctx.o, { accountId: accountArg(ctx) }, ''),
}

export async function handle(p: GamePlayer, raw: unknown) {
  const msg = parse<ActRequest>(raw)
  if (!msg || typeof msg !== 'object' || typeof msg.op !== 'string' || typeof msg.req !== 'number') return
  const reply = (r: Partial<ActResult>) => emit(p, NET.result, { req: msg.req, ok: false, ...r })
  const o = online.get(playerKey(p))
  if (!o || !o.accountId) return
  if (!allow(o.key)) return reply({ error: 'Slow down a little.' })
  const a = sync.admin(o.accountId)
  if (!a || panel.off) return reply({ error: "You're not an admin on this server." })
  const op = ops[msg.op]
  const perm = OP_PERM[msg.op]
  if (!op || perm === undefined) return reply({ error: 'Unknown action.' })
  if (!hasPerm(a.perms, perm)) return reply({ error: "You don't have permission for that." })
  const args = msg.args && typeof msg.args === 'object' && !Array.isArray(msg.args) ? msg.args : {}
  try {
    const r = await op({ o, p, perms: a.perms, args })
    reply({ ...r, ok: true })
  } catch (error) {
    if (error instanceof Refusal) return reply({ error: error.message })
    log(`Admin action ${msg.op} failed: ${String(error)}`)
    reply({ error: "That didn't work." })
  }
}
