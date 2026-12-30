// latchadmin (client): one web view for the notice stack, the warning card and the admin menu; the menu key; noclip
// flight. Since Arcane MP 1.7 a client script that throws drops the player, so every entry point is caught, and every
// game call is checked first (Kingdoms Connected and Mafia 2 Online have other client APIs).
// The menu here is only what the player sees: the server checks every request again.
import {
  CLIENT_EVENTS,
  FROM_SERVER_MAX,
  NET,
  PAGE,
  RESOURCE,
  SPEED_LEVELS,
  parse,
  type ActResult,
  type Alert,
  type Caps,
  type ClientCaps,
  type MePayload,
  type MenuData,
  type Notice,
  type PageState,
  type Perm,
  type SelfState,
  type WarnCard,
} from '../shared/protocol'

// eslint-disable-next-line @typescript-eslint/no-explicit-any
type Loose = Record<string, any>
const G = globalThis as unknown as Loose

const PAGE_URL = `fw://resources/${RESOURCE}/web/index.html`
const NO_CAPS: Caps = {
  connecting: false,
  kick: false,
  teleport: false,
  godmode: false,
  noclip: false,
  freeze: false,
  invisible: false,
  heal: false,
  revive: false,
  weather: false,
  time: false,
  season: false,
  waypoint: false,
  menu: false,
}

const log = (text: string) => {
  try {
    console.log(`[${RESOURCE}] ${text}`)
  } catch {}
}
function step(name: string, work: () => void) {
  try {
    work()
  } catch (error) {
    log(`${name} failed: ${String(error)}`)
  }
}
const fn = (obj: unknown, method: string) => {
  try {
    return !!obj && typeof (obj as Loose)[method] === 'function'
  } catch {
    return false
  }
}
// what the server sends: a full player list or a long whitelist is far bigger than anything a client sends
const fromServer = <T,>(raw: unknown) => parse<T>(raw, FROM_SERVER_MAX)
const toServer = (event: string, payload: unknown) => step('send', () => G.Events.emitServer(event, JSON.stringify(payload)))

// local raises an event for the other client scripts on this client (Events.on), never over the network. A listener
// that fails is logged; it can't break this script.
function local(event: string, payload: unknown) {
  try {
    if (!fn(G.Events, 'emit')) return
    const r = G.Events.emit(event, payload)
    if (r && typeof r.then === 'function') r.then(undefined, (error: unknown) => log(`A listener of ${event} failed: ${String(error)}`))
  } catch (error) {
    log(`A listener of ${event} failed: ${String(error)}`)
  }
}

const clientCaps: ClientCaps = {
  view: fn(G.Web, 'createView'),
  noclip: fn(G.LocalPlayer, 'getPosition') && fn(G.LocalPlayer, 'setPosition') && fn(G.LocalPlayer, 'setCollision') && fn(G.Key, 'isDown'),
  waypoint: fn(G.Blips, 'waypoint'),
}

// --- State ---

let me: MePayload = { admin: false }
let open = false
let myAccount = ''
const state: PageState = {
  open: false,
  user: '',
  perms: [],
  caps: NO_CAPS,
  client: clientCaps,
  keys: { menu: 'F10', close: 'Esc' },
  players: [],
  self: { noclip: false, godmode: false, invisible: false, speed: Math.ceil(SPEED_LEVELS / 2) },
  world: null,
  reports: { on: false, command: 'report' },
  presets: [],
  me: '',
}
// warning cards sent to the page (with their text, for when the page can't show them), and the ones it has drawn: only
// a drawn card holds the controls, so a page that never loads can't leave the player stuck
const cards = new Map<string, string>()
const drawn = new Set<string>()

// --- The view: created on first need, shown while anything is on it ---

let view = -1 // -1 not made yet, -2 this client can't make one
let pageReady = false
const backlog: Array<[string, unknown]> = []
// warning cards wait for the page apart from the rest, so a burst of notices can't push one out
const warnBacklog: WarnCard[] = []
// a page that isn't up this long after a warning came: the game's own notification carries the text instead
const PAGE_WAIT_MS = 15000
// and one that isn't up this long after the menu key: the menu closes again, with a notification
const MENU_WAIT_MS = 5000
// What the page was sent to put on screen (notices, warnings, alerts, toasts), counted. The page counts what it got and
// says so with its "idle", so an idle from before the newest one arrived doesn't hide the view under it.
const CONTENT: readonly string[] = [PAGE.notice, PAGE.warn, PAGE.alert, PAGE.toast]
let contentSent = 0

function ensureView(): boolean {
  if (view >= 0) return true
  if (view === -2 || !clientCaps.view) return false
  try {
    view = G.Web.createView(PAGE_URL, { visible: false, focus: false, zIndex: 900 })
  } catch (error) {
    log(`Can't open the page: ${String(error)}`)
    view = -2
    return false
  }
  if (typeof view !== 'number' || view < 0) {
    view = -2
    return false
  }
  pageReady = false
  step('page events', () => G.Web.on(view, PAGE.action, (raw: unknown) => step('page action', () => onPage(parse(raw)))))
  return true
}

function showView() {
  if (ensureView()) step('show view', () => G.Web.showView(view))
}

function toPage(event: string, payload: unknown) {
  if (!ensureView()) return
  if (!pageReady) {
    if (event === PAGE.warn) {
      warnBacklog.push(payload as WarnCard)
      if (warnBacklog.length > 20) warnBacklog.shift()
      return
    }
    backlog.push([event, payload])
    // a page that never loads mustn't collect them forever
    if (backlog.length > 20) backlog.shift()
    return
  }
  step('page emit', () => {
    G.Web.emit(view, event, payload)
    if (CONTENT.includes(event)) contentSent++
  })
}

const notify = (text: string) => step('notify', () => fn(G.Game, 'notify') && G.Game.notify(text))

const push = () => {
  state.open = open
  if (view >= 0) toPage(PAGE.state, state)
}

// --- Cursor and controls: exactly one lockControls(true) per lockControls(false) ---

let locked = false
let menuRelease: ReturnType<typeof setTimeout> | null = null

// The menu holds them only once the page is up, a warning only once its card is drawn: whatever goes wrong with the
// page, the player is never left with held controls and nothing on screen.
function updateFocus() {
  const want = view >= 0 && ((open && pageReady) || drawn.size > 0)
  if (want === locked) return
  locked = want
  if (view >= 0) step('focus', () => G.Web.focusView(view, want))
  step('controls', () => G.Game.lockControls(want))
  // the pause menu would open on the same Esc that closes the menu: held while focused, given back a moment later
  if (menuRelease) clearTimeout(menuRelease)
  menuRelease = null
  if (want) step('pause menu', () => fn(G.Game, 'setPauseMenuEnabled') && G.Game.setPauseMenuEnabled(false))
  else
    menuRelease = setTimeout(() => {
      menuRelease = null
      step('pause menu', () => fn(G.Game, 'setPauseMenuEnabled') && G.Game.setPauseMenuEnabled(true))
    }, 400)
}

// --- Menu ---

// Requests this script makes on its own use reserved negative ids; their answers stay here. The page's requests keep
// the page's own (positive) ids, and only answers to ids the page actually sent go back to it.
const OPEN_REQ = -1
const SPEED_REQ = -2
const CLOSE_REQ = -3
const pageReqs = new Set<number>()

function act(op: string, args: Record<string, unknown> | undefined, id: number) {
  toServer(NET.act, { req: id, op, args })
}

// pageAct sends a request the page made and remembers its id for the answer.
function pageAct(op: string, args: Record<string, unknown>, id: number) {
  pageReqs.add(id)
  // a page that asks and never hears back mustn't grow this forever
  if (pageReqs.size > 200) pageReqs.delete(pageReqs.values().next().value as number)
  act(op, args, id)
}

const CANT_OPEN = '[LatchAdmin] The admin menu could not be opened.'
let menuWait: ReturnType<typeof setTimeout> | null = null

function openMenu() {
  if (!me.admin || open) return
  if (!ensureView()) return notify(CANT_OPEN)
  open = true
  showView()
  updateFocus()
  push()
  act('open', undefined, OPEN_REQ)
  if (pageReady) return
  // the page is still loading: focus and controls wait for its "ready". One that never comes closes the menu again.
  if (menuWait) clearTimeout(menuWait)
  menuWait = setTimeout(
    () =>
      step('menu wait', () => {
        menuWait = null
        if (!open || pageReady) return
        closeMenu()
        notify(CANT_OPEN)
      }),
    MENU_WAIT_MS,
  )
}

function closeMenu() {
  if (!open) return
  open = false
  if (menuWait) clearTimeout(menuWait)
  menuWait = null
  updateFocus()
  push()
  act('close', undefined, CLOSE_REQ)
  // A page that is up says when nothing is left on it. One that isn't can't: the view goes now, unless something else
  // still waits for it.
  if (!pageReady && view >= 0 && cards.size === 0 && !backlog.some(([event]) => CONTENT.includes(event))) step('hide view', () => G.Web.hideView(view))
}

// the same key press can reach both the game binding and the page; the second one is ignored
let toggledAt = 0
function toggle() {
  const now = Date.now()
  if (now - toggledAt < 300) return
  toggledAt = now
  if (open) closeMenu()
  else openMenu()
}

let boundKey = ''
function bindMenuKey(key: string) {
  const k = key.toLowerCase()
  if (k === boundKey || !fn(G.Key, 'bind')) return
  if (boundKey) step('unbind', () => G.Key.unbind(boundKey, 'down', onMenuKey))
  boundKey = k
  step('bind', () => G.Key.bind(k, 'down', onMenuKey))
  let label = key.toUpperCase()
  try {
    label = G.Key.getLabel(k) || label
  } catch {}
  state.keys.menu = label
}
function onMenuKey() {
  if (me.admin) toggle()
}

function onPage(msg: { action?: unknown; payload?: unknown } | undefined) {
  if (!msg || typeof msg.action !== 'string') return
  const p = (msg.payload && typeof msg.payload === 'object' ? msg.payload : {}) as Loose
  switch (msg.action) {
    case 'ready': {
      pageReady = true
      const queued = backlog.splice(0)
      const warns = warnBacklog.splice(0)
      push()
      for (const [event, payload] of queued) toPage(event, payload)
      for (const card of warns) toPage(PAGE.warn, card)
      // a menu opened while the page was loading takes focus and the controls now
      return updateFocus()
    }
    case 'cardShown': {
      // the page drew the card: now it may hold the controls until it's acknowledged
      const warnId = typeof p.warnId === 'string' ? p.warnId : ''
      if (!cards.has(warnId) || drawn.has(warnId)) return
      drawn.add(warnId)
      return updateFocus()
    }
    case 'idle':
      // the page counted less than it was sent: something new is on its way to it, and its next idle follows that
      if (typeof p.seen === 'number' && p.seen < contentSent) return
      if (!open && cards.size === 0 && view >= 0) step('hide view', () => G.Web.hideView(view))
      return
    case 'crashed': {
      // A part of the page failed to draw (the menu, the warning cards, or all of it). What that part held is given
      // back, and what it can't show any more goes to the game's own notifications.
      const part = typeof p.part === 'string' ? p.part : 'page'
      log(`The page failed to draw (${part}): ${String(p.error ?? '').slice(0, 200)}`)
      if (part === 'cards' || part === 'page') {
        for (const text of cards.values()) notify(text)
        cards.clear()
        drawn.clear()
      }
      if (part === 'menu' || part === 'page') {
        const was = open
        closeMenu()
        if (was) notify('[LatchAdmin] The admin menu hit an error and was closed.')
      }
      updateFocus()
      if (part !== 'page') return
      // nothing of the page is left: from here on the game's own notifications carry notices and warnings
      if (view >= 0) step('hide view', () => G.Web.hideView(view))
      view = -2
      return
    }
    case 'close':
      if (Date.now() - toggledAt < 300) return
      toggledAt = Date.now()
      return closeMenu()
    case 'act': {
      if (!open || typeof p.op !== 'string' || typeof p.req !== 'number' || p.req < 1) return
      const args = (p.args && typeof p.args === 'object' ? p.args : {}) as Loose
      if (p.op === 'waypoint') {
        let wp: Loose | null = null
        try {
          wp = clientCaps.waypoint ? G.Blips.waypoint() : null
        } catch {}
        if (!wp) return toPage(PAGE.result, { req: p.req, ok: false, error: 'Place a waypoint on the map first.' })
        return pageAct('waypoint', { x: wp.x, y: wp.y, z: wp.z, target: wp.target ?? null }, p.req)
      }
      return pageAct(p.op, args, p.req)
    }
    case 'warnAck': {
      const warnId = typeof p.warnId === 'string' ? p.warnId : ''
      drawn.delete(warnId)
      if (!cards.delete(warnId)) return
      toServer(NET.warnSeen, { warnId })
      return updateFocus()
    }
  }
}

// --- Noclip: no game API for it; collision off and the position set every tick along the camera ---

const SPEEDS = [300, 600, 1000, 1600, 2400, 3400, 4600, 6200, 8500, 12000] // cm/s per level
const TICK_MS = 15
const TELEPORTED_CM = 1500

let flying = false
let pos: { x: number; y: number; z: number } | null = null
let lastTick = 0
let flight: ReturnType<typeof setInterval> | null = null
let landing: ReturnType<typeof setInterval> | null = null
let landingOn = false

const down = (key: string) => {
  try {
    return !!G.Key.isDown(key)
  } catch {
    return false
  }
}

// local damage immunity: godmode, flying, or still landing after a flight
function applyProtection() {
  const on = state.self.godmode || flying || landingOn
  step('invulnerable', () => fn(G.LocalPlayer?.stateInfo, 'setInvulnerableToDamage') && G.LocalPlayer.stateInfo.setInvulnerableToDamage(on))
}

function view3(): { yaw: number; pitch: number } {
  try {
    const r = G.Camera.capture()?.rotation
    if (r && Number.isFinite(r.yaw)) return { yaw: Number(r.yaw), pitch: Number(r.pitch) || 0 }
  } catch {}
  try {
    const r = G.LocalPlayer.getControlRotation()
    return { yaw: Number(r?.yaw) || 0, pitch: Number(r?.pitch) || 0 }
  } catch {}
  return { yaw: 0, pitch: 0 }
}

function controlsLocked() {
  try {
    return !!G.Game.areControlsLocked()
  } catch {
    return locked
  }
}

function tick() {
  if (!flying || !pos) return
  try {
    const now = Date.now()
    const dt = lastTick ? Math.min(0.05, (now - lastTick) / 1000) : TICK_MS / 1000
    lastTick = now
    // a server teleport (go to, bring, waypoint) moved us: continue from there instead of pulling back
    const actual = G.LocalPlayer.getPosition()
    if (actual && Math.hypot(actual.x - pos.x, actual.y - pos.y, actual.z - pos.z) > TELEPORTED_CM) {
      pos = { x: actual.x, y: actual.y, z: actual.z }
      return
    }
    let x = 0
    let y = 0
    let z = 0
    // with the menu or chat open the keys belong to them; the player still floats in place
    if (!controlsLocked()) {
      const { yaw, pitch } = view3()
      const cy = Math.cos((yaw * Math.PI) / 180)
      const sy = Math.sin((yaw * Math.PI) / 180)
      const cp = Math.cos((pitch * Math.PI) / 180)
      const sp = Math.sin((pitch * Math.PI) / 180)
      // forward follows the camera, pitch included; strafe stays level
      if (down('w')) (x += cy * cp), (y += sy * cp), (z += sp)
      if (down('s')) (x -= cy * cp), (y -= sy * cp), (z -= sp)
      if (down('d')) (x -= sy), (y += cy)
      if (down('a')) (x += sy), (y -= cy)
      if (down('space')) z += 1
      if (down('ctrl')) z -= 1
    }
    const len = Math.hypot(x, y, z)
    if (len > 0) {
      const level = Math.max(1, Math.min(SPEED_LEVELS, state.self.speed))
      const boost = down('shift') ? 3 : down('alt') ? 0.3 : 1
      const d = (SPEEDS[level - 1]! * boost * dt) / len
      pos.x += x * d
      pos.y += y * d
      pos.z += z * d
    }
    if (fn(G.LocalPlayer, 'clearVelocity')) G.LocalPlayer.clearVelocity()
    G.LocalPlayer.setPosition(pos.x, pos.y, pos.z)
  } catch (error) {
    log(`noclip tick failed: ${String(error)}`)
    stopFlight(true)
  }
}

function startFlight() {
  if (flying || !clientCaps.noclip) return
  let p: Loose | null = null
  try {
    p = G.LocalPlayer.getPosition()
  } catch {}
  if (!p) return
  if (landing) clearInterval(landing)
  landing = null
  landingOn = false
  pos = { x: p.x, y: p.y, z: p.z }
  lastTick = 0
  flying = true
  step('collision', () => G.LocalPlayer.setCollision(false))
  step('gravity', () => fn(G.LocalPlayer, 'suspendGravity') && G.LocalPlayer.suspendGravity())
  applyProtection()
  if (flight) clearInterval(flight)
  flight = setInterval(tick, TICK_MS)
}

// land: keep damage off until the player stands still (at most 10 s), so the drop out of a flight can't kill
function stopFlight(land: boolean) {
  const was = flying
  flying = false
  pos = null
  if (flight) clearInterval(flight)
  flight = null
  if (was) {
    // the game measures a fall from where it started: reset it before collision comes back
    step('gravity', () => fn(G.LocalPlayer, 'restoreGravity') && G.LocalPlayer.restoreGravity())
    step('fall', () => fn(G.LocalPlayer, 'resetFall') && G.LocalPlayer.resetFall())
  }
  step('collision', () => fn(G.LocalPlayer, 'setCollision') && G.LocalPlayer.setCollision(true))
  if (!was || !land) return applyProtection()
  landingOn = true
  applyProtection()
  let lastZ: number | null = null
  let still = 0
  let elapsed = 0
  if (landing) clearInterval(landing)
  landing = setInterval(() => {
    elapsed += 100
    let z: number | undefined
    try {
      z = G.LocalPlayer.getPosition()?.z
    } catch {}
    if (z !== undefined) {
      still = lastZ !== null && Math.abs(z - lastZ) < 2 ? still + 1 : 0
      lastZ = z
    }
    if (still >= 5 || elapsed >= 10000) {
      if (landing) clearInterval(landing)
      landing = null
      landingOn = false
      applyProtection()
    }
  }, 100)
}

// mouse wheel while flying: speed level, sent to the server a moment after the last notch
let speedTimer: ReturnType<typeof setTimeout> | null = null
function wheel(delta: number) {
  if (!flying || controlsLocked()) return
  const next = Math.max(1, Math.min(SPEED_LEVELS, state.self.speed + delta))
  if (next === state.self.speed) return
  state.self.speed = next
  push()
  toPage(PAGE.toast, { tone: 'info', text: `Noclip speed ${next}/${SPEED_LEVELS}` })
  if (view >= 0) showView()
  if (speedTimer) clearTimeout(speedTimer)
  speedTimer = setTimeout(() => {
    speedTimer = null
    act('speed', { speed: state.self.speed }, SPEED_REQ)
  }, 400)
}

let frozenNow = false
function applySelf(s: SelfState) {
  const before = state.self
  const { frozen, ...rest } = s
  state.self = { ...state.self, ...rest }
  if (s.noclip && !flying) startFlight()
  else if (!s.noclip && flying) stopFlight(true)
  if (before.godmode !== state.self.godmode) applyProtection()
  push()
  // for other client scripts: what changed for this player
  for (const k of ['godmode', 'noclip', 'invisible'] as const) if (before[k] !== state.self[k]) local(CLIENT_EVENTS[k], { on: state.self[k] })
  if (typeof frozen === 'boolean' && frozen !== frozenNow) {
    frozenNow = frozen
    local(CLIENT_EVENTS.frozen, { on: frozen })
  }
}

// --- Notices and warnings ---

function notice(raw: unknown) {
  // the server sends a JSON string; older bridges and some games hand over an object
  const n = fromServer<Notice>(raw)
  if (!n || typeof n !== 'object') return
  if (!ensureView()) {
    // no web view on this client: the game's own notification, when there is one
    notify(String(n.title || '') + (n.text ? ' - ' + n.text : ''))
    return
  }
  showView()
  toPage(PAGE.notice, n)
}

// alert shows an admin something new (a player report) over the game, with the menu open or not. It only shows the
// view: no focus, no held controls, so it can come in the middle of anything.
function alert(raw: unknown) {
  const a = fromServer<Alert>(raw)
  if (!a || typeof a !== 'object') return
  const card: Alert = { kind: String(a.kind ?? ''), id: String(a.id ?? ''), title: String(a.title ?? ''), text: String(a.text ?? '') }
  if (!card.title && !card.text) return
  if (!ensureView()) {
    notify(card.title + (card.text ? ' - ' + card.text : ''))
    return
  }
  showView()
  toPage(PAGE.alert, card)
}

function warn(raw: unknown) {
  const c = fromServer<WarnCard>(raw)
  if (!c || typeof c.warnId !== 'string' || !c.warnId) return
  local(CLIENT_EVENTS.warned, { warnId: c.warnId, title: String(c.title ?? ''), reason: String(c.reason ?? '') })
  const line = `${String(c.title ?? '')}: ${String(c.reason ?? '')}`
  if (!ensureView()) {
    // without a page the card can't be acknowledged; the text still reaches the player
    notify(line)
    return
  }
  cards.set(c.warnId, line)
  showView()
  toPage(PAGE.warn, c)
  // the controls are held only once the page says it drew the card (cardShown)
  if (!pageReady)
    setTimeout(
      () =>
        step('warn fallback', () => {
          if (pageReady || !cards.has(c.warnId)) return
          notify(line)
        }),
      PAGE_WAIT_MS,
    )
}

// --- Server ---

function onMe(raw: unknown) {
  const m = fromServer<MePayload>(raw)
  if (!m || typeof m !== 'object') return
  me = m
  if (!m.admin) {
    closeMenu()
    state.user = ''
    state.perms = []
    state.caps = NO_CAPS
    state.reports = { on: false, command: 'report' }
    state.presets = []
    if (flying) stopFlight(true)
    return push()
  }
  state.user = typeof m.user === 'string' ? m.user : ''
  state.perms = Array.isArray(m.perms) ? (m.perms as Perm[]) : []
  state.caps = { ...NO_CAPS, ...(m.caps ?? {}) }
  state.reports = m.reports && typeof m.reports === 'object' ? m.reports : { on: false, command: 'report' }
  state.presets = Array.isArray(m.presets) ? m.presets : []
  bindMenuKey(typeof m.menuKey === 'string' && m.menuKey ? m.menuKey : 'F10')
  push()
}

function onData(raw: unknown) {
  const d = fromServer<MenuData>(raw)
  if (!d || typeof d !== 'object') return
  if (Array.isArray(d.players)) state.players = d.players
  if (d.world !== undefined) state.world = d.world
  if (d.self) return applySelf(d.self)
  push()
}

function onResult(raw: unknown) {
  const r = fromServer<ActResult>(raw)
  if (!r || typeof r.req !== 'number') return
  if (r.req === OPEN_REQ) return r.ok ? onData(r.data) : toPage(PAGE.toast, { tone: 'error', text: r.error || "The menu couldn't load." })
  if (r.req === SPEED_REQ || r.req === CLOSE_REQ) return
  if (r.req === 0) {
    // a message for the player outside any request (the link command on a game without chat lines)
    if (view >= 0 || ensureView()) {
      showView()
      toPage(PAGE.toast, { tone: r.ok ? 'success' : 'error', text: String(r.message || r.error || '') })
    } else notify(String(r.message || r.error || ''))
    return
  }
  // only an answer to something the page asked goes to the page
  if (r.req < 0 || !pageReqs.delete(r.req)) return
  const data = r.data as Loose | undefined
  if (r.ok && data && typeof data === 'object' && data.world) state.world = data.world
  toPage(PAGE.result, r)
}

function main() {
  try {
    myAccount = String(G.LocalPlayer?.accountId ?? '')
  } catch {}
  state.me = myAccount
  const on = (event: string, handler: (raw: unknown) => void) =>
    step(`listen ${event}`, () =>
      G.Events.on(event, (raw: unknown) => {
        try {
          handler(raw)
        } catch (error) {
          log(`${event} failed: ${String(error)}`)
        }
      }),
    )
  on(NET.notice, notice)
  on(NET.warn, warn)
  on(NET.alert, alert)
  on(NET.me, onMe)
  on(NET.data, onData)
  on(NET.result, onResult)
  on(NET.self, (raw) => {
    const s = parse<SelfState>(raw)
    if (s && typeof s === 'object') applySelf(s)
  })
  if (fn(G.Key, 'bind')) {
    step('wheel', () => G.Key.bind('wheelup', 'down', () => step('wheel', () => wheel(1))))
    step('wheel', () => G.Key.bind('wheeldown', 'down', () => step('wheel', () => wheel(-1))))
  }
  step('resourceStop', () =>
    G.Events.on('resourceStop', (name: unknown) => {
      if (name && name !== RESOURCE) return
      if (flying) stopFlight(false)
      landingOn = false
      if (landing) clearInterval(landing)
      if (state.self.godmode) {
        state.self.godmode = false
        applyProtection()
      }
      open = false
      if (menuWait) clearTimeout(menuWait)
      cards.clear()
      drawn.clear()
      updateFocus()
      if (menuRelease) clearTimeout(menuRelease)
      step('pause menu', () => fn(G.Game, 'setPauseMenuEnabled') && G.Game.setPauseMenuEnabled(true))
    }),
  )
  toServer(NET.hello, { caps: clientCaps })
}

try {
  main()
} catch (error) {
  log(`start failed: ${String(error)}`)
}
