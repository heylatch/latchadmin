// In-game admin actions. The client is hostile: every request is only an intent. The actor is the player the game
// says sent it, the permissions are the actor's from the last sync, targets are looked up here by accountId, and every
// argument is checked. Game actions run here; moderation goes to LatchAdmin, which checks the permissions again.
// The actions themselves (setTool, heal, bring, ban, ...) are shared with the exports other resources call (api.ts):
// each one asks the guards first, then acts, logs it with LatchAdmin and raises its server event.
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
  type SelfState,
} from '../shared/protocol'
import { check as checkGuards, fire, offlineRef, ref, type Origin, type PlayerRef } from './events'
import { World, areaOf, byAccount, caps, emit, has, log, playerKey, position, worldState, type GamePlayer, type Loose } from './game'
import * as panel from './panel'
import { newClaim, remember, reporterOf } from './reports'
import { HOLD_OWNER, closeMenu, frozen, menuOpen, online, playerRows, scriptTools, selfOf, type Online, type Tool } from './state'
import * as sync from './sync'

export class Refusal extends Error {}
export const refuse = (msg: string): never => {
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
  origin: Origin
}

const actorOf = (o: Online) => ({ accountId: o.accountId, name: o.name })

export function action(o: Online, name: string, target?: Online | null, detail?: string) {
  panel.report({
    type: 'action',
    actor: actorOf(o),
    action: name,
    ...(target ? { target: actorOf(target) } : {}),
    ...(detail ? { detail: detail.slice(0, 200) } : {}),
  })
}

// logAction writes an action to LatchAdmin's player log: an admin as the actor (not repeated as the target when they
// acted on themselves), or a script by its label. Panel and game origins are logged by LatchAdmin itself.
export function logAction(origin: Origin, name: string, target?: Online | null, detail?: string) {
  if (origin.source === 'menu') return action(origin.admin, name, target && target.key !== origin.admin.key ? target : null, detail)
  if (origin.source !== 'script') return
  panel.report({
    type: 'action',
    actor: { script: origin.script },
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

export function need(cap: keyof ReturnType<typeof caps>) {
  if (!caps()[cap]) refuse("This game doesn't support that.")
}

function sameArea(a: Online, b: Online) {
  const left = areaOf(a.p)
  const right = areaOf(b.p)
  if (left !== null && right !== null && left !== right) refuse('Both players need to be in the same area.')
}

// still makes sure a player is still online after waiting (for a guard or the game).
function still(o: Online) {
  if (online.get(o.key) !== o) refuse(`${o.name} is not online any more.`)
}

// guarded asks the guards other resources added and refuses with their reason.
async function guarded(name: string, origin: Origin, target: PlayerRef | null, fields: Record<string, unknown> = {}) {
  const why = await checkGuards(name, origin, target, fields)
  if (why) refuse(why)
}

// refFor is the event's player for an account: the online player, or the account alone.
export function refFor(accountId: string, name = ''): PlayerRef {
  const p = byAccount(accountId)
  const o = p ? online.get(playerKey(p)) : undefined
  return o ? ref(o) : offlineRef(accountId, name)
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

// landed is where a teleport put the player, or where it aimed when the game doesn't say.
const landed = (p: GamePlayer, aim: { x: number; y: number; z: number }) => position(p) ?? aim

function setWorld(p: GamePlayer, world: unknown) {
  try {
    if (typeof world === 'number' && p.virtualWorld !== world && has(p, 'setVirtualWorld')) p.setVirtualWorld(world)
  } catch {}
}

export function selfState(o: Online): SelfState {
  return { ...selfOf(o.key), frozen: frozen.has(o.key) }
}

export function sendSelf(o: Online) {
  emit(o.p, NET.self, selfState(o))
}

// The online list goes to admins who may act on players; the rest of the menu doesn't need it.
function seesPlayers(perms: Perm[]) {
  return perms.some((p) => p.startsWith('players.')) || hasPerm(perms, 'ingame.players')
}

export function menuData(o: Online, perms: Perm[]): MenuData {
  return {
    players: seesPlayers(perms) ? playerRows(o.accountId) : [],
    self: selfState(o),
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

// --- Self tools: kept server-side so isNoclip(), the sync and cleanup know about them ---

export const TOOLS: Tool[] = ['noclip', 'godmode', 'invisible']

// applyTool switches a tool in the game and tells the player's client. False when it already was that way.
function applyTool(o: Online, tool: Tool, on: boolean): boolean {
  const s = selfOf(o.key)
  if (s[tool] === on) return false
  try {
    if (tool === 'godmode') o.p.setInvulnerable(on)
    if (tool === 'invisible') o.p.setVisible(!on)
  } catch {}
  s[tool] = on
  sendSelf(o)
  return true
}

// A tool a script switched on stays through syncs; one an admin switches (or anything switching it off) clears that.
function markScript(origin: Origin, o: Online, tool: Tool, on: boolean) {
  const held = scriptTools.get(o.key)
  if (on && origin.source === 'script') {
    if (held) held.add(tool)
    else scriptTools.set(o.key, new Set([tool]))
    return
  }
  held?.delete(tool)
  if (held && !held.size) scriptTools.delete(o.key)
}

// setTool switches noclip, godmode or invisibility for a player. False when nothing changed (no event then).
export async function setTool(origin: Origin, tool: Tool, t: Online, on: boolean): Promise<boolean> {
  need(tool)
  if (selfOf(t.key)[tool] === on) {
    markScript(origin, t, tool, on)
    return false
  }
  // guards are asked before something is switched on, never before it goes off: a guard must not be able to keep a
  // tool on
  if (on) await guarded(tool, origin, ref(t), { on })
  still(t)
  if (!applyTool(t, tool, on)) return false
  markScript(origin, t, tool, on)
  logAction(origin, `${tool}.${on ? 'on' : 'off'}`, t)
  fire(tool, origin, ref(t), { on })
  return true
}

// dropSelfTools turns everything off for someone who lost the right (report: logged, with events from the panel),
// or when the resource stops (nothing reported). keepScript leaves what a script switched on.
export function dropSelfTools(o: Online, report = true, keepScript = false) {
  for (const tool of TOOLS) {
    if (keepScript && scriptTools.get(o.key)?.has(tool)) continue
    if (!applyTool(o, tool, false)) continue
    if (report) {
      action(o, `${tool}.off`)
      fire(tool, { source: 'panel' }, ref(o), { on: false })
    }
  }
  if (!keepScript) scriptTools.delete(o.key)
}

export function unfreeze(o: Online) {
  if (!frozen.delete(o.key)) return false
  try {
    o.p.release(HOLD_OWNER)
  } catch {}
  return true
}

// --- Actions shared by the menu and the exports ---

export async function heal(origin: Origin, t: Online) {
  need('heal')
  await guarded('heal', origin, ref(t))
  still(t)
  try {
    t.p.setHealth('max')
  } catch {
    refuse("The game didn't take that.")
  }
  logAction(origin, 'heal', t)
  fire('heal', origin, ref(t))
}

export async function revive(origin: Origin, t: Online) {
  need('revive')
  const self = origin.source === 'menu' && origin.admin.key === t.key
  let dead = true
  try {
    if (has(t.p, 'isDead')) dead = !!t.p.isDead()
  } catch {}
  if (!dead) refuse(self ? "You're not down." : `${t.name} is not down.`)
  await guarded('revive', origin, ref(t))
  still(t)
  let ok = false
  try {
    ok = t.p.revive({ health: 'max' }) !== false
  } catch {}
  if (!ok) refuse("The game didn't revive them.")
  logAction(origin, 'revive', t)
  fire('revive', origin, ref(t))
}

// freeze holds a player in place (on) or lets them go. False when they already were that way.
export async function freeze(origin: Origin, t: Online, on: boolean): Promise<boolean> {
  need('freeze')
  if (!on) {
    if (!frozen.has(t.key)) return false
    // letting someone go is never a guard's to refuse
    if (!unfreeze(t)) return false
    logAction(origin, 'unfreeze', t)
    pushPlayers()
    sendSelf(t)
    fire('freeze', origin, ref(t), { on: false })
    return true
  }
  if (frozen.has(t.key)) return false
  if (!position(t.p)) refuse("Can't find where they are.")
  await guarded('freeze', origin, ref(t), { on: true })
  still(t)
  const at = position(t.p)
  if (!at) refuse("Can't find where they are.")
  let held = false
  try {
    held = !!t.p.hold({ owner: HOLD_OWNER, x: at!.x, y: at!.y, z: at!.z, radius: 25, radiusZ: 100, mode: 'clamp' })
  } catch {}
  if (!held) refuse("The game didn't freeze them.")
  frozen.add(t.key)
  logAction(origin, 'freeze', t)
  pushPlayers()
  sendSelf(t)
  fire('freeze', origin, ref(t), { on: true, position: at })
  return true
}

// bring moves t next to dest.
export async function bring(origin: Origin, t: Online, dest: Online) {
  need('teleport')
  if (t.key === dest.key) refuse('Pick two different players.')
  sameArea(dest, t)
  const at = position(dest.p)
  if (!at) refuse(origin.source === 'menu' && origin.admin.key === dest.key ? "Can't find where you are." : `Can't find where ${dest.name} is.`)
  const aim = { x: at!.x + 80, y: at!.y, z: at!.z + 50 }
  await guarded('bring', origin, ref(t), { to: ref(dest), position: aim })
  still(t)
  still(dest)
  await teleport(t.p, aim.x, aim.y, aim.z, true)
  setWorld(t.p, dest.p.virtualWorld)
  logAction(origin, 'bring', t, origin.source === 'menu' && origin.admin.key === dest.key ? undefined : `to ${dest.name}`)
  fire('bring', origin, ref(t), { to: ref(dest), position: landed(t.p, aim) })
}

export const POS_LIMIT = { xy: 1e8, z: 1e7 }
const finite = (v: unknown, lim: number) => typeof v === 'number' && Number.isFinite(v) && Math.abs(v) <= lim

// teleportTo puts a player at an exact position (scripts only; the menu has go to, bring and the waypoint).
export async function teleportTo(origin: Origin, t: Online, x: unknown, y: unknown, z: unknown) {
  need('teleport')
  if (!finite(x, POS_LIMIT.xy) || !finite(y, POS_LIMIT.xy) || !finite(z, POS_LIMIT.z)) refuse('Use numbers for x, y and z.')
  const aim = { x: x as number, y: y as number, z: z as number }
  await guarded('teleport', origin, ref(t), { position: aim })
  still(t)
  await teleport(t.p, aim.x, aim.y, aim.z, false)
  logAction(origin, 'teleport', t, `${Math.round(aim.x)}, ${Math.round(aim.y)}, ${Math.round(aim.z)}`)
  fire('teleport', origin, ref(t), { position: landed(t.p, aim) })
}

export async function setWeather(origin: Origin, name: unknown) {
  need('weather')
  const w = WEATHERS.find((x) => x.id === clip(name, 64))
  if (!w) refuse('Pick a weather.')
  await guarded('weather', origin, null, { weather: w!.id, label: w!.label })
  let ok = false
  try {
    ok = World!.setWeather(w!.id) !== false
  } catch {}
  if (!ok) refuse("The game didn't change the weather.")
  logAction(origin, 'weather', null, w!.id)
  fire('weather', origin, null, { weather: w!.id, label: w!.label })
  return w!
}

export async function setTime(origin: Origin, hour: unknown, minute: unknown) {
  need('time')
  const h = Number(hour)
  const m = Number(minute)
  if (!Number.isInteger(h) || h < 0 || h > 23 || !Number.isInteger(m) || m < 0 || m > 59) refuse('Use a time between 00:00 and 23:59.')
  await guarded('time', origin, null, { hour: h, minute: m })
  let ok = false
  try {
    ok = World!.setTime(h, m, 0) !== false
  } catch {}
  if (!ok) refuse("The game didn't change the time.")
  const hhmm = `${String(h).padStart(2, '0')}:${String(m).padStart(2, '0')}`
  logAction(origin, 'time', null, hhmm)
  fire('time', origin, null, { hour: h, minute: m })
  return hhmm
}

export async function setSeason(origin: Origin, season: unknown) {
  need('season')
  const s = typeof season === 'number' || typeof season === 'string' ? SEASONS.find((x) => x.id === Number(season)) : undefined
  if (!s) refuse('Pick a season.')
  await guarded('season', origin, null, { season: s!.id, label: s!.label })
  let ok = false
  try {
    ok = World!.setSeason(s!.id) !== false
  } catch {}
  if (!ok) refuse("The game didn't change the season.")
  logAction(origin, 'season', null, s!.label)
  fire('season', origin, null, { season: s!.id, label: s!.label })
  return s!
}

// --- Through LatchAdmin ---

// viaPanel asks the guards (when the call is an action with an event), then LatchAdmin, which checks the rights
// again and does it. Refuses with LatchAdmin's reason.
async function viaPanel(origin: Origin, op: string, args: Record<string, unknown>, event: string | null, target: PlayerRef | null, fields: Record<string, unknown>) {
  if (event) await guarded(event, origin, target, fields)
  let actor: panel.Actor
  if (origin.source === 'menu') actor = actorOf(origin.admin)
  else if (origin.source === 'script') actor = { script: origin.script }
  else return refuse('Only admins and scripts can do that.')
  const r = await panel.call(op, actor, args)
  if (!r.ok) refuse(r.error || 'LatchAdmin refused that.')
  return (r.data && typeof r.data === 'object' ? r.data : {}) as Loose
}

export async function kick(origin: Origin, t: Online, reason: string) {
  await viaPanel(origin, 'kick', { accountId: t.accountId, reason }, 'kick', ref(t), { reason })
  fire('kick', origin, ref(t), { reason })
}

export async function warn(origin: Origin, target: PlayerRef, reason: string) {
  const d = await viaPanel(origin, 'warn', { accountId: target.accountId, reason }, 'warn', target, { reason })
  fire('warn', origin, target, { reason, warnId: clip(d.warnId, 64) })
  if (d.banned !== true) return { banned: false, until: '' }
  // the server's rule for repeated warnings: LatchAdmin banned them with this one
  const until = clip(d.until, 64)
  const left = Date.parse(until) - Date.now()
  const hours = Number.isFinite(left) ? Math.min(BAN_HOURS_MAX, Math.max(1, Math.round(left / 3600000))) : 0
  fire('ban', origin, target, { reason: clip(d.banReason, 300) || reason, hours, until, banId: clip(d.banId, 64), automatic: true })
  return { banned: true, until }
}

export async function ban(origin: Origin, target: PlayerRef, reason: string, hours: number, idents: Array<{ kind: string; value: string }>) {
  const args = { accountId: target.accountId, name: target.name, reason, hours, idents }
  const d = await viaPanel(origin, 'ban', args, 'ban', target, { reason, hours })
  // an older panel doesn't say when the ban ends: counted from now
  const until = clip(d.until, 64) || (hours > 0 ? new Date(Date.now() + hours * 3600000).toISOString() : '')
  fire('ban', origin, target, { reason, hours, until, banId: clip(d.banId, 64) })
}

export async function unban(origin: Origin, banId: string) {
  const d = await viaPanel(origin, 'unban', { banId }, 'unban', null, { banId })
  const acc = clip(d.accountId, 64).toLowerCase()
  fire('unban', origin, ACCOUNT_RE.test(acc) ? refFor(acc, clip(d.name, LIMITS.name)) : null, { banId })
}

export async function announce(origin: Origin, title: string, text: string) {
  await viaPanel(origin, 'announce', { title, text }, 'announce', null, { title, text })
  fire('announce', origin, null, { title, text })
}

export async function whitelistAdd(origin: Origin, accountId: string, name: string) {
  const target = refFor(accountId, name)
  // an online player's name comes from the game; an offline one's is only a label
  await viaPanel(origin, 'whitelist.add', { accountId, name: target.name }, 'whitelistAdded', target, {})
  fire('whitelistAdded', origin, target)
  return target.name
}

export async function whitelistRemove(origin: Origin, accountId: string) {
  const target = refFor(accountId)
  await viaPanel(origin, 'whitelist.remove', { accountId }, 'whitelistRemoved', target, {})
  fire('whitelistRemoved', origin, target)
}

// aboutReport raises a report's event for the player who sent it: named by LatchAdmin's answer, or known from the
// list the menu loaded.
function aboutReport(event: string, origin: Origin, reportId: string, d: Loose) {
  const r = d.report && typeof d.report === 'object' ? (d.report as Loose) : d
  remember(reportId, r.accountId, r.name)
  if (event === 'reportClaimed' && !newClaim(reportId, r.claimedAt)) return
  const by = reporterOf(reportId)
  fire(event, origin, by ? refFor(by.accountId, by.name) : null, { reportId })
}

// The game refuses a message over 1 MiB, so a long list is cut to what fits: at most `max` rows and `bytes` as JSON.
// LatchAdmin keeps up to 300 reports of up to 4 KB each, which can be more than that.
export const REPORTS_MAX = 200
export const REPORTS_BYTES = 800 * 1024
export const TOO_BIG = 'That answer is too large to show here. Open it in the LatchAdmin panel.'

// Counted the way that gives more, as UTF-8 or as two bytes a character: the game doesn't say which it goes by.
const enc = typeof TextEncoder === 'function' ? new TextEncoder() : null
const jsonBytes = (v: unknown) => {
  const json = JSON.stringify(v) ?? ''
  return enc ? Math.max(enc.encode(json).length, json.length * 2) : json.length * 3
}

function fitting<T>(rows: T[], max: number, bytes: number): T[] {
  const out: T[] = []
  let size = 0
  for (const r of rows) {
    if (out.length >= max) break
    size += jsonBytes(r) + 1
    if (size > bytes) break
    out.push(r)
  }
  return out
}

// --- Operations ---

type Op = (ctx: Ctx) => Promise<Partial<ActResult>> | Partial<ActResult>

function reasonArg(ctx: Ctx): string {
  const reason = clip(ctx.args.reason, LIMITS.reason)
  if (!reason) refuse('Write a reason.')
  return reason
}

function reportArg(ctx: Ctx): string {
  const id = clip(ctx.args.reportId, 64)
  if (!id) refuse('Pick a report.')
  return id
}

const ops: Record<string, Op> = {
  open: (ctx) => {
    if (!menuOpen.has(ctx.o.key)) {
      menuOpen.add(ctx.o.key)
      fire('menuOpened', ctx.origin, ref(ctx.o))
    }
    return { data: menuData(ctx.o, ctx.perms) }
  },
  close: (ctx) => {
    closeMenu(ctx.o, ctx.origin)
    return {}
  },
  players: (ctx) => ({ data: menuData(ctx.o, ctx.perms) }),

  noclip: async (ctx) => {
    const on = ctx.args.on === true
    await setTool(ctx.origin, 'noclip', ctx.o, on)
    return { message: on ? 'Noclip on.' : 'Noclip off.' }
  },
  speed: (ctx) => {
    const v = Number(ctx.args.speed)
    if (!Number.isInteger(v) || v < 1 || v > SPEED_LEVELS) refuse(`Speed goes from 1 to ${SPEED_LEVELS}.`)
    selfOf(ctx.o.key).speed = v
    sendSelf(ctx.o)
    return {}
  },
  godmode: async (ctx) => {
    const on = ctx.args.on === true
    await setTool(ctx.origin, 'godmode', ctx.o, on)
    return { message: on ? 'Godmode on: you take no damage.' : 'Godmode off.' }
  },
  invisible: async (ctx) => {
    const on = ctx.args.on === true
    await setTool(ctx.origin, 'invisible', ctx.o, on)
    return { message: on ? "You're invisible to other players." : "You're visible again." }
  },
  waypoint: async (ctx) => {
    need('waypoint')
    const { x, y, z } = ctx.args
    if (!finite(x, POS_LIMIT.xy) || !finite(y, POS_LIMIT.xy) || !finite(z, POS_LIMIT.z)) refuse('Place a waypoint on the map first.')
    const mark = { x: x as number, y: y as number, z: z as number }
    await guarded('waypoint', ctx.origin, ref(ctx.o), { position: mark })
    // on open ground the waypoint's height is the map model's, near the terrain: start above it and drop to the ground
    const exact = typeof ctx.args.target === 'string' && ctx.args.target !== ''
    await teleport(ctx.p, mark.x, mark.y, mark.z + (exact ? 100 : 1500), true, exact ? 2000 : 20000)
    action(ctx.o, 'waypoint', null, `${Math.round(mark.x)}, ${Math.round(mark.y)}, ${Math.round(mark.z)}`)
    fire('waypoint', ctx.origin, ref(ctx.o), { position: landed(ctx.p, mark) })
    return { message: 'Teleported to your waypoint.' }
  },
  heal: async (ctx) => {
    const t = selfOrTarget(ctx)
    await heal(ctx.origin, t)
    return { message: t === ctx.o ? 'Healed.' : `${t.name} healed.` }
  },
  revive: async (ctx) => {
    const t = selfOrTarget(ctx)
    await revive(ctx.origin, t)
    return { message: t === ctx.o ? 'Revived.' : `${t.name} revived.` }
  },
  goto: async (ctx) => {
    need('teleport')
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    sameArea(ctx.o, t)
    const at = position(t.p)
    if (!at) refuse("Can't find where they are.")
    const aim = { x: at!.x + 80, y: at!.y, z: at!.z + 50 }
    await guarded('goto', ctx.origin, ref(t), { position: aim })
    still(t)
    await teleport(ctx.p, aim.x, aim.y, aim.z, true)
    setWorld(ctx.p, t.p.virtualWorld)
    action(ctx.o, 'goto', t)
    fire('goto', ctx.origin, ref(t), { position: landed(ctx.p, aim) })
    return { message: `You went to ${t.name}.` }
  },
  bring: async (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    await bring(ctx.origin, t, ctx.o)
    return { message: `${t.name} brought to you.` }
  },
  freeze: async (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    const on = ctx.args.on !== false
    await freeze(ctx.origin, t, on)
    return { message: on ? `${t.name} frozen.` : `${t.name} can move again.` }
  },
  weather: async (ctx) => {
    const w = await setWeather(ctx.origin, ctx.args.name)
    return { message: `Weather: ${w.label}.`, data: { world: worldState() } }
  },
  time: async (ctx) => {
    const hhmm = await setTime(ctx.origin, ctx.args.hour, ctx.args.minute)
    return { message: `Time set to ${hhmm}.`, data: { world: worldState() } }
  },
  season: async (ctx) => {
    const s = await setSeason(ctx.origin, ctx.args.season)
    return { message: `Season: ${s.label}.`, data: { world: worldState() } }
  },

  // --- through LatchAdmin ---
  announce: async (ctx) => {
    const title = clip(ctx.args.title, LIMITS.title)
    const text = clip(ctx.args.text, LIMITS.text)
    if (!title && !text) refuse('Write a title or a message.')
    await announce(ctx.origin, title, text)
    return { message: 'Announcement sent.' }
  },
  kick: async (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    await kick(ctx.origin, t, reasonArg(ctx))
    return { message: `${t.name} kicked.` }
  },
  warn: async (ctx) => {
    const t = onlineTarget(ctx)
    const r = await warn(ctx.origin, ref(t), reasonArg(ctx))
    if (r.banned) return { message: `${t.name} warned, and banned by this server's rule for repeated warnings.`, data: r }
    return { message: `${t.name} warned.` }
  },
  ban: async (ctx) => {
    const t = onlineTarget(ctx)
    notSelf(ctx, t)
    const reason = reasonArg(ctx)
    const hours = Number(ctx.args.hours)
    if (!Number.isInteger(hours) || hours < 0 || hours > BAN_HOURS_MAX) refuse('Pick a ban length.')
    await ban(ctx.origin, ref(t), reason, hours, banIdents(ctx.args.idents))
    return { message: `${t.name} banned.` }
  },
  unban: async (ctx) => {
    const banId = clip(ctx.args.banId, 64)
    if (!banId) refuse('Pick a ban.')
    await unban(ctx.origin, banId)
    return { message: 'Ban lifted.' }
  },
  'whitelist.set': async (ctx) => {
    const mode = ctx.args.mode
    if (mode !== 'everyone' && mode !== 'admins' && mode !== 'whitelist') refuse('Pick who can join.')
    await viaPanel(ctx.origin, 'whitelist.set', { mode }, null, null, {})
    return { message: mode === 'everyone' ? 'Everyone can join.' : mode === 'admins' ? 'Only admins can join.' : 'Only the whitelist and admins can join.' }
  },
  'whitelist.add': async (ctx) => {
    const name = await whitelistAdd(ctx.origin, accountArg(ctx), clip(ctx.args.name, LIMITS.name))
    return { message: `${name || 'Player'} added to the whitelist.` }
  },
  'whitelist.remove': async (ctx) => {
    await whitelistRemove(ctx.origin, accountArg(ctx))
    return { message: 'Removed from the whitelist.' }
  },
  'request.approve': async (ctx) => {
    const id = accountArg(ctx)
    const target = refFor(id)
    await viaPanel(ctx.origin, 'request.approve', { accountId: id }, 'requestApproved', target, {})
    fire('requestApproved', ctx.origin, target)
    return { message: 'Request approved.' }
  },
  'request.deny': async (ctx) => {
    await viaPanel(ctx.origin, 'request.deny', { accountId: accountArg(ctx) }, null, null, {})
    return { message: 'Request denied.' }
  },
  reports: async (ctx) => {
    const status = ctx.args.status === 'open' || ctx.args.status === 'closed' ? ctx.args.status : 'all'
    const d = await viaPanel(ctx.origin, 'reports', { status }, null, null, {})
    const rows = (Array.isArray(d) ? d : Array.isArray(d.reports) ? d.reports : []) as Loose[]
    for (const r of rows) {
      if (!r || typeof r !== 'object') continue
      remember(r.id, r.accountId, r.name)
      if (typeof r.id === 'string') newClaim(r.id, r.claimedAt)
    }
    // LatchAdmin lists the ones to handle first, newest first, then the closed ones: what doesn't fit is the oldest
    const reports = fitting(rows, REPORTS_MAX, REPORTS_BYTES)
    return { data: { reports, more: rows.length - reports.length } }
  },
  'report.claim': async (ctx) => {
    const reportId = reportArg(ctx)
    aboutReport('reportClaimed', ctx.origin, reportId, await viaPanel(ctx.origin, 'report.claim', { reportId }, null, null, {}))
    return { message: 'The report is yours.' }
  },
  'report.close': async (ctx) => {
    const reportId = reportArg(ctx)
    const outcome = clip(ctx.args.outcome, LIMITS.outcome)
    aboutReport('reportClosed', ctx.origin, reportId, await viaPanel(ctx.origin, 'report.close', { reportId, outcome }, null, null, {}))
    return { message: 'Report closed.' }
  },
  'report.reopen': async (ctx) => {
    await viaPanel(ctx.origin, 'report.reopen', { reportId: reportArg(ctx) }, null, null, {})
    return { message: 'Report opened again.' }
  },
  'note.add': async (ctx) => {
    const text = clip(ctx.args.text, LIMITS.note)
    if (!text) refuse('Write a note.')
    return { message: 'Note added.', data: await viaPanel(ctx.origin, 'note.add', { accountId: accountArg(ctx), text }, null, null, {}) }
  },
  'note.remove': async (ctx) => {
    const noteId = clip(ctx.args.noteId, 64)
    if (!noteId) refuse('Pick a note.')
    await viaPanel(ctx.origin, 'note.remove', { noteId }, null, null, {})
    return { message: 'Note deleted.' }
  },
  lists: async (ctx) => ({ data: await viaPanel(ctx.origin, 'lists', {}, null, null, {}) }),
  history: async (ctx) => ({ data: await viaPanel(ctx.origin, 'history', { accountId: accountArg(ctx) }, null, null, {}) }),
}

export async function handle(p: GamePlayer, raw: unknown) {
  const msg = parse<ActRequest>(raw)
  if (!msg || typeof msg !== 'object' || typeof msg.op !== 'string' || typeof msg.req !== 'number') return
  const reply = (r: Partial<ActResult>) => {
    if (emit(p, NET.result, { req: msg.req, ok: false, ...r })) return
    // the game didn't take the answer (too large, most likely): the menu hears that instead of waiting for nothing
    log(`The answer to ${msg.op} couldn't be sent to ${o?.name ?? 'a player'}.`)
    emit(p, NET.result, { req: msg.req, ok: false, error: TOO_BIG })
  }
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
    const r = await op({ o, p, perms: a.perms, args, origin: { source: 'menu', admin: o } })
    reply({ ...r, ok: true })
  } catch (error) {
    if (error instanceof Refusal) return reply({ error: error.message })
    log(`Admin action ${msg.op} failed: ${String(error)}`)
    reply({ error: "That didn't work." })
  }
}
