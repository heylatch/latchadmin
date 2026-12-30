// Typecheck only (npm run typecheck, tsconfig.types.json): latchadmin.d.ts compiles and the ways docs/scripting.md
// shows work with Arcane MP's types. Not built, not shipped.
declare global {
  interface EventMap extends LatchAdmin.ServerEventArgs {}
  namespace LatchAdmin {
    interface Config {
      player: Player
    }
  }
}

const la = Imports.get('latchadmin') as unknown as LatchAdmin.Exports

Events.on('latchadmin:godmode', (e) => {
  if (e.on && e.player) e.player.sendChat(`Godmode on (${e.source}${e.by ? ` by ${e.by.user}` : ''})`)
})
Events.on('latchadmin:action', (e) => {
  if (e.action === 'ban') console.log(e.reason, e.hours, e.until, e.banId)
  if (e.action === 'weather') console.log(e.weather, e.label)
})
Events.on('latchadmin:reported', (e) => console.log(e.name, e.reportId, e.text))
Events.on('latchadmin:reportClosed', (e) => console.log(e.accountId ?? '', e.reportId, e.by?.user ?? e.user))
Events.on('latchadmin:queued', (e) => console.log(e.name, e.position, e.total, e.priority, la.queuePosition(e.accountId)))
Events.on('latchadmin:queueAdmitted', (e) => console.log(e.waitedSeconds, la.queue().waiting))
Events.on('latchadmin:rejected', (e) => console.log(e.why, e.matchedBy ?? '', e.accountId))

const id = la.addGuard('noclip', (e) => (e.on && e.player?.virtualWorld === 7 ? 'No noclip during the event.' : undefined), 'my-events')
la.addGuard('*', async (e) => e.action !== 'kick' || e.reason.length > 3)
if (id) la.removeGuard(id)

async function demo(p: Player) {
  const r = await la.setGodmode(p, true, 'arena')
  if (!r.ok) console.log(r.error)
  const w = await la.warn(p, 'Language', 'chatfilter')
  if (w.ok && w.banned) console.log(w.until)
  const b = await la.ban(p.accountId, { reason: 'Cheating', hours: 24, by: 'anticheat' })
  if (b.ok && la.hasPermission(p, 'players.ban') && la.isAdmin(p)) console.log(la.adminOf(p)?.user, la.menuKey(), la.caps().godmode)
}
void demo

export {}
