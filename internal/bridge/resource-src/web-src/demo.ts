// Sample data for a plain browser: open web/index.html with ?demo=players, detail, me, server, whitelist, bans, log,
// warn or notices. Nothing here reaches a game.
import { type ActResult, type OnlinePlayer, type PageState } from '../src/shared/protocol'
import { initial, panelState, pushCard, pushNotice, resolveResult, setDemoHandler } from './bridge'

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
    on: true,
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

const history = {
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
    open: mode !== 'warn' && mode !== 'notices',
    user: 'ada',
    perms: ['players.view', 'players.whitelist', 'players.kick', 'players.ban', 'ingame.self', 'ingame.players', 'ingame.world', 'console.write'],
    caps: { connecting: true, kick: true, teleport: true, godmode: true, noclip: true, freeze: true, invisible: true, heal: true, revive: true, weather: true, time: true, waypoint: true, menu: true },
    client: { view: true, noclip: true, waypoint: true },
    keys: { menu: 'F10', close: 'Esc' },
    players,
    self: { noclip: mode === 'me', godmode: mode === 'me', invisible: false, speed: 5 },
    world: { weather: 'Overcast_01', hour: 18, minute: 40 },
    me: hex(1),
  }
  if (['players', 'me', 'server', 'whitelist', 'bans', 'log'].includes(mode)) initial.tab = mode
  if (mode === 'detail') {
    initial.tab = 'players'
    initial.detail = hex(2)
  }

  setDemoHandler((action, payload) => {
    if (action === 'close') return panelState.set({ ...panelState.get()!, open: false })
    if (action === 'warnAck' || action !== 'act') return
    const req = Number(payload.req)
    const op = String(payload.op)
    const args = (payload.args ?? {}) as Record<string, unknown>
    const r: ActResult = { req, ok: true }
    if (op === 'lists') r.data = lists
    else if (op === 'history') r.data = history
    else if (op === 'noclip' || op === 'godmode' || op === 'invisible') {
      const s = panelState.get()!
      panelState.set({ ...s, self: { ...s.self, [op]: args.on === true } })
      r.message = `${op} ${args.on ? 'on' : 'off'}.`
    } else if (op === 'kick') r.message = 'Bram Holloway kicked.'
    else r.message = 'Done.'
    setTimeout(() => resolveResult(r), 250)
  })

  panelState.set(state)
  if (mode === 'notices' || mode === 'players') {
    pushNotice({ kind: 'announce', label: 'Announcement from deniz', title: 'Event at the market square tonight', text: 'Doors open at 20:00. Bring a friend.' })
  }
  if (mode === 'notices') pushNotice({ kind: 'restart', label: 'Scheduled restart', title: 'The server restarts in 5 minutes', text: "Finish what you're doing and find a safe spot.", seconds: 299, now: 'Restarting now' })
  if (mode === 'warn') pushCard({ warnId: 'w2', label: 'Warning', title: 'Warning from ada', reason: 'Please keep voice chat in character inside the castle. This is your first warning.', ack: 'I understand' })
}
