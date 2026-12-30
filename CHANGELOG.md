# Changelog

## 0.6.0

Reports, the queue and automatic bans are off until you turn them on for a server.

**Added**
- Player reports: with reports on for a server, players type `/report` and what happened in the game chat.
  - Online admins with the new *Handle reports* permission see an alert in the game. The report shows in the in-game menu's new Reports tab and under Players > Reports in the panel, with the players who stood nearby.
  - An admin claims a report, goes to the player, and closes it with an optional staff note. The player is told in chat when someone takes it and when it's closed.
  - A player can send 3 reports in 10 minutes and have 5 waiting. The command name can be changed, in case a framework has its own `/report` (Spell-Box does).
  - Turn it on under Players > Reports or on the server's Settings tab. Nobody but users with all permissions has *Handle reports* until you give it.
- Connection queue with reserved slots (Arcane MP), under Players > Joining > Queue.
  - When the server is full, players wait at the connecting screen and see their place in line. They get in as slots free up, in the order they came.
  - Linked admins and the players on the priority list go to the front.
  - Reserved slots stay free for them: with 64 slots and 4 reserved, other players get in only while fewer than 60 are online.
  - A player whose connection drops keeps their place for 90 seconds.
  - The queue needs to know the server's slots, which it reads from `maxplayers` in `server.json`.
- Discord messages for moderation: kicks, warnings, bans, lifted bans, a banned player coming back on another account, and new reports. Choose them per webhook under Notifications. They name the player, who did it and the reason, never IDs or addresses. A server sends at most 20 of them a minute, and crash alerts always go first.
- Presets for warnings, kicks and bans: write your usual reasons once under Settings > Punishment presets ("RDM, 3 days") and pick them in the panel's dialogs and on a player's page in the in-game menu. Nothing happens until you press the button.
- Automatic bans: a server can ban a player by itself after 2 to 10 warnings within a number of days (Settings tab of the server).
  - Warnings given before you turned the rule on count too, and a ban starts the count again.
  - It applies even when the admin who gave the last warning can't ban. The ban shows as automatic.
- Staff notes on players, in the player's sheet in the panel and on their page in the in-game menu. Players never see them.
- For scripts (`docs/scripting.md`): the events `reported`, `reportClaimed`, `reportClosed`, `queued` and `queueAdmitted`, the exports `queue()` and `queuePosition()`, and `automatic` on the `ban` event. The `latchadmin` resource is now 2.3.0.

**Changed**
- Installing a Latch script that isn't on the server yet now also needs the *Manage resources* permission. Updating installed ones stays with *Latch scripts*.
- Turning the `latchadmin` resource off while there are active bans, not everyone may join or the queue is on also needs the permission for bans or for who can join. The switch says what is missing. The Resources tab no longer stops, disables or removes this resource; turn it off under In-game features on the Settings tab.
- The configuration page hides passwords, tokens and keys at any depth in `server.json`. In the files under `data/` they are hidden from users who can't edit the configuration. Saving a hidden value keeps the stored one; if the panel can't tell which stored value belongs to a list entry you changed, it asks you to type it again.
- On Windows, the data folder now opens only for the account that runs the panel, SYSTEM and Administrators. This is set at every start, also for the files already in it. If a backup tool runs under another ordinary account, let it run as an administrator instead. If you use `--data`, give the panel a folder of its own.
- The activity log no longer grows without limit. Changes and sign-ins are kept apart from console commands, failed sign-ins and player actions, so many of those don't push the changes out. Your existing log keeps showing. Changes to a server's report, queue and automatic ban settings are logged with their new values.
- Behind a reverse proxy, set `--trusted-proxy` if you haven't: visitors who come through a proxy no longer count as sitting at the machine itself, so without it they share one sign-in limit.
- A webhook can only send moderation messages to someone who may see the same in the panel, and a webhook whose servers were all removed has to be given servers again.
- Guards from other scripts are no longer asked when an admin switches a tool off or unfreezes a player, and `menuClosed` is now also raised when the menu closes because rights were taken or the resource stopped.
- Releases are signed in a separate step that a maintainer approves, and LatchAdmin is built with Go 1.27.5.
- Going back to 0.5.2 after using 0.6.0 loses reports, notes, the priority list, presets and the new server settings at the first save.

**Fixed**
- The in-game menu opens again on current Arcane MP versions (thanks to romainalcon, #15).
- The in-game menu's player list stayed empty on servers with more than about 85 players online.
- The in-game menu no longer takes the controls before its page has loaded, so a page that fails to load can't leave an admin stuck.
- If the check of a joining player fails while bans or a join mode are in use, the player is asked to try again in a moment instead of being let in.
- The player count is read only from the server's own status output, so "restart when empty" and the statistics can't be confused by other console lines.
- The panel limits how large and how slow requests may be and how many connections it keeps open per address, so it stays reachable when somebody floods it. Large resource uploads work as before.
- Wrong passwords entered in the settings (changing the password, turning off 2FA, linking a game account) are now limited too: 10 in 15 minutes.
- Visitors' addresses are recognised correctly behind proxies that add their own `X-Forwarded-For` line.
- The Visual C++ installer is downloaded into a folder that only the panel's account and administrators can open.
- Long numbers in `server.json` are no longer rounded when it is saved.
- Pages with wide tables (the player log, Activity) no longer scroll sideways on laptop screens.
- A player's warnings that waited for them are shown even when the panel first heard of the join from the player list.

## 0.5.2

**Added**
- Visual C++ check on Windows: game servers don't start without the Microsoft Visual C++ Redistributable (14.40 or newer), so a new server is installed only once it's there.
  - **Install Visual C++** downloads it from Microsoft, checks Microsoft's signature and installs it. Windows may ask for permission on the machine LatchAdmin runs on.
  - It isn't installed while game servers run, because the installer can't replace files they use.

**Changed**
- When Windows can't load a server because a DLL is missing (exit code 3221225781), the server's page, the console and Diagnostics name the missing file and say what to do. The server isn't restarted over and over then.

## 0.5.1

**Added**
- Who can join, on a server's Players tab and in the in-game menu: everyone, admins only, or the whitelist.
  - Admins only is made for maintenance and testing: only panel users with a linked in-game account and in-game permissions get in. The panel names them, and warns before you lock yourself out.
  - Players turned away while only admins may join see why, and leave no whitelist request. The whitelist is kept for later.
  - Players who are online stay when you change it.
  - The `latchadmin` resource is now 2.2.0. `latchadmin:rejected` says `adminsOnly` for these players.

**Changed**
- A script version that Latch repackaged under the same number is offered as an update on the Latch scripts tab, and scripts set to update automatically download it again.

**Fixed**
- Turning the `latchadmin` resource off while bans or the whitelist are in use asks first again.
- The tabs of a server no longer cover the page below them on narrow screens.

## 0.5.0

**Added**
- In-game admin menu (F10 by default, set per server):
  - Tools for yourself: noclip with adjustable speed, godmode, invisibility, heal, revive, teleport to your waypoint.
  - Actions on players: go to, bring, heal, revive, freeze, warn, kick, ban.
  - The whitelist and its requests, bans, announcements, weather, time of day, season, and the action log.
  - Each tab shows only with the matching permission.
  - The menu is part of the `latchadmin` resource, now 2.1.0, which still shows announcements and restart warnings: one resource, one menu.
- In-game account linking: get a code under Settings > In-game account (needs your password, and your 2FA code when it's on), then type `/latchadmin link CODE` in the game chat. Your panel permissions decide what you can do in the game.
- Players tab on every server:
  - Online players with kick, warn and ban.
  - The whitelist with requests: players turned away show up there and are let in with one click.
  - Bans, the player history with known identifiers, and the action log.
- Bans, temporary or permanent, enforced at the connecting screen.
  - A ban can also cover the player's Steam, Discord and hardware IDs. These are reported by the player's game, so only IDs that stayed the same for that account over 3 sessions and that no other account reported are ticked by default.
  - A banned player coming back on another account is logged as a ban evasion attempt.
- Warnings that the player has to acknowledge in the game. A warning sent while the player is offline shows at their next join.
- New permissions: `players.view`, `players.whitelist`, `players.kick`, `players.ban`, `ingame.self`, `ingame.players` and `ingame.world`.
  - A user only acts on players linked to users they outrank, and only on servers they can access.
- Scripting API for other resources (`docs/scripting.md`):
  - `latchadmin:<action>` server events for every admin action, and client events on the affected player's game.
  - 35 exports through `Imports.get('latchadmin')`.
  - Guards that can refuse an action with a reason.
  - Script callers rank below every panel user. A TypeScript declaration file ships in the resource's `types/` folder.
- Arcane MP gets everything. On Kingdoms Connected and Mafia 2 Online the resource checks what the game supports, and the panel and menu hide the rest.

**Changed**
- The in-game notices switch now turns the whole `latchadmin` resource on or off: notices, menu, whitelist and bans. The panel warns when the whitelist is on or bans are active while it's off.
- The resource gets a new key every time the server starts, and its calls, connection attempts and link codes are rate limited.
- Notice texts come in all 8 panel languages.

## 0.4.1

**Fixed**
- A framework update that couldn't move one resource folder (a file in it open in another program) left the server with some resources updated and some not. Updates now swap every folder or none, try again for a few seconds when a virus scanner holds a file, say which folder is in use and what usually keeps it open, and an update cut off by the panel stopping is finished or undone at the next start.
- Framework updates keep the owner's files at any depth (pictures in `sb-billboards/images/`, not only `config/`), list resource folders that aren't part of the new release, keep the newest 3 framework backups, accept release versions like `0.3.0-beta.1`, and refuse when `resources/` itself is a link.
- A lone `hmp-*` resource no longer counts as HMP Foundations; a framework counts as installed only with its core resource.
- Spell-Box's sample database login no longer shows as a database that was set up.
- Creating a database refuses a name or user that already exists instead of changing that user's password (which locked out the server already using it), takes back what it created when a step fails, and suggests names per server (`spellbox_main_server`).
- Latch script updates go through a staged folder swap, so a locked file can't leave a script half updated, and run as a server job a panel update waits for. Script backups are kept under `backups/scripts/`.
- The in-game notices resource is replaced without being deleted first, so a locked file can no longer turn notices off for good.
- Switching versions with more than 5 kept deleted some of them, and a failed update could delete the oldest kept version. Kept versions are pruned only after success, backups hold every runtime file, "put back data/" now replaces data/ as it was, and a rollback that can't put everything back says which files.
- Switching to a version kept as "unknown" left the newer version number on the server.
- File changes (resources, configuration, the token, the database) wait while an update or install runs on the server. Disabling or removing a resource on a running server tries again when it's in use and starts the resource again if it couldn't be moved.
- On Windows, closing the console window now stops the game servers before anything else (press Ctrl+C to give them all the time they need), and clicking into the window no longer pauses the panel.
- `latchadmin.json` is synced before saving and kept as `latchadmin.json.bak`, which the panel falls back to if the file is damaged. Leftover staging folders and half-made backups are removed at start.
- Game downloads retry dropped connections, GitHub's rate limit is explained in plain words, read-only files no longer block updates on Windows, and on Linux the server binaries stay executable.
- A panel self-update that can't move its files says exactly which ones to rename.

## 0.4.0

**Added**
- Spell-Box, a roleplay framework for Arcane MP by [Trident](https://github.com/Trident40), next to HMP Foundations: pick it when you install a server, or install and update it from the server's Resources tab. All its `sb-*` resources update together from its GitHub releases. It's in beta, and the panel says so.
- Database setup for Spell-Box: give an administrator login (or an existing database) and LatchAdmin writes the login into `sb-core/config/core.json`, where Spell-Box reads it. No first start is needed to create the file; everything else in it keeps Spell-Box's defaults.

**Changed**
- Framework updates keep everything inside the old resource folders that the new release doesn't ship, such as `config/` folders and database files, so settings carry over.
- A server runs one framework at a time. While HMP Foundations or Spell-Box is installed, the other can't be installed; its card says why.

## 0.3.1

**Added**
- Switch between game versions: the Updates tab lists the versions this server has had, and "Switch to" puts one back. The server stops and starts again around it, and the version you leave is kept too, so you can switch back. Your current `server.json` and `data/` stay unless you also choose to put back the ones from that time. Switching to a version older than the latest turns automatic game updates off, so the next restart doesn't install the latest again.
- Choose how many versions each server keeps (2 to 10, 5 by default). Only the newest copy of each version is kept.

**Changed**
- "Restore" on the Updates tab is replaced by "Switch to", which keeps the running version instead of overwriting it.

## 0.3.0

**Added**
- Wait until the server is empty: game updates, Latch script updates and daily restarts can wait until nobody is playing, up to a limit you set. When the time runs out, players get the usual restart countdown. A card shows how many are still on and when the wait ends, with "Apply now". Panel updates can also wait until every running server is empty (at most 6 hours, 1 hour for urgent releases).
- Diagnostics page: the panel's background tasks and their last errors, free disk space, and for each server the game port (same in the panel and `server.json`, shared with another server, answering, free while stopped), the server token, in-game notices and the resource monitor. Copy-ready firewall commands for Windows and Linux, and a support summary without folder paths, user names or secrets.
- Alert rules for staff Discord channels: server CPU, server memory, slow resources, machine memory and free disk space, each with a limit, how long it must last, a cooldown and the servers it applies to. A "back to normal" message follows when it recovers.
- Crash loop limit: after 5 crashes in 15 minutes (adjustable per server) LatchAdmin stops restarting the server, says so on the server page and sends a "Crash loop" alert. Starting it again resets the count.
- Flexible restarts: pick the weekdays for each daily restart time, add a one-off restart (at a time or in N minutes), skip only the next restart, and skip a restart when the server started recently. The server page shows when the next restart is, and the panel warns when updates are set to wait for a restart but there are no restart times.

**Fixed**
- In-game announcements and restart warnings now reach players on Kingdoms Connected and Mafia 2 Online too, not only Arcane MP. The `latchadmin` resource updates itself to 1.0.2 at the next server start.
- Restart messages on Discord say why the server restarted (daily, one-off, when empty, at the end of a wait, or by hand).

**Note**
- A daily restart limited to some weekdays is stored in a new format. If you go back to 0.2.x, set those restarts to every day first.

## 0.2.0

A cleanup release: many fixes to how servers start, stop and update, a panel that keeps itself up to date on screen, and clearer pages for people with limited permissions.

**Fixed**
- The in-game notice card could freeze players' notice overlay when a fourth notice arrived while three were on screen. The `latchadmin` resource updates itself to 1.0.1 at the next server start.
- Pressing Stop during a restart, a game update or a Foundations update is no longer undone when that finishes: the server stays stopped.
- Turning "Restart after a crash" off now applies to a running server, including a restart that is already counting down. A start from the panel resets the crash count and the wait between crash restarts.
- Switching panel updates to "off" drops an update that was downloaded on its own. The update card shows the downloaded version instead of a file path, leftover download files are cleaned up, and a panel update waits for running jobs and doesn't let new ones start.
- A failed version check no longer makes the latest versions disappear; the error is shown instead.
- A server install that fails half-way cleans up after itself, so trying again works. If the game installs but Foundations fails, the server is still added and Foundations can be installed from its Resources tab.
- Removing a resource now stops it by its real name, so a resource whose folder name differs doesn't keep running.
- Resource performance no longer switches itself off when the server is busy and answers slowly.
- With in-game notices turned off while a server runs, the resource stops quietly instead of logging a key error every minute. Announcements explain that notices start with the server's next start.
- Names with non-English letters are counted in characters, not bytes, so a 40-letter Turkish name is accepted.
- A status message that is turned off now shows its servers as offline in Discord instead of keeping the last player count.
- Changing a server's port also writes it to `server.json`.
- Removing a server cleans up everything kept for it (logs, alerts, status messages, user access) and waits for running jobs.
- A second Ctrl+C while the panel shuts down stops it at once.
- Today's console log showed 0 B in the log list on Windows.

**Changed**
- Pages keep themselves current: update progress started by the schedule or by someone else, the Latch link, Foundations, Discord alerts and status messages refresh on their own, and a note in the header says when the panel can't be reached.
- Stop and Restart ask first on a running server, naming the players who would be disconnected. Removing the server token and turning off someone's two-factor sign-in ask first too.
- People only see the controls they can use: configuration is read-only without "edit configuration", the update policy needs "server settings", "Check now" needs "update the panel", and the Users menu appears only for accounts you are allowed to change.
- Console logs moved to the Console tab and HMP Foundations to the Resources tab, next to the permissions they need.
- Dates, times and durations follow the panel language in all 8 languages, and every Activity entry has a readable name.
- Restart warnings allow up to 5 times, and the page says so. Texts that said new uploads or scripts apply right away now say they start at the next restart.
- Version numbers are compared in order everywhere, so a newer local version is never offered an older "update".

## 0.1.5

**Fixed**
- A server whose Foundations resources are links into a Foundations checkout (a development setup) now says so on its Updates tab, with the folder they point to, instead of offering an update that fails. The update is refused before the server is stopped, and every folder is checked before any of them is moved.
- The Foundations card picks up a change made outside the panel (like a git pull) within half a minute, and a version newer than the latest release no longer shows as an update.

## 0.1.4

**Added**
- Announcements on players' screens: write a message on the server's console page or its Settings and it appears at the top of every player's screen, in a card made for it (not the chat). Optionally with your name.
- Restart warnings: before each scheduled restart players see a countdown, by default 10, 5 and 1 minutes before. The times and the language (English or Turkish) are set per server.
- Both work through a small `latchadmin` resource that LatchAdmin keeps in the server's `resources/` folder and updates itself. It talks to the panel only on this machine, with a key of its own. It can be turned off per server.
- Six more languages for the panel: German, Spanish, French, Italian, Portuguese and Russian, next to English and Turkish. Pick one from the language menu; a new visitor gets their browser's language.
- Resource performance on the Performance tab: script time per tick, slowest tick, memory, garbage collection and slow ticks for every resource, charted for the heaviest ones over the last hour or six hours. LatchAdmin reads the server's own resource monitor once a minute, without filling the console.

**Changed**
- Every available update now shows a card at the top of the panel, not only urgent ones. Regular updates get a calm card ("LatchAdmin 0.1.4 is available") for the people who can install them; urgent ones stay red and are shown to everyone. Game updates for several servers on the same version share one card.

## 0.1.3

**Added**
- HMP Foundations for Arcane MP: install it with a new server or later from the server's Updates tab, and update its 30 resources together from the latest GitHub release. Old folders are kept in `backups/`, existing `data/` settings are never overwritten, and resources that clash with Foundations are listed.
- Database setup: give an administrator login of MySQL or MariaDB (XAMPP's `root` works) and LatchAdmin creates the database and a user with rights on it only, or enter an existing database. The administrator login is used once and not saved; the server gets its login as secret variables (`HMP_MYSQL_*`). Setting up a database needs every permission, since the panel connects to the host you enter.

## 0.1.2

**Added**
- A new start screen in the console: the Latch wordmark, the panel's addresses and, on first start, a setup box. On Windows the browser opens the setup page with the PIN already filled in; elsewhere, open the link in the box. Colors are used only in a real terminal (`NO_COLOR` turns them off).
- The folder picker's address bar takes a pasted path (quotes from Windows' "Copy as path" are removed).

**Fixed**
- The last point of a chart was cut off at the right edge.

## 0.1.1

A security update. Please update: Settings > Panel update, or let a panel on the default "urgent updates" setting install it once the release is marked urgent.

**Fixed**
- A user who could add servers could register another server's folder under a different spelling (a trailing dot, `\\?\`, a network path, an 8.3 short name) and reach that server's files and settings. Folders are now compared by identity, can't sit inside or around another server's folder or the panel's data, and adding an existing folder needs every permission, because the panel runs the program it finds there.
- Sign-in limits could be passed with parallel requests or by rotating IPv6 addresses, and a burst of requests could use gigabytes of memory. Attempts are now counted before the password is checked, IPv6 addresses are limited per /64, each username has its own limit (except on the machine itself, so an owner can't be locked out), at most four password hashes run at once, a two-factor code is checked and used up in one step, and setup locks after 50 wrong PINs except from localhost.
- A user who could edit configuration could read a secret variable by un-marking it. Showing a secret now needs its value typed again, and variables that change how the server loads code or trusts connections (`PATH`, `LD_*`, `NODE_*` except `NODE_ENV`, `OPENSSL_*`, `SSL_*` and similar) can't be set.
- Users with access to some servers could see and change Discord alerts and status messages for other servers.
- Windows junctions inside a resource were not treated as links, so extraction could write outside it. "Keep" rules now ignore case on Windows, short (8.3) names in archives are refused, and archives are limited to 20,000 files.
- Downloads are limited to MafiaHub's and Latch's own storage and GitHub's release hosts, not any storage account. A Latch package must name the script and version that was asked for.
- A two-factor code could be used more than once within its 90 seconds.
- A failed game update at a scheduled restart left the server stopped; it now starts the previous version again. Version numbers from Latch are accepted only as plain `x.y.z`.
- `server.json` is written readable by the panel's account only, values named like a token or secret are masked in the editor, and clearing the server token also removes it from the backup.
- Signed download links and local folder paths no longer end up in the console log or Discord messages.

**Added**
- `--trusted-proxy`: behind a reverse proxy, sign-in limits and the activity log see visitors' real addresses, and the session cookie is marked secure.

**Changed**
- SECURITY.md and the permission descriptions now say plainly that game servers run as the panel's account, so managing resources, editing configuration and adding servers amount to running code on the machine.

## 0.1.0

The first release of LatchAdmin, a web panel for MafiaHub game servers on Windows and Linux.

**Servers**
- Install Arcane MP, Kingdoms Connected and Mafia 2 Online servers from the official MafiaHub releases, or add a server folder you already have (Fallout MP, Mafia MP and Vanta MP too, by picking the server binary).
- Start, stop and restart, crash restarts with back-off, daily scheduled restarts.
- Live console with command suggestions from the server's `help`, clear and download.
- Resources: enable, disable, upload, restart while running.
- Configuration: environment variables (secrets encrypted), `server.json`, resource data files, MafiaHub server token.

**Updates**
- Game updates with a backup first, automatic roll back on failure and one-click restore.
- Panel self-update from signed GitHub releases: urgent only (default), all, or off; installed only while no server runs or at a scheduled restart.

**Latch**
- Link a Latch account with a code, install and update the scripts in your Library per server, by hand, at the next restart or right away.

**Watching**
- Statistics for every server and the machine: players, CPU, memory, uptime and crashes, 1 hour to 7 days.
- Discord staff alerts (crashes, restarts, updates, player records) and a public status message players can see, edited in place.
- Activity log.

**People**
- Users with 16 permissions in 6 groups, access to all or chosen servers, generated passwords, two-factor sign-in.

Download `latchadmin-windows-amd64.exe`, `latchadmin-linux-amd64` or `latchadmin-linux-arm64` below. `SHA256SUMS` lists every file's hash and is signed (`SHA256SUMS.sig`, Ed25519) with the key built into the panel.
