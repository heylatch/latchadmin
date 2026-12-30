// latchadmin (server): LatchAdmin's own resource. It shows the panel's notices, keeps the whitelist and bans at the
// door, reports who comes and goes, and runs the in-game admin menu for panel users who linked their game account.
// Installed and updated by LatchAdmin; edits here are overwritten. https://github.com/heylatch/latchadmin
import { BAN_HOURS_MAX, NET, RESOURCE, clip, fill, parse, type WarnCard } from '../shared/protocol'
import * as api from './api'
import { dropGuardsOf, fire, ref, type Origin, type PlayerRef } from './events'
import { Events, accountOf, caps, game, log, nameOf, playerKey, players, tell, type GamePlayer, type Loose } from './game'
import * as gate from './gate'
import { allow, dropSelfTools, forget, handle, pushPlayers, refFor, sendSelf, unfreeze } from './menu'
import * as panel from './panel'
import * as queue from './queue'
import * as reports from './reports'
import { closeMenu, deliverWarns, frozen, menuOpen, online, pendingWarns, reconcile, reportRow, selfOf, sendMe, shownWarns, track, untrack } from './state'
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
  // events: restart warnings, and announcements written in the panel (the menu's and scripts' raised theirs already)
  if (notice.kind === 'restart') {
    const seconds = Number(notice.seconds)
    fire('restartWarning', { source: 'panel' }, null, { seconds: Number.isFinite(seconds) ? seconds : 0, title: clip(notice.title, 200), text: clip(notice.text, 500) })
  } else if (notice.kind === 'announce' && notice.source === 'panel') {
    fire('announce', panelOrigin(notice.by), null, { title: clip(notice.title, 200), text: clip(notice.text, 500) })
  }
}

const panelOrigin = (by: unknown): Origin => {
  const user = clip(by, 64)
  return user ? { source: 'panel', user } : { source: 'panel' }
}

// --- Commands from LatchAdmin ---

function command(c: Loose) {
  if (!c || typeof c !== 'object') return
  const accountId = clip(c.accountId, 64).toLowerCase()
  if (!accountId) return
  // Kicks and warnings the menu or a script asked for raised their events when LatchAdmin took them; only the ones
  // from the panel itself raise theirs here.
  const fromPanel = c.source === 'panel'
  if (c.type === 'kick') {
    // one event, even when a dropped connection still lingers next to the new one
    let raised = false
    for (const p of players() ?? []) {
      if (accountOf(p) !== accountId) continue
      const o = online.get(playerKey(p))
      const target: PlayerRef = o ? ref(o) : { player: p, playerId: typeof p.id === 'number' ? p.id : null, accountId, name: nameOf(p) }
      try {
        p.kick(clip(c.reason, 400) || undefined)
      } catch {}
      if (!fromPanel || raised) continue
      raised = true
      const b = c.ban && typeof c.ban === 'object' ? (c.ban as Loose) : null
      if (b) {
        const hours = Number(b.hours)
        fire('ban', panelOrigin(c.by), target, {
          reason: clip(b.reason, 300),
          hours: Number.isInteger(hours) && hours >= 0 && hours <= BAN_HOURS_MAX ? hours : 0,
          until: clip(b.until, 64),
          banId: clip(b.id, 64),
          ...(b.auto === true ? { automatic: true } : {}),
        })
      } else fire('kick', panelOrigin(c.by), target, { reason: clip(c.why, 400) || clip(c.reason, 400) })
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
    if (fromPanel) fire('warn', panelOrigin(c.by), refFor(accountId), { reason: card.reason, warnId: card.warnId })
    return
  }
  if (c.type === 'tell') {
    // a line for one player, such as "your report was closed"; nothing happens when they're gone
    const line = clip(c.text, 400)
    if (line) for (const o of online.values()) if (o.accountId === accountId) tell(o.p, line)
    const reportId = clip(c.reportId, 64)
    if (fromPanel && reportId && (c.event === 'claimed' || c.event === 'closed'))
      fire(c.event === 'claimed' ? 'reportClaimed' : 'reportClosed', panelOrigin(c.by), refFor(accountId), { reportId })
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

// joined: the game says a player is in. Their entry may exist already (a snapshot, their client's hello or their world
// load can come first), so what a join does goes by the entry's own mark, not by who made it.
function joined(p: GamePlayer) {
  if (!p) return
  const { entry } = track(p)
  // they hold a real slot now, whatever else happened before: the queue's hold for them ends
  queue.arrived(entry.accountId)
  if (entry.joined) return
  entry.joined = true
  if (entry.accountId) panel.report({ type: 'join', ...reportRow(entry) })
  const a = entry.accountId && !panel.off ? sync.admin(entry.accountId) : null
  if (a) fire('adminJoined', { source: 'game' }, ref(entry), { user: a.user, perms: [...a.perms] })
  helloIfChanged()
  snapshotSoon()
  pushSoon()
}

// clientUp sends a player's client everything it needs: admin or not, waiting warnings, and tools or a freeze switched
// on before it could listen.
function clientUp(p: GamePlayer) {
  if (!p) return
  const { entry } = track(p)
  entry.ready = true
  sendMe(entry, true)
  deliverWarns(entry)
  const s = selfOf(entry.key)
  if (s.noclip || s.godmode || s.invisible || frozen.has(entry.key)) sendSelf(entry)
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
  // LatchAdmin starts over with an empty line on every hello
  queue.again()
}
const helloIfChanged = () => hello(false)

// --- Sync: tell each player what changed for them ---

function afterSync() {
  for (const o of online.values()) {
    const a = sync.admin(o.accountId)
    if (!a || !(a.perms.includes('ingame.self') || a.perms.includes('ingame.players'))) {
      const s = selfOf(o.key)
      // what a script switched on stays: the script decides about it
      if (s.noclip || s.godmode || s.invisible) dropSelfTools(o, true, true)
    }
    sendMe(o)
  }
  queue.refresh()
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

// --- Chat: /latchadmin link CODE, and the players' report command ---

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
  const now = online.get(playerKey(p))
  if (now) fire('linked', { source: 'game' }, ref(now), { user })
  const key = sync.current?.menuKey ?? 'F10'
  tell(p, `Linked to the LatchAdmin user ${user || 'you'}. ${key} opens the admin menu in a few seconds.`)
}

function chatCommand(p: GamePlayer, message: unknown, command: unknown, args: unknown) {
  const cmd = String(command ?? '')
    .replace(/^\//, '')
    .toLowerCase()
  if (reports.isCommand(cmd)) return void reports.report(p, message, args).catch((error) => log(`A report failed: ${String(error)}`))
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
  queue.release()
  for (const o of online.values()) {
    try {
      dropSelfTools(o, false)
    } catch {}
    if (frozen.has(o.key) && unfreeze(o)) sendSelf(o)
    // the menu can't be used any more: LatchAdmin turned the resource off, or the resource stops
    closeMenu(o, { source: panel.off ? 'panel' : 'game' })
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
  // Exports for anti-cheats and other resources (Imports.get('latchadmin')); see api.ts and docs/scripting.md. Queries
  // work even when LatchAdmin didn't start the server; actions don't.
  api.register(VERSION)

  if (!panel.started) {
    log('Not started by LatchAdmin; notices, the admin menu and the whitelist are off.')
    return
  }

  gate.install()
  // Arcane MP raises both the new and the deprecated names; track() and untrack() make the second one a no-op.
  for (const e of ['playerConnected', 'playerConnect']) on(e, (p) => joined(p as GamePlayer))
  for (const e of ['playerDisconnected', 'playerDisconnect']) on(e, (p) => left(p as GamePlayer))
  // On Arcane MP the client script starts before the connection is up, so its hello can be lost. worldReady comes later,
  // on every world load. Hello still covers a resource restart, when no player's world loads.
  on('worldReady', (p) => clientUp(p as GamePlayer))
  on('chatCommand', (p, message, command, args) => chatCommand(p as GamePlayer, message, command, args))
  on('resourceStop', (name) => {
    if (!name || name === RESOURCE) cleanup()
    else if (typeof name === 'string') dropGuardsOf(name)
  })

  onClient(NET.hello, (p) => {
    if (!allow(`${playerKey(p)}:hello`, 3, 0.5)) return
    clientUp(p)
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
    fire('warnAcknowledged', { source: 'game' }, ref(o), { warnId })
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

// What the Node harness reaches into (src/server/test.ts). Nothing in the resource that ships calls this, so the build
// leaves it out of dist/server.js, together with everything only the harness uses.
export const internals = () => ({ show, command, sync, online, cleanup, panel, forget, api, queue, reports })
