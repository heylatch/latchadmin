// Client for the panel's own API (same origin). Every write carries X-LatchAdmin, which the server requires as
// proof the request came from these pages.

export class ApiError extends Error {
  constructor(status, code, message) {
    super(message)
    this.status = status
    this.code = code
  }
}

// unreachable reports whether a request failed because the panel couldn't be reached at all (network down, panel
// restarting, a proxy in front of it answering for it), rather than the panel refusing it.
export const unreachable = (err) => Boolean(err) && (!(err instanceof ApiError) || err.status >= 502)

let onUnauthorized = () => {}
export const setUnauthorizedHandler = (fn) => (onUnauthorized = fn)

// A refused request (403) usually means the user's permissions changed since the page loaded them.
let onForbidden = () => {}
export const setForbiddenHandler = (fn) => (onForbidden = fn)

async function request(method, path, body, { raw = false } = {}) {
  const headers = { "X-LatchAdmin": "1" }
  let payload
  if (body instanceof FormData) payload = body
  else if (typeof body === "string") {
    headers["Content-Type"] = "application/json"
    payload = body
  } else if (body !== undefined) {
    headers["Content-Type"] = "application/json"
    payload = JSON.stringify(body)
  }
  const res = await fetch(`/api${path}`, { method, headers, body: payload, credentials: "same-origin" })
  if (raw && res.ok) return res.text()
  const json = await res.json().catch(() => null)
  if (!res.ok) {
    const err = new ApiError(res.status, json?.error?.code ?? "failed", json?.error?.message ?? `Request failed (${res.status})`)
    if (res.status === 401 && err.code === "unauthorized") onUnauthorized()
    if (res.status === 403) onForbidden()
    throw err
  }
  return json
}

const get = (p, o) => request("GET", p, undefined, o)
const post = (p, b) => request("POST", p, b ?? {})
const put = (p, b) => request("PUT", p, b)
const patch = (p, b) => request("PATCH", p, b)
const del = (p, b) => request("DELETE", p, b ?? {})
const id = encodeURIComponent

export const api = {
  session: () => get("/session"),
  setup: (b) => post("/setup", b),
  login: (b) => post("/login", b),
  logout: () => post("/logout"),
  changePassword: (b) => post("/me/password", b),
  totpSetup: () => post("/me/totp/setup"),
  totpEnable: (code) => post("/me/totp", { Code: code }),
  totpDisable: (password) => del("/me/totp", { Password: password }),

  permissions: () => get("/permissions"),
  webhooks: () => get("/webhooks"),
  createWebhook: (b) => post("/webhooks", b),
  updateWebhook: (w, b) => patch(`/webhooks/${id(w)}`, b),
  deleteWebhook: (w) => del(`/webhooks/${id(w)}`),
  testWebhook: (w) => post(`/webhooks/${id(w)}/test`),
  alerts: () => get("/alerts"),
  saveAlerts: (b) => put("/alerts", b),
  diagnostics: () => get("/diagnostics"),
  boards: () => get("/status-boards"),
  createBoard: (b) => post("/status-boards", b),
  updateBoard: (w, b) => patch(`/status-boards/${id(w)}`, b),
  deleteBoard: (w) => del(`/status-boards/${id(w)}`),
  refreshBoard: (w, repost = false) => post(`/status-boards/${id(w)}/refresh`, { Repost: repost }),
  users: () => get("/users"),
  createUser: (b) => post("/users", b),
  updateUser: (u, b) => patch(`/users/${id(u)}`, b),
  deleteUser: (u) => del(`/users/${id(u)}`),

  panel: () => get("/panel"),
  panelSettings: (b) => patch("/panel/settings", b),
  panelCheck: () => post("/panel/check"),
  panelUpdate: (now) => post("/panel/update", { Now: now }),
  audit: () => get("/audit"),
  browse: (path) => get(`/browse?path=${id(path ?? "")}`),
  stats: (range) => get(`/stats?range=${id(range)}`),
  serverStats: (s, range) => get(`/servers/${id(s)}/stats?range=${id(range)}`),

  games: () => get("/games"),
  visualCpp: () => get("/visual-cpp"),
  installVisualCpp: () => post("/visual-cpp"),
  servers: () => get("/servers"),
  server: (s) => get(`/servers/${id(s)}`),
  installServer: (b) => post("/servers", b),
  importPreview: (dir) => post("/servers/import/preview", { Dir: dir }),
  importServer: (dir, name, game, exe) => post("/servers/import", { Dir: dir, Name: name, Game: game ?? "", Exe: exe ?? "" }),
  setToken: (s, token) => put(`/servers/${id(s)}/token`, { Token: token }),
  patchServer: (s, b) => patch(`/servers/${id(s)}`, b),
  restartOnce: (s, b) => post(`/servers/${id(s)}/restart-once`, b),
  cancelRestartOnce: (s) => del(`/servers/${id(s)}/restart-once`),
  skipRestart: (s, skip) => put(`/servers/${id(s)}/skip-restart`, { Skip: skip }),
  applyWait: (s) => post(`/servers/${id(s)}/wait/apply`, {}),
  cancelWait: (s) => del(`/servers/${id(s)}/wait`),
  deleteServer: (s) => del(`/servers/${id(s)}`),
  serverAction: (s, action, body) => post(`/servers/${id(s)}/${action}`, body),
  command: (s, command) => post(`/servers/${id(s)}/command`, { Command: command }),
  logs: (s) => get(`/servers/${id(s)}/logs`),
  resources: (s) => get(`/servers/${id(s)}/resources`),
  uploadResource: (s, file) => {
    const fd = new FormData()
    fd.append("file", file)
    return request("POST", `/servers/${id(s)}/resources`, fd)
  },
  resourceAction: (s, folder, action) => post(`/servers/${id(s)}/resources/${id(folder)}/${action}`),
  removeResource: (s, folder) => del(`/servers/${id(s)}/resources/${id(folder)}`),
  config: (s) => get(`/servers/${id(s)}/config`, { raw: true }),
  saveConfig: (s, text) => put(`/servers/${id(s)}/config`, text),
  env: (s) => get(`/servers/${id(s)}/env`),
  saveEnv: (s, list) => put(`/servers/${id(s)}/env`, list),
  dataFiles: (s) => get(`/servers/${id(s)}/data`),
  dataFile: (s, f) => get(`/servers/${id(s)}/data/${id(f)}`, { raw: true }),
  saveDataFile: (s, f, text) => put(`/servers/${id(s)}/data/${id(f)}`, text),
  backups: (s) => get(`/servers/${id(s)}/backups`),
  switchVersion: (s, name, body) => post(`/servers/${id(s)}/backups/${id(name)}/switch`, body),
  job: (j) => get(`/jobs/${id(j)}`),
  frameworks: (s) => get(`/servers/${id(s)}/frameworks`),
  installFramework: (s, fw) => post(`/servers/${id(s)}/frameworks/${id(fw)}`),
  setDatabase: (s, fw, b) => post(`/servers/${id(s)}/database`, { ...b, framework: fw }),
  announce: (s, b) => post(`/servers/${id(s)}/announce`, b),
  resmon: (s, range) => get(`/servers/${id(s)}/resmon?range=${range}`),

  // In-game admin: players, whitelist, bans and the player log of one server (the latchadmin resource), and the
  // link between a panel user and their in-game account.
  players: (s) => get(`/servers/${id(s)}/players`),
  playerHistory: (s, q = "", limit = 100) => get(`/servers/${id(s)}/players/history?q=${id(q)}&limit=${limit}`),
  player: (s, acc) => get(`/servers/${id(s)}/players/${id(acc)}`),
  kickPlayer: (s, acc, reason) => post(`/servers/${id(s)}/players/${id(acc)}/kick`, { reason }),
  warnPlayer: (s, acc, reason) => post(`/servers/${id(s)}/players/${id(acc)}/warn`, { reason }),
  whitelist: (s) => get(`/servers/${id(s)}/whitelist`),
  setJoinMode: (s, mode) => put(`/servers/${id(s)}/whitelist`, { mode }), // everyone | admins | whitelist
  addWhitelist: (s, b) => post(`/servers/${id(s)}/whitelist`, b), // {accountId, name, note}
  removeWhitelist: (s, acc) => del(`/servers/${id(s)}/whitelist/${id(acc)}`),
  approveRequest: (s, acc) => post(`/servers/${id(s)}/whitelist/requests/${id(acc)}`),
  denyRequest: (s, acc) => del(`/servers/${id(s)}/whitelist/requests/${id(acc)}`),
  bans: (s) => get(`/servers/${id(s)}/bans`),
  ban: (s, b) => post(`/servers/${id(s)}/bans`, b), // {accountId, name, reason, hours (0 = permanent), idents: [{kind, value}]}: only the identifiers given are banned
  liftBan: (s, ban) => del(`/servers/${id(s)}/bans/${id(ban)}`),
  addNote: (s, acc, text) => post(`/servers/${id(s)}/players/${id(acc)}/notes`, { text }),
  removeNote: (s, acc, note) => del(`/servers/${id(s)}/players/${id(acc)}/notes/${id(note)}`),
  // Player reports. The list has the open and claimed ones first, then the closed ones, newest first in both.
  reports: (s, status = "all") => get(`/servers/${id(s)}/reports?status=${id(status)}`),
  claimReport: (s, r) => post(`/servers/${id(s)}/reports/${id(r)}/claim`),
  closeReport: (s, r, outcome) => post(`/servers/${id(s)}/reports/${id(r)}/close`, { outcome }),
  reopenReport: (s, r) => post(`/servers/${id(s)}/reports/${id(r)}/reopen`),
  // The connection queue: {on, reserved, max, slots (0 = unknown), supported, waiting (the first 50 of total),
  // priority}. The switch and the numbers are server settings (patchServer {queue: {on, reserved, max}}).
  queue: (s) => get(`/servers/${id(s)}/queue`),
  addPriority: (s, b) => post(`/servers/${id(s)}/queue/priority`, b), // {accountId, name, note}
  removePriority: (s, acc) => del(`/servers/${id(s)}/queue/priority/${id(acc)}`),
  // Punishment presets, shared by every server: [{id, label, reason, action: warn|kick|ban, hours (0 = permanent)}].
  presets: () => get("/presets"),
  savePresets: (list) => put("/presets", list),
  playerLog: (s, { before = "", q = "", limit = 100 } = {}) => get(`/servers/${id(s)}/player-log?before=${id(before)}&q=${id(q)}&limit=${limit}`),
  gameLink: (b) => post("/me/game-link", b), // {password, code?}: the current password, and the authenticator code with 2FA on
  gameUnlink: () => del("/me/game-link"),
  unlinkUserGame: (u) => del(`/users/${id(u)}/game-link`),

  latch: () => get("/latch"),
  latchLink: () => post("/latch/link"),
  latchCancelLink: () => del("/latch/link"),
  latchKey: (key) => post("/latch/key", { Key: key }),
  latchUnlink: () => del("/latch"),
  library: () => get("/latch/library"),
  installScript: (s, script, restart) => post(`/servers/${id(s)}/scripts/${id(script)}/install`, { Restart: restart }),
  scriptPolicy: (s, script, policy) => put(`/servers/${id(s)}/scripts/${id(script)}/policy`, { Policy: policy }),
}

// consoleStream opens the server's live console (server-sent events).
export function consoleStream(serverId, { onHistory, onLine, onStatus, onError }) {
  const es = new EventSource(`/api/servers/${id(serverId)}/console`)
  es.addEventListener("history", (e) => onHistory?.(JSON.parse(e.data)))
  es.addEventListener("line", (e) => onLine?.(JSON.parse(e.data)))
  es.addEventListener("status", (e) => onStatus?.(JSON.parse(e.data)))
  es.onerror = () => onError?.()
  return () => es.close()
}
