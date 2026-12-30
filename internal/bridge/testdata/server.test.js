var __defProp = Object.defineProperty;
var __export = (target, all) => {
  for (var name in all)
    __defProp(target, name, { get: all[name], enumerable: true });
};

// src/shared/protocol.ts
var RESOURCE = "latchadmin";
var NET = {
  // server -> client
  notice: "latchadmin:notice",
  // a notice (announcement, restart warning); same name as 1.x
  me: "latchadmin:me",
  // MePayload: admin or not, perms, menu key
  data: "latchadmin:data",
  // MenuData (partial): players, self, world
  result: "latchadmin:result",
  // ActResult for an act request
  warn: "latchadmin:warn",
  // WarnCard
  alert: "latchadmin:alert",
  // Alert: something an admin should see now, menu open or not
  self: "latchadmin:self",
  // SelfState (noclip, godmode, invisible, speed)
  // client -> server
  hello: "latchadmin:hello",
  // the client script is up: { caps: ClientCaps }
  act: "latchadmin:act",
  // ActRequest
  warnSeen: "latchadmin:warnSeen"
  // { warnId }
};
var PERMS = [
  "players.view",
  "players.whitelist",
  "players.kick",
  "players.ban",
  "players.reports",
  "ingame.self",
  "ingame.players",
  "ingame.world",
  "console.write"
];
var IDENT_KINDS = ["steamId", "discordId", "hardwareId"];
var SPEED_LEVELS = 10;
var SEASONS = [
  { id: 0, label: "Spring" },
  { id: 1, label: "Summer" },
  { id: 2, label: "Autumn" },
  { id: 3, label: "Winter" }
];
var WEATHERS = [
  { id: "Clear", label: "Clear" },
  { id: "LightClouds_01", label: "Light clouds" },
  { id: "Overcast_01", label: "Overcast" },
  { id: "Overcast_Windy_01", label: "Windy" },
  { id: "LightRain_01", label: "Drizzle" },
  { id: "Rainy", label: "Rain" },
  { id: "Stormy_01", label: "Storm" },
  { id: "StormyLarge_01", label: "Heavy storm" },
  { id: "Misty_01", label: "Mist" },
  { id: "SnowLight_01", label: "Light snow" },
  { id: "Snow_01", label: "Snow" }
];
var OP_PERM = {
  open: null,
  close: null,
  players: null,
  noclip: "ingame.self",
  speed: "ingame.self",
  godmode: "ingame.self",
  invisible: "ingame.self",
  waypoint: "ingame.self",
  heal: "ingame.self",
  revive: "ingame.self",
  goto: "ingame.players",
  bring: "ingame.players",
  freeze: "ingame.players",
  weather: "ingame.world",
  time: "ingame.world",
  season: "ingame.world",
  announce: "console.write",
  kick: "players.kick",
  warn: "players.kick",
  ban: "players.ban",
  unban: "players.ban",
  "whitelist.set": "players.whitelist",
  "whitelist.add": "players.whitelist",
  "whitelist.remove": "players.whitelist",
  "request.approve": "players.whitelist",
  "request.deny": "players.whitelist",
  lists: "players.any",
  history: "players.history",
  reports: "players.reports",
  "report.claim": "players.reports",
  "report.close": "players.reports",
  "report.reopen": "players.reports",
  "note.add": "players.kick",
  "note.remove": "players.moderate"
};
var ACCOUNT_RE = /^[0-9a-f]{32}$/;
var BAN_HOURS_MAX = 8760;
var LIMITS = { reason: 200, name: 64, title: 100, text: 500, note: 500, outcome: 200, reportMin: 5, reportMax: 300, reportsOpen: 5 };
var PRESETS_MAX = 50;
function hasPerm(perms, need2) {
  if (need2 === null) return perms.length > 0;
  if (need2 === "players.any") return perms.some((p) => p.startsWith("players."));
  if (need2 === "players.history") return perms.includes("players.view") || perms.includes("players.ban");
  if (need2 === "players.moderate") return perms.includes("players.kick") || perms.includes("players.ban");
  if (perms.includes(need2)) return true;
  return need2 === "ingame.self" && perms.includes("ingame.players");
}
function clip(value, max) {
  return typeof value === "string" ? value.trim().slice(0, max) : "";
}
var FROM_CLIENT_MAX = 16384;
var FROM_SERVER_MAX = 8 << 20;
function parse(raw, max = FROM_CLIENT_MAX) {
  try {
    if (typeof raw === "string") {
      if (raw.length > max) return void 0;
      return JSON.parse(raw);
    }
    return raw === null || raw === void 0 ? void 0 : raw;
  } catch {
    return void 0;
  }
}
function fill(template, values) {
  return template.replace(/\{(\w+)\}/g, (m, k) => k in values ? values[k] : m);
}

// src/server/api.ts
var api_exports = {};
__export(api_exports, {
  LABEL_RE: () => LABEL_RE,
  SCRIPT_LIMITS: () => SCRIPT_LIMITS,
  UNNAMED: () => UNNAMED,
  exportsTable: () => exportsTable,
  onlineOf: () => onlineOf,
  register: () => register,
  resetLimits: () => resetLimits2,
  setClock: () => setClock2
});

// src/server/game.ts
var G = globalThis;
var log = (text2) => {
  try {
    console.log(text2);
  } catch {
  }
};
function has(obj2, method) {
  try {
    return !!obj2 && typeof obj2[method] === "function";
  } catch {
    return false;
  }
}
function read(obj2, key) {
  try {
    return obj2 ? obj2[key] : void 0;
  } catch {
    return void 0;
  }
}
function detectGame() {
  if (has(G.PlayerManager, "getAll")) return "arcane-mp";
  if (G.Player !== void 0 && read(G.Player, "all") !== void 0) return "kingdoms-connected";
  if (G.World !== void 0 && read(G.World, "players") !== void 0) return "mafia2-online";
  return "unknown";
}
var game = detectGame();
function list(all) {
  if (!all) return [];
  if (Array.isArray(all)) return all;
  const out = [];
  const a = all;
  if (typeof a.forEach === "function") a.forEach((p) => out.push(p));
  else if (typeof all[Symbol.iterator] === "function") for (const p of a) out.push(p);
  return out;
}
function players() {
  const ways = [
    () => has(G.PlayerManager, "getAll") ? G.PlayerManager.getAll() : void 0,
    // Arcane MP
    () => {
      const all = read(G.Player, "all");
      return typeof all === "function" ? all.call(G.Player) : all;
    },
    () => read(G.World, "players")
    // Mafia 2 Online
  ];
  for (const way of ways) {
    try {
      const all = way();
      if (all !== void 0 && all !== null) return list(all).filter((p) => !!p);
    } catch {
    }
  }
  return null;
}
function str(obj2, key, max = 256) {
  const v = read(obj2, key);
  return typeof v === "string" ? v.slice(0, max) : typeof v === "number" && Number.isFinite(v) ? String(v) : "";
}
function accountOf(p) {
  const id = str(p, "accountId").trim().toLowerCase();
  return ACCOUNT_RE.test(id) ? id : "";
}
function nameOf(p) {
  const n = str(p, "nickname", 64) || str(p, "name", 64);
  if (n) return n;
  const id = read(p, "id");
  return typeof id === "number" ? `Player ${id}` : "Player";
}
function identsOf(p) {
  return {
    steamId: str(p, "steamId", 128),
    discordId: str(p, "discordId", 128),
    hardwareId: str(p, "hardwareId", 256),
    discordName: str(p, "discordName", 64)
  };
}
function playerKey(p) {
  const id = read(p, "id");
  return typeof id === "number" || typeof id === "string" ? String(id) : accountOf(p);
}
function byAccount(accountId) {
  if (!accountId) return null;
  for (const p of players() ?? []) if (accountOf(p) === accountId) return p;
  return null;
}
function emit(p, event, payload2) {
  try {
    p.emit(event, JSON.stringify(payload2));
    return true;
  } catch {
    return false;
  }
}
function tell(p, line2) {
  try {
    if (has(p, "sendChat")) return void p.sendChat(line2);
    if (has(G.Chat, "sendToPlayer")) return void G.Chat.sendToPlayer(p, line2);
  } catch {
  }
  emit(p, NET.result, { req: 0, ok: true, message: line2 });
}
function position(p) {
  const pos = read(p, "position");
  if (!pos) return null;
  const x = Number(read(pos, "x"));
  const y = Number(read(pos, "y"));
  const z = Number(read(pos, "z"));
  return [x, y, z].every(Number.isFinite) ? { x, y, z } : null;
}
function areaOf(p) {
  try {
    if (!has(p, "location")) return null;
    const loc = p.location();
    const area = loc ? read(loc, "areaId") : null;
    return typeof area === "string" ? area.toLowerCase() : null;
  } catch {
    return null;
  }
}
function sample() {
  const first = (players() ?? [])[0];
  if (first) return first;
  try {
    const proto = read(G.Player, "prototype");
    if (proto) return proto;
  } catch {
  }
  return null;
}
var accountsSeen = false;
function noteAccount(p) {
  if (!accountsSeen && accountOf(p)) accountsSeen = true;
}
var hasAccounts = () => game === "arcane-mp" || accountsSeen;
function caps() {
  const p = sample();
  const onClient2 = has(G.Events, "onClient");
  const arcane = game === "arcane-mp";
  const online2 = (players() ?? []).length > 0;
  const can = (m) => has(p, m) || arcane && !online2;
  const teleport2 = can("teleport") || can("teleportAsync");
  return {
    // playerConnecting with PendingConnection.accountId is only known on Arcane MP
    connecting: arcane && has(G.Events, "on"),
    kick: can("kick"),
    teleport: teleport2,
    godmode: can("setInvulnerable"),
    // noclip and the waypoint run in the client script on Arcane MP's client API
    noclip: arcane && onClient2,
    freeze: can("hold") && can("release"),
    invisible: can("setVisible"),
    heal: can("setHealth"),
    revive: can("revive"),
    weather: has(G.World, "setWeather"),
    time: has(G.World, "setTime"),
    season: has(G.World, "setSeason"),
    waypoint: arcane && onClient2 && teleport2,
    menu: onClient2 && can("emit") && hasAccounts()
  };
}
function worldState() {
  const W = G.World;
  if (!W) return null;
  const weather = read(W, "weather");
  const hour = Number(read(W, "hour"));
  const minute = Number(read(W, "minute"));
  const season = Number(read(W, "season"));
  if (typeof weather !== "string" && !Number.isFinite(hour)) return null;
  return {
    weather: typeof weather === "string" ? weather : "",
    hour: Number.isFinite(hour) ? hour : -1,
    minute: Number.isFinite(minute) ? minute : -1,
    season: Number.isInteger(season) && season >= 0 && season <= 3 ? season : -1
  };
}
var Events = G.Events;
var World = G.World;
var Exports = G.Exports;

// src/server/sync.ts
var sync_exports = {};
__export(sync_exports, {
  DEFAULT_TEXTS: () => DEFAULT_TEXTS,
  QUEUE_MAX_DEFAULT: () => QUEUE_MAX_DEFAULT,
  REPORT_COMMAND_RE: () => REPORT_COMMAND_RE,
  activeBan: () => activeBan,
  admin: () => admin,
  apply: () => apply,
  current: () => current,
  formatUntil: () => formatUntil,
  inForce: () => inForce,
  matchBan: () => matchBan,
  parseSync: () => parseSync,
  shields: () => shields,
  text: () => text,
  usable: () => usable,
  waitFor: () => waitFor
});
var DEFAULT_TEXTS = {
  notWhitelisted: "You're not on this server's whitelist. Your request was sent to the admins.",
  adminsOnly: "Only admins can join this server right now.",
  tooFast: "Too many tries. Wait a minute and connect again.",
  banned: "You're banned from this server: {reason}",
  bannedUntil: "You're banned from this server until {until}: {reason}",
  starting: "The server is starting. Try again in a moment.",
  checking: "Checking access",
  kicked: "Kicked: {reason}",
  warnLabel: "Warning",
  warnFrom: "Warning from {by}",
  warnAck: "I understand",
  queueWait: "You're {position} of {total} in line. Keep this window open.",
  queueFull: "The server and its queue are full. Try again in a few minutes.",
  reportSent: "Your report was sent to the admins.",
  reportClaimed: "{by} is looking at your report.",
  reportClosed: "Your report was closed. Thanks for telling us.",
  reportTooShort: "Write a little more, so the admins know what happened.",
  reportTooMany: "Too many reports. Wait a few minutes.",
  reportTooManyOpen: "You already have {count} reports waiting. You can send another when one is closed.",
  reportFailed: "Your report couldn't be sent. Try again in a moment.",
  reportUsage: "Use /{command} and what happened, for example who and where.",
  reportAlert: "New report from {name}"
};
var current = null;
var s = (v, max = 256) => typeof v === "string" ? v.slice(0, max) : "";
var MENU_KEY_RE = /^F([1-9]|1[0-2])$/i;
function ids(v) {
  const out = /* @__PURE__ */ new Set();
  if (Array.isArray(v)) {
    for (const id of v) if (typeof id === "string" && ACCOUNT_RE.test(id.toLowerCase())) out.add(id.toLowerCase());
  }
  return out;
}
var obj = (v) => v && typeof v === "object" ? v : {};
var whole = (v, min, max, otherwise) => typeof v === "number" && Number.isInteger(v) && v >= min && v <= max ? v : otherwise;
var QUEUE_MAX_DEFAULT = 300;
function parseQueue(v) {
  const q = obj(v);
  const slots = whole(q.slots, 0, 1e5, 0);
  return {
    on: q.on === true,
    slots,
    // at least one slot stays open to everyone, whatever the settings say
    reserved: Math.min(whole(q.reserved, 0, 1e5, 0), Math.max(0, slots - 1)),
    max: whole(q.max, 1, 1e5, QUEUE_MAX_DEFAULT),
    priority: ids(q.priority)
  };
}
var REPORT_COMMAND_RE = /^[a-z0-9_-]{2,20}$/;
function parseReports(v) {
  const r = obj(v);
  const command2 = s(r.command, 32).toLowerCase();
  return { on: r.on === true, command: REPORT_COMMAND_RE.test(command2) && command2 !== "latchadmin" ? command2 : "report" };
}
function parsePresets(v) {
  const out = [];
  for (const x of Array.isArray(v) ? v : []) {
    const p = obj(x);
    const label = clip(p.label, 40);
    const reason = clip(p.reason, LIMITS.reason);
    if (!label || !reason || !["warn", "kick", "ban"].includes(p.action)) continue;
    out.push({ id: clip(p.id, 64), label, reason, action: p.action, hours: p.action === "ban" ? whole(p.hours, 0, BAN_HOURS_MAX, 0) : 0 });
    if (out.length >= PRESETS_MAX) break;
  }
  return out;
}
function parseSync(raw) {
  if (!raw || typeof raw !== "object") return null;
  const r = raw;
  const rev = s(r.rev, 64);
  if (!rev) return null;
  const wl = r.whitelist && typeof r.whitelist === "object" ? r.whitelist : {};
  const whitelist = /* @__PURE__ */ new Set();
  if (Array.isArray(wl.ids)) {
    for (const id of wl.ids) if (typeof id === "string" && ACCOUNT_RE.test(id.toLowerCase())) whitelist.add(id.toLowerCase());
  }
  const bans = [];
  if (Array.isArray(r.bans))
    for (const b of r.bans) {
      if (!b || typeof b !== "object") continue;
      bans.push({
        id: s(b.id, 64),
        accountId: s(b.accountId, 64).toLowerCase(),
        steamId: s(b.steamId, 128),
        discordId: s(b.discordId, 128),
        hardwareId: s(b.hardwareId, 256),
        reason: s(b.reason, 300),
        until: s(b.until, 64),
        exempt: ids(b.exempt)
      });
    }
  const admins = /* @__PURE__ */ new Map();
  if (Array.isArray(r.admins))
    for (const a of r.admins) {
      if (!a || typeof a !== "object") continue;
      const accountId = s(a.accountId, 64).toLowerCase();
      if (!ACCOUNT_RE.test(accountId)) continue;
      const perms = Array.isArray(a.perms) ? a.perms.filter((p) => PERMS.includes(p)) : [];
      const prot = /* @__PURE__ */ new Set();
      if (Array.isArray(a.protected)) {
        for (const id of a.protected) if (typeof id === "string" && ACCOUNT_RE.test(id.toLowerCase())) prot.add(id.toLowerCase());
      }
      if (perms.length) admins.set(accountId, { accountId, user: s(a.user, 64), perms, protected: prot });
    }
  const texts = { ...DEFAULT_TEXTS };
  if (r.texts && typeof r.texts === "object") {
    for (const [k, v] of Object.entries(r.texts)) if (typeof v === "string" && v) texts[k] = v.slice(0, 400);
  }
  const menuKey = s(r.menuKey, 8);
  return {
    rev,
    menuKey: MENU_KEY_RE.test(menuKey) ? menuKey.toUpperCase() : "F10",
    whitelistOn: wl.on === true,
    adminsOnly: wl.on === true && wl.adminsOnly === true,
    whitelist,
    bans,
    admins,
    queue: parseQueue(r.queue),
    reports: parseReports(r.reports),
    presets: parsePresets(r.presets),
    texts
  };
}
var waiters = /* @__PURE__ */ new Set();
function apply(raw) {
  const next = parseSync(raw);
  if (!next) return null;
  current = next;
  for (const w of [...waiters]) w();
  return next;
}
function waitFor(ms, stop) {
  if (current) return Promise.resolve(true);
  return new Promise((resolve) => {
    const done = (v) => {
      waiters.delete(ready);
      clearTimeout(timer3);
      clearInterval(check3);
      resolve(v);
    };
    const ready = () => done(true);
    waiters.add(ready);
    const timer3 = setTimeout(() => done(!!current), ms);
    const check3 = setInterval(() => {
      if (stop && stop()) done(!!current);
    }, 500);
  });
}
var inForce = (off2) => current ? current.whitelistOn || current.bans.length > 0 : !off2;
var text = (key) => (current ? current.texts[key] : void 0) ?? DEFAULT_TEXTS[key] ?? key;
function admin(accountId) {
  return accountId && current?.admins.get(accountId) || null;
}
function shields(actor, target) {
  if (!actor || !target || actor === target) return false;
  return !!admin(actor)?.protected.has(target);
}
function usable(id) {
  const v = id.trim().toLowerCase();
  return v !== "" && !/^0+$/.test(v) && v !== "null" && v !== "undefined" && v !== "none" && v !== "unknown";
}
function activeBan(b, now = Date.now()) {
  if (!b.until) return true;
  const t = Date.parse(b.until);
  return !Number.isFinite(t) || t > now;
}
function matchBan(ids2) {
  if (!current) return null;
  const account = ids2.accountId.trim().toLowerCase();
  const all = ["accountId", "steamId", "discordId", "hardwareId"];
  let found = null;
  for (const b of current.bans) {
    if (!activeBan(b)) continue;
    const kinds = b.exempt.has(account) ? ["accountId"] : all;
    for (const kind of kinds) {
      const mine = ids2[kind];
      const theirs = b[kind];
      if (!usable(mine) || !usable(theirs)) continue;
      if (mine.trim().toLowerCase() !== theirs.trim().toLowerCase()) continue;
      if (kind === "accountId") return { ban: b, by: kind };
      found = found ?? { ban: b, by: kind };
    }
  }
  return found;
}
function formatUntil(until) {
  const t = Date.parse(until);
  if (!Number.isFinite(t)) return until;
  return new Date(t).toISOString().slice(0, 16).replace("T", " ") + " UTC";
}

// src/server/events.ts
var PREFIX = "latchadmin:";
function ref(o) {
  let id;
  try {
    id = o.p ? o.p.id : void 0;
  } catch {
  }
  return { player: o.p ?? null, playerId: typeof id === "number" || typeof id === "string" ? id : o.key, accountId: o.accountId, name: o.name };
}
function offlineRef(accountId, name) {
  return { player: null, playerId: null, accountId, name };
}
function byOf(origin) {
  if (origin.source !== "menu") return null;
  const a = admin(origin.admin.accountId);
  return Object.freeze({ ...ref(origin.admin), user: a?.user ?? "" });
}
function payload(origin, target, fields) {
  return {
    ...target ?? {},
    by: byOf(origin),
    source: origin.source,
    ...origin.source === "script" ? { script: origin.script } : {},
    ...origin.source === "panel" && origin.user ? { user: origin.user } : {},
    ...fields
  };
}
var failedAt = /* @__PURE__ */ new Map();
function listenerFailed(event, error) {
  const now = Date.now();
  if (now - (failedAt.get(event) ?? 0) < 6e4) return;
  failedAt.set(event, now);
  const e = error;
  const first = e && Array.isArray(e.errors) && e.errors.length ? e.errors[0] : error;
  log(`A listener of ${event} failed: ${String(first)}`);
}
function send(event, e) {
  if (!Events || typeof Events.emit !== "function") return;
  try {
    const r = Events.emit(event, e);
    if (r && typeof r.then === "function") r.then(void 0, (error) => listenerFailed(event, error));
  } catch (error) {
    listenerFailed(event, error);
  }
}
function fire(name, origin, target, fields = {}) {
  const e = payload(origin, target, fields);
  send(PREFIX + name, Object.freeze(e));
  send(PREFIX + "action", Object.freeze({ ...e, action: name }));
}
var GUARDABLE = [
  "noclip",
  "godmode",
  "invisible",
  "heal",
  "revive",
  "freeze",
  "goto",
  "bring",
  "waypoint",
  "teleport",
  "weather",
  "time",
  "season",
  "announce",
  "kick",
  "warn",
  "ban",
  "unban",
  "whitelistAdded",
  "whitelistRemoved",
  "requestApproved"
];
var GUARD_MAX = 64;
var GUARD_TIMEOUT_MS = 1e3;
var REFUSED = "A server script refused that.";
var guards = [];
var seq = 0;
function addGuard(action2, fn, resource) {
  const a = typeof action2 === "string" ? action2 : "";
  if (a !== "*" && !GUARDABLE.includes(a)) return null;
  if (typeof fn !== "function") return null;
  if (guards.length >= GUARD_MAX) {
    log(`Too many guards (${GUARD_MAX}); one more for ${a} was not added.`);
    return null;
  }
  const id = `g${++seq}`;
  guards.push({ id, action: a, fn, resource: clip(resource, 64) });
  return id;
}
function removeGuard(id) {
  const i = guards.findIndex((g) => g.id === id);
  if (i < 0) return false;
  guards.splice(i, 1);
  return true;
}
function dropGuardsOf(resource) {
  for (let i = guards.length - 1; i >= 0; i--) if (guards[i].resource && guards[i].resource === resource) guards.splice(i, 1);
}
function bounded(p) {
  return new Promise((resolve) => {
    const timer3 = setTimeout(() => {
      log(`A guard took longer than ${GUARD_TIMEOUT_MS} ms and was skipped.`);
      resolve(void 0);
    }, GUARD_TIMEOUT_MS);
    p.then(
      (v) => {
        clearTimeout(timer3);
        resolve(v);
      },
      (error) => {
        clearTimeout(timer3);
        log(`A guard failed and was skipped: ${String(error)}`);
        resolve(void 0);
      }
    );
  });
}
async function check(name, origin, target, fields = {}) {
  const list2 = guards.filter((g) => g.action === name || g.action === "*");
  if (!list2.length) return null;
  const e = Object.freeze({ ...payload(origin, target, fields), action: name });
  for (const g of list2) {
    let verdict;
    try {
      verdict = g.fn(e);
      if (verdict && typeof verdict.then === "function") verdict = await bounded(verdict);
    } catch (error) {
      log(`A guard for ${name} failed and was skipped: ${String(error)}`);
      continue;
    }
    if (verdict === false) return REFUSED;
    if (typeof verdict === "string" && verdict.trim()) return verdict.trim().slice(0, 200);
  }
  return null;
}

// src/server/panel.ts
var panel_exports = {};
__export(panel_exports, {
  BATCH_BYTES: () => BATCH_BYTES,
  call: () => call,
  off: () => off,
  onOff: () => onOff,
  pollLoop: () => pollLoop,
  report: () => report,
  started: () => started
});
function fromEnv() {
  try {
    if (typeof process === "undefined" || !process.env) return { base: "", key: "" };
    const base = process.env.LATCHADMIN_BRIDGE_URL || "";
    const key = process.env.LATCHADMIN_BRIDGE_TOKEN || "";
    delete process.env.LATCHADMIN_BRIDGE_TOKEN;
    return { base: base.replace(/\/+$/, ""), key };
  } catch {
    return { base: "", key: "" };
  }
}
var { base: BASE, key: KEY } = fromEnv();
var started = !!BASE && !!KEY;
var off = false;
var offListeners = [];
function onOff(fn) {
  offListeners.push(fn);
}
function turnOff() {
  if (off) return;
  off = true;
  log("The latchadmin resource was turned off in LatchAdmin. Notices and the admin menu stay off until the server starts again; bans and the whitelist from the last sync are still checked.");
  for (const fn of offListeners) {
    try {
      fn();
    } catch {
    }
  }
}
var sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
var auth = () => ({ Authorization: `Bearer ${KEY}` });
function timeout(ms) {
  try {
    return AbortSignal.timeout(ms);
  } catch {
    return void 0;
  }
}
async function pollLoop(rev, onBody, onRecover) {
  let failures = 0;
  let rejected = false;
  for (; ; ) {
    if (off) return;
    try {
      const url = `${BASE}/poll?v=2&rev=${encodeURIComponent(rev())}`;
      const res = await fetch(url, { headers: auth(), signal: timeout(4e4) });
      if (res.status === 410) return turnOff();
      if (res.status === 401) {
        if (!rejected) log("LatchAdmin didn't accept this server's key. Restart the server from LatchAdmin.");
        rejected = true;
        await sleep(6e4);
        continue;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const body = await res.json();
      if (failures > 0 || rejected) onRecover();
      failures = 0;
      rejected = false;
      onBody(body && typeof body === "object" ? body : {});
    } catch {
      failures++;
      await sleep(Math.min(3e4, 1e3 * 2 ** Math.min(failures, 5)));
    }
  }
}
var MAX_QUEUE = 500;
var BATCH = 100;
var BATCH_BYTES = 256 * 1024;
var queue = [];
var sizes = [];
var timer = null;
var flushing = false;
var reportFailures = 0;
var splitTo = BATCH;
var inflight = 0;
var enc = typeof TextEncoder === "function" ? new TextEncoder() : null;
var byteSize = (s2) => enc ? enc.encode(s2).length : s2.length * 3;
function report(event) {
  if (!started || off) return;
  if (event.type === "players" || event.type === "queue") {
    for (let i = queue.length - 1; i >= inflight; i--)
      if (queue[i].type === event.type) {
        queue.splice(i, 1);
        sizes.splice(i, 1);
      }
  }
  queue.push(event);
  sizes.push(byteSize(JSON.stringify(event)) + 1);
  if (queue.length > MAX_QUEUE) {
    const drop2 = Math.min(queue.length - MAX_QUEUE, queue.length - inflight - 1);
    queue.splice(inflight, drop2);
    sizes.splice(inflight, drop2);
  }
  schedule(250);
}
function schedule(ms) {
  if (timer) return;
  timer = setTimeout(() => {
    timer = null;
    void flush();
  }, ms);
}
function nextBatch() {
  let n = 0;
  let bytes = 16;
  while (n < queue.length && n < splitTo && (n === 0 || bytes + sizes[n] <= BATCH_BYTES)) bytes += sizes[n++];
  return n;
}
async function flush() {
  if (flushing || off) return;
  flushing = true;
  try {
    while (queue.length && !off) {
      const count = nextBatch();
      const batch = queue.slice(0, count);
      let res;
      inflight = count;
      try {
        res = await fetch(`${BASE}/report`, {
          method: "POST",
          headers: { ...auth(), "Content-Type": "application/json" },
          body: JSON.stringify({ events: batch }),
          signal: timeout(15e3)
        });
      } catch {
        inflight = 0;
        reportFailures++;
        schedule(Math.min(3e4, 1e3 * 2 ** Math.min(reportFailures, 5)));
        return;
      }
      inflight = 0;
      if (res.status === 410) {
        queue.length = 0;
        sizes.length = 0;
        turnOff();
        return;
      }
      if (res.status === 413) {
        if (count > 1) {
          splitTo = Math.max(1, Math.ceil(count / 2));
          continue;
        }
        log("LatchAdmin refused a report as too large; it was dropped.");
        queue.splice(0, 1);
        sizes.splice(0, 1);
        continue;
      }
      if (res.status === 401 || res.status === 429 || res.status >= 500) {
        reportFailures++;
        schedule(Math.min(3e4, 1e3 * 2 ** Math.min(reportFailures, 5)));
        return;
      }
      reportFailures = 0;
      queue.splice(0, count);
      sizes.splice(0, count);
      if (!queue.length) splitTo = BATCH;
    }
  } finally {
    flushing = false;
  }
}
async function call(op, actor, args) {
  if (!started) return { ok: false, error: "This server was not started by LatchAdmin." };
  if (off) return { ok: false, error: "The latchadmin resource is turned off in LatchAdmin." };
  try {
    const res = await fetch(`${BASE}/call`, {
      method: "POST",
      headers: { ...auth(), "Content-Type": "application/json" },
      body: JSON.stringify({ op, actor, args }),
      signal: timeout(1e4)
    });
    if (res.status === 410) {
      turnOff();
      return { ok: false, error: "The latchadmin resource is turned off in LatchAdmin." };
    }
    if (res.status === 401) return { ok: false, error: "LatchAdmin didn't accept this server's key." };
    if (res.status === 429) return { ok: false, error: "Too many requests. Try again in a moment.", code: "rateLimited" };
    if (!res.ok) return { ok: false, error: "LatchAdmin didn't answer. Try again." };
    const body = await res.json();
    if (!body || typeof body !== "object") return { ok: false, error: "LatchAdmin didn't answer. Try again." };
    return { ok: body.ok === true, data: body.data, error: typeof body.error === "string" ? body.error.slice(0, 300) : void 0, code: typeof body.code === "string" ? body.code.slice(0, 64) : void 0 };
  } catch {
    return { ok: false, error: "LatchAdmin didn't answer. Try again." };
  }
}

// src/server/reports.ts
var reports_exports = {};
__export(reports_exports, {
  PER_WINDOW: () => PER_WINDOW,
  WINDOW_MS: () => WINDOW_MS,
  alertAdmins: () => alertAdmins,
  isCommand: () => isCommand,
  nearby: () => nearby,
  newClaim: () => newClaim,
  remember: () => remember,
  report: () => report2,
  reporterOf: () => reporterOf,
  resetLimits: () => resetLimits,
  shownLength: () => shownLength,
  textOf: () => textOf
});

// src/server/state.ts
var online = /* @__PURE__ */ new Map();
var self = /* @__PURE__ */ new Map();
var frozen = /* @__PURE__ */ new Set();
var menuOpen = /* @__PURE__ */ new Set();
var scriptTools = /* @__PURE__ */ new Map();
var pendingWarns = /* @__PURE__ */ new Map();
var shownWarns = /* @__PURE__ */ new Map();
var HOLD_OWNER = "latchadmin";
function closeMenu(o, origin) {
  if (!menuOpen.delete(o.key)) return false;
  fire("menuClosed", origin, ref(o));
  return true;
}
function track(p) {
  const key = playerKey(p);
  const known = online.get(key);
  if (known) {
    known.p = p;
    return { entry: known, added: false };
  }
  noteAccount(p);
  const entry = { p, key, accountId: accountOf(p), name: nameOf(p), since: Date.now(), ready: false, joined: false, me: "" };
  online.set(key, entry);
  return { entry, added: true };
}
function untrack(p) {
  const key = playerKey(p);
  const entry = online.get(key) ?? null;
  if (entry) closeMenu(entry, { source: "game" });
  online.delete(key);
  self.delete(key);
  frozen.delete(key);
  menuOpen.delete(key);
  scriptTools.delete(key);
  if (entry?.accountId) {
    pendingWarns.delete(entry.accountId);
    shownWarns.delete(entry.accountId);
  }
  return entry;
}
function reconcile() {
  const all = players();
  const added = [];
  const removed = [];
  if (!all) return { added, removed };
  const seen = /* @__PURE__ */ new Set();
  for (const p of all) {
    const { entry, added: isNew } = track(p);
    seen.add(entry.key);
    if (isNew) added.push(entry);
  }
  for (const [key, entry] of online) {
    if (!seen.has(key)) {
      untrack(entry.p);
      removed.push(entry);
    }
  }
  return { added, removed };
}
function selfOf(key) {
  let s2 = self.get(key);
  if (!s2) {
    s2 = { noclip: false, godmode: false, invisible: false, speed: Math.ceil(SPEED_LEVELS / 2) };
    self.set(key, s2);
  }
  return s2;
}
function playerRows(viewer = "") {
  return [...online.values()].filter((o) => o.accountId).map((o) => ({
    accountId: o.accountId,
    name: o.name,
    discordName: identsOf(o.p).discordName,
    since: o.since,
    frozen: frozen.has(o.key),
    admin: !!admin(o.accountId),
    protected: shields(viewer, o.accountId)
  })).sort((a, b) => a.name.localeCompare(b.name));
}
function reportRow(o) {
  const ids2 = identsOf(o.p);
  return { accountId: o.accountId, name: o.name, discordName: ids2.discordName, steamId: ids2.steamId, discordId: ids2.discordId, hardwareId: ids2.hardwareId };
}
function mePayload(o) {
  const a = admin(o.accountId);
  const c = caps();
  if (!a || !current || !c.menu || off) return { admin: false };
  const s2 = current;
  const presets = s2.presets.filter((p) => a.perms.includes(p.action === "ban" ? "players.ban" : "players.kick"));
  return {
    admin: true,
    user: a.user,
    perms: a.perms,
    menuKey: s2.menuKey,
    caps: c,
    ...a.perms.includes("players.reports") ? { reports: s2.reports } : {},
    ...presets.length ? { presets } : {}
  };
}
function sendMe(o, force = false) {
  if (!o.ready) return;
  const me = mePayload(o);
  const json = JSON.stringify(me);
  if (!force && json === o.me) return;
  o.me = json;
  if (!me.admin) closeMenu(o, { source: "panel" });
  emit(o.p, NET.me, me);
}
function deliverWarns(o) {
  if (!o.ready || !o.accountId) return;
  const list2 = pendingWarns.get(o.accountId);
  if (!list2?.length) return;
  pendingWarns.delete(o.accountId);
  let shown = shownWarns.get(o.accountId);
  if (!shown) shownWarns.set(o.accountId, shown = /* @__PURE__ */ new Set());
  for (const card of list2) {
    shown.add(card.warnId);
    emit(o.p, NET.warn, card);
  }
}

// src/server/reports.ts
var WINDOW_MS = 10 * 6e4;
var PER_WINDOW = 3;
var TRIES_PER_WINDOW = 6;
var NEAR_CM = 5e3;
var NEAR_MAX = 5;
var sent = /* @__PURE__ */ new Map();
function recent(accountId, now) {
  for (const [k, list2] of sent) if (!list2.some((t) => now - t.at < WINDOW_MS)) sent.delete(k);
  return (sent.get(accountId) ?? []).filter((t) => now - t.at < WINDOW_MS);
}
function resetLimits() {
  sent.clear();
}
function isCommand(cmd) {
  const r = current?.reports;
  return !!r && r.on && !off && cmd === r.command;
}
var BLANK = /[\p{Cf}\u115f\u1160\u3164\uffa0\u2800]/gu;
var MARK = /[\p{Mn}\p{Me}]/gu;
var MARK_PILE = /([\p{Mn}\p{Me}]{4})[\p{Mn}\p{Me}]+/gu;
function textOf(message, args) {
  const whole2 = typeof message === "string" ? message.trim().replace(/^\S+\s*/, "") : "";
  const raw = whole2 || (Array.isArray(args) ? args.map((a) => String(a)).join(" ") : "");
  const clean = raw.replace(/[\u0000-\u001f\u007f-\u009f\u2028\u2029]/g, " ").replace(BLANK, "").replace(MARK_PILE, "$1").replace(/\s+/g, " ").trim();
  return Array.from(clean).slice(0, LIMITS.reportMax).join("").trim();
}
var shownLength = (text2) => Array.from(text2.replace(MARK, "")).length;
function worldOf(p) {
  try {
    return p.virtualWorld;
  } catch {
    return void 0;
  }
}
function nearby(me) {
  const at = position(me.p);
  if (!at) return [];
  const area = areaOf(me.p);
  const world = worldOf(me.p);
  const out = [];
  for (const o of online.values()) {
    if (o.key === me.key || !o.accountId || o.accountId === me.accountId) continue;
    try {
      const pos = position(o.p);
      if (!pos || areaOf(o.p) !== area || worldOf(o.p) !== world) continue;
      const cm = Math.hypot(pos.x - at.x, pos.y - at.y, pos.z - at.z);
      if (cm <= NEAR_CM) out.push({ accountId: o.accountId, name: o.name, cm });
    } catch {
    }
  }
  return out.sort((a, b) => a.cm - b.cm).slice(0, NEAR_MAX).map(({ accountId, name, cm }) => ({ accountId, name, distance: Math.round(cm / 100) }));
}
var reporters = /* @__PURE__ */ new Map();
function remember(id, accountId, name) {
  if (typeof id !== "string" || !id || typeof accountId !== "string" || !accountId) return;
  reporters.delete(id);
  reporters.set(id, { accountId, name: typeof name === "string" ? name.slice(0, LIMITS.name) : "" });
  if (reporters.size > 500) reporters.delete(reporters.keys().next().value);
}
var claims = /* @__PURE__ */ new Map();
function newClaim(id, claimedAt) {
  if (typeof claimedAt !== "string" || !claimedAt) return true;
  const known = claims.get(id) === claimedAt;
  claims.delete(id);
  claims.set(id, claimedAt);
  if (claims.size > 500) claims.delete(claims.keys().next().value);
  return !known;
}
var reporterOf = (id) => reporters.get(id) ?? null;
function alertAdmins(alert, except = "") {
  for (const o of online.values()) {
    if (except && o.accountId === except) continue;
    const a = admin(o.accountId);
    if (a && hasPerm(a.perms, "players.reports")) emit(o.p, NET.alert, alert);
  }
}
var REFUSALS = { rateLimited: "reportTooMany", tooShort: "reportTooShort", tooManyOpen: "reportTooManyOpen" };
function refusal(r) {
  const key = REFUSALS[r.code ?? ""] ?? "reportFailed";
  if (key !== "reportTooManyOpen") return text(key);
  const said = Number(r.data?.count);
  return fill(text(key), { count: String(Number.isInteger(said) && said > 0 ? said : LIMITS.reportsOpen) });
}
async function report2(p, message, args) {
  const accountId = accountOf(p);
  const me = online.get(playerKey(p));
  if (!accountId || !me) return;
  const text2 = textOf(message, args);
  if (!text2) return tell(p, fill(text("reportUsage"), { command: current?.reports.command ?? "report" }));
  if (shownLength(text2) < LIMITS.reportMin) return tell(p, text("reportTooShort"));
  const now = Date.now();
  const mine = recent(accountId, now);
  if (mine.filter((t) => !t.failed).length >= PER_WINDOW || mine.length >= TRIES_PER_WINDOW) return tell(p, text("reportTooMany"));
  const attempt = { at: now, failed: false };
  sent.set(accountId, [...mine, attempt]);
  const r = await call("report", { accountId, name: me.name }, { text: text2, nearby: nearby(me) });
  if (!r.ok) {
    attempt.failed = true;
    return tell(p, refusal(r));
  }
  tell(p, text("reportSent"));
  const id = String(r.data?.reportId ?? "").slice(0, 64);
  remember(id, accountId, me.name);
  const still2 = online.get(me.key) === me;
  fire("reported", { source: "game" }, still2 ? ref(me) : offlineRef(accountId, me.name), { reportId: id, text: text2 });
  alertAdmins({ kind: "report", id, title: fill(text("reportAlert"), { name: me.name }), text: text2 }, accountId);
}

// src/server/menu.ts
var Refusal = class extends Error {
};
var refuse = (msg) => {
  throw new Refusal(msg);
};
var buckets = /* @__PURE__ */ new Map();
function allow(key, capacity = 10, perSecond = 3) {
  const now = Date.now();
  const b = buckets.get(key) ?? { tokens: capacity, at: now };
  b.tokens = Math.min(capacity, b.tokens + (now - b.at) / 1e3 * perSecond);
  b.at = now;
  buckets.set(key, b);
  if (b.tokens < 1) return false;
  b.tokens -= 1;
  return true;
}
function forget(key) {
  for (const k of [...buckets.keys()]) if (k === key || k.startsWith(`${key}:`)) buckets.delete(k);
}
var actorOf = (o) => ({ accountId: o.accountId, name: o.name });
function action(o, name, target, detail) {
  report({
    type: "action",
    actor: actorOf(o),
    action: name,
    ...target ? { target: actorOf(target) } : {},
    ...detail ? { detail: detail.slice(0, 200) } : {}
  });
}
function logAction(origin, name, target, detail) {
  if (origin.source === "menu") return action(origin.admin, name, target && target.key !== origin.admin.key ? target : null, detail);
  if (origin.source !== "script") return;
  report({
    type: "action",
    actor: { script: origin.script },
    action: name,
    ...target ? { target: actorOf(target) } : {},
    ...detail ? { detail: detail.slice(0, 200) } : {}
  });
}
function accountArg(ctx, key = "accountId") {
  const id = clip(ctx.args[key], 64).toLowerCase();
  if (!ACCOUNT_RE.test(id)) refuse("Pick a player first.");
  return id;
}
var PROTECTED_MSG = "They're a panel user with rights you don't have, so you can't do that to them.";
function onlineTarget(ctx) {
  const id = accountArg(ctx);
  const p = byAccount(id);
  const o = p ? online.get(playerKey(p)) : void 0;
  if (!o) refuse("That player is not online any more.");
  if (shields(ctx.o.accountId, o.accountId)) refuse(PROTECTED_MSG);
  return o;
}
function selfOrTarget(ctx) {
  if (ctx.args.accountId === void 0 || ctx.args.accountId === ctx.o.accountId) return ctx.o;
  if (!hasPerm(ctx.perms, "ingame.players")) refuse("You don't have permission for that.");
  return onlineTarget(ctx);
}
function banIdents(raw) {
  if (raw === void 0 || raw === null) return [];
  if (!Array.isArray(raw) || raw.length > IDENT_KINDS.length) refuse("Pick the identifiers again.");
  const out = [];
  for (const item of raw) {
    const r = item && typeof item === "object" ? item : {};
    const kind = clip(r.kind, 16);
    const value = clip(r.value, 128);
    if (!IDENT_KINDS.includes(kind) || !usable(value) || out.some((x) => x.kind === kind)) refuse("Pick the identifiers again.");
    out.push({ kind, value });
  }
  return out;
}
function notSelf(ctx, t) {
  if (t.key === ctx.o.key) refuse("You can't do that to yourself.");
}
function need(cap) {
  if (!caps()[cap]) refuse("This game doesn't support that.");
}
function sameArea(a, b) {
  const left2 = areaOf(a.p);
  const right = areaOf(b.p);
  if (left2 !== null && right !== null && left2 !== right) refuse("Both players need to be in the same area.");
}
function still(o) {
  if (online.get(o.key) !== o) refuse(`${o.name} is not online any more.`);
}
async function guarded(name, origin, target, fields = {}) {
  const why = await check(name, origin, target, fields);
  if (why) refuse(why);
}
function refFor(accountId, name = "") {
  const p = byAccount(accountId);
  const o = p ? online.get(playerKey(p)) : void 0;
  return o ? ref(o) : offlineRef(accountId, name);
}
var TELEPORT_TIMEOUT_MS = 6e4;
async function teleport(p, x, y, z, snap, snapCm = 2e3) {
  const opts = snap ? { snapToGround: true, groundSnapDistance: snapCm } : { snapToGround: false };
  if (has(p, "teleportAsync")) {
    let timer3;
    const done = await Promise.race([
      p.teleportAsync(x, y, z, opts),
      new Promise((resolve) => {
        timer3 = setTimeout(() => resolve({ status: -1 }), TELEPORT_TIMEOUT_MS);
      })
    ]);
    clearTimeout(timer3);
    const status = Number(done?.status ?? 0);
    if (status === -1) refuse("The teleport took too long.");
    if (status !== 0) refuse(`The game couldn't finish the teleport (status ${status}).`);
    return;
  }
  if (has(p, "teleport")) {
    p.teleport(x, y, z, opts);
    return;
  }
  refuse("This game can't teleport players.");
}
var landed = (p, aim) => position(p) ?? aim;
function setWorld(p, world) {
  try {
    if (typeof world === "number" && p.virtualWorld !== world && has(p, "setVirtualWorld")) p.setVirtualWorld(world);
  } catch {
  }
}
function selfState(o) {
  return { ...selfOf(o.key), frozen: frozen.has(o.key) };
}
function sendSelf(o) {
  emit(o.p, NET.self, selfState(o));
}
function seesPlayers(perms) {
  return perms.some((p) => p.startsWith("players.")) || hasPerm(perms, "ingame.players");
}
function menuData(o, perms) {
  return {
    players: seesPlayers(perms) ? playerRows(o.accountId) : [],
    self: selfState(o),
    world: hasPerm(perms, "ingame.world") ? worldState() : null
  };
}
function pushPlayers() {
  for (const key of menuOpen) {
    const o = online.get(key);
    const a = o ? admin(o.accountId) : null;
    if (!o || !a) continue;
    emit(o.p, NET.data, { players: seesPlayers(a.perms) ? playerRows(o.accountId) : [] });
  }
}
var TOOLS = ["noclip", "godmode", "invisible"];
function applyTool(o, tool2, on2) {
  const s2 = selfOf(o.key);
  if (s2[tool2] === on2) return false;
  try {
    if (tool2 === "godmode") o.p.setInvulnerable(on2);
    if (tool2 === "invisible") o.p.setVisible(!on2);
  } catch {
  }
  s2[tool2] = on2;
  sendSelf(o);
  return true;
}
function markScript(origin, o, tool2, on2) {
  const held = scriptTools.get(o.key);
  if (on2 && origin.source === "script") {
    if (held) held.add(tool2);
    else scriptTools.set(o.key, /* @__PURE__ */ new Set([tool2]));
    return;
  }
  held?.delete(tool2);
  if (held && !held.size) scriptTools.delete(o.key);
}
async function setTool(origin, tool2, t, on2) {
  need(tool2);
  if (selfOf(t.key)[tool2] === on2) {
    markScript(origin, t, tool2, on2);
    return false;
  }
  if (on2) await guarded(tool2, origin, ref(t), { on: on2 });
  still(t);
  if (!applyTool(t, tool2, on2)) return false;
  markScript(origin, t, tool2, on2);
  logAction(origin, `${tool2}.${on2 ? "on" : "off"}`, t);
  fire(tool2, origin, ref(t), { on: on2 });
  return true;
}
function dropSelfTools(o, report4 = true, keepScript = false) {
  for (const tool2 of TOOLS) {
    if (keepScript && scriptTools.get(o.key)?.has(tool2)) continue;
    if (!applyTool(o, tool2, false)) continue;
    if (report4) {
      action(o, `${tool2}.off`);
      fire(tool2, { source: "panel" }, ref(o), { on: false });
    }
  }
  if (!keepScript) scriptTools.delete(o.key);
}
function unfreeze(o) {
  if (!frozen.delete(o.key)) return false;
  try {
    o.p.release(HOLD_OWNER);
  } catch {
  }
  return true;
}
async function heal(origin, t) {
  need("heal");
  await guarded("heal", origin, ref(t));
  still(t);
  try {
    t.p.setHealth("max");
  } catch {
    refuse("The game didn't take that.");
  }
  logAction(origin, "heal", t);
  fire("heal", origin, ref(t));
}
async function revive(origin, t) {
  need("revive");
  const self2 = origin.source === "menu" && origin.admin.key === t.key;
  let dead = true;
  try {
    if (has(t.p, "isDead")) dead = !!t.p.isDead();
  } catch {
  }
  if (!dead) refuse(self2 ? "You're not down." : `${t.name} is not down.`);
  await guarded("revive", origin, ref(t));
  still(t);
  let ok = false;
  try {
    ok = t.p.revive({ health: "max" }) !== false;
  } catch {
  }
  if (!ok) refuse("The game didn't revive them.");
  logAction(origin, "revive", t);
  fire("revive", origin, ref(t));
}
async function freeze(origin, t, on2) {
  need("freeze");
  if (!on2) {
    if (!frozen.has(t.key)) return false;
    if (!unfreeze(t)) return false;
    logAction(origin, "unfreeze", t);
    pushPlayers();
    sendSelf(t);
    fire("freeze", origin, ref(t), { on: false });
    return true;
  }
  if (frozen.has(t.key)) return false;
  if (!position(t.p)) refuse("Can't find where they are.");
  await guarded("freeze", origin, ref(t), { on: true });
  still(t);
  const at = position(t.p);
  if (!at) refuse("Can't find where they are.");
  let held = false;
  try {
    held = !!t.p.hold({ owner: HOLD_OWNER, x: at.x, y: at.y, z: at.z, radius: 25, radiusZ: 100, mode: "clamp" });
  } catch {
  }
  if (!held) refuse("The game didn't freeze them.");
  frozen.add(t.key);
  logAction(origin, "freeze", t);
  pushPlayers();
  sendSelf(t);
  fire("freeze", origin, ref(t), { on: true, position: at });
  return true;
}
async function bring(origin, t, dest) {
  need("teleport");
  if (t.key === dest.key) refuse("Pick two different players.");
  sameArea(dest, t);
  const at = position(dest.p);
  if (!at) refuse(origin.source === "menu" && origin.admin.key === dest.key ? "Can't find where you are." : `Can't find where ${dest.name} is.`);
  const aim = { x: at.x + 80, y: at.y, z: at.z + 50 };
  await guarded("bring", origin, ref(t), { to: ref(dest), position: aim });
  still(t);
  still(dest);
  await teleport(t.p, aim.x, aim.y, aim.z, true);
  setWorld(t.p, dest.p.virtualWorld);
  logAction(origin, "bring", t, origin.source === "menu" && origin.admin.key === dest.key ? void 0 : `to ${dest.name}`);
  fire("bring", origin, ref(t), { to: ref(dest), position: landed(t.p, aim) });
}
var POS_LIMIT = { xy: 1e8, z: 1e7 };
var finite = (v, lim) => typeof v === "number" && Number.isFinite(v) && Math.abs(v) <= lim;
async function teleportTo(origin, t, x, y, z) {
  need("teleport");
  if (!finite(x, POS_LIMIT.xy) || !finite(y, POS_LIMIT.xy) || !finite(z, POS_LIMIT.z)) refuse("Use numbers for x, y and z.");
  const aim = { x, y, z };
  await guarded("teleport", origin, ref(t), { position: aim });
  still(t);
  await teleport(t.p, aim.x, aim.y, aim.z, false);
  logAction(origin, "teleport", t, `${Math.round(aim.x)}, ${Math.round(aim.y)}, ${Math.round(aim.z)}`);
  fire("teleport", origin, ref(t), { position: landed(t.p, aim) });
}
async function setWeather(origin, name) {
  need("weather");
  const w = WEATHERS.find((x) => x.id === clip(name, 64));
  if (!w) refuse("Pick a weather.");
  await guarded("weather", origin, null, { weather: w.id, label: w.label });
  let ok = false;
  try {
    ok = World.setWeather(w.id) !== false;
  } catch {
  }
  if (!ok) refuse("The game didn't change the weather.");
  logAction(origin, "weather", null, w.id);
  fire("weather", origin, null, { weather: w.id, label: w.label });
  return w;
}
async function setTime(origin, hour, minute) {
  need("time");
  const h = Number(hour);
  const m = Number(minute);
  if (!Number.isInteger(h) || h < 0 || h > 23 || !Number.isInteger(m) || m < 0 || m > 59) refuse("Use a time between 00:00 and 23:59.");
  await guarded("time", origin, null, { hour: h, minute: m });
  let ok = false;
  try {
    ok = World.setTime(h, m, 0) !== false;
  } catch {
  }
  if (!ok) refuse("The game didn't change the time.");
  const hhmm = `${String(h).padStart(2, "0")}:${String(m).padStart(2, "0")}`;
  logAction(origin, "time", null, hhmm);
  fire("time", origin, null, { hour: h, minute: m });
  return hhmm;
}
async function setSeason(origin, season) {
  need("season");
  const s2 = typeof season === "number" || typeof season === "string" ? SEASONS.find((x) => x.id === Number(season)) : void 0;
  if (!s2) refuse("Pick a season.");
  await guarded("season", origin, null, { season: s2.id, label: s2.label });
  let ok = false;
  try {
    ok = World.setSeason(s2.id) !== false;
  } catch {
  }
  if (!ok) refuse("The game didn't change the season.");
  logAction(origin, "season", null, s2.label);
  fire("season", origin, null, { season: s2.id, label: s2.label });
  return s2;
}
async function viaPanel(origin, op, args, event, target, fields) {
  if (event) await guarded(event, origin, target, fields);
  let actor;
  if (origin.source === "menu") actor = actorOf(origin.admin);
  else if (origin.source === "script") actor = { script: origin.script };
  else return refuse("Only admins and scripts can do that.");
  const r = await call(op, actor, args);
  if (!r.ok) refuse(r.error || "LatchAdmin refused that.");
  return r.data && typeof r.data === "object" ? r.data : {};
}
async function kick(origin, t, reason) {
  await viaPanel(origin, "kick", { accountId: t.accountId, reason }, "kick", ref(t), { reason });
  fire("kick", origin, ref(t), { reason });
}
async function warn(origin, target, reason) {
  const d = await viaPanel(origin, "warn", { accountId: target.accountId, reason }, "warn", target, { reason });
  fire("warn", origin, target, { reason, warnId: clip(d.warnId, 64) });
  if (d.banned !== true) return { banned: false, until: "" };
  const until = clip(d.until, 64);
  const left2 = Date.parse(until) - Date.now();
  const hours = Number.isFinite(left2) ? Math.min(BAN_HOURS_MAX, Math.max(1, Math.round(left2 / 36e5))) : 0;
  fire("ban", origin, target, { reason: clip(d.banReason, 300) || reason, hours, until, banId: clip(d.banId, 64), automatic: true });
  return { banned: true, until };
}
async function ban(origin, target, reason, hours, idents) {
  const args = { accountId: target.accountId, name: target.name, reason, hours, idents };
  const d = await viaPanel(origin, "ban", args, "ban", target, { reason, hours });
  const until = clip(d.until, 64) || (hours > 0 ? new Date(Date.now() + hours * 36e5).toISOString() : "");
  fire("ban", origin, target, { reason, hours, until, banId: clip(d.banId, 64) });
}
async function unban(origin, banId) {
  const d = await viaPanel(origin, "unban", { banId }, "unban", null, { banId });
  const acc = clip(d.accountId, 64).toLowerCase();
  fire("unban", origin, ACCOUNT_RE.test(acc) ? refFor(acc, clip(d.name, LIMITS.name)) : null, { banId });
}
async function announce(origin, title, text2) {
  await viaPanel(origin, "announce", { title, text: text2 }, "announce", null, { title, text: text2 });
  fire("announce", origin, null, { title, text: text2 });
}
async function whitelistAdd(origin, accountId, name) {
  const target = refFor(accountId, name);
  await viaPanel(origin, "whitelist.add", { accountId, name: target.name }, "whitelistAdded", target, {});
  fire("whitelistAdded", origin, target);
  return target.name;
}
async function whitelistRemove(origin, accountId) {
  const target = refFor(accountId);
  await viaPanel(origin, "whitelist.remove", { accountId }, "whitelistRemoved", target, {});
  fire("whitelistRemoved", origin, target);
}
function aboutReport(event, origin, reportId, d) {
  const r = d.report && typeof d.report === "object" ? d.report : d;
  remember(reportId, r.accountId, r.name);
  if (event === "reportClaimed" && !newClaim(reportId, r.claimedAt)) return;
  const by = reporterOf(reportId);
  fire(event, origin, by ? refFor(by.accountId, by.name) : null, { reportId });
}
var REPORTS_MAX = 200;
var REPORTS_BYTES = 800 * 1024;
var TOO_BIG = "That answer is too large to show here. Open it in the LatchAdmin panel.";
var enc2 = typeof TextEncoder === "function" ? new TextEncoder() : null;
var jsonBytes = (v) => {
  const json = JSON.stringify(v) ?? "";
  return enc2 ? Math.max(enc2.encode(json).length, json.length * 2) : json.length * 3;
};
function fitting(rows, max, bytes) {
  const out = [];
  let size = 0;
  for (const r of rows) {
    if (out.length >= max) break;
    size += jsonBytes(r) + 1;
    if (size > bytes) break;
    out.push(r);
  }
  return out;
}
function reasonArg(ctx) {
  const reason = clip(ctx.args.reason, LIMITS.reason);
  if (!reason) refuse("Write a reason.");
  return reason;
}
function reportArg(ctx) {
  const id = clip(ctx.args.reportId, 64);
  if (!id) refuse("Pick a report.");
  return id;
}
var ops = {
  open: (ctx) => {
    if (!menuOpen.has(ctx.o.key)) {
      menuOpen.add(ctx.o.key);
      fire("menuOpened", ctx.origin, ref(ctx.o));
    }
    return { data: menuData(ctx.o, ctx.perms) };
  },
  close: (ctx) => {
    closeMenu(ctx.o, ctx.origin);
    return {};
  },
  players: (ctx) => ({ data: menuData(ctx.o, ctx.perms) }),
  noclip: async (ctx) => {
    const on2 = ctx.args.on === true;
    await setTool(ctx.origin, "noclip", ctx.o, on2);
    return { message: on2 ? "Noclip on." : "Noclip off." };
  },
  speed: (ctx) => {
    const v = Number(ctx.args.speed);
    if (!Number.isInteger(v) || v < 1 || v > SPEED_LEVELS) refuse(`Speed goes from 1 to ${SPEED_LEVELS}.`);
    selfOf(ctx.o.key).speed = v;
    sendSelf(ctx.o);
    return {};
  },
  godmode: async (ctx) => {
    const on2 = ctx.args.on === true;
    await setTool(ctx.origin, "godmode", ctx.o, on2);
    return { message: on2 ? "Godmode on: you take no damage." : "Godmode off." };
  },
  invisible: async (ctx) => {
    const on2 = ctx.args.on === true;
    await setTool(ctx.origin, "invisible", ctx.o, on2);
    return { message: on2 ? "You're invisible to other players." : "You're visible again." };
  },
  waypoint: async (ctx) => {
    need("waypoint");
    const { x, y, z } = ctx.args;
    if (!finite(x, POS_LIMIT.xy) || !finite(y, POS_LIMIT.xy) || !finite(z, POS_LIMIT.z)) refuse("Place a waypoint on the map first.");
    const mark = { x, y, z };
    await guarded("waypoint", ctx.origin, ref(ctx.o), { position: mark });
    const exact = typeof ctx.args.target === "string" && ctx.args.target !== "";
    await teleport(ctx.p, mark.x, mark.y, mark.z + (exact ? 100 : 1500), true, exact ? 2e3 : 2e4);
    action(ctx.o, "waypoint", null, `${Math.round(mark.x)}, ${Math.round(mark.y)}, ${Math.round(mark.z)}`);
    fire("waypoint", ctx.origin, ref(ctx.o), { position: landed(ctx.p, mark) });
    return { message: "Teleported to your waypoint." };
  },
  heal: async (ctx) => {
    const t = selfOrTarget(ctx);
    await heal(ctx.origin, t);
    return { message: t === ctx.o ? "Healed." : `${t.name} healed.` };
  },
  revive: async (ctx) => {
    const t = selfOrTarget(ctx);
    await revive(ctx.origin, t);
    return { message: t === ctx.o ? "Revived." : `${t.name} revived.` };
  },
  goto: async (ctx) => {
    need("teleport");
    const t = onlineTarget(ctx);
    notSelf(ctx, t);
    sameArea(ctx.o, t);
    const at = position(t.p);
    if (!at) refuse("Can't find where they are.");
    const aim = { x: at.x + 80, y: at.y, z: at.z + 50 };
    await guarded("goto", ctx.origin, ref(t), { position: aim });
    still(t);
    await teleport(ctx.p, aim.x, aim.y, aim.z, true);
    setWorld(ctx.p, t.p.virtualWorld);
    action(ctx.o, "goto", t);
    fire("goto", ctx.origin, ref(t), { position: landed(ctx.p, aim) });
    return { message: `You went to ${t.name}.` };
  },
  bring: async (ctx) => {
    const t = onlineTarget(ctx);
    notSelf(ctx, t);
    await bring(ctx.origin, t, ctx.o);
    return { message: `${t.name} brought to you.` };
  },
  freeze: async (ctx) => {
    const t = onlineTarget(ctx);
    notSelf(ctx, t);
    const on2 = ctx.args.on !== false;
    await freeze(ctx.origin, t, on2);
    return { message: on2 ? `${t.name} frozen.` : `${t.name} can move again.` };
  },
  weather: async (ctx) => {
    const w = await setWeather(ctx.origin, ctx.args.name);
    return { message: `Weather: ${w.label}.`, data: { world: worldState() } };
  },
  time: async (ctx) => {
    const hhmm = await setTime(ctx.origin, ctx.args.hour, ctx.args.minute);
    return { message: `Time set to ${hhmm}.`, data: { world: worldState() } };
  },
  season: async (ctx) => {
    const s2 = await setSeason(ctx.origin, ctx.args.season);
    return { message: `Season: ${s2.label}.`, data: { world: worldState() } };
  },
  // --- through LatchAdmin ---
  announce: async (ctx) => {
    const title = clip(ctx.args.title, LIMITS.title);
    const text2 = clip(ctx.args.text, LIMITS.text);
    if (!title && !text2) refuse("Write a title or a message.");
    await announce(ctx.origin, title, text2);
    return { message: "Announcement sent." };
  },
  kick: async (ctx) => {
    const t = onlineTarget(ctx);
    notSelf(ctx, t);
    await kick(ctx.origin, t, reasonArg(ctx));
    return { message: `${t.name} kicked.` };
  },
  warn: async (ctx) => {
    const t = onlineTarget(ctx);
    const r = await warn(ctx.origin, ref(t), reasonArg(ctx));
    if (r.banned) return { message: `${t.name} warned, and banned by this server's rule for repeated warnings.`, data: r };
    return { message: `${t.name} warned.` };
  },
  ban: async (ctx) => {
    const t = onlineTarget(ctx);
    notSelf(ctx, t);
    const reason = reasonArg(ctx);
    const hours = Number(ctx.args.hours);
    if (!Number.isInteger(hours) || hours < 0 || hours > BAN_HOURS_MAX) refuse("Pick a ban length.");
    await ban(ctx.origin, ref(t), reason, hours, banIdents(ctx.args.idents));
    return { message: `${t.name} banned.` };
  },
  unban: async (ctx) => {
    const banId = clip(ctx.args.banId, 64);
    if (!banId) refuse("Pick a ban.");
    await unban(ctx.origin, banId);
    return { message: "Ban lifted." };
  },
  "whitelist.set": async (ctx) => {
    const mode = ctx.args.mode;
    if (mode !== "everyone" && mode !== "admins" && mode !== "whitelist") refuse("Pick who can join.");
    await viaPanel(ctx.origin, "whitelist.set", { mode }, null, null, {});
    return { message: mode === "everyone" ? "Everyone can join." : mode === "admins" ? "Only admins can join." : "Only the whitelist and admins can join." };
  },
  "whitelist.add": async (ctx) => {
    const name = await whitelistAdd(ctx.origin, accountArg(ctx), clip(ctx.args.name, LIMITS.name));
    return { message: `${name || "Player"} added to the whitelist.` };
  },
  "whitelist.remove": async (ctx) => {
    await whitelistRemove(ctx.origin, accountArg(ctx));
    return { message: "Removed from the whitelist." };
  },
  "request.approve": async (ctx) => {
    const id = accountArg(ctx);
    const target = refFor(id);
    await viaPanel(ctx.origin, "request.approve", { accountId: id }, "requestApproved", target, {});
    fire("requestApproved", ctx.origin, target);
    return { message: "Request approved." };
  },
  "request.deny": async (ctx) => {
    await viaPanel(ctx.origin, "request.deny", { accountId: accountArg(ctx) }, null, null, {});
    return { message: "Request denied." };
  },
  reports: async (ctx) => {
    const status = ctx.args.status === "open" || ctx.args.status === "closed" ? ctx.args.status : "all";
    const d = await viaPanel(ctx.origin, "reports", { status }, null, null, {});
    const rows = Array.isArray(d) ? d : Array.isArray(d.reports) ? d.reports : [];
    for (const r of rows) {
      if (!r || typeof r !== "object") continue;
      remember(r.id, r.accountId, r.name);
      if (typeof r.id === "string") newClaim(r.id, r.claimedAt);
    }
    const reports = fitting(rows, REPORTS_MAX, REPORTS_BYTES);
    return { data: { reports, more: rows.length - reports.length } };
  },
  "report.claim": async (ctx) => {
    const reportId = reportArg(ctx);
    aboutReport("reportClaimed", ctx.origin, reportId, await viaPanel(ctx.origin, "report.claim", { reportId }, null, null, {}));
    return { message: "The report is yours." };
  },
  "report.close": async (ctx) => {
    const reportId = reportArg(ctx);
    const outcome = clip(ctx.args.outcome, LIMITS.outcome);
    aboutReport("reportClosed", ctx.origin, reportId, await viaPanel(ctx.origin, "report.close", { reportId, outcome }, null, null, {}));
    return { message: "Report closed." };
  },
  "report.reopen": async (ctx) => {
    await viaPanel(ctx.origin, "report.reopen", { reportId: reportArg(ctx) }, null, null, {});
    return { message: "Report opened again." };
  },
  "note.add": async (ctx) => {
    const text2 = clip(ctx.args.text, LIMITS.note);
    if (!text2) refuse("Write a note.");
    return { message: "Note added.", data: await viaPanel(ctx.origin, "note.add", { accountId: accountArg(ctx), text: text2 }, null, null, {}) };
  },
  "note.remove": async (ctx) => {
    const noteId = clip(ctx.args.noteId, 64);
    if (!noteId) refuse("Pick a note.");
    await viaPanel(ctx.origin, "note.remove", { noteId }, null, null, {});
    return { message: "Note deleted." };
  },
  lists: async (ctx) => ({ data: await viaPanel(ctx.origin, "lists", {}, null, null, {}) }),
  history: async (ctx) => ({ data: await viaPanel(ctx.origin, "history", { accountId: accountArg(ctx) }, null, null, {}) })
};
async function handle(p, raw) {
  const msg = parse(raw);
  if (!msg || typeof msg !== "object" || typeof msg.op !== "string" || typeof msg.req !== "number") return;
  const reply = (r) => {
    if (emit(p, NET.result, { req: msg.req, ok: false, ...r })) return;
    log(`The answer to ${msg.op} couldn't be sent to ${o?.name ?? "a player"}.`);
    emit(p, NET.result, { req: msg.req, ok: false, error: TOO_BIG });
  };
  const o = online.get(playerKey(p));
  if (!o || !o.accountId) return;
  if (!allow(o.key)) return reply({ error: "Slow down a little." });
  const a = admin(o.accountId);
  if (!a || off) return reply({ error: "You're not an admin on this server." });
  const op = ops[msg.op];
  const perm = OP_PERM[msg.op];
  if (!op || perm === void 0) return reply({ error: "Unknown action." });
  if (!hasPerm(a.perms, perm)) return reply({ error: "You don't have permission for that." });
  const args = msg.args && typeof msg.args === "object" && !Array.isArray(msg.args) ? msg.args : {};
  try {
    const r = await op({ o, p, perms: a.perms, args, origin: { source: "menu", admin: o } });
    reply({ ...r, ok: true });
  } catch (error) {
    if (error instanceof Refusal) return reply({ error: error.message });
    log(`Admin action ${msg.op} failed: ${String(error)}`);
    reply({ error: "That didn't work." });
  }
}

// src/server/queue.ts
var queue_exports = {};
__export(queue_exports, {
  HOLD_MAX_MS: () => HOLD_MAX_MS,
  HOLD_MS: () => HOLD_MS,
  MAX_WAIT_MS: () => MAX_WAIT_MS,
  PLACE_MS: () => PLACE_MS,
  REPORT_MS: () => REPORT_MS,
  UPDATE_MS: () => UPDATE_MS,
  active: () => active,
  again: () => again,
  arrived: () => arrived,
  enter: () => enter,
  position: () => position2,
  refresh: () => refresh,
  release: () => release,
  setClock: () => setClock,
  state: () => state,
  tick: () => tick
});

// src/server/conn.ts
function who(c) {
  return {
    accountId: str(c, "accountId", 64).trim().toLowerCase(),
    name: str(c, "nickname", 64),
    discordName: str(c, "discordName", 64),
    steamId: str(c, "steamId", 128),
    discordId: str(c, "discordId", 128),
    hardwareId: str(c, "hardwareId", 256)
  };
}
function fit(text2, bytes) {
  let t = text2;
  try {
    const enc3 = new TextEncoder();
    while (enc3.encode(t).length > bytes) t = t.slice(0, -8);
    return t;
  } catch {
    return text2.slice(0, Math.floor(bytes / 3));
  }
}
function pending(c, failed = true) {
  try {
    return typeof c.isPending === "function" ? c.isPending() !== false : true;
  } catch {
    return failed;
  }
}
var stuck = /* @__PURE__ */ new WeakSet();
function reject(c, reason) {
  try {
    if (reason === void 0) c.reject();
    else c.reject(fit(reason, 500));
    return;
  } catch {
  }
  if (reason !== void 0) {
    try {
      c.reject();
      return;
    } catch {
    }
  }
  try {
    stuck.add(c);
  } catch {
  }
}
function unrejected(c) {
  try {
    return stuck.has(c);
  } catch {
    return false;
  }
}
function update(c, text2) {
  try {
    c.update(fit(text2, 250));
  } catch {
  }
}

// src/server/queue.ts
var TICK_MS = 1e3;
var UPDATE_MS = 4e3;
var HOLD_MS = 6e4;
var HOLD_MAX_MS = 18e4;
var PLACE_MS = 9e4;
var MAX_WAIT_MS = 2 * 36e5;
var REPORT_MS = 5e3;
var REPORT_ROWS = 50;
var line = [];
var admitted = /* @__PURE__ */ new Map();
var places = /* @__PURE__ */ new Map();
var seq2 = 0;
var clock = () => Date.now();
function setClock(fn) {
  clock = fn;
}
function active() {
  const q = current?.queue;
  return !!q && q.on && q.slots > 0 && !off && caps().connecting && players() !== null;
}
var privileged = (accountId) => !!accountId && (!!admin(accountId) || !!current?.queue.priority.has(accountId));
var free = () => (current?.queue.slots ?? 0) - (players()?.length ?? 0) - admitted.size;
function keep(key, from, now) {
  if (key.startsWith("?")) return;
  places.set(key, { seq: from.seq, since: from.since, told: from.told, until: now + PLACE_MS });
}
function sweep(now) {
  for (const [key, h] of admitted) {
    if (now - h.at < HOLD_MS && now - h.first < HOLD_MAX_MS) continue;
    admitted.delete(key);
    keep(key, h, now);
  }
  for (const [key, p] of places) if (now >= p.until) places.delete(key);
}
function sort() {
  const first = new Map(line.map((e) => [e, privileged(e.who.accountId)]));
  line.sort((a, b) => Number(first.get(b)) - Number(first.get(a)) || a.seq - b.seq);
}
function drop(e) {
  line = line.filter((x) => x !== e);
  e.settle();
}
function refuseFull(c, w) {
  reject(c, text("queueFull"));
  fire("rejected", { source: "game" }, offlineRef(w.accountId, w.name), { discordName: w.discordName, why: "queueFull" });
}
function release() {
  const all = line;
  line = [];
  admitted.clear();
  places.clear();
  for (const e of all) e.settle();
}
function pump() {
  const now = clock();
  sweep(now);
  if (!active()) release();
  for (const e of [...line]) {
    if (!pending(e.c, false)) {
      keep(e.key, e, now);
      drop(e);
    } else if (now - e.asked >= MAX_WAIT_MS) {
      refuseFull(e.c, e.who);
      drop(e);
    }
  }
  sort();
  const reserved = current?.queue.reserved ?? 0;
  let room = line.length ? free() : 0;
  for (const e of [...line]) {
    if (room <= (privileged(e.who.accountId) ? 0 : reserved)) continue;
    room--;
    admitted.set(e.key, { at: now, first: now, seq: e.seq, since: e.since, told: e.told });
    drop(e);
    if (e.told) fire("queueAdmitted", { source: "game" }, offlineRef(e.who.accountId, e.who.name), { waitedSeconds: Math.max(0, Math.round((now - e.since) / 1e3)) });
  }
  const total = line.length;
  line.forEach((e, i) => {
    const position3 = i + 1;
    if (now - e.updated >= UPDATE_MS) {
      e.updated = now;
      update(e.c, fill(text("queueWait"), { position: String(position3), total: String(total) }));
    }
  });
  for (const [i, e] of [...line].entries()) {
    if (e.told) continue;
    e.told = true;
    fire("queued", { source: "game" }, offlineRef(e.who.accountId, e.who.name), { position: i + 1, total, priority: privileged(e.who.accountId) });
  }
  report3(now);
}
var reported = "";
var reportedAt = 0;
var lineKey = () => line.length ? line.map((e) => `${e.key}${privileged(e.who.accountId) ? "+" : ""}`).join() : "";
function report3(now) {
  const key = lineKey();
  if (key === reported || now - reportedAt < REPORT_MS) return;
  reported = key;
  reportedAt = now;
  report({
    type: "queue",
    waiting: line.slice(0, REPORT_ROWS).map((e, i) => ({
      accountId: e.who.accountId,
      name: e.who.name,
      position: i + 1,
      priority: privileged(e.who.accountId),
      since: new Date(e.since).toISOString()
    })),
    total: line.length
  });
}
function again() {
  reported = line.length ? "?" : reported;
  reportedAt = 0;
  tick();
}
var timer2 = null;
function tick() {
  try {
    pump();
  } catch (error) {
    log(`The queue failed and let everyone through: ${String(error)}`);
    release();
  }
  const busy = line.length > 0 || lineKey() !== reported && !off;
  if (busy && !timer2) timer2 = setInterval(tick, TICK_MS);
  if (!busy && timer2) {
    clearInterval(timer2);
    timer2 = null;
  }
}
function enter(c, w, allowed2) {
  if (!active()) return Promise.resolve();
  const now = clock();
  sweep(now);
  const key = w.accountId || `?${++seq2}`;
  const held = admitted.get(key);
  if (held) {
    held.at = now;
    return Promise.resolve();
  }
  const old = line.find((e) => e.key === key);
  const kept = old ?? places.get(key);
  places.delete(key);
  if (old) {
    if (pending(old.c, false)) reject(old.c);
    drop(old);
  }
  if (!kept && !privileged(w.accountId) && line.filter((e) => !privileged(e.who.accountId)).length >= current.queue.max && free() <= current.queue.reserved) {
    refuseFull(c, w);
    return Promise.resolve();
  }
  return new Promise((resolve) => {
    line.push({ key, who: w, c, seq: kept?.seq ?? ++seq2, since: kept?.since ?? now, asked: now, updated: 0, told: kept?.told ?? false, allowed: allowed2, settle: resolve });
    tick();
  });
}
function refresh() {
  let failed = false;
  for (const e of [...line]) {
    let ok = true;
    try {
      ok = !pending(e.c, false) || e.allowed();
    } catch (error) {
      if (!failed) log(`Access check failed for a waiting player: ${String(error)}`);
      failed = true;
      if (inForce(off)) {
        reject(e.c, text("starting"));
        ok = false;
      }
    }
    if (!ok) drop(e);
  }
  tick();
}
function arrived(accountId) {
  if (!accountId) return;
  places.delete(accountId);
  if (admitted.delete(accountId)) tick();
}
function state() {
  const q = current?.queue;
  return { on: active(), slots: q?.slots ?? 0, reserved: q?.reserved ?? 0, waiting: line.length };
}
var position2 = (accountId) => accountId ? line.findIndex((e) => e.key === accountId) + 1 : 0;

// src/server/api.ts
var LABEL_RE = /^[A-Za-z0-9 _.:-]{1,40}$/;
var UNNAMED = "unnamed";
var SCRIPT_LIMITS = { game: { capacity: 30, perSecond: 10 }, panel: { capacity: 5, perSecond: 1 } };
var fail = (error) => ({ ok: false, error });
function onlineOf(p) {
  try {
    if (typeof p === "number") return Number.isFinite(p) ? online.get(String(p)) ?? null : null;
    if (typeof p === "string") {
      const s2 = p.trim().toLowerCase();
      if (ACCOUNT_RE.test(s2)) {
        const gp = byAccount(s2);
        return gp ? online.get(playerKey(gp)) ?? null : null;
      }
      return online.get(p.trim()) ?? null;
    }
    if (p && typeof p === "object") return online.get(playerKey(p)) ?? null;
  } catch {
  }
  return null;
}
function targetOf(p) {
  const o = onlineOf(p);
  if (o) return o.accountId ? ref(o) : null;
  if (typeof p !== "string") return null;
  const acc = p.trim().toLowerCase();
  return ACCOUNT_RE.test(acc) ? offlineRef(acc, "") : null;
}
var adminRow = (o) => o && !off ? admin(o.accountId) : null;
var buckets2 = /* @__PURE__ */ new Map();
var clock2 = () => Date.now();
function setClock2(fn) {
  clock2 = fn;
}
function take(kind) {
  const { capacity, perSecond } = SCRIPT_LIMITS[kind];
  const now = clock2();
  const b = buckets2.get(kind) ?? { tokens: capacity, at: now };
  b.tokens = Math.min(capacity, b.tokens + (now - b.at) / 1e3 * perSecond);
  b.at = now;
  buckets2.set(kind, b);
  if (b.tokens < 1) return false;
  b.tokens -= 1;
  return true;
}
function resetLimits2() {
  buckets2.clear();
}
async function run(kind, by, work) {
  try {
    if (!started) return fail("This server wasn't started by LatchAdmin, so its admin actions are off.");
    if (off) return fail("The latchadmin resource is turned off in LatchAdmin.");
    let script = UNNAMED;
    if (by !== void 0 && by !== null) {
      if (typeof by !== "string" || !LABEL_RE.test(by) || by.trim() !== by) return fail("by is a label of 1 to 40 letters, digits, spaces or _ . : -");
      script = by;
    }
    if (!take(kind)) return fail("Too many script actions. Slow down.");
    const extra = await work({ source: "script", script });
    return { ok: true, ...extra ?? {} };
  } catch (error) {
    if (error instanceof Refusal) return fail(error.message);
    log(`A script action failed: ${String(error)}`);
    return fail("That didn't work.");
  }
}
var NOT_ONLINE = "That player is not online.";
function player(p) {
  const o = onlineOf(p);
  if (!o) refuse(NOT_ONLINE);
  return o;
}
function onOff2(on2) {
  if (typeof on2 !== "boolean") refuse("on must be true or false.");
  return on2;
}
function reasonOf(reason) {
  const r = clip(reason, LIMITS.reason);
  if (!r) refuse(`Give a reason (up to ${LIMITS.reason} characters).`);
  return r;
}
function accountOf2(id) {
  const acc = typeof id === "string" ? id.trim().toLowerCase() : "";
  if (!ACCOUNT_RE.test(acc)) refuse("That is not an account id (32 characters, 0-9 and a-f).");
  return acc;
}
var tool = (t) => (p, on2, by) => run("game", by, async (origin) => ({ changed: await setTool(origin, t, player(p), onOff2(on2)) }));
function exportsTable(version) {
  return {
    // queries
    version: () => version,
    isAdmin: (p) => {
      const a = adminRow(onlineOf(p));
      return !!a && a.perms.some((perm) => perm.startsWith("ingame."));
    },
    isNoclip: (p) => {
      const o = onlineOf(p);
      return !!o && self.get(o.key)?.noclip === true;
    },
    isGodmode: (p) => {
      const o = onlineOf(p);
      return !!o && self.get(o.key)?.godmode === true;
    },
    isInvisible: (p) => {
      const o = onlineOf(p);
      return !!o && self.get(o.key)?.invisible === true;
    },
    isFrozen: (p) => {
      const o = onlineOf(p);
      return !!o && frozen.has(o.key);
    },
    hasPermission: (p, perm) => {
      if (typeof perm !== "string" || !PERMS.includes(perm)) return false;
      const a = adminRow(onlineOf(p));
      return !!a && hasPerm(a.perms, perm);
    },
    adminOf: (p) => {
      const a = adminRow(onlineOf(p));
      return a ? { user: a.user, perms: [...a.perms] } : null;
    },
    admins: () => [...online.values()].map((o) => ({ o, a: adminRow(o) })).filter((x) => !!x.a).map(({ o, a }) => ({ ...ref(o), user: a.user, perms: [...a.perms] })),
    permissions: () => [...PERMS],
    menuKey: () => current?.menuKey ?? "F10",
    caps: () => ({ ...caps() }),
    weathers: () => WEATHERS.map((w) => ({ ...w })),
    seasons: () => SEASONS.map((s2) => ({ ...s2 })),
    guardable: () => [...GUARDABLE],
    queue: () => state(),
    queuePosition: (accountId) => typeof accountId === "string" ? position2(accountId.trim().toLowerCase()) : 0,
    // game-side actions
    setNoclip: tool("noclip"),
    setGodmode: tool("godmode"),
    setInvisible: tool("invisible"),
    freeze: (p, on2, by) => run("game", by, async (origin) => ({ changed: await freeze(origin, player(p), onOff2(on2)) })),
    heal: (p, by) => run("game", by, (origin) => heal(origin, player(p))),
    revive: (p, by) => run("game", by, (origin) => revive(origin, player(p))),
    teleport: (p, x, y, z, by) => run("game", by, (origin) => teleportTo(origin, player(p), x, y, z)),
    bring: (target, to, by) => run("game", by, (origin) => bring(origin, player(target), player(to))),
    setWeather: (name, by) => run("game", by, async (origin) => void await setWeather(origin, name)),
    setTime: (hour, minute, by) => run("game", by, async (origin) => void await setTime(origin, hour, minute)),
    setSeason: (season, by) => run("game", by, async (origin) => void await setSeason(origin, season)),
    // through LatchAdmin
    kick: (p, reason, by) => run("panel", by, async (origin) => {
      const t = player(p);
      await kick(origin, t, reasonOf(reason));
    }),
    warn: (p, reason, by) => run("panel", by, async (origin) => {
      const t = targetOf(p);
      if (!t) refuse("Give an online player or an account id.");
      return warn(origin, t, reasonOf(reason));
    }),
    ban: (p, opts) => {
      const o = opts && typeof opts === "object" ? opts : {};
      return run("panel", o.by, async (origin) => {
        const t = targetOf(p);
        if (!t) refuse("Give an online player or an account id.");
        const reason = reasonOf(o.reason);
        const hours = o.hours;
        if (typeof hours !== "number" || !Number.isInteger(hours) || hours < 0 || hours > BAN_HOURS_MAX) refuse(`hours is 0 for a permanent ban, or 1 to ${BAN_HOURS_MAX}.`);
        await ban(origin, t, reason, hours, []);
      });
    },
    unban: (banId, by) => run("panel", by, async (origin) => {
      const id = clip(banId, 64);
      if (!id) refuse("Give the ban id.");
      await unban(origin, id);
    }),
    announce: (title, text2, by) => run("panel", by, async (origin) => {
      const t = clip(title, LIMITS.title);
      const x = clip(text2, LIMITS.text);
      if (!t && !x) refuse("Give a title or a text.");
      await announce(origin, t, x);
    }),
    whitelistAdd: (accountId, name, by) => run("panel", by, async (origin) => {
      await whitelistAdd(origin, accountOf2(accountId), clip(name, LIMITS.name));
    }),
    whitelistRemove: (accountId, by) => run("panel", by, async (origin) => {
      await whitelistRemove(origin, accountOf2(accountId));
    }),
    // guards
    addGuard: (actionName, fn, resource) => addGuard(actionName, fn, resource),
    removeGuard: (id) => removeGuard(id)
  };
}
function register(version) {
  if (!Exports || typeof Exports.register !== "function") return;
  for (const [name, value] of Object.entries(exportsTable(version))) {
    try {
      Exports.register(name, value);
    } catch {
    }
  }
}

// src/server/gate.ts
var FIRST_SYNC_WAIT_MS = 2e4;
var TRIES_WINDOW_MS = 6e4;
var TRIES_PER_ACCOUNT = 6;
var TRIES_PER_ADDRESS = 20;
var tries = /* @__PURE__ */ new Map();
function tooFast(key, max, now) {
  if (!key) return false;
  const list2 = (tries.get(key) ?? []).filter((t) => now - t < TRIES_WINDOW_MS);
  list2.push(now);
  tries.set(key, list2);
  return list2.length > max;
}
var swept = 0;
function sweep2(now) {
  if (now - swept < TRIES_WINDOW_MS) return;
  swept = now;
  for (const [k, list2] of tries) if (!list2.some((t) => now - t < TRIES_WINDOW_MS)) tries.delete(k);
}
function turnedAway(p, fields) {
  fire("rejected", { source: "game" }, offlineRef(p.accountId, p.name), { discordName: p.discordName, ...fields });
}
async function check2(c) {
  if (off && !current) return;
  const now = Date.now();
  sweep2(now);
  const account = str(c, "accountId", 64).toLowerCase();
  const address = str(c, "ip", 64);
  const fromAccount = tooFast(account && `a:${account}`, TRIES_PER_ACCOUNT, now);
  const fromAddress = tooFast(address && `i:${address}`, TRIES_PER_ADDRESS, now);
  if (fromAccount || fromAddress) {
    reject(c, text("tooFast"));
    return;
  }
  if (!current) {
    update(c, text("checking"));
    const got = await waitFor(FIRST_SYNC_WAIT_MS, () => !pending(c) || off);
    if (!pending(c) || off && !current) return;
    if (!got) {
      reject(c, text("starting"));
      const p2 = who(c);
      report({ type: "rejected", ...p2, why: "starting" });
      turnedAway(p2, { why: "starting" });
      return;
    }
  }
  const p = who(c);
  if (!allowed(c, p)) return;
  try {
    await enter(c, p, () => allowed(c, p));
  } catch (error) {
    log(`The queue failed for a connecting player, who goes on to the game's own check: ${String(error)}`);
  }
}
function allowed(c, p) {
  const hit = matchBan(p);
  if (hit) {
    const reason = hit.ban.reason || "-";
    const msg = hit.ban.until ? fill(text("bannedUntil"), { reason, until: formatUntil(hit.ban.until) }) : fill(text("banned"), { reason });
    reject(c, msg);
    report({ type: "rejected", ...p, why: "ban", ...hit.by !== "accountId" ? { banId: hit.ban.id, matchedBy: hit.by } : {} });
    turnedAway(p, { why: "ban", banId: hit.ban.id, matchedBy: hit.by });
    return false;
  }
  const s2 = current;
  if (!s2.whitelistOn || admin(p.accountId)) return true;
  if (!s2.adminsOnly && s2.whitelist.has(p.accountId)) return true;
  const why = s2.adminsOnly ? "adminsOnly" : "whitelist";
  reject(c, text(s2.adminsOnly ? "adminsOnly" : "notWhitelisted"));
  report({ type: "rejected", ...p, why });
  turnedAway(p, { why });
  return false;
}
function install() {
  if (!Events || typeof Events.on !== "function") return;
  try {
    Events.on("playerConnecting", async (c) => {
      try {
        await check2(c);
      } catch (error) {
        log(`Access check failed: ${String(error)}`);
        if (inForce(off) && pending(c)) reject(c, text("starting"));
      }
      if (unrejected(c)) throw new Error("latchadmin turned this player away");
    });
  } catch {
  }
}

// src/server/main.ts
var VERSION = true ? "2.3.0" : "0.0.0";
function broadcast(notice) {
  const payload2 = JSON.stringify(notice);
  const all = players();
  if (Events && typeof Events.emitAllClients === "function") {
    try {
      Events.emitAllClients(NET.notice, payload2);
      return all ? all.length : null;
    } catch {
    }
  }
  let count = 0;
  for (const p of all ?? []) {
    try {
      p.emit(NET.notice, payload2);
      count++;
    } catch {
    }
  }
  return count;
}
function show(notice) {
  const what = notice && notice.kind === "restart" ? "Restart warning" : "Announcement";
  const count = broadcast(notice);
  if (count === null) log(`${what} sent to all players`);
  else log(`${what} shown to ${count} player${count === 1 ? "" : "s"}`);
  if (notice.kind === "restart") {
    const seconds = Number(notice.seconds);
    fire("restartWarning", { source: "panel" }, null, { seconds: Number.isFinite(seconds) ? seconds : 0, title: clip(notice.title, 200), text: clip(notice.text, 500) });
  } else if (notice.kind === "announce" && notice.source === "panel") {
    fire("announce", panelOrigin(notice.by), null, { title: clip(notice.title, 200), text: clip(notice.text, 500) });
  }
}
var panelOrigin = (by) => {
  const user = clip(by, 64);
  return user ? { source: "panel", user } : { source: "panel" };
};
function command(c) {
  if (!c || typeof c !== "object") return;
  const accountId = clip(c.accountId, 64).toLowerCase();
  if (!accountId) return;
  const fromPanel = c.source === "panel";
  if (c.type === "kick") {
    let raised = false;
    for (const p of players() ?? []) {
      if (accountOf(p) !== accountId) continue;
      const o = online.get(playerKey(p));
      const target = o ? ref(o) : { player: p, playerId: typeof p.id === "number" ? p.id : null, accountId, name: nameOf(p) };
      try {
        p.kick(clip(c.reason, 400) || void 0);
      } catch {
      }
      if (!fromPanel || raised) continue;
      raised = true;
      const b = c.ban && typeof c.ban === "object" ? c.ban : null;
      if (b) {
        const hours = Number(b.hours);
        fire("ban", panelOrigin(c.by), target, {
          reason: clip(b.reason, 300),
          hours: Number.isInteger(hours) && hours >= 0 && hours <= BAN_HOURS_MAX ? hours : 0,
          until: clip(b.until, 64),
          banId: clip(b.id, 64),
          ...b.auto === true ? { automatic: true } : {}
        });
      } else fire("kick", panelOrigin(c.by), target, { reason: clip(c.why, 400) || clip(c.reason, 400) });
    }
    return;
  }
  if (c.type === "warn") {
    const card = {
      warnId: clip(c.warnId, 64),
      label: text("warnLabel"),
      title: fill(text("warnFrom"), { by: clip(c.by, 64) || "LatchAdmin" }),
      reason: clip(c.reason, 400),
      ack: text("warnAck")
    };
    if (!card.warnId) return;
    const list2 = pendingWarns.get(accountId) ?? [];
    list2.push(card);
    pendingWarns.set(accountId, list2.slice(-5));
    for (const o of online.values()) if (o.accountId === accountId) deliverWarns(o);
    if (fromPanel) fire("warn", panelOrigin(c.by), refFor(accountId), { reason: card.reason, warnId: card.warnId });
    return;
  }
  if (c.type === "tell") {
    const line2 = clip(c.text, 400);
    if (line2) {
      for (const o of online.values()) if (o.accountId === accountId) tell(o.p, line2);
    }
    const reportId = clip(c.reportId, 64);
    if (fromPanel && reportId && (c.event === "claimed" || c.event === "closed"))
      fire(c.event === "claimed" ? "reportClaimed" : "reportClosed", panelOrigin(c.by), refFor(accountId), { reportId });
  }
}
var snapshotTimer = null;
function snapshotSoon(ms = 2e3) {
  if (snapshotTimer) return;
  snapshotTimer = setTimeout(() => {
    snapshotTimer = null;
    snapshot();
  }, ms);
}
function snapshot() {
  reconcile();
  report({ type: "players", players: [...online.values()].filter((o) => o.accountId).map(reportRow) });
}
var pushTimer = null;
function pushSoon() {
  if (pushTimer) return;
  pushTimer = setTimeout(() => {
    pushTimer = null;
    pushPlayers();
  }, 500);
}
function joined(p) {
  if (!p) return;
  const { entry } = track(p);
  arrived(entry.accountId);
  if (entry.joined) return;
  entry.joined = true;
  if (entry.accountId) report({ type: "join", ...reportRow(entry) });
  const a = entry.accountId && !off ? admin(entry.accountId) : null;
  if (a) fire("adminJoined", { source: "game" }, ref(entry), { user: a.user, perms: [...a.perms] });
  helloIfChanged();
  snapshotSoon();
  pushSoon();
}
function clientUp(p) {
  if (!p) return;
  const { entry } = track(p);
  entry.ready = true;
  sendMe(entry, true);
  deliverWarns(entry);
  const s2 = selfOf(entry.key);
  if (s2.noclip || s2.godmode || s2.invisible || frozen.has(entry.key)) sendSelf(entry);
}
function left(p) {
  if (!p) return;
  const entry = untrack(p);
  if (!entry) return;
  forget(entry.key);
  if (entry.accountId) report({ type: "leave", ...reportRow(entry) });
  snapshotSoon();
  pushSoon();
}
var helloSent = "";
function hello(force = false) {
  const c = caps();
  const key = JSON.stringify(c);
  if (!force && key === helloSent) return;
  helloSent = key;
  report({ type: "hello", game, version: VERSION, caps: c });
  again();
}
var helloIfChanged = () => hello(false);
function afterSync() {
  for (const o of online.values()) {
    const a = admin(o.accountId);
    if (!a || !(a.perms.includes("ingame.self") || a.perms.includes("ingame.players"))) {
      const s2 = selfOf(o.key);
      if (s2.noclip || s2.godmode || s2.invisible) dropSelfTools(o, true, true);
    }
    sendMe(o);
  }
  refresh();
  pushSoon();
}
function poll() {
  void pollLoop(
    () => current?.rev ?? "",
    (body) => {
      if (body.sync !== void 0 && body.sync !== null && apply(body.sync)) afterSync();
      for (const c of Array.isArray(body.commands) ? body.commands : []) {
        try {
          command(c);
        } catch {
        }
      }
      for (const n of Array.isArray(body.notices) ? body.notices : []) {
        try {
          if (n && typeof n === "object") show(n);
        } catch {
        }
      }
    },
    () => {
      hello(true);
      snapshot();
    }
  );
}
var CODE_RE = /^[ABCDEFGHJKLMNPQRSTUVWXYZ23456789]{6}$/;
async function link(p, rawCode) {
  const accountId = accountOf(p);
  if (!accountId) return tell(p, "This game didn't give your account an id, so it can't be linked.");
  if (!started || off) return tell(p, "LatchAdmin isn't running this server's admin menu.");
  if (!allow(`link:${accountId}`, 5, 5 / 600)) return tell(p, "Too many tries. Wait a few minutes.");
  const code = clip(rawCode, 16).toUpperCase();
  if (!CODE_RE.test(code)) return tell(p, "Use /latchadmin link CODE with the 6-character code from your LatchAdmin account page.");
  const o = online.get(playerKey(p));
  const r = await call("link", { accountId, name: o?.name ?? "" }, { code });
  if (!r.ok) return tell(p, r.error || "That code didn't work. Make a new one on your LatchAdmin account page.");
  const user = clip(r.data?.user, 64);
  const now = online.get(playerKey(p));
  if (now) fire("linked", { source: "game" }, ref(now), { user });
  const key = current?.menuKey ?? "F10";
  tell(p, `Linked to the LatchAdmin user ${user || "you"}. ${key} opens the admin menu in a few seconds.`);
}
function chatCommand(p, message, command2, args) {
  const cmd = String(command2 ?? "").replace(/^\//, "").toLowerCase();
  if (isCommand(cmd)) return void report2(p, message, args).catch((error) => log(`A report failed: ${String(error)}`));
  if (cmd !== RESOURCE) return;
  let list2 = Array.isArray(args) ? args.map((a) => String(a)) : [];
  if (!list2.length && typeof message === "string") list2 = message.trim().split(/\s+/).slice(1);
  if ((list2[0] ?? "").toLowerCase() === "link") return void link(p, list2[1]);
  tell(p, "Use /latchadmin link CODE with the code from your LatchAdmin account page.");
}
var stopped = false;
function cleanup() {
  if (stopped) return;
  stopped = true;
  release();
  for (const o of online.values()) {
    try {
      dropSelfTools(o, false);
    } catch {
    }
    if (frozen.has(o.key) && unfreeze(o)) sendSelf(o);
    closeMenu(o, { source: off ? "panel" : "game" });
  }
  menuOpen.clear();
}
function on(event, fn) {
  try {
    if (Events && typeof Events.on === "function") Events.on(event, fn);
  } catch {
  }
}
function onClient(event, fn) {
  try {
    if (Events && typeof Events.onClient === "function")
      Events.onClient(event, (p, payload2) => {
        try {
          return fn(p, payload2);
        } catch (error) {
          log(`${event} failed: ${String(error)}`);
        }
      });
  } catch {
  }
}
function start() {
  register(VERSION);
  if (!started) {
    log("Not started by LatchAdmin; notices, the admin menu and the whitelist are off.");
    return;
  }
  install();
  for (const e of ["playerConnected", "playerConnect"]) on(e, (p) => joined(p));
  for (const e of ["playerDisconnected", "playerDisconnect"]) on(e, (p) => left(p));
  on("worldReady", (p) => clientUp(p));
  on("chatCommand", (p, message, command2, args) => chatCommand(p, message, command2, args));
  on("resourceStop", (name) => {
    if (!name || name === RESOURCE) cleanup();
    else if (typeof name === "string") dropGuardsOf(name);
  });
  onClient(NET.hello, (p) => {
    if (!allow(`${playerKey(p)}:hello`, 3, 0.5)) return;
    clientUp(p);
  });
  onClient(NET.act, (p, payload2) => handle(p, payload2));
  onClient(NET.warnSeen, (p, payload2) => {
    const o = online.get(playerKey(p));
    const msg = parse(payload2);
    const warnId = clip(msg?.warnId, 64);
    if (!o || !o.accountId || !warnId) return;
    if (!shownWarns.get(o.accountId)?.delete(warnId)) return;
    report({ type: "warnSeen", warnId, accountId: o.accountId });
    fire("warnAcknowledged", { source: "game" }, ref(o), { warnId });
  });
  onOff(() => {
    cleanup();
    for (const o of online.values()) sendMe(o);
  });
  reconcile();
  hello(true);
  snapshot();
  setInterval(() => {
    snapshot();
    helloIfChanged();
  }, 6e4);
  poll();
}
try {
  start();
} catch (error) {
  log(`latchadmin failed to start: ${String(error)}`);
}
var internals = () => ({ show, command, sync: sync_exports, online, cleanup, panel: panel_exports, forget, api: api_exports, queue: queue_exports, reports: reports_exports });

// src/server/test.ts
var G2 = globalThis;
if (G2.__latchadminTest === true) G2.__latchadmin = internals();
