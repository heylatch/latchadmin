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
  history: "players.history"
};
var ACCOUNT_RE = /^[0-9a-f]{32}$/;
var BAN_HOURS_MAX = 8760;
var LIMITS = { reason: 200, name: 64, title: 100, text: 500 };
function hasPerm(perms, need2) {
  if (need2 === null) return perms.length > 0;
  if (need2 === "players.any") return perms.some((p) => p.startsWith("players."));
  if (need2 === "players.history") return perms.includes("players.view") || perms.includes("players.ban");
  if (perms.includes(need2)) return true;
  return need2 === "ingame.self" && perms.includes("ingame.players");
}
function clip(value, max) {
  return typeof value === "string" ? value.trim().slice(0, max) : "";
}
function parse(raw) {
  try {
    if (typeof raw === "string") {
      if (raw.length > 16384) return void 0;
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
  resetLimits: () => resetLimits
});

// src/server/game.ts
var G = globalThis;
var log = (text2) => {
  try {
    console.log(text2);
  } catch {
  }
};
function has(obj, method) {
  try {
    return !!obj && typeof obj[method] === "function";
  } catch {
    return false;
  }
}
function read(obj, key) {
  try {
    return obj ? obj[key] : void 0;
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
function str(obj, key, max = 256) {
  const v = read(obj, key);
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
var Chat = G.Chat;

// src/server/sync.ts
var sync_exports = {};
__export(sync_exports, {
  DEFAULT_TEXTS: () => DEFAULT_TEXTS,
  activeBan: () => activeBan,
  admin: () => admin,
  apply: () => apply,
  current: () => current,
  formatUntil: () => formatUntil,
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
  warnAck: "I understand"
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
      clearTimeout(timer2);
      clearInterval(check3);
      resolve(v);
    };
    const ready = () => done(true);
    waiters.add(ready);
    const timer2 = setTimeout(() => done(!!current), ms);
    const check3 = setInterval(() => {
      if (stop && stop()) done(!!current);
    }, 500);
  });
}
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
    const timer2 = setTimeout(() => {
      log(`A guard took longer than ${GUARD_TIMEOUT_MS} ms and was skipped.`);
      resolve(void 0);
    }, GUARD_TIMEOUT_MS);
    p.then(
      (v) => {
        clearTimeout(timer2);
        resolve(v);
      },
      (error) => {
        clearTimeout(timer2);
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
  if (event.type === "players") {
    for (let i = queue.length - 1; i >= inflight; i--)
      if (queue[i].type === "players") {
        queue.splice(i, 1);
        sizes.splice(i, 1);
      }
  }
  queue.push(event);
  sizes.push(byteSize(JSON.stringify(event)) + 1);
  if (queue.length > MAX_QUEUE) {
    const drop = Math.min(queue.length - MAX_QUEUE, queue.length - inflight - 1);
    queue.splice(inflight, drop);
    sizes.splice(inflight, drop);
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
    if (res.status === 429) return { ok: false, error: "Too many requests. Try again in a moment." };
    if (!res.ok) return { ok: false, error: "LatchAdmin didn't answer. Try again." };
    const body = await res.json();
    if (!body || typeof body !== "object") return { ok: false, error: "LatchAdmin didn't answer. Try again." };
    return { ok: body.ok === true, data: body.data, error: typeof body.error === "string" ? body.error.slice(0, 300) : void 0 };
  } catch {
    return { ok: false, error: "LatchAdmin didn't answer. Try again." };
  }
}

// src/server/state.ts
var online = /* @__PURE__ */ new Map();
var self = /* @__PURE__ */ new Map();
var frozen = /* @__PURE__ */ new Set();
var menuOpen = /* @__PURE__ */ new Set();
var scriptTools = /* @__PURE__ */ new Map();
var pendingWarns = /* @__PURE__ */ new Map();
var shownWarns = /* @__PURE__ */ new Map();
var HOLD_OWNER = "latchadmin";
function track(p) {
  const key = playerKey(p);
  const known = online.get(key);
  if (known) {
    known.p = p;
    return { entry: known, added: false };
  }
  noteAccount(p);
  const entry = { p, key, accountId: accountOf(p), name: nameOf(p), since: Date.now(), ready: false, me: "" };
  online.set(key, entry);
  return { entry, added: true };
}
function untrack(p) {
  const key = playerKey(p);
  const entry = online.get(key) ?? null;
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
  return { admin: true, user: a.user, perms: a.perms, menuKey: current.menuKey, caps: c };
}
function sendMe(o, force = false) {
  if (!o.ready) return;
  const me = mePayload(o);
  const json = JSON.stringify(me);
  if (!force && json === o.me) return;
  o.me = json;
  if (!me.admin) menuOpen.delete(o.key);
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
    let timer2;
    const done = await Promise.race([
      p.teleportAsync(x, y, z, opts),
      new Promise((resolve) => {
        timer2 = setTimeout(() => resolve({ status: -1 }), TELEPORT_TIMEOUT_MS);
      })
    ]);
    clearTimeout(timer2);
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
  await guarded(tool2, origin, ref(t), { on: on2 });
  still(t);
  if (!applyTool(t, tool2, on2)) return false;
  markScript(origin, t, tool2, on2);
  logAction(origin, `${tool2}.${on2 ? "on" : "off"}`, t);
  fire(tool2, origin, ref(t), { on: on2 });
  return true;
}
function dropSelfTools(o, report2 = true, keepScript = false) {
  for (const tool2 of TOOLS) {
    if (keepScript && scriptTools.get(o.key)?.has(tool2)) continue;
    if (!applyTool(o, tool2, false)) continue;
    if (report2) {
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
    await guarded("freeze", origin, ref(t), { on: false });
    still(t);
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
function reasonArg(ctx) {
  const reason = clip(ctx.args.reason, LIMITS.reason);
  if (!reason) refuse("Write a reason.");
  return reason;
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
    if (menuOpen.delete(ctx.o.key)) fire("menuClosed", ctx.origin, ref(ctx.o));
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
    await warn(ctx.origin, ref(t), reasonArg(ctx));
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
  lists: async (ctx) => ({ data: await viaPanel(ctx.origin, "lists", {}, null, null, {}) }),
  history: async (ctx) => ({ data: await viaPanel(ctx.origin, "history", { accountId: accountArg(ctx) }, null, null, {}) })
};
async function handle(p, raw) {
  const msg = parse(raw);
  if (!msg || typeof msg !== "object" || typeof msg.op !== "string" || typeof msg.req !== "number") return;
  const reply = (r) => emit(p, NET.result, { req: msg.req, ok: false, ...r });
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
function take(kind) {
  const { capacity, perSecond } = SCRIPT_LIMITS[kind];
  const now = Date.now();
  const b = buckets2.get(kind) ?? { tokens: capacity, at: now };
  b.tokens = Math.min(capacity, b.tokens + (now - b.at) / 1e3 * perSecond);
  b.at = now;
  buckets2.set(kind, b);
  if (b.tokens < 1) return false;
  b.tokens -= 1;
  return true;
}
function resetLimits() {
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
      await warn(origin, t, reasonOf(reason));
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
function sweep(now) {
  if (now - swept < TRIES_WINDOW_MS) return;
  swept = now;
  for (const [k, list2] of tries) if (!list2.some((t) => now - t < TRIES_WINDOW_MS)) tries.delete(k);
}
function pending(c) {
  try {
    return typeof c.isPending === "function" ? c.isPending() !== false : true;
  } catch {
    return true;
  }
}
function reject(c, reason) {
  let r = reason;
  try {
    const enc2 = new TextEncoder();
    while (enc2.encode(r).length > 500) r = r.slice(0, -8);
  } catch {
    r = r.slice(0, 160);
  }
  try {
    c.reject(r);
  } catch {
  }
}
function who(c) {
  return {
    accountId: str(c, "accountId", 64).toLowerCase(),
    name: str(c, "nickname", 64),
    discordName: str(c, "discordName", 64),
    steamId: str(c, "steamId", 128),
    discordId: str(c, "discordId", 128),
    hardwareId: str(c, "hardwareId", 256)
  };
}
function turnedAway(p, fields) {
  fire("rejected", { source: "game" }, offlineRef(p.accountId, p.name), { discordName: p.discordName, ...fields });
}
async function check2(c) {
  if (off && !current) return;
  const now = Date.now();
  sweep(now);
  const account = str(c, "accountId", 64).toLowerCase();
  const address = str(c, "ip", 64);
  const fromAccount = tooFast(account && `a:${account}`, TRIES_PER_ACCOUNT, now);
  const fromAddress = tooFast(address && `i:${address}`, TRIES_PER_ADDRESS, now);
  if (fromAccount || fromAddress) {
    reject(c, text("tooFast"));
    return;
  }
  if (!current) {
    try {
      c.update(text("checking"));
    } catch {
    }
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
  const hit = matchBan(p);
  if (hit) {
    const reason = hit.ban.reason || "-";
    const msg = hit.ban.until ? fill(text("bannedUntil"), { reason, until: formatUntil(hit.ban.until) }) : fill(text("banned"), { reason });
    reject(c, msg);
    report({ type: "rejected", ...p, why: "ban", ...hit.by !== "accountId" ? { banId: hit.ban.id, matchedBy: hit.by } : {} });
    turnedAway(p, { why: "ban", banId: hit.ban.id, matchedBy: hit.by });
    return;
  }
  const s2 = current;
  if (!s2.whitelistOn || admin(p.accountId)) return;
  if (!s2.adminsOnly && s2.whitelist.has(p.accountId)) return;
  const why = s2.adminsOnly ? "adminsOnly" : "whitelist";
  reject(c, text(s2.adminsOnly ? "adminsOnly" : "notWhitelisted"));
  report({ type: "rejected", ...p, why });
  turnedAway(p, { why });
}
function inForce() {
  const s2 = current;
  return s2 ? s2.whitelistOn || s2.bans.length > 0 : !off;
}
function install() {
  if (!Events || typeof Events.on !== "function") return;
  try {
    Events.on("playerConnecting", async (c) => {
      try {
        await check2(c);
      } catch (error) {
        log(`Access check failed: ${String(error)}`);
        if (inForce() && pending(c)) reject(c, text("starting"));
      }
    });
  } catch {
  }
}

// src/server/main.ts
var VERSION = true ? "2.2.1" : "0.0.0";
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
    for (const p of players() ?? []) {
      if (accountOf(p) !== accountId) continue;
      const o = online.get(playerKey(p));
      const target = o ? ref(o) : { player: p, playerId: typeof p.id === "number" ? p.id : null, accountId, name: nameOf(p) };
      try {
        p.kick(clip(c.reason, 400) || void 0);
      } catch {
      }
      if (!fromPanel) continue;
      const b = c.ban && typeof c.ban === "object" ? c.ban : null;
      if (b) {
        const hours = Number(b.hours);
        fire("ban", panelOrigin(c.by), target, {
          reason: clip(b.reason, 300),
          hours: Number.isInteger(hours) && hours >= 0 && hours <= BAN_HOURS_MAX ? hours : 0,
          until: clip(b.until, 64),
          banId: clip(b.id, 64)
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
  const { entry, added } = track(p);
  if (!added) return;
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
function tell(p, textLine) {
  try {
    if (has(p, "sendChat")) return p.sendChat(textLine);
    if (Chat && typeof Chat.sendToPlayer === "function") return Chat.sendToPlayer(p, textLine);
  } catch {
  }
  emit(p, NET.result, { req: 0, ok: true, message: textLine });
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
  for (const o of online.values()) {
    try {
      dropSelfTools(o, false);
    } catch {
    }
    if (frozen.has(o.key) && unfreeze(o)) sendSelf(o);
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
if (globalThis.__latchadminTest === true) globalThis.__latchadmin = { show, command, sync: sync_exports, online, cleanup, panel: panel_exports, forget, api: api_exports };
