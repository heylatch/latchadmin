// latchadmin (server): LatchAdmin's own resource. It shows the panel's notices, keeps the whitelist and bans at the
// door, reports who comes and goes, and runs the in-game admin menu for panel users who linked their game account.
// Installed and updated by LatchAdmin; edits here are overwritten. https://github.com/heylatch/latchadmin
import { NET, RESOURCE, clip, fill, parse, type WarnCard } from '../shared/protocol'
import { Chat, Events, Exports, accountOf, caps, emit, game, has, log, playerKey, players, type GamePlayer, type Loose } from './game'
import * as gate from './gate'
import { allow, dropSelfTools, forget, handle, pushPlayers, unfreeze } from './menu'
import * as panel from './panel'
import { deliverWarns, frozen, menuOpen, online, pendingWarns, reconcile, reportRow, selfOf, sendMe, shownWarns, track, untrack } from './state'
import * as sync from './sync'

declare const __VERSION__: string
const VERSION = typeof __VERSION__ === 'string' ? __VERSION__ : '0.0.0'

// --- Notices (unchanged from 1.x: a JSON string to every client) ---

// broadcast hands the notice to every player and returns how many got it, or null when the game can't say.
function broadcast(notice: unknown): number | null {
  const payload = JSON.stringify(notice)
  const all = players()
  if (Events && typeof Events.emitAllClients === 'function') {
    try {
      Events.emitAllClients(NET.notice, payload)
      return all ? all.length : null
    } catch {}
  }
  let count = 0
  for (const p of all ?? []) {
    try {
      p.emit(NET.notice, payload)
      count++
    } catch {}
  }
  return count
}

function show(notice: Loose) {
  const what = notice && notice.kind === 'restart' ? 'Restart warning' : 'Announcement'
  const count = broadcast(notice)
  if (count === null) log(`${what} sent to all players`)
  else log(`${what} shown to ${count} player${count === 1 ? '' : 's'}`)
}

// --- Commands from LatchAdmin ---

function command(c: Loose) {
  if (!c || typeof c !== 'object') return
  const accountId = clip(c.accountId, 64).toLowerCase()
  if (!accountId) return
  if (c.type === 'kick') {
    for (const p of players() ?? []) {
      if (accountOf(p) !== accountId) continue
      try {
        p.kick(clip(c.reason, 400) || undefined)
      } catch {}
    }
    return
  }
  if (c.type === 'warn') {
    const card: WarnCard = {
      warnId: clip(c.warnId, 64),
      label: sync.text('warnLabel'),
      title: fill(sync.text('warnFrom'), { by: clip(c.by, 64) || 'LatchAdmin' }),
      reason: clip(c.reason, 400),
      ack: sync.text('warnAck'),
    }
    if (!card.warnId) return
    const list = pendingWarns.get(accountId) ?? []
    list.push(card)
    pendingWarns.set(accountId, list.slice(-5))
    for (const o of online.values()) if (o.accountId === accountId) deliverWarns(o)
  }
}

// --- Players: join, leave, snapshots ---

let snapshotTimer: ReturnType<typeof setTimeout> | null = null
function snapshotSoon(ms = 2000) {
  if (snapshotTimer) return
  snapshotTimer = setTimeout(() => {
    snapshotTimer = null
    snapshot()
  }, ms)
}
function snapshot() {
  reconcile()
  panel.report({ type: 'players', players: [...online.values()].filter((o) => o.accountId).map(reportRow) })
}

let pushTimer: ReturnType<typeof setTimeout> | null = null
function pushSoon() {
  if (pushTimer) return
  pushTimer = setTimeout(() => {
    pushTimer = null
    pushPlayers()
  }, 500)
}

function joined(p: GamePlayer) {
  if (!p) return
  const { entry, added } = track(p)
  if (!added) return
  if (entry.accountId) panel.report({ type: 'join', ...reportRow(entry) })
  helloIfChanged()
  snapshotSoon()
  pushSoon()
}

function left(p: GamePlayer) {
  if (!p) return
  const entry = untrack(p)
  if (!entry) return
  forget(entry.key)
  if (entry.accountId) panel.report({ type: 'leave', ...reportRow(entry) })
  snapshotSoon()
  pushSoon()
}

// --- Hello: what this game offers, again whenever it changes or LatchAdmin was away ---

let helloSent = ''
function hello(force = false) {
  const c = caps()
  const key = JSON.stringify(c)
  if (!force && key === helloSent) return
  helloSent = key
  panel.report({ type: 'hello', game, version: VERSION, caps: c })
}
const helloIfChanged = () => hello(false)

// --- Sync: tell each player what changed for them ---

function afterSync() {
  for (const o of online.values()) {
    const a = sync.admin(o.accountId)
    if (!a || !(a.perms.includes('ingame.self') || a.perms.includes('ingame.players'))) {
      const s = selfOf(o.key)
      if (s.noclip || s.godmode || s.invisible) dropSelfTools(o)
    }
    sendMe(o)
  }
  pushSoon()
}

function poll() {
  void panel.pollLoop(
    () => sync.current?.rev ?? '',
    (body) => {
      if (body.sync !== undefined && body.sync !== null && sync.apply(body.sync)) afterSync()
      for (const c of Array.isArray(body.commands) ? body.commands : []) {
        try {
          command(c as Loose)
        } catch {}
      }
      for (const n of Array.isArray(body.notices) ? body.notices : []) {
        try {
          if (n && typeof n === 'object') show(n as Loose)
        } catch {}
      }
    },
    () => {
      hello(true)
      snapshot()
    },
  )
}

// --- Chat: /latchadmin link CODE ---

function tell(p: GamePlayer, textLine: string) {
  try {
    if (has(p, 'sendChat')) return p.sendChat(textLine)
    if (Chat && typeof Chat.sendToPlayer === 'function') return Chat.sendToPlayer(p, textLine)
  } catch {}
  emit(p, NET.result, { req: 0, ok: true, message: textLine })
}

const CODE_RE = /^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{6}$/

async function link(p: GamePlayer, rawCode: unknown) {
  const accountId = accountOf(p)
  if (!accountId) return tell(p, "This game didn't give your account an id, so it can't be linked.")
  if (!panel.started || panel.off) return tell(p, "LatchAdmin isn't running this server's admin menu.")
  // by account, not by the game's player id: reconnecting doesn't give new tries (LatchAdmin limits them too)
  if (!allow(`link:${accountId}`, 5, 5 / 600)) return tell(p, 'Too many tries. Wait a few minutes.')
  const code = clip(rawCode, 16).toUpperCase()
  if (!CODE_RE.test(code)) return tell(p, 'Use /latchadmin link CODE with the 6-character code from your LatchAdmin account page.')
  const o = online.get(playerKey(p))
  const r = await panel.call('link', { accountId, name: o?.name ?? '' }, { code })
  if (!r.ok) return tell(p, r.error || "That code didn't work. Make a new one on your LatchAdmin account page.")
  const user = clip((r.data as Loose | undefined)?.user, 64)
  const key = sync.current?.menuKey ?? 'F10'
  tell(p, `Linked to the LatchAdmin user ${user || 'you'}. ${key} opens the admin menu in a few seconds.`)
}

function chatCommand(p: GamePlayer, message: unknown, command: unknown, args: unknown) {
  const cmd = String(command ?? '')
    .replace(/^\//, '')
    .toLowerCase()
  if (cmd !== RESOURCE) return
  let list = Array.isArray(args) ? args.map((a) => String(a)) : []
  if (!list.length && typeof message === 'string') list = message.trim().split(/\s+/).slice(1)
  if ((list[0] ?? '').toLowerCase() === 'link') return void link(p, list[1])
  tell(p, 'Use /latchadmin link CODE with the code from your LatchAdmin account page.')
}

// --- Cleanup when the resource stops: nothing it switched on may stay on ---

let stopped = false
function cleanup() {
  if (stopped) return
  stopped = true
  for (const o of online.values()) {
    try {
      dropSelfTools(o, false)
    } catch {}
    if (frozen.has(o.key)) unfreeze(o)
  }
  menuOpen.clear()
}

// --- Start ---

function on(event: string, fn: (...args: unknown[]) => unknown) {
  try {
    if (Events && typeof Events.on === 'function') Events.on(event, fn)
  } catch {}
}
function onClient(event: string, fn: (p: GamePlayer, payload: unknown) => unknown) {
  try {
    if (Events && typeof Events.onClient === 'function')
      Events.onClient(event, (p: GamePlayer, payload: unknown) => {
        try {
          return fn(p, payload)
        } catch (error) {
          log(`${event} failed: ${String(error)}`)
        }
      })
  } catch {}
}

function start() {
  // Exports for anti-cheats and other resources, each taking a player (or a player id):
  //   isNoclip(player): true while this resource has the player in noclip (flying through walls, moved by the client
  //     every tick). Only admins with ingame.self can turn it on, so movement checks can skip them while it's true.
  //   isAdmin(player): true when the player's game account is linked to a LatchAdmin user with at least one in-game
  //     power on this server (ingame.self, ingame.players or ingame.world): noclip, godmode, invisibility, teleports,
  //     freezing, weather. Users who can only moderate (players.*) or announce don't count: nothing they do moves them
  //     or changes the world. False before the first sync and after LatchAdmin turned the resource off.
  const keyOf = (p: unknown) => (typeof p === 'number' ? String(p) : playerKey(p))
  try {
    if (Exports && typeof Exports.register === 'function') {
      Exports.register('isNoclip', (p: unknown) => !!online.get(keyOf(p)) && selfOf(keyOf(p)).noclip)
      Exports.register('isAdmin', (p: unknown) => {
        const o = online.get(keyOf(p))
        const a = o && !panel.off ? sync.admin(o.accountId) : null
        return !!a && a.perms.some((perm) => perm.startsWith('ingame.'))
      })
    }
  } catch {}

  if (!panel.started) {
    log('Not started by LatchAdmin; notices, the admin menu and the whitelist are off.')
    return
  }

  gate.install()
  // Arcane MP raises both the new and the deprecated names; track() and untrack() make the second one a no-op.
  for (const e of ['playerConnected', 'playerConnect']) on(e, (p) => joined(p as GamePlayer))
  for (const e of ['playerDisconnected', 'playerDisconnect']) on(e, (p) => left(p as GamePlayer))
  on('chatCommand', (p, message, command, args) => chatCommand(p as GamePlayer, message, command, args))
  on('resourceStop', (name) => {
    if (!name || name === RESOURCE) cleanup()
  })

  onClient(NET.hello, (p) => {
    if (!allow(`${playerKey(p)}:hello`, 3, 0.5)) return
    const { entry } = track(p)
    entry.ready = true
    sendMe(entry, true)
    deliverWarns(entry)
  })
  onClient(NET.act, (p, payload) => handle(p, payload))
  onClient(NET.warnSeen, (p, payload) => {
    const o = online.get(playerKey(p))
    const msg = parse<{ warnId?: unknown }>(payload)
    const warnId = clip(msg?.warnId, 64)
    if (!o || !o.accountId || !warnId) return
    // only a warning this player was shown can be marked seen
    if (!shownWarns.get(o.accountId)?.delete(warnId)) return
    panel.report({ type: 'warnSeen', warnId, accountId: o.accountId })
  })

  panel.onOff(() => {
    cleanup()
    for (const o of online.values()) sendMe(o)
  })

  reconcile()
  hello(true)
  snapshot()
  setInterval(() => {
    snapshot()
    helloIfChanged()
  }, 60000)
  poll()
}

try {
  start()
} catch (error) {
  log(`latchadmin failed to start: ${String(error)}`)
}

// Test hook for the Node harness only (internal/bridge/testdata); never set in a game.
if ((globalThis as Loose).__latchadminTest === true) (globalThis as Loose).__latchadmin = { show, command, sync, online, cleanup, panel, forget }
