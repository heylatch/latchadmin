# Scripting the latchadmin resource

LatchAdmin keeps a small resource called `latchadmin` in every server it runs. Besides notices, the whitelist and the in-game admin menu, it has an API for your own resources:

- **Server events.** Something happened (an admin turned on godmode, a player was banned or sent a report, the weather changed): react to it in your script.
- **Client events.** The affected player's own client hears about their godmode, noclip, invisibility, freeze and warnings, so a client script can show an effect.
- **Exports.** Ask who is an admin and what they may do, switch godmode or freeze a player, teleport, change the weather, kick, warn, ban, announce and edit the whitelist from your script.
- **Guards.** Refuse an action before it happens: no noclip inside your event arena, no weather changes during a race.

The resource is installed and updated by LatchAdmin (version 2.1.0 and later have this API; what came later says so). Don't edit it; refer to it from your own resources.

- [Quick start](#quick-start)
- [Server events](#server-events)
- [Client events](#client-events)
- [Exports](#exports)
- [Guards](#guards)
- [Permissions](#permissions)
- [Panel, menu and script: where an action came from](#panel-menu-and-script-where-an-action-came-from)
- [Limits and validation](#limits-and-validation)
- [Trust](#trust)
- [Kingdoms Connected and Mafia 2 Online](#kingdoms-connected-and-mafia-2-online)
- [TypeScript](#typescript)

## Quick start

Godmode on, then your script does something:

```js
// resources/my-arena/server/main.js
Events.on('latchadmin:godmode', (e) => {
  // e = { player, playerId, accountId, name, on, by, source, script? }
  if (e.on && e.player) e.player.sendChat('Godmode is on. Your arena score is paused.')
  if (e.source === 'menu') console.log(`${e.by.user} switched godmode for ${e.name}`)
})
```

Use the exports from a command:

```js
const la = Imports.get('latchadmin')

Events.on('chatCommand', async (player, message, command) => {
  if (command !== 'arena') return
  if (!la.hasPermission(player, 'ingame.players')) return player.sendChat('Admins only.')
  const r = await la.setWeather('Stormy_01', 'my-arena')
  player.sendChat(r.ok ? 'Storm on.' : r.error)
})
```

Keep admins out of noclip inside your arena:

```js
la.addGuard('noclip', (e) => (e.on && inArena(e.player) ? 'No noclip inside the arena.' : undefined), 'my-arena')
```

Declare the resource as an optional dependency, so it starts first when it's there and your resource still runs when it isn't:

```json
{
  "name": "my-arena",
  "mafiahub": {
    "serverScripts": ["server/main.js"],
    "resourceDependencies": [{ "name": "latchadmin", "optional": true }]
  }
}
```

## Server events

Listen from any resource with `Events.on('latchadmin:<name>', fn)`. Every event is also raised as `latchadmin:action`, with `action` set to the name, so one listener can see everything:

```js
Events.on('latchadmin:action', (e) => console.log(e.action, e.source, e.name ?? ''))
```

Events are raised after the action happened. Actions that go through LatchAdmin (kick, warn, ban, unban, announce, the whitelist) are raised once LatchAdmin accepted them; the kick itself reaches the player a moment later. Nothing is raised for an action that was refused, or that changed nothing (godmode on for someone who already has it).

### Fields every event has

| Field | Type | Meaning |
| --- | --- | --- |
| `player` | player or `null` | The affected player, as the game's own player object. `null` when they aren't online. Events without a player (weather, time, season, announce, restartWarning) have none of these four fields. |
| `playerId` | number or `null` | The game's player id. |
| `accountId` | string | The player's account id: 32 lowercase hex characters. |
| `name` | string | The player's name (may be `''` for an offline account). |
| `by` | object or `null` | The admin, when it came from the in-game menu: `{ player, playerId, accountId, name, user }`, where `user` is their LatchAdmin username. `null` otherwise. |
| `source` | string | `'menu'`, `'panel'`, `'script'` or `'game'`. See [where an action came from](#panel-menu-and-script-where-an-action-came-from). |
| `script` | string | Only for `source: 'script'`: the label the script gave. |
| `user` | string | Only for `source: 'panel'`, when known: the LatchAdmin user who did it in the panel. |

Payloads are frozen objects; copy what you want to keep.

### Every event

| Event | Extra fields | Raised when | Sources |
| --- | --- | --- | --- |
| `latchadmin:noclip` | `on` | Noclip switched for the player. | menu, script, panel (`on: false` when an admin lost the right) |
| `latchadmin:godmode` | `on` | Godmode (no damage) switched. | menu, script, panel (as above) |
| `latchadmin:invisible` | `on` | Invisibility switched. | menu, script, panel (as above) |
| `latchadmin:heal` | | The player was healed to full health. | menu, script |
| `latchadmin:revive` | | The player was revived. | menu, script |
| `latchadmin:freeze` | `on`, `position` (when frozen) | The player was frozen in place, or let go (`on: false`). | menu, script |
| `latchadmin:goto` | `position` | The admin (`by`) went to the player. `position` is where the admin landed. | menu |
| `latchadmin:bring` | `to`, `position` | The player was brought next to `to` (a player, like `by`). `position` is where they landed. | menu, script |
| `latchadmin:waypoint` | `position` | The admin teleported to their map waypoint. | menu |
| `latchadmin:teleport` | `position` | A script put the player at an exact position. | script |
| `latchadmin:kick` | `reason` | The player was kicked. | menu, script, panel |
| `latchadmin:warn` | `reason`, `warnId` | The player was warned. They see a card they must acknowledge. | menu, script, panel |
| `latchadmin:warnAcknowledged` | `warnId` | The player pressed the button on a warning card. | game |
| `latchadmin:ban` | `reason`, `hours`, `until`, `banId`, `automatic` | The player was banned. `hours` is 0 for a permanent ban; `until` is an ISO time, `''` when permanent. `automatic` is `true` when the server's rule for repeated warnings banned them (2.3.0): the event follows the `warn` of the last warning. | menu, script, panel (only when the player was online) |
| `latchadmin:unban` | `banId` (and the player fields when known) | A ban was lifted. | menu, script |
| `latchadmin:weather` | `weather`, `label` | The weather changed. `weather` is the game's id (`'Rainy'`), `label` its name (`'Rain'`). | menu, script |
| `latchadmin:time` | `hour`, `minute` | The time of day was set. | menu, script |
| `latchadmin:season` | `season`, `label` | The season changed: 0 spring, 1 summer, 2 autumn, 3 winter. | menu, script |
| `latchadmin:announce` | `title`, `text` | An announcement was sent to every player's screen. | menu, script, panel |
| `latchadmin:restartWarning` | `seconds`, `title`, `text` | Players were warned of a scheduled or one-off restart in `seconds`. | panel |
| `latchadmin:menuOpened` | | An admin opened the admin menu (`player` and `by` are the admin). | menu |
| `latchadmin:menuClosed` | | The menu closed. Raised once for every `menuOpened`, whoever closed it: the admin (`menu`, with `by`), rights taken away or the resource turned off in LatchAdmin (`panel`), the admin leaving or the resource stopping (`game`). `by` is `null` unless the admin closed it. | menu, panel, game |
| `latchadmin:adminJoined` | `user`, `perms` | A player whose game account is linked to a LatchAdmin user with in-game rights on this server connected. `perms` lists those rights. | game |
| `latchadmin:rejected` | `why`, `discordName`, `banId`, `matchedBy` | A connecting player was turned away. `why` is `'whitelist'`, `'adminsOnly'` (only admins may join right now, resource 2.2.0), `'ban'`, `'starting'` (LatchAdmin hadn't answered yet) or `'queueFull'` (the server and its queue are full, 2.3.0). For a ban, `matchedBy` says which identifier matched (`'accountId'`, `'steamId'`, `'discordId'`, `'hardwareId'`). `player` is `null`: they never got in. | game |
| `latchadmin:whitelistAdded` | | An account was put on the whitelist. | menu, script |
| `latchadmin:whitelistRemoved` | | An account was taken off it. | menu, script |
| `latchadmin:requestApproved` | | A whitelist request was approved. | menu |
| `latchadmin:linked` | `user` | A player linked their game account to the LatchAdmin user `user` with `/latchadmin link CODE`. | game |
| `latchadmin:reported` | `reportId`, `text` | The player sent a report with the server's report command (2.3.0). | game |
| `latchadmin:reportClaimed` | `reportId` | An admin took on the player's report (2.3.0). | menu, panel (only when the player was online) |
| `latchadmin:reportClosed` | `reportId` | An admin closed the player's report (2.3.0). What staff wrote about how it ended isn't included. | menu, panel (as above) |
| `latchadmin:queued` | `position`, `total`, `priority` | A connecting player has to wait in line (2.3.0). Raised once, not when someone finds a free slot at once. `priority` is `true` for linked admins and the priority list. `player` is `null`: they aren't in yet. | game |
| `latchadmin:queueAdmitted` | `waitedSeconds` | A player who waited was let through (2.3.0). `player` is `null`; `playerConnected` follows when they're in. Someone who was let through and didn't arrive in time waits again in the place they had, and the event is raised again when their turn comes. | game |
| `latchadmin:action` | `action` + the fields of that event | Every one of the above. | all |

`position` is `{ x, y, z }`.

A listener that throws or rejects doesn't stop the action or other listeners. The resource logs it, at most once a minute per event.

## Client events

On the affected player's own client, the resource raises local events about that player only. They are on by default.

```js
// resources/my-hud/client/main.js
Events.on('latchadmin:godmode', (e) => {
  // e = { on }
  showShieldIcon(e.on)
})
Events.on('latchadmin:warned', (e) => {
  // e = { warnId, title, reason }
  playSound('warning')
})
```

| Event | Payload | Raised when |
| --- | --- | --- |
| `latchadmin:godmode` | `{ on }` | Godmode switched for this player. |
| `latchadmin:noclip` | `{ on }` | Noclip switched. |
| `latchadmin:invisible` | `{ on }` | Invisibility switched. |
| `latchadmin:frozen` | `{ on }` | The player was frozen or let go. |
| `latchadmin:warned` | `{ warnId, title, reason }` | A warning card arrived for the player. |

They come from what the server told this client, whatever switched it (the menu, a script, lost rights). They're for showing things; don't make decisions on the client from them.

## Exports

```js
const la = Imports.get('latchadmin')
```

A player can be given as the game's player object, the player id (a number), or, where the table says so, the account id. Queries answer at once. Actions return a Promise of `{ ok: true, ... }` or `{ ok: false, error }`; they never throw, and `error` is a sentence you can show to an admin.

Actions take an optional `by` as their last argument: your label in LatchAdmin's logs and in the events' `script` field. Use 1 to 40 letters, digits, spaces, `_`, `.`, `:` or `-`, with no space at either end, such as `'my-arena'`. Without it the label is `unnamed`. A label that doesn't fit is refused.

### Queries

| Export | Returns |
| --- | --- |
| `version()` | The resource's version, such as `'2.3.0'`. |
| `isAdmin(player)` | `true` when the player's game account is linked to a LatchAdmin user with at least one in-game power on this server (`ingame.self`, `ingame.players` or `ingame.world`). Users who can only moderate or announce don't count. |
| `isNoclip(player)` | `true` while the player is in noclip. Movement checks of an anti-cheat can skip them. |
| `isGodmode(player)` | `true` while the player takes no damage through this resource. |
| `isInvisible(player)` | `true` while the player is invisible to others. |
| `isFrozen(player)` | `true` while the player is held in place. |
| `hasPermission(player, perm)` | `true` when the player is a linked admin with this [permission](#permissions) here. `ingame.players` includes `ingame.self`. |
| `adminOf(player)` | `{ user, perms }` for a linked admin, or `null`. |
| `admins()` | Linked admins online now: `[{ player, playerId, accountId, name, user, perms }]`. |
| `permissions()` | Every permission name. |
| `menuKey()` | The key that opens the admin menu, such as `'F10'`. |
| `caps()` | What this game supports: `{ connecting, kick, teleport, godmode, noclip, freeze, invisible, heal, revive, weather, time, season, waypoint, menu }`, each `true` or `false`. |
| `weathers()` | The weathers `setWeather` takes: `[{ id, label }]`. |
| `seasons()` | `[{ id, label }]`, 0 to 3. |
| `guardable()` | The action names a guard can be added for. |
| `queue()` | The connection queue (2.3.0): `{ on, slots, reserved, waiting }`. `on` is `true` when players wait in line once the server is full; `slots` is 0 when LatchAdmin doesn't know how many the server has; `reserved` is how many of them are kept for linked admins and the priority list (see [the queue](#reports-the-queue-and-notes)); `waiting` is how many wait now. |
| `queuePosition(accountId)` | A waiting player's place in line, 1 for the next one; 0 when they aren't waiting (2.3.0). |

Admin queries answer `false` or `null` before LatchAdmin's first answer after a start, and after LatchAdmin turned the resource off.

### Game actions

These run in the game, without LatchAdmin's permission check: your script decides who may use them. They are logged in LatchAdmin's player log as `script <label>`.

| Export | Returns | Notes |
| --- | --- | --- |
| `setGodmode(player, on, by?)` | `{ ok, changed }` | `on` must be `true` or `false`. `changed: false` when it already was that way. |
| `setInvisible(player, on, by?)` | `{ ok, changed }` | |
| `setNoclip(player, on, by?)` | `{ ok, changed }` | Arcane MP only: noclip flight runs in the player's client script. Works for any player, admin or not. |
| `freeze(player, on, by?)` | `{ ok, changed }` | Holds the player where they stand, or lets them go. |
| `heal(player, by?)` | `{ ok }` | Full health. |
| `revive(player, by?)` | `{ ok }` | Refused when the player isn't down. |
| `teleport(player, x, y, z, by?)` | `{ ok }` | The exact position, not snapped to the ground. |
| `bring(target, to, by?)` | `{ ok }` | Puts `target` next to the player `to`. Both must be in the same area. |
| `setWeather(id, by?)` | `{ ok }` | An id from `weathers()`, such as `'Rainy'`. |
| `setTime(hour, minute, by?)` | `{ ok }` | Whole numbers, 0 to 23 and 0 to 59. |
| `setSeason(season, by?)` | `{ ok }` | 0 spring, 1 summer, 2 autumn, 3 winter. |

What a script switches on stays on until a script, an admin or a resource stop switches it off. An admin's own godmode, noclip or invisibility from the menu goes off when they lose the right; godmode a script gave them doesn't.

### Moderation, through LatchAdmin

These go to LatchAdmin, which checks them again, logs them in the player log and the activity log (`script <label>`, marked "via script"), and carries them out. A script ranks below every LatchAdmin user: it can't kick, warn or ban a game account linked to a user who has access to this server, and can't ban an identifier such an account has reported.

| Export | Returns | Notes |
| --- | --- | --- |
| `kick(player, reason, by?)` | `{ ok }` | The player must be online. |
| `warn(player, reason, by?)` | `{ ok, banned, until }` | An online player or an account id. An offline player sees the warning when they next join. `banned` is `true` when the server's rule for repeated warnings banned them with this one, `until` when that ends (`''` for good; both 2.3.0). |
| `ban(player, { reason, hours, by? })` | `{ ok }` | An online player or an account id. `hours` is required: 0 for a permanent ban, or 1 to 8760. The ban covers the account only; ban other identifiers from the panel or the menu. |
| `unban(banId, by?)` | `{ ok }` | The id from the `ban` event (`banId`). |
| `announce(title, text, by?)` | `{ ok }` | Shown at the top of every player's screen. A title, a text or both. |
| `whitelistAdd(accountId, name, by?)` | `{ ok }` | `name` is only a label for the list; an online player's name comes from the game. |
| `whitelistRemove(accountId, by?)` | `{ ok }` | |

```js
Events.on('myAnticheat:detected', async (player, what) => {
  const r = await la.ban(player, { reason: `Cheating (${what})`, hours: 0, by: 'my-anticheat' })
  if (!r.ok) console.log(`Ban refused: ${r.error}`)
})
```

### Reports, the queue and notes

Players' reports, the queue's priority list and staff notes belong to LatchAdmin's users: there are no exports to send, claim or close a report, to change the priority list, or to read or write notes. Use the events to pass a report on:

```js
Events.on('latchadmin:reported', (e) => {
  // e.text is what the player typed: escape it like any other player's text
  console.log(`Report ${e.reportId} from ${e.name}: ${e.text}`)
})
```

The report command (`/report` unless the owner picked another word) is only taken while reports are on. While they're off, your own resource can use it.

A resource that handles `playerConnecting` itself works next to the queue: the game waits for every handler, and a player your handler rejects leaves the line.

How the queue fills the server:

- **Reserved slots.** Everyone else gets in only while more than `reserved` slots are free. Linked admins and the priority list get in while any slot is free. So the reserved slots stay empty until an admin or someone on the priority list takes them, and they stay empty when admins are already online: a server with 64 slots and 4 reserved lets 60 other players in, however many admins are on.
- **Let through, not there yet.** A player who was let through counts as a taken slot until the game says they joined, for up to 60 seconds after their last connection and never more than 3 minutes after they were let through. After that the slot goes to the next in line; when they connect again within 90 seconds they wait in the place they had, ahead of everyone who came later.
- **A dropped connection.** A waiting player whose connection drops finds their place again in the same way, for 90 seconds.

Only `queued` and `queueAdmitted` are raised. Nothing is raised when a waiting player gives up, when their connection drops, or when everyone waiting is let go to the game's own check because the queue was turned off or the resource stops. To follow the line, ask `queue()` (how many wait now) and `queuePosition(accountId)` (0 once someone is no longer waiting, whether they got in or left).

## Guards

A guard runs before an action and can refuse it.

```js
const id = la.addGuard('noclip', (e) => {
  // e is the event as it would be raised, with action set: here { action, player, on, by, source, ... }
  if (e.on && inArena(e.player)) return 'No noclip inside the arena.'
}, 'my-arena')

la.removeGuard(id)
```

- `addGuard(action, fn, resource?)` returns the guard's id, or `null` when the action name or `fn` isn't usable. `action` is one of `guardable()` or `'*'` for all of them.
- `fn(e)` gets the event as it would be raised, before anything happened. For a teleport, `position` is where it aims.
- Return `false` to refuse with "A server script refused that.", or a string to refuse with that reason (up to 200 characters). Anything else lets it go ahead. The admin sees the reason in the menu; a script gets it as `error`.
- `fn` may return a Promise. Each guard gets 1 second; one that takes longer, throws or rejects is skipped and logged, so a broken script can't lock admins out.
- Pass your resource's name as `resource` and the guard is removed when your resource stops. Otherwise remove it yourself (`removeGuard`) in your `resourceStop`.
- At most 64 guards at a time.

Guards run for actions from the in-game menu and from scripts, including the script that added them. Actions done in the LatchAdmin panel can't be refused: they reach the game as done.

A guard is asked before something is switched on, never before it goes off: noclip, godmode or invisibility off and letting a frozen player go always work, so a `noclip`, `godmode`, `invisible` or `freeze` guard only ever sees `on: true`. A guard that refuses everything can't keep a player frozen or a tool on.

Guardable actions: `noclip`, `godmode`, `invisible`, `heal`, `revive`, `freeze`, `goto`, `bring`, `waypoint`, `teleport`, `weather`, `time`, `season`, `announce`, `kick`, `warn`, `ban`, `unban`, `whitelistAdded`, `whitelistRemoved`, `requestApproved`.

## Permissions

A LatchAdmin user's in-game rights on a server, as `hasPermission`, `adminOf` and `adminJoined` name them:

| Permission | What it allows in game |
| --- | --- |
| `players.view` | See players, their history and the player log in the menu. |
| `players.whitelist` | Edit the whitelist and its requests. |
| `players.kick` | Kick, warn and write staff notes. |
| `players.ban` | Ban and lift bans. |
| `players.reports` | See and handle players' reports, and get a notice in game when one comes in (2.3.0). |
| `ingame.self` | Noclip, godmode, invisibility, heal and revive themselves, teleport to their waypoint. |
| `ingame.players` | Everything in `ingame.self`, and go to, bring, freeze, heal and revive other players. |
| `ingame.world` | Weather, time and season. |
| `console.write` | Send announcements. |

Rights are set per user in the LatchAdmin panel (**Users**). A user gets them in game after linking their game account (**Account → In-game account**, then `/latchadmin link CODE` in game).

## Panel, menu and script: where an action came from

| `source` | Who | `by` | Extra |
| --- | --- | --- | --- |
| `menu` | An admin in the in-game menu. | The admin, with their LatchAdmin `user`. | |
| `panel` | A LatchAdmin user in the web panel, or LatchAdmin itself (restart warnings, rights taken away). | `null` | `user` when known. |
| `script` | A resource through the exports. | `null` | `script`: its label. |
| `game` | The player or the game: connecting, waiting in line, being turned away, sending a report, acknowledging a warning, linking. | `null` | |

The resource only hears about what reaches the game, so from the panel it raises events for:

- kicks of an online player (`kick`),
- warnings to an online player (`warn`; a warning given while they were away isn't raised again when they join),
- bans of an online player (`ban`, when the kick that carries it arrives),
- reports claimed or closed while the player who sent them is online (`reportClaimed`, `reportClosed`),
- announcements and restart warnings (`announce`, `restartWarning`),
- rights taken away (`noclip`, `godmode`, `invisible` with `on: false`, and `menuClosed` when their menu was open).

Bans of offline players, lifted bans, whitelist changes and request decisions made in the panel raise nothing. Actions from the menu or a script raise their event once, when they're done, never a second time when LatchAdmin's command comes back.

## Limits and validation

Everything a script passes in is checked like a request from the menu.

| What | Limit |
| --- | --- |
| Game actions from scripts | 30 at once, then 10 a second, across all scripts. Past that: `{ ok: false, error: 'Too many script actions. Slow down.' }` |
| Moderation from scripts | 5 at once, then 1 a second, across all scripts. LatchAdmin also allows 20 calls a second per server, shared with the menu. |
| `reason` | 1 to 200 characters after trimming. |
| `name` | Up to 64 characters. |
| `title`, `text` | Up to 80 and 400 characters reach players; longer is cut. |
| `hours` | Whole number, 0 to 8760. |
| `x`, `y`, `z` | Numbers; up to 100,000,000 for `x` and `y`, 10,000,000 for `z` (game units). |
| Report text | 5 to 300 characters; longer is cut. Characters that show nothing (zero-width ones and the like) are taken out and combining marks don't count towards the 5. Each player can send 3 in 10 minutes and have 5 waiting at a time. |
| Account id | 32 characters, 0-9 and a-f. |
| `by` label | 1 to 40 letters, digits, spaces, `_ . : -`; no space at either end. |
| Guards | 64 at most; 1 second each. |

Actions are refused while LatchAdmin isn't running the resource: the server wasn't started from LatchAdmin, or the resource was turned off in the server's settings. Queries still answer.

## Trust

- Any resource on the server can use these exports. You decide which resources run on your server; treat the exports like the rest of your server's code.
- A script's `by` label is what the script says it is. It tells you which script to look at in the logs, not who is allowed.
- Every resource can raise events with any name, including `latchadmin:*`. When a decision matters (giving items, letting someone into an area), ask the exports (`isAdmin`, `hasPermission`) instead of trusting a payload.
- Client events come from the player's own game and are for showing things only. Check on the server.
- Scripts never get more than LatchAdmin gives them: moderation goes through LatchAdmin's checks, and a script outranks no LatchAdmin user.

## Kingdoms Connected and Mafia 2 Online

Arcane MP has the full API. LatchAdmin also runs Kingdoms Connected and Mafia 2 Online servers, whose scripting APIs differ; there the resource looks for each feature and only offers what it finds.

- Check `typeof Imports !== 'undefined'` (or `Exports`) before using the exports, and `la.caps()` before an action. An action the game doesn't support answers `{ ok: false, error: "This game doesn't support that." }`.
- Events only fire for what happens: on a game without the admin menu (`caps().menu` false) there are no menu events, and without the connecting check (`caps().connecting`, Arcane MP only) no `rejected`, no queue and no queue events. Reports need the game's `chatCommand` event and players with an account id.
- A game without `Events.emit` gets no server events at all; Mafia 2 Online has no `Events`.
- Noclip and the waypoint teleport need Arcane MP's client API. Client events need a client with `Events.emit`.

## TypeScript

The resource ships its declarations at `resources/latchadmin/types/latchadmin.d.ts` (the source is in this repository at `internal/bridge/resource-src/types/latchadmin.d.ts`). Copy the file into your project:

```ts
const la = Imports.get('latchadmin') as unknown as LatchAdmin.Exports

Events.on('latchadmin:ban', (raw) => {
  const e = raw as LatchAdmin.BanEvent
  console.log(e.banId, e.until)
})
```

With Arcane MP's types (`@hogwartsmp/types`), let `Events.on` type the handlers: add this to one file of your server build,

```ts
declare global {
  interface EventMap extends LatchAdmin.ServerEventArgs {}
  namespace LatchAdmin {
    interface Config {
      player: Player
    }
  }
}
export {}
```

and `interface EventMap extends LatchAdmin.ClientEventArgs {}` to your client build. Then `Events.on('latchadmin:godmode', (e) => e.on)` is typed, and `e.player` is a `Player`.

## How the exports behave across resources

For developers who wonder what crosses the line between resources (from Arcane MP's API declarations):

- `Exports.register` keeps the value itself in the `latchadmin` resource, and `Imports.get('latchadmin')` hands your resource those functions. Calling one runs it in `latchadmin`, with your arguments as they are: a function you pass (a guard) is called later, and a Promise it returns is awaited.
- The exports' Promises are ordinary Promises; `await` them.
- `Events.emit` on the server reaches every resource's `Events.on` in the same server; the payload object is shared, which is why it's frozen. Client events stay on that one client.
- When a resource stops, the game removes its event listeners and exports. The resource also forgets guards added with that resource's name.
