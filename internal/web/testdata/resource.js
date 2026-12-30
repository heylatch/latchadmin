const vm = require('vm'), fs = require('fs')
const { PANEL, KEY, OWNER, MOD, PLAYER } = process.env
const wait = (ms) => new Promise((r) => setTimeout(r, ms))
const until = async (f, ms = 8000) => { for (let i = 0; i < ms / 50; i++) { if (await f()) return true; await wait(50) } return false }
const check = (n, ok, x) => console.log((ok ? 'ok   ' : 'FAIL ') + n + (ok ? '' : ' -- ' + JSON.stringify(x)))
const ctl = async (m, p, b) => { const r = await fetch(`${PANEL}/ctl?m=${m}&p=${encodeURIComponent(p)}`, { method: 'POST', body: b ? JSON.stringify(b) : '' }); const t = await r.text(); try { return JSON.parse(t) } catch { return t } }
const on = {}, client = {}, emitted = []
const Events = { on: (n, f) => (on[n] ??= []).push(f), onClient: (n, f) => (client[n] = f), emitAllClients() {}, emit: (n, e) => { emitted.push([n, e]); return Promise.resolve() } }
const fire = (n, ...a) => Promise.all((on[n] ?? []).map((f) => f(...a)))
const got = (n) => emitted.filter((e) => e[0] === 'latchadmin:' + n).map((e) => e[1])
class Player {
  constructor(id, accountId, nickname, x) { Object.assign(this, { id, accountId, nickname, discordName: '', steamId: '', discordId: '', hardwareId: '', virtualWorld: 0, position: { x, y: 0, z: 0 }, chat: [], sent: [] }) }
  emit(e, p) { this.sent.push([e, JSON.parse(p)]) } sendChat(t) { this.chat.push(t) } kick(r) { this.kicked = r } location() { return { areaId: 'o' } }
  setHealth() {} teleportAsync() { return Promise.resolve({ status: 0 }) }
}
const list = [new Player(1, OWNER, 'Olive', 9e6), new Player(2, PLAYER, 'Pam', 0), new Player(3, MOD, 'Max', 700)]
const ctx = vm.createContext({ console: { log: (m) => console.log('  log: ' + m) }, process: { env: { LATCHADMIN_BRIDGE_URL: PANEL + '/bridge', LATCHADMIN_BRIDGE_TOKEN: KEY } }, setTimeout, clearTimeout, setInterval, clearInterval, AbortSignal, TextEncoder, fetch, Events, Player, PlayerManager: { getAll: () => list }, __latchadminTest: true })
const conn = (accountId, nickname) => { const c = { accountId, nickname, updates: [], rejected: null, on: true, update: (t) => c.updates.push(t), reject: (r) => { c.rejected = r ?? ''; c.on = false }, isPending: () => c.on }; return c }
let req = 0
const act = async (p, op, args) => { const n = ++req; ctx.__latchadmin.forget(String(p.id)); await client['latchadmin:act'](p, JSON.stringify({ req: n, op, args })); return p.sent.find((s) => s[0] === 'latchadmin:result' && s[1].req === n)?.[1] }
;(async () => {
  await ctl('PUT', '/api/presets', [{ label: 'Insults', reason: 'Insulting others', action: 'warn', hours: 0 }])
  await ctl('PATCH', '/api/servers/s1', { reports: true, reportCommand: 'ihbar', queue: { on: true, reserved: 1, max: 10 }, autoBan: { warnings: 2, days: 0, hours: 48 } })
  vm.runInContext(fs.readFileSync(process.argv[2], 'utf8'), ctx)
  const T = ctx.__latchadmin, [olive, pam, max] = list
  check('sync applied', await until(() => T.sync.current))
  const s = T.sync.current
  check('sync: queue, reports, presets, texts', s.queue.on && s.queue.slots === 3 && s.queue.reserved === 1 && s.reports.on && s.reports.command === 'ihbar' && s.presets.length === 1, { q: s.queue, r: s.reports, p: s.presets })
  await wait(700)
  await client['latchadmin:hello'](olive, '{}')
  const me = olive.sent.find((x) => x[0] === 'latchadmin:me')[1]
  check('admin has reports and presets', me.admin && me.perms.includes('players.reports') && me.reports.command === 'ihbar' && me.presets[0].label === 'Insults', me)
  await fire('chatCommand', pam, '/ihbar someone blocks the bridge', 'ihbar', ['someone'])
  await until(() => got('reported').length)
  check('report stored, player told, admin alerted', pam.chat[0] === 'Your report was sent to the admins.' && got('reported').length === 1 && olive.sent.some((x) => x[0] === 'latchadmin:alert' && x[1].text === 'someone blocks the bridge'), pam.chat)
  let r = await act(olive, 'reports', { status: 'open' })
  const rep = r.data?.reports?.[0]
  check('menu lists it, with who was near', rep?.id === got('reported')[0].reportId && rep.nearby[0].name === 'Max' && rep.nearby[0].distance === 7, r)
  r = await act(olive, 'report.claim', { reportId: rep.id })
  await until(() => pam.chat.length > 1)
  await act(olive, 'report.claim', { reportId: rep.id })
  await wait(400)
  check('claimed from the menu: one event, one chat line', r.ok && got('reportClaimed').length === 1 && got('reportClaimed')[0].source === 'menu' && got('reportClaimed')[0].player === pam && pam.chat.length === 2 && /owner is looking/.test(pam.chat[1]), [got('reportClaimed').length, pam.chat])
  await ctl('POST', `/api/servers/s1/reports/${rep.id}/close`, { outcome: 'secret' })
  await until(() => got('reportClosed').length)
  check('closed in the panel: one event with source panel, no outcome in chat', got('reportClosed').length === 1 && got('reportClosed')[0].source === 'panel' && got('reportClosed')[0].user === 'owner' && !pam.chat.join().includes('secret') && pam.chat.length === 3, pam.chat)
  r = await act(olive, 'report.reopen', { reportId: rep.id })
  const r2 = await act(olive, 'report.close', { reportId: rep.id, outcome: 'done' })
  await wait(400)
  check('reopened and closed from the menu', r.ok && r2.ok && got('reportClosed').length === 2 && got('reportClosed')[1].source === 'menu', [r, r2])
  r = await act(olive, 'note.add', { accountId: PLAYER, text: 'reliable' })
  let h = await act(olive, 'history', { accountId: PLAYER })
  check('note added and read', r.ok && h.data.notes[0].text === 'reliable' && h.data.notes[0].by === 'owner', [r, h])
  r = await act(olive, 'note.remove', { noteId: h.data.notes[0].id })
  h = await act(olive, 'history', { accountId: PLAYER })
  check('note deleted', r.ok && h.data.notes.length === 0, r)

  // the queue: 3 slots, all taken
  const wq = async () => (await ctl('GET', '/api/servers/s1/queue'))
  const ann = conn('0a'.repeat(16), 'Ann'), bob = conn('0b'.repeat(16), 'Bob')
  let annIn = false, bobIn = false
  fire('playerConnecting', ann).then(() => (annIn = true)); fire('playerConnecting', bob).then(() => (bobIn = true))
  check('panel sees both waiting', await until(async () => (await wq()).total === 2, 9000), await wq())
  let q = await wq()
  check('panel: names, places, since', q.waiting[0].name === 'Ann' && q.waiting[0].position === 1 && Date.now() - Date.parse(q.waiting[0].since) < 20000 && !annIn && /1 of/.test(ann.updates[0]), q)
  // forget what was sent and say hello again, as after the panel lost sight of the resource
  T.panel.report({ type: 'hello', game: 'arcane-mp', version: '2.3.0', caps: { connecting: true } })
  check('a hello clears the line in the panel', await until(async () => (await wq()).total === 0), await wq())
  T.queue.again()
  check('and the resource sends it again', await until(async () => (await wq()).total === 2), await wq())
  console.log('  prio', JSON.stringify(await ctl('POST', '/api/servers/s1/queue/priority', { accountId: '0b'.repeat(16), name: 'Bob', note: '' })))
  check('priority moves Bob ahead', await until(() => T.queue.position('0b'.repeat(16)) === 1))
  list.splice(2, 1); await fire('playerDisconnected', max)
  check('Bob takes the reserved slot, Ann waits', (await until(() => bobIn)) && !annIn && got('queueAdmitted').length === 1, [bobIn, annIn])
  await ctl('PATCH', '/api/servers/s1', { queue: { on: false } })
  check('queue off lets Ann through', (await until(() => annIn)) && ann.rejected === null)

  // two warnings from the menu: the rule bans, one ban event; the kick follows
  r = await act(olive, 'warn', { accountId: PLAYER, reason: 'language' })
  const w2 = await act(olive, 'warn', { accountId: PLAYER, reason: 'language again' })
  await until(() => pam.kicked)
  await wait(300)
  check('automatic ban from the menu: one event, kicked', r.data === undefined && w2.data?.banned && got('ban').length === 1 && got('ban')[0].automatic && got('ban')[0].hours === 48 && got('ban')[0].source === 'menu' && /2 warnings: language again/.test(got('ban')[0].reason) && pam.kicked, [r, w2, got('ban'), pam.kicked])
  // and from the panel, for someone else
  const cat = new Player(9, '0c'.repeat(16), 'Cat', 0); list.push(cat); await fire('playerConnected', cat); await wait(600)
  for (const reason of ['one', 'two']) await ctl('POST', `/api/servers/s1/players/${cat.accountId}/warn`, { reason })
  await until(() => cat.kicked); await wait(300)
  check('automatic ban from the panel: one event', got('ban').length === 2 && got('ban')[1].source === 'panel' && got('ban')[1].automatic === true && got('ban')[1].player === cat && got('ban')[1].hours === 48, [got('ban').length, cat.kicked])
  await ctl('PATCH', '/api/servers/s1', { reports: false })
  await until(() => !T.sync.current.reports.on)
  process.exit(0)
})().catch((e) => { console.log('FAIL threw ' + e.stack); process.exit(1) })
