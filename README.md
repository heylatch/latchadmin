# LatchAdmin

**A web panel for MafiaHub game servers.** Run one file, open your browser, and install, run, update and watch your Arcane MP, Kingdoms Connected or Mafia 2 Online servers from there. Made by [Latch](https://heylatch.app), open source under the MIT license.

## What it does

**Servers**
- Install a server from the official MafiaHub release in seconds (only the server files are downloaded, not the game client), or add a server folder you already have without changing any file in it.
- Start, stop and restart. Crash restarts with back-off and daily scheduled restarts. A server that keeps crashing (5 times in 15 minutes by default, set per server under **Settings → Restart after a crash**) isn't restarted again until someone starts it, and the panel shows why.
- Restart schedule under **Settings → Daily restarts**: each time can run every day or only on chosen weekdays. Add a one-off restart (at a time, or in 5 to 1440 minutes), skip only the next scheduled restart (written to the activity log), and skip a scheduled restart when the server started less than N hours before it (0 to 12, off by default). The server page shows when the next restart is and whether it's skipped. One-off restarts get the same in-game warnings as scheduled ones.
- Wait for an empty server: daily restarts can wait until no one is playing (**Settings → Daily restarts → Wait until the server is empty**, up to 1 to 12 hours, 2 by default, off by default). Empty means two player counts of 0 in a row from the once-a-minute player check. If players are still on when the wait runs out, the server restarts then, after the usual in-game warnings. The server page and the overview show what's waiting and until when, with **Apply now** and **Stop waiting**. Applying a waiting game update takes the game update permission. Restart times are the panel machine's time, and the panel shows them in that time whatever the browser's time zone.
- Live console with command suggestions taken from your server's own `help`, plus clear and download.
- Resources: list, enable and disable, upload a .zip, restart one while the server runs.
- Configuration: environment variables (secrets stored encrypted), `server.json`, resource `data/*.json` and the MafiaHub server token.

**Ready-made frameworks (Arcane MP)**
- Pick a framework when you install a server, or install one later from its Resources tab, and update all of its resources together:
  - [HMP Foundations](https://github.com/arcane-mp/foundations), the open-source gameplay framework: 30 resources for characters, inventory, houses, admin tools and more. Your `data/` settings are never overwritten, and resources that clash with it are pointed out.
  - [Spell-Box](https://github.com/Trident40/spell-box) by [Trident](https://github.com/Trident40) (beta, early days, not for a live server yet): a roleplay framework built around school life, with sorting, classes, house points and exams, then jobs, gangs and Gringotts after graduation. [Docs](https://trident40.github.io/spell-box-docs) · [Discord](https://discord.gg/tkCjNeGZY6). Spell-Box itself sends an anonymous server count (a random id, its version and a rough player range) about twice a day; turn it off with `"counter": {"enabled": false}` in `resources/sb-core/config/core.json`. That traffic comes from Spell-Box, not from LatchAdmin.
- Both are full roleplay frameworks, so a server runs one of them: while one is installed, the other can't be. To switch, remove the installed one's resources first.
- An update moves the old resource folders to `backups/` and carries over whatever the server or you added inside them (`config/` folders, `data/`, database files). Resource folders linked into a git checkout are left alone; update those with git.
- Set up the database like txAdmin does: give an administrator login of MySQL or MariaDB (XAMPP's `root` works) and LatchAdmin creates the database and a user that can only use it, or enter a database you already have. The administrator login is used once and not saved. Foundations gets the login as the server's secret variables (`HMP_MYSQL_*`); Spell-Box only reads it from `resources/sb-core/config/core.json`, so LatchAdmin writes it there, in plain text, and leaves the rest of that file as it is.

**Updates**
- Game updates in one click, with a backup first. Switch back to an earlier version from the Updates tab; each server keeps the last 2 to 10 versions it had (5 by default).
- Install new game versions by hand, at the next scheduled restart, or when the server is empty (right away if it's stopped; after the server's wait limit, with a warned restart). If updates wait for a restart but the server has no daily restarts, the panel warns you.
- LatchAdmin updates itself from signed GitHub releases.

**Latch scripts**
- Link your [Latch](https://heylatch.app) account and install the scripts you bought on each server.
- Keep them up to date by hand, at the next restart, when the server is empty (the resource is reloaded once no one is playing), or right away.

**Players and moderation**
- A **Players** tab per server: who is online with kick, warn and ban, who can join (everyone, admins only or a whitelist), bans, the player history and a log of who did what. Link your game account and the same tools are in the in-game admin menu.
- Player reports (off by default, **Players → Reports**): players type `/report` and what happened in the game chat (you choose the command). Staff sees new reports in the panel and as a card in the game, takes them on and closes them, and the player is told in chat. At most 3 reports per player in 10 minutes, 5 open ones per player, and 30 new ones per server in 10 minutes.
- Connection queue (Arcane MP, off by default, **Players → Joining → Queue**): when the server is full, players wait in line and see their place. Keep up to 64 slots for linked admins and a priority list. LatchAdmin reads the number of slots from `maxplayers` in `server.json` when the server starts.
- Presets (**Settings**): ready-made reasons for warnings, kicks and bans, the same for every server.
- Automatic bans (off by default, per server): a player who gets 2 to 10 warnings within the days you choose is banned for the length you choose. Warnings from before the player's last ban don't count, and the rule also applies to warnings from users who can't ban.
- Notes about a player for your staff, up to 50 per player. Players never see them.

**Watching**
- Statistics for every server and the machine: players, CPU, memory, uptime and crashes, from 1 hour to 7 days.
- Discord alerts for your staff: crashes, crash loops, restarts, game and panel updates, script updates, player records, moderation (kicks, warnings, bans, possible ban evasion and new player reports), and alert rules for high CPU or memory, a slow resource, machine memory and low disk space.
- Announcements and restart warnings on players' screens: write a message in the panel and it shows at the top of every player's screen, and before each scheduled or one-off restart players get a countdown (10, 5 and 1 minutes by default). LatchAdmin keeps a small `latchadmin` resource in the server for this. It works on Arcane MP, Kingdoms Connected and Mafia 2 Online.
- Resource performance: the script time, memory and slow ticks of every resource, from the server's own resource monitor.
- A public status message for your players: which servers are online, how many are playing and how to connect, kept up to date in one Discord message.
- Activity log of who did what.
- Diagnostics (**Panel → Diagnostics**, for users who can change panel settings): the panel's version, system, uptime and free disk space; when each background task (scheduler, statistics, version check, Latch report, script updates, status boards) last ran and its last error; and for each server you can see, whether its port in `server.json` matches the panel, another server uses the same port, the game port answers while it runs, the port is free (UDP and TCP) while it's stopped, the MafiaHub server token is set, the in-game notices bridge is connected and the resource monitor works. It also gives copy-ready firewall commands for each server's port and a **Copy for support** button for a plain-text summary without folder paths, user names, tokens or other secrets. The checks run when you open the page or press **Run again**, only on this machine.

**Languages**
- The panel speaks English, German, Spanish, French, Italian, Portuguese, Russian and Turkish. In-game texts come in the same eight languages, set per server; Discord messages come in English or Turkish.

**People**
- Users with 24 permissions in 8 groups (txAdmin style), access to all servers or chosen ones, generated passwords and two-factor sign-in.

## Supported games

| Game | Install from LatchAdmin | Add an existing server |
| --- | --- | --- |
| Arcane MP | Yes | Yes |
| Kingdoms Connected | Yes | Yes |
| Mafia 2 Online | Yes | Yes |
| Fallout MP | When MafiaHub publishes a release | Yes (pick the server binary) |
| Mafia MP | When MafiaHub publishes a release | Yes (pick the server binary) |
| Vanta MP | When MafiaHub publishes a release | Yes (pick the server binary) |

## Quick start

### Windows

1. Download `latchadmin-windows-amd64.exe` from [Releases](https://github.com/heylatch/latchadmin/releases/latest).
2. Put it in its own folder (for example `C:\LatchAdmin`) and double-click it. Windows SmartScreen may say the app is unrecognised: choose **More info → Run anyway**. The exe isn't code-signed yet; every release lists the exe's SHA-256 in `SHA256SUMS` so you can check it.
3. A window opens with the panel's address and a first-time setup box. Your browser opens the setup page with the **setup PIN** already filled in; if it doesn't, Ctrl+click the link in the box (or open `http://localhost:40120` and type the PIN).
4. Create the owner account.

Keep the window open while the panel runs. To stop the panel, press **Ctrl+C** in the window: your game servers stop cleanly (they save and quit) and start again with the panel. Closing the window instead gives them only a few seconds before Windows ends everything.

Game servers need the [Microsoft Visual C++ Redistributable](https://aka.ms/vs/17/release/vc_redist.x64.exe) (2015–2022, 14.40 or newer). LatchAdmin checks for it before it installs a server; if it's missing or too old, **Install Visual C++** downloads it from Microsoft and installs it. Windows may ask for permission on the machine LatchAdmin runs on.

### Linux

```sh
sudo useradd --system --create-home --home-dir /opt/latchadmin latchadmin
sudo -u latchadmin curl -L -o /opt/latchadmin/latchadmin https://github.com/heylatch/latchadmin/releases/latest/download/latchadmin-linux-amd64
sudo chmod +x /opt/latchadmin/latchadmin
```

Use `latchadmin-linux-arm64` on ARM machines. Then run it as a service:

```ini
# /etc/systemd/system/latchadmin.service
[Unit]
Description=LatchAdmin
After=network-online.target
Wants=network-online.target

[Service]
User=latchadmin
WorkingDirectory=/opt/latchadmin
ExecStart=/opt/latchadmin/latchadmin --data /opt/latchadmin/data
Restart=always
KillMode=mixed
# A game update or install in progress is allowed to finish before the servers stop.
TimeoutStopSec=900

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now latchadmin
journalctl -u latchadmin | grep -A4 'First-time setup'
```

Don't run it as root. The service user must be able to write to `/opt/latchadmin` (data and self-updates).

### Reaching the panel from another computer

The panel listens on port **40120** on every network interface. Open that TCP port in the firewall to reach it from home, and use HTTPS before signing in over the internet:

- pass `--tls-cert` and `--tls-key` with your certificate, or
- put it behind a reverse proxy that handles HTTPS (Caddy, nginx) and pass `--trusted-proxy 127.0.0.1`, or
- keep it private with `--host 127.0.0.1` and reach it through an SSH tunnel: `ssh -L 40120:127.0.0.1:40120 your-server`.

## Adding a server

**Add server** offers two ways:

- **Install a new server:** choose the game, a name, an empty folder and the port. The panel downloads the latest release from MafiaHub, sets up `resources/`, `data/` and `logs/`, and writes the port into `server.json`.
- **Use an existing server:** choose the folder with your server binary. LatchAdmin finds the game and port, and copies the variables your start script used (`server.env`, `.env`, `latch.env`). Nothing in the folder changes. From then on, start the server from the panel, not from your own script.

Players connect on the game port over **UDP and TCP**; open both in the firewall.

### MafiaHub server token

To show your server in the in-game server browser, register it on [mafiahub.dev](https://mafiahub.dev/) (name, IP, port, location, language and the mod) and paste the token you get there. You can do it while adding the server or later under **Configuration → MafiaHub server token**. The panel stores it in `server.json` and never shows it again. Without a token the server still runs, but players can only join with its address.

## Latch scripts

1. Open the **Latch** page and choose **Link with Latch**. The panel shows a code; approve it on heylatch.app. The panel receives a key that can only list and download the scripts in your Library and send the panel's report every 15 minutes (versions and installed Latch scripts, see [docs/TELEMETRY.md](docs/TELEMETRY.md)). You can revoke it any time on heylatch.app under Settings > API keys.
2. Add your license key as `LATCH_LICENSE` under **Configuration → Environment variables** (mark it secret). Your keys are at [heylatch.app/app/keys](https://heylatch.app/app/keys).
3. On each server's **Latch scripts** tab, install scripts and choose how they update: when you click Update, at the next restart, when the server is empty, or right away.

Latch can repackage a version without changing its number (a protection refresh does that); the server console then says to download it again. LatchAdmin treats that like a new version: the tab offers **Update** with a note, and scripts set to update automatically download the new package themselves.

## Scripting

The `latchadmin` resource LatchAdmin keeps in each server has an API for your own resources. Server events tell your scripts what admins did (`Events.on('latchadmin:godmode', ...)`: noclip, godmode, freezes, teleports, kicks, warnings, bans, weather, announcements, players turned away and more), client events tell a player's own client about their godmode, noclip, freeze and warnings, and exports (`Imports.get('latchadmin')`) let a script check who is an admin, switch godmode, teleport, change the weather, kick, warn, ban, announce, edit the whitelist and refuse admin actions with guards. Moderation from a script goes through LatchAdmin's checks and is logged as `script <label>`; a script ranks below every panel user.

Events, payloads, exports, limits and TypeScript declarations: [docs/scripting.md](docs/scripting.md).

## Users and permissions

The first account has all permissions. Under **Users** you can add people with exactly the permissions they need, grouped like this:

| Group | Permissions |
| --- | --- |
| Servers | start/stop/restart, server settings, add servers, remove servers |
| Console | see the console, send commands |
| Resources | manage resources |
| Configuration | see configuration, edit configuration |
| Updates | game updates, Latch scripts |
| Panel | manage users, panel settings, update the panel, Latch account, activity log |
| Players | see players, whitelist and the queue (its priority list, and with server settings its switch and slots), kick and warn (and write notes), ban, player reports |
| In-game menu | tools for yourself, actions on players, weather and time |

Each user also gets access to all servers or only chosen ones; other servers don't appear for them at all. Nobody can give a permission or a server they don't have themselves.

Game servers run as the same system account as the panel, so *manage resources*, *edit configuration* and *add servers* let someone run code on the machine. Give them only to people you'd trust with it. Adding an existing server folder needs every permission.

## Discord

Both kinds of message use a Discord webhook (Discord: Server settings → Integrations → Webhooks → New webhook → Copy webhook URL) and can be in English or Turkish. Webhook URLs are stored encrypted.

**Staff alerts.** Under **Notifications → Staff alerts**, pick the events and the servers a channel hears about. Messages carry the event, the server's name and details like versions or player counts, never config, keys or console output. The **Moderation** events also carry player names, who did it, the reason, a ban's length, and for a new report its text and the names of players nearby, so pick them only for a channel your staff reads. No message holds an account, Steam, Discord or hardware ID. A banned player who keeps trying with another account posts at most once per account in 10 minutes, and a server posts at most 20 moderation messages a minute: when there were more, one message says how many, and the player log has them all. Crashes and other alerts are sent ahead of moderation messages. Set **Settings → Public address** to get an "Open in panel" button on each message.

**Alert rules.** Also under **Notifications**, five preset rules post to the webhooks that tick **Alert rules**: a server's CPU above a share of one core, a server's memory above some GB, any resource's script time per tick above some ms (the message names the resource; needs the game's `resmon`), the machine's memory above a percentage, and free space below some GB on the panel's drive or a server's drive (the message names the drive, such as `C:` or `/`, or says "a network drive", never a folder). Each rule has an on/off switch, a limit, how many minutes the value must stay past it, how often it may post at most (default every 30 minutes) and, except machine memory, the servers it covers. A rule sends one alert when it trips and one "back to normal" message once the value has stayed back for a minute; a trip inside the quiet time sends nothing, and neither does its recovery. Resources of one server that trip at the same time share one message that names the slowest three. Machine memory and disk space alerts go only to webhooks that cover every server. Rules are checked with the statistics the panel already collects (CPU and memory every 15 seconds, averaged over the last minute for CPU, resources once a minute), and their state is kept in memory, so a panel restart starts them over. The card also lists the crash-loop limit, which is set per server. Only users with access to every server can change the rules.

**Public server status.** Under **Notifications → Public server status**, add a message for a channel your players can see. Choose the servers, the address players connect to for each one, a short "how to join" text and up to 3 link buttons (Discord invite, website, rules); the dialog shows a preview. The panel posts one message and edits it in place when a server goes up or down or the player count changes (at most once a minute, and at least every 5 minutes so "Updated" stays current). When the panel shuts down, the servers show as offline. It shows only what you chose: never the panel's address, config or console. "Post again at the bottom" moves the message under newer ones in the channel.

## Updates

- **Game:** the server's **Updates** tab shows the installed and latest MafiaHub versions. Updating stops the server, backs up the runtime, `server.json` and `data/`, installs the new version and starts it again; if anything fails the backup is put back. Under **Versions**, **Switch to** puts back a version the server had before: the server stops and starts again, the running version is kept so you can switch back, and your current `server.json` and `data/` stay unless you tick the box to put back the ones from that time. MafiaHub only offers the latest release for download, so the list holds the versions this server has run. Set to **When the server is empty**, a new version installs once no one is playing, at once on a stopped server, and with a warned restart when the server's wait limit (**Settings → Daily restarts**) runs out. If that update fails, the same version isn't tried again on its own when the server empties (so a busy server isn't restarted for it over and over); press **Update** to try again, or it goes in with a newer version or a daily restart.
- **Panel:** under **Settings**, choose whether LatchAdmin installs urgent updates by itself (default), every update, or none. Updates install only while no server is running or at a daily scheduled restart (not a one-off restart or **Apply now**), so players aren't kicked by a panel update. With **Only when every server is empty** on (off by default), a downloaded update also waits until no one is playing on any running server, and installs as soon as they're all empty; after 6 hours (1 hour for an urgent release) it installs by the usual rule again.
- **Update cards:** every available panel or game update shows a card at the top of the panel until it's installed: a calm one for regular updates (shown to the people who can install them) and a red one, shown to everyone, when the Latch team marked the release urgent.

## Options

| Flag | Default | |
| --- | --- | --- |
| `--port` | `40120` | Web panel port |
| `--host` | `0.0.0.0` | `127.0.0.1` makes the panel reachable from this machine only |
| `--data` | `latchadmin-data` next to the binary | Settings, users, logs, statistics. Give it a folder of its own: on Windows only the panel's account and administrators can open it |
| `--tls-cert`, `--tls-key` | | Serve HTTPS with your certificate |
| `--trusted-proxy` | | Address or CIDR range of your reverse proxy, so sign-in limits and the audit log see visitors' real addresses |
| `--version` | | Print the version and exit |

Everything the panel keeps is in the data folder:

| In the data folder | What it holds |
| --- | --- |
| `latchadmin.json` | Settings, servers, users, Discord webhooks, alert rules and presets, with secrets encrypted. `latchadmin.json.bak` is the copy from before the last change |
| `secret.key` | The key those secrets are encrypted with (protected with Windows DPAPI or `0600`) |
| `players/` | Per server: `<server>.json` with who can join, the whitelist and its requests, bans, warnings, player reports, staff notes, the queue's priority list and the players seen (with a `.bak` like above), and the player log `<server>-log.jsonl` |
| `audit.jsonl`, `audit-busy.jsonl` | The activity log, in two files: sign-ins and changes in the first, console commands, failed sign-ins and the like in the second. Older parts are numbered (`audit.jsonl.1` …) |
| `metrics.json.gz` | The performance history |
| `servers/<server>/console/` | The daily console logs |

Back up the whole folder, together with your server folders. `latchadmin.json`, `secret.key` and `players/` are what can't be made again: without `players/` the bans, the whitelist, warnings, reports and notes are gone, and without `secret.key` the encrypted values in `latchadmin.json` can't be read. On Windows that key opens only for the Windows account that runs the panel, so a copy restored under another account or on another machine can't read them. The rest is history: logs and charts.

## Troubleshooting

- **A server exits right after starting on Windows (exit code 3221225781):** Windows couldn't find a DLL the server needs. The server's page names the file, and installs Visual C++ when that is what's missing.
- **"Server will not be announced to masterlist" in the console:** the MafiaHub server token is missing.
- **Players can't connect:** open the game port for both UDP and TCP, and check that the port in `server.json` matches the one you registered on MafiaHub. **Panel → Diagnostics** points out port clashes and ports in use, and has the firewall commands for each server.
- **Forgot your password:** another user with the "manage users" permission can set a new one. If you're the only user, stop the panel, move `latchadmin-data` away and set up again (your servers' files are untouched; add them back with "Use an existing server").

## Trust

LatchAdmin is open source so you can check exactly what it does:

- It only connects to `api.heylatch.app`, `api.mafiahub.dev`, GitHub and their download hosts, and the Discord webhooks you add. The list is in [`internal/netx/netx.go`](internal/netx/netx.go) and is enforced on every request and redirect. The one exception is the MySQL or MariaDB server you enter when you set up a database for a framework: the panel connects to it directly, only users with every permission can set one up, and link-local addresses (such as cloud metadata services) are refused.
- **Latch can't reach your panel or your servers.** The panel calls Latch, never the other way round, and no command comes from Latch. Latch scripts are code and run on your server, but only the versions you install (or chose to update automatically).
- Panel updates install only when their Ed25519 signature checks out against the key built into the binary.
- What the panel tells Latch is in [docs/TELEMETRY.md](docs/TELEMETRY.md): without an account, only an anonymous version check you can turn off; with a linked account, a short report that the panel shows exactly on its Latch page.

See [SECURITY.md](SECURITY.md) for the full model and how to report a vulnerability.

## Building from source

Needs Go (the version in `go.mod`) and Node.js 22.

```sh
cd ui && npm ci && npm run build && cd ..
go build -o latchadmin ./cmd/latchadmin
go test ./...
```

`npm run dev` in `ui/` serves the interface with hot reload and sends `/api` to a panel on `127.0.0.1:40120` (set `LATCHADMIN_URL` to change it). See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).
