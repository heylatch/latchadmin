// Typecheck only (npm run typecheck, tsconfig.types-client.json): the client events work with Arcane MP's client types.
declare global {
  interface EventMap extends LatchAdmin.ClientEventArgs {}
}

Events.on('latchadmin:godmode', (e) => {
  if (e.on) Game.notify('You are in godmode.')
})
Events.on('latchadmin:warned', (e) => console.log(e.warnId, e.title, e.reason))

export {}
