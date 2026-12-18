// Runs the built resource scripts (dist/server.js, dist/client.js) under Node with each game's globals stubbed, and
// prints "ok <name>" / "FAIL <name>" per check. Driven by resource_test.go; also runnable by hand:
//   node harness.js ../resource/dist/server.js ../resource/dist/client.js
"use strict";
const vm = require("vm");
const fs = require("fs");
const [serverSrc, clientSrc] = [fs.readFileSync(process.argv[2], "utf8"), fs.readFileSync(process.argv[3], "utf8")];
const out = [];
const check = (name, ok, extra) => out.push((ok ? "ok " : "FAIL ") + name + (ok || extra === undefined ? "" : " -- " + JSON.stringify(extra)));
const wait = (ms) => new Promise((r) => setTimeout(r, ms));
const acc = (n) => n.toString(16).padStart(32, "0");
const TOKEN = "k".repeat(40);

// --- A fake LatchAdmin: polls are held until the test answers them; reports and calls are recorded ---
function panel() {
  const p = { polls: [], reports: [], calls: [], answer: () => ({ ok: true }) };
  const res = (status, body) => ({ status, ok: status >= 200 && status < 300, json: async () => body });
  p.fetch = async (url, init) => {
    const u = String(url);
    if (u.includes("/poll?")) {
      if (!u.includes("v=2")) return res(400, {});
      return new Promise((resolve) => p.polls.push({ url: u, auth: init && init.headers && init.headers.Authorization, resolve: (status, body) => resolve(res(status, body)) }));
    }
    const body = JSON.parse(init.body);
    if (u.endsWith("/report")) {
      p.reports.push(...body.events);
      return res(204, null);
    }
    if (u.endsWith("/call")) {
      p.calls.push(body);
      return res(200, p.answer(body));
    }
    return res(404, {});
  };
  p.events = (type) => p.reports.filter((e) => e.type === type);
  p.reply = async (body, status = 200) => {
    for (let i = 0; i < 50 && !p.polls.length; i++) await wait(10);
    const next = p.polls.shift();
    if (!next) throw new Error("no poll waiting");
    next.resolve(status, body);
    await wait(30);
  };
  return p;
}

// --- Arcane MP server stubs ---
class ArcanePlayer {
  constructor(id, accountId, name, extra) {
    Object.assign(this, { id, accountId, nickname: name, discordName: "", steamId: "", discordId: "", hardwareId: "", virtualWorld: 0 }, extra || {});
    this.position = { x: id * 1000, y: 0, z: 0 };
    this.got = [];
    this.chat = [];
    this.holds = [];
    this.kicked = null;
    this.invulnerable = false;
    this.visible = true;
  }
  emit(e, payload) {
    this.got.push([e, JSON.parse(payload)]);
  }
  kick(reason) {
    this.kicked = reason;
  }
  setInvulnerable(on) {
    this.invulnerable = on;
  }
  setVisible(v) {
    this.visible = v;
  }
  setHealth(h) {
    this.health = h;
  }
  isDead() {
    return this.dead === true;
  }
  revive() {
    this.dead = false;
    return true;
  }
  teleport() {
    return 1;
  }
  teleportAsync(x, y, z) {
    this.position = { x, y, z };
    return Promise.resolve({ status: 0 });
  }
  hold(o) {
    this.holds.push(o.owner);
    return true;
  }
  release(owner) {
    const had = this.holds.includes(owner);
    this.holds = this.holds.filter((h) => h !== owner);
    return had;
  }
  location() {
    return { areaId: "Overland" };
  }
  sendChat(t) {
    this.chat.push(t);
  }
  last(event) {
    const all = this.got.filter((g) => g[0] === event);
    return all.length ? all[all.length - 1][1] : undefined;
  }
}

function events() {
  const on = {}, client = {}, all = [];
  return {
    on: (n, f) => ((on[n] = on[n] || []).push(f), () => {}),
    onClient: (n, f) => ((client[n] = f), () => {}),
    emitAllClients: (n, p) => all.push([n, p]),
    fire: async (n, ...a) => {
      for (const f of on[n] || []) await f(...a);
    },
    client: async (n, player, payload) => client[n] && (await client[n](player, JSON.stringify(payload))),
    all,
    has: (n) => !!(on[n] && on[n].length),
  };
}

function server(globals, env) {
  const logs = [];
  const processEnv = Object.assign({}, env || {});
  const ctx = vm.createContext(
    Object.assign(
      { console: { log: (m) => logs.push(String(m)), warn() {}, error() {} }, process: { env: processEnv }, setTimeout, clearTimeout, setInterval, clearInterval, AbortSignal, TextEncoder, __latchadminTest: true },
      globals,
    ),
  );
  vm.runInContext(serverSrc, ctx);
  return { ctx, logs, env: processEnv, t: ctx.__latchadmin };
}

const conn = (accountId, extra) => {
  const c = Object.assign({ accountId, nickname: "Joiner", discordName: "", steamId: "", discordId: "", hardwareId: "", updates: [], rejected: null, pending: true }, extra || {});
  c.update = (m) => c.updates.push(m);
  c.reject = (r) => {
    c.rejected = r;
    c.pending = false;
  };
  c.isPending = () => c.pending;
  return c;
};

const ADMIN = acc(0xad);
const NOBODY = acc(0x11);
const WL = acc(0x22);
const BANNED = acc(0x33);
const baseSync = (over) =>
  Object.assign(
    {
      rev: "a1b2c3d4e5f6",
      menuKey: "F9",
      whitelist: { on: true, ids: [WL] },
      bans: [
        { id: "b1", accountId: BANNED, reason: "cheating", until: "" },
        { id: "b2", accountId: acc(0x44), steamId: "76561198000000001", discordId: "0", reason: "griefing", until: "2999-01-01T10:00:00Z", exempt: [ADMIN, acc(0x77)] },
        { id: "b3", accountId: acc(0x45), reason: "old", until: "2001-01-01T00:00:00Z" },
      ],
      admins: [{ accountId: ADMIN, user: "deniz", perms: ["ingame.self", "ingame.players", "players.kick", "players.view"] }],
      texts: { notWhitelisted: "Not on the list.", banned: "Banned: {reason}", bannedUntil: "Banned until {until}: {reason}", starting: "Starting.", checking: "Checking access", warnFrom: "Warning from {by}" },
    },
    over || {},
  );

async function arcane() {
  const lp = panel();
  const ev = events();
  const admin = new ArcanePlayer(1, ADMIN, "Ada");
  const other = new ArcanePlayer(2, NOBODY, "Bram", { discordName: "bramh", steamId: "765", ip: "10.0.0.9" });
  const list = [admin, other];
  const exported = {};
  const world = { weather: "Clear", hour: 12, minute: 0, season: 2, setWeather(n) { this.weather = n; return true; }, setTime(h, m) { this.hour = h; this.minute = m; return true; }, setSeason(x) { this.season = x; return true; } };
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => list }, World: world, Exports: { register: (n, f) => (exported[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
  );
  check("arcane: token removed from the environment", s.env.LATCHADMIN_BRIDGE_TOKEN === undefined && s.env.LATCHADMIN_BRIDGE_URL);
  await wait(400);
  const hello = lp.events("hello")[0];
  check("arcane: hello with caps", hello && hello.game === "arcane-mp" && hello.version === "2.0.0" && hello.caps.connecting && hello.caps.menu && hello.caps.freeze && hello.caps.noclip && hello.caps.season, hello);
  const snap = lp.events("players")[0];
  check("arcane: players snapshot, idents, no ip", snap && snap.players.length === 2 && snap.players[1].steamId === "765" && snap.players[1].discordName === "bramh" && !JSON.stringify(snap).includes("10.0.0.9"), snap);
  check("arcane: poll v2 with key", lp.polls[0] && lp.polls[0].url.includes("v=2&rev=") && lp.polls[0].auth === "Bearer " + TOKEN);

  // Before the first sync a joiner waits with "checking"; the sync lets the whitelisted one in.
  const early = conn(WL);
  const gate = ev.fire("playerConnecting", early);
  await wait(50);
  check("gate: holds before the first sync", early.updates[0] === "Checking access" && early.rejected === null);
  await lp.reply({ notices: [], commands: [], sync: baseSync() });
  await gate;
  check("gate: whitelisted gets in after the sync", early.rejected === null);
  check("poll: next poll carries the rev", lp.polls[0] && lp.polls[0].url.includes("rev=a1b2c3d4e5f6"));

  const stranger = conn(acc(0x99), { nickname: "Stranger", discordName: "strange" });
  await ev.fire("playerConnecting", stranger);
  check("gate: not on the whitelist", stranger.rejected === "Not on the list.");
  const banned = conn(BANNED);
  await ev.fire("playerConnecting", banned);
  check("gate: banned by account", banned.rejected === "Banned: cheating");
  const evader = conn(WL, { steamId: "76561198000000001" });
  await ev.fire("playerConnecting", evader);
  check("gate: banned by steamId, until shown", evader.rejected === "Banned until 2999-01-01 10:00 UTC: griefing", evader.rejected);
  const zero = conn(WL, { discordId: "0" });
  await ev.fire("playerConnecting", zero);
  check("gate: placeholder ids never match", zero.rejected === null);
  const expired = conn(acc(0x45));
  await ev.fire("playerConnecting", expired);
  check("gate: an expired ban no longer matches", expired.rejected === "Not on the list.");
  const adminJoin = conn(ADMIN);
  await ev.fire("playerConnecting", adminJoin);
  check("gate: linked admins skip the whitelist", adminJoin.rejected === null);
  const adminShared = conn(ADMIN, { steamId: "76561198000000001" });
  await ev.fire("playerConnecting", adminShared);
  check("gate: a linked admin is never turned away by a reported id on someone else's ban", adminShared.rejected === null, adminShared.rejected);
  await wait(350);
  const rej = lp.events("rejected");
  const evade = rej.find((e) => e.matchedBy);
  check("report: rejected events", rej.length === 4 && rej[0].why === "whitelist" && rej[0].discordName === "strange" && evade && evade.banId === "b2" && evade.matchedBy === "steamId" && evade.why === "ban", rej);
  // Too many attempts: turned away at once, not reported.
  const reportsBefore = lp.reports.length;
  let last;
  for (let i = 0; i < 7; i++) {
    last = conn(acc(0x5a), { ip: "198.51.100.7" });
    await ev.fire("playerConnecting", last);
  }
  check("gate: too many tries per account", last.rejected === "Too many tries. Wait a minute and connect again.", last.rejected);
  let fromIp;
  for (let i = 0; i < 21; i++) {
    fromIp = conn(acc(0x600 + i), { ip: "198.51.100.8" });
    await ev.fire("playerConnecting", fromIp);
  }
  check("gate: too many tries per address", fromIp.rejected === "Too many tries. Wait a minute and connect again.", fromIp.rejected);
  await wait(350);
  const flood = lp.reports.slice(reportsBefore).filter((e) => e.type === "rejected");
  check("gate: limited tries aren't reported, the address never is", flood.length === 6 + 20 && !JSON.stringify(lp.reports).includes("198.51.100"), flood.length);
  lp.reports.splice(reportsBefore);
  // An account the ban exempts (a panel user its author doesn't outrank) is only reached by accountId.
  const linkedUser = conn(acc(0x77), { steamId: "76561198000000001" });
  await ev.fire("playerConnecting", linkedUser);
  check("gate: an exempt account is only banned by its own accountId", linkedUser.rejected === "Not on the list.", linkedUser.rejected);
  await wait(350);
  lp.reports.splice(reportsBefore);

  // Admin status reaches the client on hello; others hear "not admin".
  await ev.client("latchadmin:hello", other, { caps: {} });
  await ev.client("latchadmin:hello", admin, { caps: {} });
  check("menu: non-admin told no", other.last("latchadmin:me") && other.last("latchadmin:me").admin === false);
  const me = admin.last("latchadmin:me");
  check("menu: admin gets key and perms", me && me.admin && me.menuKey === "F9" && me.user === "deniz" && me.perms.includes("ingame.self"), me);

  const act = async (p, req, op, args) => {
    await ev.client("latchadmin:act", p, { req, op, args });
    await wait(20);
    return p.got.filter((g) => g[0] === "latchadmin:result" && g[1].req === req).map((g) => g[1])[0];
  };
  let r = await act(other, 1, "godmode", { on: true });
  check("menu: non-admin refused", r && !r.ok && other.invulnerable === false, r);
  r = await act(admin, 2, "open");
  check("menu: open returns players", r && r.ok && r.data.players.length === 2 && r.data.self.godmode === false, r);
  r = await act(admin, 3, "godmode", { on: true });
  check("menu: godmode", r && r.ok && admin.invulnerable === true && admin.last("latchadmin:self").godmode === true, r);
  r = await act(admin, 4, "weather", { name: "Clear" });
  check("menu: missing perm refused", r && !r.ok && /permission/.test(r.error), r);
  r = await act(admin, 41, "season", { season: 3 });
  check("menu: season needs the world permission", r && !r.ok && /permission/.test(r.error) && world.season === 2, r);
  await wait(700); // give the per-player limit back the call above took
  r = await act(admin, 5, "goto", { accountId: NOBODY });
  check("menu: goto lands next to the target", r && r.ok && admin.position.x === other.position.x + 80, r);
  r = await act(admin, 6, "freeze", { accountId: NOBODY, on: true });
  check("menu: freeze holds with owner latchadmin", r && r.ok && other.holds[0] === "latchadmin", r);
  r = await act(admin, 7, "kick", { accountId: NOBODY, reason: "  spamming  ", actor: { accountId: acc(0xbad) } });
  const kickCall = lp.calls.find((c) => c.op === "kick");
  check("menu: kick goes to the panel with the server-side actor", r && r.ok && kickCall && kickCall.actor.accountId === ADMIN && kickCall.actor.name === "Ada" && kickCall.args.accountId === NOBODY && kickCall.args.reason === "spamming", kickCall);
  r = await act(admin, 8, "kick", { accountId: NOBODY, reason: "" });
  check("menu: kick needs a reason", r && !r.ok);
  r = await act(admin, 9, "kick", { accountId: ADMIN, reason: "x" });
  check("menu: can't kick yourself", r && !r.ok);
  r = await act(admin, 10, "heal", { accountId: NOBODY });
  check("menu: heal someone else", r && r.ok && other.health === "max", r);
  r = await act(admin, 11, "noclip", { on: true });
  check("menu: noclip kept server-side", r && r.ok && exported.isNoclip(admin) === true && exported.isNoclip(other) === false && exported.isAdmin(admin) && !exported.isAdmin(other), r);
  r = await act(admin, 12, "nonsense");
  check("menu: unknown op", r && !r.ok);
  r = await act(admin, 13, "waypoint", { x: "1", y: 2, z: 3 });
  check("menu: waypoint checks numbers", r && !r.ok);
  await wait(350);
  const acts = lp.events("action").map((e) => e.action);
  check("report: game actions", ["godmode.on", "goto", "freeze", "heal", "noclip.on"].every((a) => acts.includes(a)) && lp.events("action")[0].actor.accountId === ADMIN, acts);

  // Ban: only the identifiers the admin ticked go to the panel, checked first.
  s.t.forget("1"); // the per-player rate limit, refilled for the checks below
  other.steamId = "76561198000000077";
  r = await act(admin, 14, "ban", { accountId: NOBODY, reason: "cheats", hours: 0 });
  check("menu: ban without picked ids sends none", r && !r.ok && /permission/.test(r.error), r);
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "b0b0b0b0b0b0", admins: [{ accountId: ADMIN, user: "deniz", perms: ["ingame.self", "ingame.players", "players.kick", "players.ban", "players.view"], protected: [] }] }) });
  r = await act(admin, 15, "ban", { accountId: NOBODY, reason: "cheats", hours: 0 });
  let banCall = lp.calls.filter((c) => c.op === "ban").pop();
  check("menu: ban sends no ids unless picked", r && r.ok && banCall && Array.isArray(banCall.args.idents) && banCall.args.idents.length === 0 && !("steamId" in banCall.args), banCall);
  r = await act(admin, 16, "ban", { accountId: NOBODY, reason: "cheats", hours: 0, idents: [{ kind: "discordId", value: "4242" }] });
  banCall = lp.calls.filter((c) => c.op === "ban").pop();
  check("menu: ban sends the picked ids as given", r && r.ok && banCall.args.idents.length === 1 && banCall.args.idents[0].kind === "discordId" && banCall.args.idents[0].value === "4242", banCall);
  const bans = lp.calls.filter((c) => c.op === "ban").length;
  for (const [n, idents] of [[17, [{ kind: "ip", value: "1.2.3.4" }]], [18, [{ kind: "steamId", value: "0" }]], [19, [{ kind: "steamId", value: "1" }, { kind: "steamId", value: "2" }]], [20, "x"]]) {
    r = await act(admin, n, "ban", { accountId: NOBODY, reason: "cheats", hours: 0, idents });
    check(`menu: bad ban ids refused (${n})`, r && !r.ok, r);
  }
  check("menu: refused bans never reach the panel", lp.calls.filter((c) => c.op === "ban").length === bans);

  // A target linked to a panel user the admin doesn't outrank: nothing works on them, and the list says so.
  await lp.reply({
    notices: [],
    commands: [],
    sync: baseSync({
      rev: "c0c0c0c0c0c0",
      admins: [
        { accountId: ADMIN, user: "deniz", perms: ["ingame.self", "ingame.players", "players.kick", "players.ban", "players.view"], protected: [NOBODY] },
        { accountId: NOBODY, user: "mod", perms: ["players.kick"], protected: [] },
      ],
    }),
  });
  const calls = lp.calls.length;
  s.t.forget("1");
  for (const [n, op, args] of [[21, "freeze", { accountId: NOBODY, on: true }], [22, "bring", { accountId: NOBODY }], [23, "goto", { accountId: NOBODY }], [24, "heal", { accountId: NOBODY }], [25, "revive", { accountId: NOBODY }], [26, "kick", { accountId: NOBODY, reason: "x" }], [27, "warn", { accountId: NOBODY, reason: "x" }], [28, "ban", { accountId: NOBODY, reason: "x", hours: 1 }]]) {
    r = await act(admin, n, op, args);
    check(`menu: protected target refused (${op})`, r && !r.ok && /rights you don't have/.test(r.error), r);
  }
  check("menu: protected target, nothing sent", lp.calls.length === calls);
  r = await act(admin, 29, "players");
  const rows = r && r.ok ? r.data.players : [];
  check("menu: rows mark the protected player", rows.find((x) => x.accountId === NOBODY).protected === true && rows.find((x) => x.accountId === ADMIN).protected === false, rows);
  r = await act(admin, 30, "heal");
  check("menu: healing yourself still works", r && r.ok, r);
  check("exports: isAdmin needs an in-game power", exported.isAdmin(admin) === true && exported.isAdmin(other) === false, [exported.isAdmin(admin), exported.isAdmin(other)]);

  // Commands: kick text as given; warning card, acknowledged once.
  lp.answer = (b) => (b.op === "link" ? { ok: true, data: { user: "deniz" } } : { ok: true });
  await lp.reply({
    notices: [{ kind: "announce", label: "Announcement", title: "Hi" }],
    commands: [
      { id: "c1", type: "kick", accountId: NOBODY, reason: "Kicked: spamming" },
      { id: "c2", type: "warn", accountId: ADMIN, warnId: "w1", reason: "Be nice", by: "ilimix" },
    ],
  });
  check("command: kick text passed as is", other.kicked === "Kicked: spamming", other.kicked);
  const card = admin.last("latchadmin:warn");
  check("command: warning card", card && card.warnId === "w1" && card.title === "Warning from ilimix" && card.reason === "Be nice" && card.ack === "I understand", card);
  check("notice: emitAllClients", ev.all.length === 1 && JSON.parse(ev.all[0][1]).title === "Hi" && s.logs.includes("Announcement shown to 2 players"), s.logs);
  await ev.client("latchadmin:warnSeen", admin, { warnId: "w1" });
  await ev.client("latchadmin:warnSeen", admin, { warnId: "w1" });
  await ev.client("latchadmin:warnSeen", other, { warnId: "w9" });
  await wait(350);
  const seen = lp.events("warnSeen");
  check("report: warnSeen once, only for a shown card", seen.length === 1 && seen[0].warnId === "w1" && seen[0].accountId === ADMIN, seen);

  // Chat: link
  await ev.fire("chatCommand", other, "/latchadmin link ab2cd3", "latchadmin", ["link", "ab2cd3"]);
  await wait(30);
  const link = lp.calls.find((c) => c.op === "link");
  check("chat: link call", link && link.args.code === "AB2CD3" && link.actor.accountId === NOBODY && other.chat.some((l) => l.includes("deniz")), link);
  for (let i = 0; i < 4; i++) await ev.fire("chatCommand", other, "", "latchadmin", ["link", "ZZZZZZ"]);
  await wait(30);
  const linkCalls = lp.calls.filter((c) => c.op === "link").length;
  // the same account on a new connection (new player id) has no new tries
  const again = new ArcanePlayer(9, NOBODY, "Bram");
  await ev.fire("chatCommand", again, "", "latchadmin", ["link", "ZZZZZZ"]);
  await wait(30);
  check("chat: link tries limited per account", linkCalls === 5 && lp.calls.filter((c) => c.op === "link").length === 5 && again.chat.some((l) => /Too many tries/.test(l)), [linkCalls, again.chat]);

  // Leaving and joining
  list.pop();
  await ev.fire("playerDisconnected", other);
  await ev.fire("playerDisconnect", other);
  const third = new ArcanePlayer(3, acc(0x77), "Cleo");
  list.push(third);
  await ev.fire("playerConnected", third);
  await ev.fire("playerConnect", third);
  await wait(350);
  check("report: join and leave once each", lp.events("leave").length === 1 && lp.events("join").length === 1 && lp.events("join")[0].name === "Cleo");

  // A sync that drops the admin turns their tools off and closes the menu.
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "ffffffffffff", admins: [] }) });
  check("sync: lost rights drop godmode and noclip", admin.invulnerable === false && admin.last("latchadmin:self").noclip === false && admin.last("latchadmin:me").admin === false);

  // Turned off: the last sync's bans and whitelist still hold for this run; nothing is reported any more.
  await lp.reply({}, 410);
  const before = lp.reports.length;
  const later = conn(acc(0x98));
  await ev.fire("playerConnecting", later);
  const stillBanned = conn(BANNED);
  await ev.fire("playerConnecting", stillBanned);
  const listed = conn(WL);
  await ev.fire("playerConnecting", listed);
  await wait(350);
  check("off: bans and whitelist still checked", later.rejected === "Not on the list." && stillBanned.rejected === "Banned: cheating" && listed.rejected === null && s.logs.some((l) => l.includes("turned off")), [later.rejected, stillBanned.rejected, listed.rejected]);
  check("off: nothing reported", lp.reports.length === before, lp.reports.slice(before));
  check("off: isAdmin false", !exported.isAdmin(admin));
  await ev.fire("resourceStop", "latchadmin");
  check("stop: nothing thrown", true);
}

async function arcaneStartFails() {
  // Holding before the first sync ends quietly when the player gives up (the 20 s "starting" rejection isn't waited for here).
  const lp = panel();
  const ev = events();
  server({ fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => [] }, Player: ArcanePlayer }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
  const c = conn(WL);
  const done = ev.fire("playerConnecting", c);
  await wait(50);
  c.pending = false; // the player gave up
  await done;
  check("gate: a player who left isn't rejected", c.rejected === null);
}

async function reportQueue() {
  // Only the newest players snapshot is sent; a batch the panel finds too large (413) goes again in halves.
  const lp = panel();
  const sizes = [];
  const inner = lp.fetch;
  lp.fetch = async (url, init) => {
    if (String(url).endsWith("/report")) {
      const events = JSON.parse(init.body).events;
      sizes.push(events.length);
      if (events.length > 3) return { status: 413, ok: false, json: async () => ({}) };
    }
    return inner(url, init);
  };
  const ev = events();
  const s = server({ fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => [] }, Player: ArcanePlayer }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
  await wait(400);
  lp.reports.length = 0;
  sizes.length = 0;
  const p = s.t.panel;
  p.report({ type: "players", players: [{ accountId: acc(1) }] });
  for (let i = 0; i < 6; i++) p.report({ type: "action", action: "heal", detail: String(i) });
  p.report({ type: "players", players: [{ accountId: acc(2) }] });
  await wait(400);
  const snaps = lp.events("players");
  check("report: only the newest snapshot", snaps.length === 1 && snaps[0].players[0].accountId === acc(2), snaps);
  check("report: 413 splits the batch", lp.events("action").length === 6 && sizes[0] === 7 && sizes.slice(1).every((n) => n <= 4), sizes);
  // A huge batch is cut by bytes before it's sent.
  sizes.length = 0;
  lp.reports.length = 0;
  const big = "x".repeat(60 * 1024);
  for (let i = 0; i < 3; i++) p.report({ type: "action", action: "heal", detail: big });
  await wait(400);
  check("report: batches capped by bytes", sizes.length >= 1 && lp.events("action").length === 3 && sizes.every((n) => n <= 3), sizes);
}

function others() {
  // Not started by LatchAdmin: notices off, nothing registered, nothing thrown.
  {
    const ev = events();
    const s = server({ fetch: () => { throw new Error("no fetch"); }, Events: ev, PlayerManager: { getAll: () => [] } }, {});
    check("bare: not started", s.logs.some((l) => l.includes("Not started by LatchAdmin")) && !ev.has("playerConnecting"));
  }
  // Kingdoms Connected: Player.all, no onClient: no menu, no gate, notices still go out.
  {
    const lp = panel();
    const got = [];
    const ev = events();
    delete ev.onClient;
    const kcPlayer = { id: 1, name: "Knight", emit: (e, p) => got.push([e, p]) };
    const s = server({ fetch: lp.fetch, Events: ev, Player: { all: () => [kcPlayer] } }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
    s.t.show({ kind: "restart", label: "Scheduled restart", title: "Soon", seconds: 60 });
    check("kc: notice", ev.all.length === 1 && s.logs.includes("Restart warning shown to 1 player"));
    return wait(400).then(() => {
      const h = lp.events("hello")[0];
      check("kc: caps", h && h.game === "kingdoms-connected" && !h.caps.connecting && !h.caps.menu && !h.caps.noclip, h);
    });
  }
}

function m2o() {
  // Mafia 2 Online: World.players with forEach, no Events at all.
  const got = [];
  const p = { id: 1, emit: (e, payload) => got.push(payload) };
  let threw = false;
  try {
    const lp = panel();
    const s = server({ fetch: lp.fetch, World: { players: { forEach: (f) => [p, p].forEach(f) } } }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
    s.t.show({ kind: "announce", label: "Announcement", title: "Hi" });
    check("m2o: per player", got.length === 2 && s.logs.includes("Announcement shown to 2 players"));
  } catch (e) {
    threw = e;
  }
  check("m2o: no throw", !threw, String(threw));
}

// --- Client ---
function client(globals) {
  const h = { on: {}, sent: [], page: [], views: 0, viewEvents: {}, lock: 0, locks: [], focus: [], notes: [], binds: {}, shown: 0, hidden: 0, collision: [], invuln: [] };
  const base = {
    console: { log() {}, warn() {}, error() {} },
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    Events: { on: (e, f) => (h.on[e] = f), emitServer: (e, p) => h.sent.push([e, JSON.parse(p)]) },
    Web: {
      createView: () => (h.views++, 7),
      on: (v, e, f) => (h.viewEvents[e] = f),
      emit: (v, e, p) => h.page.push([e, JSON.parse(JSON.stringify(p))]),
      showView: () => h.shown++,
      hideView: () => h.hidden++,
      focusView: (v, on) => h.focus.push(on),
    },
    Game: { lockControls: (on) => (h.lock += on ? 1 : -1, h.locks.push(on)), areControlsLocked: () => h.lock > 0, setPauseMenuEnabled() {}, notify: (t) => h.notes.push(t) },
    Key: { bind: (k, s, f) => (h.binds[k] = f), unbind: (k) => delete h.binds[k], getLabel: (k) => k.toUpperCase(), isDown: () => false },
    LocalPlayer: {
      accountId: ADMIN,
      getPosition: () => ({ x: 1, y: 2, z: 3 }),
      setPosition() {},
      clearVelocity() {},
      setCollision: (on) => h.collision.push(on),
      suspendGravity() {},
      restoreGravity() {},
      resetFall() {},
      getControlRotation: () => ({ yaw: 0, pitch: 0 }),
      stateInfo: { setInvulnerableToDamage: (on) => h.invuln.push(on) },
    },
    Camera: { capture: () => ({ rotation: { yaw: 90, pitch: 0 } }) },
    Blips: { waypoint: () => ({ x: 10, y: 20, z: 30, target: null }) },
  };
  const ctx = vm.createContext(Object.assign(base, globals ? globals(h) : {}));
  vm.runInContext(clientSrc, ctx);
  h.fire = (e, p) => h.on[e] && h.on[e](typeof p === "string" ? p : JSON.stringify(p));
  h.pageAct = (action, payload) => h.viewEvents["latchadmin:page"] && h.viewEvents["latchadmin:page"](JSON.stringify({ action, payload }));
  h.last = (e) => h.sent.filter((s) => s[0] === e).pop();
  return h;
}

async function clientTests() {
  const c = client();
  check("client: hello on start", c.sent[0] && c.sent[0][0] === "latchadmin:hello" && c.sent[0][1].caps.noclip === true);
  c.fire("latchadmin:me", { admin: false });
  check("client: no key for non-admins", Object.keys(c.binds).every((k) => k.startsWith("wheel")) && c.views === 0);
  c.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["ingame.self"], menuKey: "F9", caps: { noclip: true, menu: true } });
  check("client: menu key bound", typeof c.binds.f9 === "function");
  c.binds.f9();
  c.pageAct("ready");
  const st = c.page.filter((p) => p[0] === "latchadmin:state").pop();
  check("client: open locks once and asks the server", c.lock === 1 && c.focus[0] === true && c.last("latchadmin:act")[1].op === "open" && st && st[1].open === true && st[1].keys.menu === "F9", st);
  c.pageAct("act", { req: 5, op: "waypoint", args: { x: 999 } });
  const wp = c.last("latchadmin:act")[1];
  check("client: waypoint read from the map, not the page", wp.req === 5 && wp.args.x === 10 && wp.args.z === 30, wp);
  const results = () => c.page.filter((p) => p[0] === "latchadmin:result").map((p) => p[1].req);
  c.fire("latchadmin:result", { req: 5, ok: true });
  c.fire("latchadmin:result", { req: 5, ok: true });
  c.fire("latchadmin:result", { req: 6, ok: true });
  c.fire("latchadmin:result", { req: -3, ok: true });
  check("client: only answers to the page's own requests reach it, once", results().join() === "5", results());
  await wait(320);
  c.binds.f9();
  check("client: close unlocks once", c.lock === 0 && c.locks.join() === "true,false" && c.last("latchadmin:act")[1].op === "close" && c.last("latchadmin:act")[1].req < 0, c.last("latchadmin:act"));
  c.fire("latchadmin:warn", { warnId: "w1", label: "Warning", title: "Warning from x", reason: "r", ack: "OK" });
  check("client: warning card waits for the page to draw it", c.lock === 0 && c.page.some((p) => p[0] === "latchadmin:warn"));
  c.pageAct("cardShown", { warnId: "w9" });
  check("client: a card it wasn't sent doesn't lock", c.lock === 0);
  c.pageAct("cardShown", { warnId: "w1" });
  c.pageAct("cardShown", { warnId: "w1" });
  check("client: drawn card takes focus once", c.lock === 1);
  c.pageAct("warnAck", { warnId: "w1" });
  c.pageAct("warnAck", { warnId: "w1" });
  check("client: ack reported once, focus released", c.sent.filter((s) => s[0] === "latchadmin:warnSeen").length === 1 && c.lock === 0);
  c.fire("latchadmin:self", { noclip: true, godmode: false, invisible: false, speed: 5 });
  check("client: noclip collision off", c.collision[0] === false && c.invuln.includes(true));
  c.fire("latchadmin:self", { noclip: false, godmode: false, invisible: false, speed: 5 });
  check("client: noclip collision back", c.collision[c.collision.length - 1] === true);
  let threw = false;
  try {
    c.fire("latchadmin:notice", "not json");
    c.fire("latchadmin:me", 42);
    c.fire("latchadmin:data", "{");
    c.pageAct("act", { req: "x", op: 5 });
  } catch (e) {
    threw = e;
  }
  check("client: junk ignored", !threw, String(threw));
  c.fire("latchadmin:notice", { kind: "restart", label: "L", title: "T", seconds: 60 });
  check("client: notice to page", c.page.some((p) => p[0] === "latchadmin:notice" && p[1].seconds === 60));
  c.fire("latchadmin:me", { admin: false });
  c.binds.f9 && c.binds.f9();
  check("client: demoted admin can't open", c.lock === 0);
  c.on.resourceStop && c.on.resourceStop("latchadmin");

  // Before the page is up: a burst of notices doesn't push a warning out, and nothing locks until it's drawn.
  const b = client();
  b.fire("latchadmin:warn", { warnId: "wb", label: "Warning", title: "T", reason: "R", ack: "OK" });
  for (let i = 0; i < 30; i++) b.fire("latchadmin:notice", { kind: "announce", label: "L", title: "n" + i });
  check("client: no lock while the page isn't up", b.lock === 0 && b.page.length === 0);
  b.pageAct("ready");
  check("client: warning kept through the backlog", b.page.some((p) => p[0] === "latchadmin:warn" && p[1].warnId === "wb"));
  b.pageAct("cardShown", { warnId: "wb" });
  b.pageAct("warnAck", { warnId: "wb" });
  check("client: drawn and acknowledged, locks paired", b.locks.join() === "true,false" && b.lock === 0, b.locks);

  // No web view at all (another game's client): the game's own notification.
  const k = client(() => ({ Web: undefined }));
  k.fire("latchadmin:notice", { title: "A", text: "B" });
  check("client: no view falls back to Game.notify", k.notes[0] === "A - B");
  // createView throws: nothing escapes
  let threw2 = false;
  try {
    const t = client(() => ({ Web: { createView: () => { throw new Error("no"); } }, Game: {} }));
    t.fire("latchadmin:notice", { title: "A" });
    t.fire("latchadmin:warn", { warnId: "w", title: "t", reason: "r" });
  } catch (e) {
    threw2 = e;
  }
  check("client: failing view, no throw", !threw2, String(threw2));
  // No Events.emitServer, no Key: the script still starts
  let threw3 = false;
  try {
    client(() => ({ Events: { on() {} }, Key: undefined, LocalPlayer: undefined }));
  } catch (e) {
    threw3 = e;
  }
  check("client: bare game, no throw", !threw3, String(threw3));
}

(async () => {
  try {
    await arcane();
    await arcaneStartFails();
    await reportQueue();
    await others();
    m2o();
    await clientTests();
  } catch (e) {
    out.push("FAIL harness threw: " + (e && e.stack ? e.stack : e));
  }
  console.log(out.join("\n"));
  process.exit(0);
})();
