// Sample data for a plain browser: open web/index.html with ?demo=players, detail, reports, close, alert, alerts, me,
// server, whitelist, bans, log, warn, notices or toasts. Nothing here reaches a game.
import { SEASONS, WEATHERS, type ActResult, type OnlinePlayer, type PageState } from '../src/shared/protocol'
import { initial, panelState, pushAlert, pushCard, pushNotice, resolveResult, setDemoHandler, toast } from './bridge'
import { hoursText } from './format'

const hex = (seed: number) => {
  let out = ''
  let x = seed * 2654435761
  for (let i = 0; i < 32; i++) {
    x = (x * 1103515245 + 12345) >>> 0
    out += (x >>> 24).toString(16).padStart(2, '0').slice(-1)
  }
  return out
}

const now = Date.now()
const min = 60000
const players: OnlinePlayer[] = [
  { name: 'Ada Whitlock', discordName: 'ada.w', since: now - 92 * min, frozen: false, admin: true, protected: false },
  { name: 'Bram Holloway', discordName: 'bramh', since: now - 41 * min, frozen: false, admin: false, protected: false },
  { name: 'Clara Mendes', discordName: '', since: now - 18 * min, frozen: true, admin: false, protected: false },
  { name: 'Duncan Reyes', discordName: 'dreyes', since: now - 7 * min, frozen: false, admin: false, protected: false },
  { name: 'Elsie Park', discordName: 'elsiep', since: now - 3 * min, frozen: false, admin: false, protected: false },
  { name: 'Felix Morrow', discordName: 'fmorrow', since: now - 64 * min, frozen: false, admin: true, protected: true },
].map((p, i) => ({ ...p, accountId: hex(i + 1) }))

const iso = (t: number) => new Date(t).toISOString()
const lists = {
  whitelist: {
    mode: 'whitelist',
    entries: [
      { accountId: hex(1), name: 'Ada Whitlock', note: 'Staff', addedBy: 'deniz', addedAt: iso(now - 40 * 1440 * min) },
      { accountId: hex(2), name: 'Bram Holloway', note: '', addedBy: 'ada', addedAt: iso(now - 12 * 1440 * min) },
      { accountId: hex(3), name: 'Clara Mendes', note: 'Event team', addedBy: 'ada', addedAt: iso(now - 5 * 1440 * min) },
    ],
  },
  requests: [
    { accountId: hex(21), name: 'Gareth Lind', discordName: 'glind', tries: 3, firstAt: iso(now - 50 * min), lastAt: iso(now - 4 * min) },
    { accountId: hex(22), name: 'Hana Ito', discordName: '', tries: 1, firstAt: iso(now - 22 * min), lastAt: iso(now - 22 * min) },
  ],
  bans: [
    { id: 'b1', accountId: hex(31), name: 'Ivo Stark', reason: 'Spawning items with a modified client', by: 'ada', at: iso(now - 3 * 1440 * min), until: '', steamId: '76561198000000001', discordId: '', hardwareId: 'a9f2' },
    { id: 'b2', accountId: hex(32), name: 'Jonah Pike', reason: 'Harassing new players in chat', by: 'deniz', at: iso(now - 20 * 60 * min), until: iso(now + 52 * 60 * min) },
  ],
  log: [
    { at: iso(now - 2 * min), source: 'game', actor: 'Ada Whitlock', action: 'freeze', target: 'Clara Mendes' },
    { at: iso(now - 4 * min), source: 'game', actor: 'Gareth Lind', action: 'rejected', detail: 'Not on the whitelist' },
    { at: iso(now - 9 * min), source: 'game', actor: 'Kit Ward', action: 'ban.evade', detail: 'Matched ban b1 by Steam ID' },
    { at: iso(now - 15 * min), source: 'panel', actor: 'deniz', action: 'announce', detail: 'Event at the market square tonight' },
    { at: iso(now - 31 * min), source: 'game', actor: 'Ada Whitlock', action: 'noclip.on' },
    { at: iso(now - 41 * min), source: 'game', actor: 'Bram Holloway', action: 'join' },
    { at: iso(now - 70 * min), source: 'panel', actor: 'ada', action: 'warn', target: 'Duncan Reyes', detail: 'Stay in character' },
  ],
}

const reports: Array<Record<string, unknown>> = [
  {
    id: 'r5',
    accountId: hex(4),
    name: 'Duncan Reyes',
    text: 'Someone keeps blocking the bridge to the village and knocks everyone off who walks past.',
    nearby: [
      { accountId: hex(5), name: 'Elsie Park', distance: 6 },
      { accountId: hex(3), name: 'Clara Mendes', distance: 14 },
      { accountId: hex(41), name: 'Rowan Thackeray', distance: 38 },
    ],
    at: iso(now - 2 * min),
    status: 'open',
  },
  { id: 'r4', accountId: hex(5), name: 'Elsie Park', text: 'I fell through the floor near the clock tower and can not get out.', nearby: [], at: iso(now - 6 * min), status: 'claimed', claimedBy: 'ada', claimedAt: iso(now - 5 * min) },
  { id: 'r3', accountId: hex(43), name: 'Tomas Lindqvist', text: 'Insults in the common room chat after I asked them to stop.', nearby: [{ accountId: hex(2), name: 'Bram Holloway', distance: 3 }], at: iso(now - 24 * min), status: 'claimed', claimedBy: 'deniz', claimedAt: iso(now - 20 * min) },
  { id: 'r2', accountId: hex(2), name: 'Bram Holloway', text: 'Item duplication at the market stall', nearby: [], at: iso(now - 26 * 60 * min), status: 'closed', closedBy: 'deniz', closedAt: iso(now - 25 * 60 * min), outcome: 'Could not reproduce it, watching the stall.' },
  { id: 'r1', accountId: hex(44), name: 'Wren Abbott', text: 'My friend can not join, it says the server is full.', nearby: [], at: iso(now - 50 * 60 * min), status: 'closed', closedBy: 'ada', closedAt: iso(now - 49 * 60 * min) },
]

const history = {
  notes: [
    { id: 'n2', accountId: hex(2), text: 'Asked to help with the summer event. Reliable, knows the map well.', by: 'deniz', at: iso(now - 4 * 1440 * min) },
    { id: 'n1', accountId: hex(2), text: 'Talked about the voice chat rules, took it well.', by: 'ada', at: iso(now - 9 * 1440 * min) },
  ],
  seen: { accountId: hex(2), name: 'Bram Holloway', names: ['Bram Holloway', 'Bram H'], discordName: 'bramh', firstAt: iso(now - 60 * 1440 * min), lastAt: iso(now), sessions: 48, playtimeSec: 61 * 3600 + 20 * 60 },
  warnings: [{ id: 'w1', reason: 'Stay in character in public areas', by: 'ada', at: iso(now - 9 * 1440 * min), seenAt: iso(now - 9 * 1440 * min) }],
  bans: [],
  idents: [
    { kind: 'steamId', value: '76561198000000042', sessions: 31, trusted: true, sharedWithOthers: false },
    { kind: 'discordId', value: '310492817466720256', sessions: 2, trusted: false, sharedWithOthers: false },
    { kind: 'hardwareId', value: 'c41f9e07', sessions: 12, trusted: false, sharedWithOthers: true },
  ],
}

export function runDemo() {
  // a dark backdrop stands in for the game behind the panel
  document.body.style.background = 'radial-gradient(circle at 30% 40%, #46513f 0%, #20281f 45%, #0c0f0d 100%)'
  const mode = (/[?&]demo=([\w-]+)/.exec(location.search) || [])[1] || 'players'
  const state: PageState = {
    open: mode !== 'warn' && mode !== 'notices' && mode !== 'alert' && mode !== 'alerts',
    user: 'ada',
    perms: ['players.view', 'players.whitelist', 'players.kick', 'players.ban', 'players.reports', 'ingame.self', 'ingame.players', 'ingame.world', 'console.write'],
    caps: { connecting: true, kick: true, teleport: true, godmode: true, noclip: true, freeze: true, invisible: true, heal: true, revive: true, weather: true, time: true, season: true, waypoint: true, menu: true },
    client: { view: true, noclip: true, waypoint: true },
    keys: { menu: 'F10', close: 'Esc' },
    players,
    self: { noclip: mode === 'me', godmode: mode === 'me', invisible: false, speed: 5 },
    world: { weather: 'Overcast_01', hour: 18, minute: 40, season: 2 },
    reports: { on: true, command: 'report' },
    presets: [
      { id: 'p1', label: 'Out of character', reason: 'Staying out of character in public areas', action: 'warn', hours: 0 },
      { id: 'p2', label: 'Insults', reason: 'Insulting other players', action: 'warn', hours: 0 },
      { id: 'p3', label: 'Idle at the spawn', reason: 'Idle for a long time while others wait to join', action: 'kick', hours: 0 },
      { id: 'p4', label: 'Cheating', reason: 'Cheating or using a modified client', action: 'ban', hours: 0 },
      { id: 'p5', label: 'Griefing, 3 days', reason: 'Ruining events for other players on purpose', action: 'ban', hours: 72 },
    ],
    me: hex(1),
  }
  if (['players', 'me', 'server', 'whitelist', 'bans', 'log'].includes(mode)) initial.tab = mode
  if (mode === 'reports' || mode === 'close') initial.tab = 'reports'
  if (mode === 'close') initial.closing = 'r4'
  if (mode === 'detail') {
    initial.tab = 'players'
    initial.detail = hex(2)
  }

  const pad = (n: number) => String(n).padStart(2, '0')
  const nameOf = (id: unknown) => players.find((p) => p.accountId === id)?.name ?? 'That player'
  const patchPlayer = (id: unknown, patch: Partial<OnlinePlayer>) => {
    const st = panelState.get()!
    panelState.set({ ...st, players: st.players.map((p) => (p.accountId === id ? { ...p, ...patch } : p)) })
  }
  const listName = (arr: Array<{ accountId: string; name: string }>, id: unknown) => arr.find((x) => x.accountId === id)?.name ?? 'That player'

  // Answers like the real server's: what happened, in a few words. Reviving someone who isn't down fails, as it does
  // in game, so the error toast can be seen.
  const answer = (op: string, args: Record<string, unknown>): Omit<ActResult, 'req'> => {
    const st = panelState.get()!
    const who = nameOf(args.accountId)
    switch (op) {
      case 'lists':
        return { ok: true, data: lists }
      case 'history':
        return { ok: true, data: { ...history, notes: [...history.notes] } }
      case 'reports':
        return { ok: true, data: { reports: reports.map((r) => ({ ...r })) } }
      case 'report.claim':
      case 'report.close':
      case 'report.reopen': {
        const r = reports.find((x) => x.id === args.reportId)
        if (!r) return { ok: false, error: 'Not found: it may have been removed meanwhile.' }
        if (op === 'report.claim') Object.assign(r, { status: 'claimed', claimedBy: st.user, claimedAt: iso(Date.now()) })
        if (op === 'report.close') Object.assign(r, { status: 'closed', closedBy: st.user, closedAt: iso(Date.now()), outcome: String(args.outcome ?? '') })
        if (op === 'report.reopen') Object.assign(r, { status: 'open', claimedBy: '', closedBy: '', outcome: '' })
        return { ok: true, message: op === 'report.claim' ? 'The report is yours.' : op === 'report.close' ? 'Report closed.' : 'Report opened again.' }
      }
      case 'note.add':
        history.notes.unshift({ id: `n${Date.now()}`, accountId: String(args.accountId), text: String(args.text), by: st.user, at: iso(Date.now()) })
        return { ok: true, message: 'Note added.' }
      case 'note.remove':
        history.notes = history.notes.filter((n) => n.id !== args.noteId)
        return { ok: true, message: 'Note deleted.' }
      case 'noclip':
      case 'godmode':
      case 'invisible': {
        const on = args.on === true
        panelState.set({ ...st, self: { ...st.self, [op]: on } })
        if (op === 'noclip') return { ok: true, message: on ? 'Noclip on.' : 'Noclip off.' }
        if (op === 'godmode') return { ok: true, message: on ? 'Godmode on: you take no damage.' : 'Godmode off.' }
        return { ok: true, message: on ? "You're invisible to other players." : "You're visible again." }
      }
      case 'speed':
        panelState.set({ ...st, self: { ...st.self, speed: Number(args.speed) || st.self.speed } })
        return { ok: true }
      case 'heal':
        return { ok: true, message: args.accountId ? `${who} healed.` : 'You were healed.' }
      case 'revive':
        return args.accountId ? { ok: false, error: `${who} isn't down, so there's nothing to revive.` } : { ok: true, message: 'You were revived.' }
      case 'waypoint':
        return { ok: true, message: 'Teleported to your waypoint.' }
      case 'goto':
        return { ok: true, message: `Teleported to ${who}.` }
      case 'bring':
        return { ok: true, message: `${who} was brought to you.` }
      case 'freeze':
        patchPlayer(args.accountId, { frozen: args.on === true })
        return { ok: true, message: args.on ? `${who} is frozen in place.` : `${who} can move again.` }
      case 'warn':
        return { ok: true, message: `Warning sent to ${who}.` }
      case 'kick':
        return { ok: true, message: `${who} was kicked.` }
      case 'ban': {
        const h = Number(args.hours) || 0
        return { ok: true, message: h > 0 ? `${who} was banned for ${hoursText(h)}.` : `${who} was banned permanently.` }
      }
      case 'whitelist.add':
        return lists.whitelist.entries.some((e) => e.accountId === args.accountId || e.name === args.name)
          ? { ok: false, error: `${String(args.name)} is already on the whitelist.` }
          : { ok: true, message: `${String(args.name)} is on the whitelist.` }
      case 'whitelist.set':
        lists.whitelist.mode = String(args.mode)
        return { ok: true, message: args.mode === 'everyone' ? 'Everyone can join.' : args.mode === 'admins' ? 'Only admins can join.' : 'Only the whitelist and admins can join.' }
      case 'whitelist.remove': {
        const n = listName(lists.whitelist.entries, args.accountId)
        lists.whitelist.entries = lists.whitelist.entries.filter((e) => e.accountId !== args.accountId)
        return { ok: true, message: `${n} was removed from the whitelist.` }
      }
      case 'request.approve':
      case 'request.deny': {
        const n = listName(lists.requests, args.accountId)
        lists.requests = lists.requests.filter((r) => r.accountId !== args.accountId)
        return { ok: true, message: op === 'request.approve' ? `${n} can join now.` : `Request from ${n} denied.` }
      }
      case 'unban': {
        const b = lists.bans.find((x) => x.id === args.banId)
        lists.bans = lists.bans.filter((x) => x.id !== args.banId)
        return { ok: true, message: `Ban on ${b?.name ?? 'that player'} lifted.` }
      }
      case 'announce':
        return { ok: true, message: `Announcement sent to ${st.players.length} players.` }
      case 'weather': {
        const label = WEATHERS.find((x) => x.id === args.name)?.label ?? String(args.name)
        panelState.set({ ...st, world: { ...(st.world ?? { hour: 12, minute: 0, season: -1 }), weather: String(args.name) } })
        return { ok: true, message: `Weather: ${label}.` }
      }
      case 'season': {
        const label = SEASONS.find((x) => x.id === Number(args.season))?.label ?? String(args.season)
        panelState.set({ ...st, world: { ...(st.world ?? { weather: 'Clear', hour: 12, minute: 0 }), season: Number(args.season) } })
        return { ok: true, message: `Season: ${label}.` }
      }
      case 'time': {
        const h = Number(args.hour)
        const m = Number(args.minute)
        panelState.set({ ...st, world: { ...(st.world ?? { weather: 'Clear', season: -1 }), hour: h, minute: m } })
        return { ok: true, message: `Time set to ${pad(h)}:${pad(m)}.` }
      }
      default:
        return { ok: false, error: "This demo doesn't know that action." }
    }
  }

  setDemoHandler((action, payload) => {
    if (action === 'close') return panelState.set({ ...panelState.get()!, open: false })
    if (action === 'warnAck' || action !== 'act') return
    const req = Number(payload.req)
    const r: ActResult = { req, ...answer(String(payload.op), (payload.args ?? {}) as Record<string, unknown>) }
    setTimeout(() => resolveResult(r), 300)
  })

  panelState.set(state)
  if (mode === 'notices' || mode === 'players') {
    pushNotice({ kind: 'announce', label: 'Announcement from deniz', title: 'Event at the market square tonight', text: 'Doors open at 20:00. Bring a friend.' })
  }
  if (mode === 'notices') pushNotice({ kind: 'restart', label: 'Scheduled restart', title: 'The server restarts in 5 minutes', text: "Finish what you're doing and find a safe spot.", seconds: 299, now: 'Restarting now' })
  if (mode === 'toasts') {
    // success, an error, and the same message twice (one card with a counter, not two cards); repeats so it can be watched
    const show = () => {
      setTimeout(() => toast('success', 'Godmode on: you take no damage.'), 200)
      setTimeout(() => toast('error', "Bram Holloway isn't down, so there's nothing to revive."), 500)
      setTimeout(() => toast('success', 'Bram Holloway healed.'), 800)
      setTimeout(() => toast('success', 'Bram Holloway healed.'), 1100)
    }
    show()
    setInterval(show, 9000)
  }
  if (mode === 'alert' || mode === 'reports')
    pushAlert({ kind: 'report', id: 'r5', title: 'New report from Duncan Reyes', text: 'Someone keeps blocking the bridge to the village and knocks everyone off who walks past.' })
  // a wave of reports with the menu closed: two short cards and a count, whatever the names and texts are
  if (mode === 'alerts') {
    pushAlert({ kind: 'report', id: 'r6', title: 'New report from Maximilian_Featherstonehaugh_the_Third_of_Ravenclaw_Tower_12', text: 'A'.repeat(300) })
    pushAlert({ kind: 'report', id: 'r7', title: 'New report from Duncan Reyes', text: 'Someone keeps blocking the bridge to the village and knocks everyone off who walks past. It has been going on for ten minutes now.' })
    for (const id of ['r8', 'r9', 'r10']) pushAlert({ kind: 'report', id, title: 'New report from Elsie Park', text: 'Still stuck under the clock tower.' })
  }
  if (mode === 'warn') pushCard({ warnId: 'w2', label: 'Warning', title: 'Warning from ada', reason: 'Please keep voice chat in character inside the castle. This is your first warning.', ack: 'I understand' })
}
