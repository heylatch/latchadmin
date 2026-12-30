# Security

## Reporting a vulnerability

Please report it privately through GitHub: **Security → Report a vulnerability** on this repository. Don't open a public issue. We'll answer within a few days and credit you in the release notes if you'd like.

## Security model

LatchAdmin runs on a game server machine with the rights of the account that starts it, and it starts game servers. It is built so that neither the network nor Latch can turn it into a way into that machine.

### Who can control the panel

- **Setup:** until an owner exists, the setup page needs a 6-digit PIN printed only to the panel's console. Five wrong PINs replace it, and after 50 wrong PINs setup is locked for everyone except the machine itself (localhost) until the panel restarts. A request that came through a proxy never counts as the machine itself.
- **Sign-in:** argon2id password hashes (at most four computed at once); optional TOTP two-factor codes, each usable once. Attempts are counted before the password is checked: 10 per address (IPv6: per /64) and 30 per username per 15 minutes, then a wait. The per-username limit doesn't apply on the machine itself, so nobody can lock an owner out of `http://localhost:40120` or an SSH tunnel.
- **Password checks after sign-in** (changing the password, turning 2FA off, linking a game account): 10 wrong ones per user per 15 minutes, so an open session can't be used to guess the password.
- **Request limits:** a request without a session may send 8 KB and has 15 seconds to do it; with a session it has 2 minutes (resource uploads have no time limit). The panel keeps at most 256 connections open per address (IPv6: per /64) and 2048 in all; this machine and trusted proxies aren't limited or counted.
- **Behind a reverse proxy:** pass `--trusted-proxy <address>` so the panel takes the visitor's address from `X-Forwarded-For` (the last address in it that isn't a trusted proxy) and HTTPS from the last `X-Forwarded-Proto`. Without it the addresses in those headers are ignored, because anyone can send them, and all visitors share the proxy's address and its sign-in limit. Always set it behind a proxy.
- **Sessions:** random 256-bit tokens in an `HttpOnly`, `SameSite=Strict` cookie. Only their SHA-256 is stored. Changing a password signs out other sessions.
- **Request forgery:** every state-changing request must carry an `X-LatchAdmin` header, which a browser only sends from the panel's own pages (the panel has no CORS), and its `Origin`, if present, must match the panel's host.
- **Permissions:** each user has a set of permissions (24, in eight groups, or "all") and access to all servers or chosen ones. A server the user can't access answers as if it didn't exist. Nobody can grant a permission or server they don't hold, or change a user who holds more than they do.
- **Activity log:** sign-ins, user changes, settings, updates and other changes are kept apart from what anyone can repeat quickly (console commands, failed sign-ins, starts and stops, player actions), so a flood of those doesn't push the changes out. Texts in it are shortened, and characters that could hide something are written out. Both logs together take at most 70 MB (77 MB while another program holds one of the files); the oldest entries go first. Someone who may change things can still push old entries out with tens of thousands of changes, so copy the log elsewhere if you have to keep it.
- **Headers:** a strict Content-Security-Policy (no inline scripts), `X-Frame-Options: DENY`, `nosniff`, `no-referrer`.

Serve the panel over HTTPS before signing in across the internet (see the README).

### What the panel connects to

All outgoing web traffic goes through [`internal/netx`](internal/netx/netx.go), which allows HTTPS to these hosts only, on every request and every redirect. The one connection outside this list is the database server you set up for a framework (HMP Foundations or Spell-Box), described below the table.

| Host | Why |
| --- | --- |
| `api.heylatch.app` | Account link, Library, version manifest, panel report |
| `api.mafiahub.dev` | Game server releases |
| MafiaHub's and Latch's own storage on `r2.cloudflarestorage.com` (two account hosts, listed in the code) | Release zips and Latch packages (signed, short-lived links) |
| `api.github.com`, `github.com`, `release-assets.githubusercontent.com`, `objects.githubusercontent.com` | LatchAdmin releases, and the releases of HMP Foundations (`arcane-mp/foundations`) and Spell-Box (`Trident40/spell-box`) |
| `aka.ms`, `download.visualstudio.microsoft.com` | The Microsoft Visual C++ Redistributable game servers need on Windows, only when someone with the permission to add servers presses **Install Visual C++**. It runs only if its Authenticode signature is valid and the signer is Microsoft Corporation ([`internal/windeps`](internal/windeps/windeps_windows.go)) |
| `discord.com`, `discordapp.com` (and `canary.`/`ptb.`) | Discord webhooks you add for staff alerts and public status messages; only `/api/webhooks/` URLs are accepted. Alerts carry the event, the server name and figures such as CPU, memory, a resource's name or a drive label (`C:`, `/`, a device name or file system type; a network share is just "a network drive"), never a folder path. Moderation messages (kicks, warnings, bans, possible ban evasion, new player reports) go only to webhooks that picked them, and carry player names, who did it (a panel user or `script <label>`), the reason, a ban's length and end, and for a report its text and the names of players nearby: never an account, Steam, Discord or hardware ID or an address. What players write is escaped, so it can't become a link, formatting or a mention. Machine-wide alerts (machine memory, disk space) go only to webhooks that cover every server, since a drive's message names every server on it; status messages carry only the servers, addresses, text and links you chose |

The panel also checks each game server's health at `127.0.0.1:<game port>`. The Diagnostics page, when someone opens it, asks the same address and, for a stopped server, takes its game port for a moment on this machine (UDP and TCP) to see whether another program holds it; it sends nothing anywhere. Its "Copy for support" text goes only to the clipboard of the person who presses it, with folder paths, user names, server tokens, environment values and keys taken out. When you set up a database (for HMP Foundations or Spell-Box), it connects directly to the MySQL or MariaDB server you enter, outside the allow-list, and only for that: to test the login, or once with an administrator login to create the database and its user. Only users with every permission can do this, because the panel connects to whatever host they enter, and link-local addresses (`169.254.0.0/16`, `fe80::/10`, where cloud providers serve instance metadata) are refused. The administrator login is never saved. The game server's own login is stored as encrypted secret variables for Foundations; Spell-Box reads its login only from `resources/sb-core/config/core.json`, so there it is written in plain text (readable by the file's owner only on Linux), like any setting the game server reads from its own files. Both frameworks are downloaded from GitHub (`arcane-mp/foundations` and `Trident40/spell-box` releases) through the allow-list above. Spell-Box itself sends an anonymous server count to its author about twice a day unless you turn it off in that same file (`"counter": {"enabled": false}`); that request comes from the game server, not from LatchAdmin.

### Latch has no way in

- The panel makes every request. There is no listening socket, websocket, command queue or remote setting through which Latch, or anyone controlling Latch, can reach the panel or a server.
- Answers from Latch are data: version numbers (accepted only as plain `x.y.z`), urgent flags, an optional free-text note per release (shown as plain text on the update card, never as HTML or a link), and download links that still have to pass the allow-list above. No command and no file path comes from them.
- **Latch scripts are code from Latch, and they run.** That's what installing one means. A package is installed only when you install or update it, or when you chose automatic updates for that script (off by default), and its `latch.json` must name the exact script and version that was asked for. If you want to review every script update, keep the default.
- The Latch admin page can only read what panels report and mark a release urgent, optionally with a note. An urgent mark shows a red card with that note; with the default "urgent updates" policy it lets the panel install a **signed** LatchAdmin release. It never updates a game server without the owner.

### Game servers and frameworks from their publishers

MafiaHub's game server releases, HMP Foundations and Spell-Box aren't signed in a way the panel could check. The panel downloads them over HTTPS from the hosts above and trusts what it gets: whoever controls the publisher's account or storage decides what runs on your machine after an install or update. Nothing of this is installed without you, unless you chose automatic game updates.

### Updates of LatchAdmin itself

Releases are built and signed in GitHub Actions ([`.github/workflows/release.yml`](.github/workflows/release.yml)). `SHA256SUMS` starts with `# latchadmin <version>` and is signed with an Ed25519 key kept only as a GitHub Actions secret. The panel downloads the binary from `github.com`, checks the signature against the public key built into it ([`internal/selfupdate`](internal/selfupdate/selfupdate.go)), checks that the signed file names the version it asked for, and checks the binary's hash. It refuses anything else, and never installs an older version.

### Files

- Zip archives (game releases, resources, Latch packages) are extracted with checks against path traversal, absolute paths, Windows device names and trailing dots, links, and size limits ([`internal/archive`](internal/archive/archive.go)).
- LatchAdmin never writes through a symbolic link or Windows junction into a resource, and never overwrites a resource folder that isn't a Latch package. Archives may hold at most 20,000 files; on Windows, short (8.3) names are refused and the "keep" rules ignore case.
- A server folder can't be (another spelling of) a folder another server uses, sit inside one, or hold one; folders are compared by identity, not by text. Adding an existing folder needs every permission, because the panel runs the program it finds there.
- `server.json` and its backup are written with mode `0600`: on Linux only the panel's account can read them. Windows ignores that mode, and LatchAdmin doesn't change permissions on server folders, so there the folder's own permissions decide.
- The configuration page masks values in `server.json` whose name, or the name of anything around them, looks like a secret's (it contains pass, pwd, secret, token, key, license or auth), for everyone. In `data/*.json` they are masked for users who can't edit the configuration; users who can see these files as they are. A secret under another name isn't recognised.
- Removing a resource moves it to `backups/removed-resources`; game updates make a backup first.
- Installing or updating a framework (HMP Foundations, Spell-Box) moves the old resource folders to `backups/<framework>-<version>-<time>`, and the newest three of these are kept per framework. They hold the old resources' own files as they were, so a Spell-Box backup includes `sb-core/config/core.json` with the database password in plain text. Delete a backup folder you don't need, or protect `backups/` like the server folder itself. Updating a Latch script keeps the replaced version (with its `config.json` and `data/`) under `backups/scripts/<folder>/`, also the newest three.

### Secrets at rest

The Latch account key, environment values marked secret, TOTP secrets, the Discord webhook URLs for staff alerts and public status messages, and each server's key for the latchadmin resource are encrypted with AES-256-GCM. The key lives in `latchadmin-data/secret.key`, protected with Windows DPAPI for the account that runs the panel, or with `0600` permissions on Linux. Secret values are never sent back to the browser.

On Windows, LatchAdmin restricts its data folder at every start: the account that runs the panel, SYSTEM and Administrators get full access, everything inside inherits exactly that, and files that belonged to another account go to the panel's. A file that has another name elsewhere (a hard link) is replaced by a private copy; the other name keeps the old content. Links inside the folder and anything the panel's account isn't allowed to change are left as they are, and so is everything inside a folder that couldn't be restricted. Nothing is changed on a network drive, on a drive that isn't NTFS, when the data folder is a whole drive or a home folder, or when a server folder is inside it. In all these cases the panel starts all the same and logs one line that says why, or how many entries aren't protected and which is the first; those may still be open to other accounts. It can't undo what happened before: another account that could read the folder earlier may have a copy. The folder for the Visual C++ installer gets the same permissions the moment it is made, and nothing is installed if that fails.

### The latchadmin resource (notices, admin menu, whitelist, bans, reports, queue)

For everything it does in the game, LatchAdmin writes a small resource of its own into each server's `resources/latchadmin` (the files are built into the panel, nothing is downloaded) and replaces it when it changes. It never touches a `resources/latchadmin` folder it didn't create. Turning the resource off for a server removes it at the server's next start; until then it keeps checking the bans and the whitelist it last heard of.

The resource talks to the panel over a second listener that LatchAdmin opens on `127.0.0.1` only, on a random port, with a key that belongs to that one server, changes at every start and is passed in the server's environment. With that key it can:

- **Ask what it needs to know:** notices to show, kicks, warnings and chat lines to deliver, the whitelist, bans, linked admins with their in-game permissions, the queue's settings and priority list, presets and texts.
- **Report what happens:** who joins and leaves with their name, account ID and the Steam, Discord and hardware IDs their game reports, who was turned away, who waits in the queue, and what admins do in the menu. This stays in the panel's data folder (the queue only in memory). No addresses are sent, and nothing of it goes to Latch.
- **Pass on what an admin does in the in-game menu.** The panel finds the panel user linked to that game account, checks their permissions, server access and rank itself, and refuses players it doesn't see on the server.
- **Pass on a player's report.** Besides linking an account, this is the only thing a player without a panel user can make it do. It works only while reports are on for the server and the panel sees the player on it. The panel cleans the text (5 to 300 characters) and keeps at most 5 open reports per player, 30 new ones per server in 10 minutes and 300 in all.
- **Pass on what a server script asks for** through the resource's exports: kick, warn, ban, unban, announce and whitelist entries. A script ranks below every panel user. It can't see or change reports, notes, presets or the queue's priority list.

Reports are shown only to users with the *player reports* permission; the player log and the activity log say that there was a report, not what it said. Notes are shown to users who can see players, and never sent to the game except to such an admin's own menu. An automatic ban follows the server's own rule, so it can ban a player for a warning given by someone who can't ban; it never reaches a panel user the author of the warning doesn't outrank, because the warning itself is refused.

The queue only goes by the account ID the game itself proves. Steam, Discord and hardware IDs are reported by the player's game and can be faked, so they never give anyone a reserved slot or a better place.

Any code running in the game server can use the key, so scripts on a server can do all of this for that server.

What the panel keeps about players, per server, in `latchadmin-data/players/`: account ID, player names (the last 10), Discord name, the Steam, Discord and hardware IDs their game reported, first and last visit, sessions and play time (up to 20,000 players), whitelist entries and requests, the queue's priority list, bans, warnings, reports (the newest 300), staff notes, and a log of joins and admin actions (up to 20 MB). It stays on this machine and isn't sent to Latch. IP addresses of players aren't sent to the panel. Removing a server from the panel deletes its player files.

Bans and who can join are checked by this resource only. Turning it off while there are active bans needs the *Ban players* permission too, and while not everyone may join, *Manage who can join*. The Resources tab doesn't stop, disable or remove it. If its check fails while bans or a join mode are in force, the player is turned away.

### Game servers

Servers get a minimal environment (system paths plus the variables you set), not the panel's full environment. Variables that change how a program loads code (`PATH`, `LD_*`, `NODE_OPTIONS` and similar) can't be set from the panel. On Windows servers run in a job object, and on Linux they get a parent-death signal, so they never outlive the panel as orphans.

**Servers run as the same operating-system account as the panel.** Code a server runs (resources, Latch scripts) can therefore read what that account can read, including the panel's data folder. Treat these permissions as trust in the person, not as limits: *manage resources* (which installing a Latch script that isn't on the server yet also needs), *edit configuration* and *add servers* let someone put code on the machine. Give them only to people you'd trust with the machine, and run LatchAdmin under its own account (not root, not an administrator), as the README's Linux service does.

*Send commands* gives the server's whole console, and LatchAdmin doesn't try to judge commands: with it someone can stop any resource, `latchadmin` included, and so switch off bans and the whitelist until the next start, or do whatever the commands of your scripts allow. *Latch scripts* on its own only updates scripts that are already on the server: the panel knows them by the script ID Latch writes into every package, and a package for another ID is refused, whichever account is linked. What such an update contains is up to the script's developer and Latch.
