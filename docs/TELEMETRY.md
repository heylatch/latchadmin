# What LatchAdmin sends to Latch

## Without a linked account

Nothing that identifies you or your servers. Every 30 minutes the panel reads the public version list from `GET https://api.heylatch.app/public/v1/latchadmin/manifest`. The request carries no key and no id; like every request the panel makes, it sends the header `User-Agent: LatchAdmin/<version>`, so the panel's version is visible. The answer holds the latest LatchAdmin and game versions, which of them the Latch team marked urgent, and an optional note per release.

**Settings → Read versions from Latch** is on by default. Turn it off and an unlinked panel doesn't contact Latch at all: it reads the latest game versions from `api.mafiahub.dev` and the latest LatchAdmin version from the GitHub API instead. Either way, panel updates are downloaded from GitHub releases and installed only with a valid signature.

## With a linked account

The panel sends `POST https://api.heylatch.app/public/v1/me/panel` with your account API key right after linking, every 15 minutes, and when you press **Check now** under Settings. This report replaces the anonymous version check above: Latch answers it with the same version list, which the panel uses while **Read versions from Latch** is on. The report itself is sent either way; unlink the account to stop it. This is the whole payload:

```json
{
  "instanceId": "random id made when the panel was set up",
  "name": "the panel name from Settings",
  "panelVersion": "0.2.0",
  "os": "windows",
  "servers": [
    {
      "game": "arcane-mp",
      "gameVersion": "1.12.2",
      "state": "running",
      "scripts": [{ "scriptId": "id of a Latch script installed on this server", "version": "1.4.0" }]
    }
  ]
}
```

- `os` is `windows`, `linux` or `other`.
- `gameVersion` is `null` when the panel doesn't know which version the server runs.
- `state` is the server's run state: `stopped`, `starting`, `running`, `crashed` or `updating` (a server that is stopping counts as `running`).
- At most 20 servers and 200 scripts per server are sent, and the name is cut to 60 characters.

It's built in [`internal/app/latch.go`](../internal/app/latch.go) (`BuildReport`) and the panel shows the exact next report on its **Latch** page.

Latch keeps the last report per panel for 30 days so you and the Latch team can see which versions run where. It doesn't store your IP with it. Only scripts that are in your Latch Library are kept; other ids are dropped.

## Never sent

- IP addresses, player names or counts, chat
- Console output, logs, `server.json`, `data/` files, environment variables or license keys
- Resources that aren't Latch scripts, file names or folder paths

## Downloads

Installing or updating a Latch script asks Latch for a short-lived download link to your own copy of the package, the same file the Latch dashboard gives you. That download is counted as your downloaded version, as on the dashboard.
