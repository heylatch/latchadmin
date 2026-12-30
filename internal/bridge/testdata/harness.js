// Runs the built resource scripts under Node with each game's globals stubbed, and prints "ok <name>" / "FAIL <name>"
// per check. Driven by resource_test.go; also runnable by hand:
//   node harness.js server.test.js ../resource/dist/client.js ../resource/dist/server.js
// server.test.js is dist/server.js built with the hook these checks reach inside through (resource-src/src/server/
// test.ts); the script that ships has none, which shipped() checks, along with that it works without one.
"use strict";
const vm = require("vm");
const fs = require("fs");
const [serverSrc, clientSrc, shippedSrc] = [2, 3, 4].map((i) => fs.readFileSync(process.argv[i], "utf8"));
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
  const on = {}, client = {}, all = [], emitted = [];
  return {
    on: (n, f) => ((on[n] = on[n] || []).push(f), () => {}),
    onClient: (n, f) => ((client[n] = f), () => {}),
    emitAllClients: (n, p) => all.push([n, p]),
    // the shared bus, like Arcane MP's: every handler runs; failures reject with an AggregateError
    emit: (n, ...a) => {
      emitted.push([n, ...a]);
      const errors = [];
      for (const f of on[n] || []) {
        try {
          f(...a);
        } catch (e) {
          errors.push(e);
        }
      }
      return errors.length ? Promise.reject(new AggregateError(errors, "handler failed")) : Promise.resolve();
    },
    emitted,
    got: (n) => emitted.filter((e) => e[0] === n).map((e) => e[1]),
    fire: async (n, ...a) => {
      for (const f of on[n] || []) await f(...a);
    },
    client: async (n, player, payload) => client[n] && (await client[n](player, JSON.stringify(payload))),
    all,
    has: (n) => !!(on[n] && on[n].length),
  };
}

function server(globals, env, src = serverSrc) {
  const logs = [];
  const processEnv = Object.assign({}, env || {});
  const ctx = vm.createContext(
    Object.assign(
      { console: { log: (m) => logs.push(String(m)), warn() {}, error() {} }, process: { env: processEnv }, setTimeout, clearTimeout, setInterval, clearInterval, AbortSignal, TextEncoder, __latchadminTest: true },
      globals,
    ),
  );
  vm.runInContext(src, ctx);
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
  check("arcane: hello with caps", hello && hello.game === "arcane-mp" && hello.version === "2.3.0" && hello.caps.connecting && hello.caps.menu && hello.caps.freeze && hello.caps.noclip && hello.caps.season, hello);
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
  // A rejection the game doesn't take with its text goes again without one; one it doesn't take at all makes the
  // handler throw, which turns the player away too.
  const picky = conn(BANNED, { nickname: "Picky" });
  picky.reject = (r) => {
    if (r !== undefined) throw new RangeError("reason too long");
    picky.rejected = "";
    picky.pending = false;
  };
  await ev.fire("playerConnecting", picky);
  check("gate: a rejection the game refuses with its text is sent without one", picky.rejected === "" && picky.pending === false, picky.rejected);
  const deaf = conn(BANNED, { nickname: "Deaf", ip: "10.0.0.77" });
  deaf.reject = () => {
    throw new Error("gone");
  };
  let thrown = null;
  await ev.fire("playerConnecting", deaf).catch((e) => (thrown = e));
  const fine = conn(WL, { ip: "10.0.0.78" });
  let thrownFine = null;
  await ev.fire("playerConnecting", fine).catch((e) => (thrownFine = e));
  check("gate: a rejection the game doesn't take at all fails the handler, which turns them away", /turned this player away/.test(String(thrown)) && thrownFine === null && fine.rejected === null, String(thrown));
  await wait(350);
  const rej = lp.events("rejected").filter((e) => e.name !== "Picky" && e.name !== "Deaf");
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
  // The game's join event can come after the player is known already (their client's hello, their world load, a
  // snapshot): the join is still reported, once.
  const eager = new ArcanePlayer(4, acc(0x78), "Dara");
  list.push(eager);
  await ev.client("latchadmin:hello", eager, { caps: {} });
  await ev.fire("worldReady", eager);
  await ev.fire("playerConnected", eager);
  await ev.fire("playerConnect", eager);
  await wait(350);
  check("report: join and leave once each", lp.events("leave").length === 1 && lp.events("join").filter((e) => e.name === "Cleo").length === 1 && lp.events("join")[0].name === "Cleo");
  check("report: a join seen after the player's client is still reported, once", lp.events("join").filter((e) => e.name === "Dara").length === 1 && lp.events("join").length === 2, lp.events("join"));
  list.pop();
  await ev.fire("playerDisconnected", eager);

  // A hello sent before the connection is up is lost: worldReady brings the player's client up without it.
  const linked = baseSync({ rev: "abababababab" });
  linked.admins = [...linked.admins, { accountId: third.accountId, user: "cleo", perms: ["ingame.self"] }];
  await lp.reply({ notices: [], commands: [{ id: "c9", type: "warn", accountId: third.accountId, warnId: "w9", reason: "Be nice", by: "ilimix" }], sync: linked });
  check("ready: nothing sent before the client is up", !third.last("latchadmin:me") && !third.last("latchadmin:warn"), third.got);
  await ev.fire("worldReady", third);
  const up = third.last("latchadmin:me");
  check("ready: worldReady sends rights, key and warnings", up && up.admin && up.menuKey === "F9" && third.last("latchadmin:warn").warnId === "w9", third.got);
  await ev.fire("worldReady", third);
  check("ready: a later world load doesn't repeat the warning", third.got.filter((g) => g[0] === "latchadmin:warn").length === 1, third.got);

  // A sync that drops the admin turns their tools off and closes the menu.
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "ffffffffffff", admins: [] }) });
  check("sync: lost rights drop godmode and noclip", admin.invulnerable === false && admin.last("latchadmin:self").noclip === false && admin.last("latchadmin:me").admin === false);

  // Admins only: the list doesn't count, linked admins get in, bans still apply. Off lets everyone in again.
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "adadadadadad", whitelist: { on: true, adminsOnly: true, ids: [WL] } }) });
  const onList = conn(WL);
  await ev.fire("playerConnecting", onList);
  const linkedAdmin = conn(ADMIN);
  await ev.fire("playerConnecting", linkedAdmin);
  const bannedThen = conn(BANNED);
  await ev.fire("playerConnecting", bannedThen);
  check("gate: admins only", onList.rejected === "Only admins can join this server right now." && linkedAdmin.rejected === null && bannedThen.rejected === "Banned: cheating", [onList.rejected, linkedAdmin.rejected, bannedThen.rejected]);
  await wait(350);
  check("report: admins only", lp.events("rejected").some((e) => e.why === "adminsOnly" && e.accountId === WL));
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "eeeeeeeeeeee", whitelist: { on: false, adminsOnly: false, ids: [] } }) });
  const anyone = conn(acc(0x97));
  await ev.fire("playerConnecting", anyone);
  check("gate: everyone", anyone.rejected === null, anyone.rejected);
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "ffffffffffff", admins: [] }) });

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

// The scripting API: server events, exports, script calls to the panel and guards.
const EXPORTS = [
  "version", "isAdmin", "isNoclip", "isGodmode", "isInvisible", "isFrozen", "hasPermission", "adminOf", "admins", "permissions", "menuKey", "caps",
  "weathers", "seasons", "guardable", "setNoclip", "setGodmode", "setInvisible", "freeze", "heal", "revive", "teleport", "bring", "setWeather", "setTime",
  "setSeason", "kick", "warn", "ban", "unban", "announce", "whitelistAdd", "whitelistRemove", "addGuard", "removeGuard", "queue", "queuePosition",
];

async function scripting() {
  const lp = panel();
  const ev = events();
  const admin = new ArcanePlayer(1, ADMIN, "Ada");
  const other = new ArcanePlayer(2, NOBODY, "Bram");
  const list = [admin, other];
  const ex = {};
  const world = { weather: "Clear", hour: 12, minute: 0, season: 2, setWeather(n) { this.weather = n; return true; }, setTime(h, m) { this.hour = h; this.minute = m; return true; }, setSeason(x) { this.season = x; return true; } };
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => list }, World: world, Exports: { register: (n, f) => (ex[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
  );
  const all = ["ingame.self", "ingame.players", "ingame.world", "players.view", "players.kick", "players.ban", "players.whitelist", "console.write"];
  // the scripts' limits run on a clock that only moves when a check moves it, so a slow machine changes nothing
  let apiNow = 1_800_000_000_000;
  s.t.api.setClock(() => apiNow);
  await wait(300);
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "5c5c5c5c5c5c", admins: [{ accountId: ADMIN, user: "deniz", perms: all, protected: [] }] }) });
  await ev.client("latchadmin:hello", admin, { caps: {} });
  await ev.client("latchadmin:hello", other, { caps: {} });
  const act = async (p, req, op, args) => {
    await ev.client("latchadmin:act", p, { req, op, args });
    await wait(20);
    return p.got.filter((g) => g[0] === "latchadmin:result" && g[1].req === req).map((g) => g[1])[0];
  };
  const last = (n) => {
    const got = ev.got("latchadmin:" + n);
    return got[got.length - 1];
  };
  const count = (n) => ev.got("latchadmin:" + n).length;

  check("exports: every one registered, as the manifest lists them", EXPORTS.every((n) => typeof ex[n] === "function") && Object.keys(ex).length === EXPORTS.length, Object.keys(ex));

  // Menu actions raise events with the admin as by.
  let r = await act(admin, 1, "open");
  check("event: menuOpened", r && r.ok && count("menuOpened") === 1 && last("menuOpened").player === admin && last("menuOpened").source === "menu", last("menuOpened"));
  r = await act(admin, 2, "godmode", { on: true });
  let e = last("godmode");
  check("event: godmode from the menu", r && r.ok && e && e.on === true && e.source === "menu" && e.player === admin && e.playerId === 1 && e.accountId === ADMIN && e.by.user === "deniz" && e.by.player === admin && Object.isFrozen(e), e);
  const generic = ev.got("latchadmin:action").filter((x) => x.action === "godmode");
  check("event: latchadmin:action carries it too", generic.length === 1 && generic[0].on === true && generic[0].source === "menu");
  r = await act(admin, 3, "freeze", { accountId: NOBODY, on: true });
  e = last("freeze");
  check("event: freeze with position", r && r.ok && e.on === true && e.player === other && e.position && e.position.x === 2000 && other.last("latchadmin:self").frozen === true, e);
  r = await act(admin, 4, "weather", { name: "Rainy" });
  check("event: weather", r && r.ok && last("weather").weather === "Rainy" && last("weather").label === "Rain" && last("weather").player === undefined, last("weather"));
  r = await act(admin, 5, "kick", { accountId: NOBODY, reason: "spam" });
  check("event: kick from the menu once LatchAdmin took it", r && r.ok && last("kick").reason === "spam" && last("kick").player === other && last("kick").by.accountId === ADMIN, last("kick"));
  lp.answer = (b) => (b.op === "ban" ? { ok: true, data: { banId: "b7", until: "2030-01-01T00:00:00Z" } } : b.op === "warn" ? { ok: true, data: { warnId: "w7" } } : b.op === "unban" ? { ok: true, data: { banId: "b7", accountId: NOBODY, name: "Bram" } } : { ok: true });
  r = await act(admin, 6, "ban", { accountId: NOBODY, reason: "cheats", hours: 24 });
  e = last("ban");
  check("event: ban with the panel's id and end", r && r.ok && e.banId === "b7" && e.until === "2030-01-01T00:00:00Z" && e.hours === 24 && e.reason === "cheats", e);
  r = await act(admin, 7, "warn", { accountId: NOBODY, reason: "language" });
  check("event: warn with its id", r && r.ok && last("warn").warnId === "w7" && last("warn").reason === "language", last("warn"));
  s.t.forget("1");
  r = await act(admin, 8, "unban", { banId: "b7" });
  check("event: unban names the account", r && r.ok && last("unban").banId === "b7" && last("unban").accountId === NOBODY && last("unban").player === other, last("unban"));
  r = await act(admin, 9, "whitelist.add", { accountId: acc(0x66), name: "Dora" });
  check("event: whitelistAdded for an offline account", r && r.ok && last("whitelistAdded").accountId === acc(0x66) && last("whitelistAdded").player === null && last("whitelistAdded").name === "Dora", last("whitelistAdded"));
  r = await act(admin, 10, "announce", { title: "Hi", text: "All" });
  check("event: announce from the menu", r && r.ok && last("announce").title === "Hi" && last("announce").source === "menu");
  r = await act(admin, 11, "close");
  check("event: menuClosed", r && r.ok && count("menuClosed") === 1);
  await act(admin, 12, "close");
  check("event: menuClosed only once", count("menuClosed") === 1);
  s.t.forget("1");
  r = await act(admin, 13, "freeze", { accountId: NOBODY, on: false });
  check("event: unfreeze", r && r.ok && last("freeze").on === false && other.holds.length === 0 && other.last("latchadmin:self").frozen === false, last("freeze"));

  // Queries.
  check("exports: queries", ex.isAdmin(admin) && !ex.isAdmin(other) && ex.isGodmode(admin) && !ex.isGodmode(other) && ex.isGodmode(1) && ex.isGodmode(ADMIN) && !ex.isFrozen(other) && ex.version() === "2.3.0");
  check("exports: hasPermission", ex.hasPermission(admin, "players.ban") && !ex.hasPermission(admin, "nonsense") && !ex.hasPermission(other, "ingame.self"));
  const ad = ex.adminOf(admin);
  check("exports: adminOf", ad && ad.user === "deniz" && ad.perms.length === all.length && ex.adminOf(other) === null, ad);
  ad.perms.push("x");
  check("exports: adminOf hands out a copy", ex.adminOf(admin).perms.length === all.length);
  const admins = ex.admins();
  check("exports: admins", admins.length === 1 && admins[0].player === admin && admins[0].user === "deniz", admins);
  check("exports: lists", ex.permissions().length === 9 && ex.menuKey() === "F9" && ex.caps().godmode === true && ex.weathers().some((w) => w.id === "Rainy") && ex.seasons().length === 4 && ex.guardable().includes("noclip"));

  // Game-side actions from a script.
  const reportsBefore = lp.reports.length;
  let res = await ex.setGodmode(other, true, "arena");
  e = last("godmode");
  check("script: setGodmode", res.ok && res.changed === true && other.invulnerable === true && e.player === other && e.source === "script" && e.script === "arena" && e.by === null && other.last("latchadmin:self").godmode === true, [res, e]);
  const godCount = count("godmode");
  res = await ex.setGodmode(other, true, "arena");
  check("script: no change, no event", res.ok && res.changed === false && count("godmode") === godCount, res);
  for (const [name, call] of [
    ["not a boolean", () => ex.setGodmode(other, "yes", "arena")],
    ["unknown player", () => ex.setGodmode(999, true)],
    ["bad label", () => ex.setGodmode(other, false, "bad/label")],
    ["long label", () => ex.setGodmode(other, false, "x".repeat(41))],
    ["position not numbers", () => ex.teleport(other, "1", 2, 3)],
    ["unknown weather", () => ex.setWeather("Lava")],
    ["bad time", () => ex.setTime(25, 0)],
    ["bad season", () => ex.setSeason(4)],
    ["revive someone not down", () => ex.revive(other)],
    ["bring to themselves", () => ex.bring(other, other)],
  ]) {
    res = await call();
    check(`script: refused (${name})`, res && res.ok === false && typeof res.error === "string" && res.error.length > 0, res);
  }
  check("script: refused ones changed nothing", other.invulnerable === true && world.weather === "Rainy" && world.hour === 12);
  res = await ex.heal(2, "medic");
  check("script: heal by player id", res.ok && other.health === "max" && last("heal").script === "medic", res);
  res = await ex.freeze(NOBODY, true, "jail");
  check("script: freeze by account id", res.ok && res.changed && ex.isFrozen(other) && other.holds.includes("latchadmin"), res);
  res = await ex.freeze(other, false, "jail");
  check("script: unfreeze", res.ok && !ex.isFrozen(other));
  res = await ex.teleport(other, 100, 200, 300, "tp");
  check("script: teleport", res.ok && other.position.z === 300 && last("teleport").position.x === 100, [res, last("teleport")]);
  res = await ex.bring(other, admin, "tp");
  check("script: bring", res.ok && other.position.x === admin.position.x + 80 && last("bring").to.player === admin, res);
  res = await ex.setWeather("Snow_01", "weather-bot");
  check("script: weather", res.ok && world.weather === "Snow_01" && last("weather").label === "Snow" && last("weather").script === "weather-bot");
  res = await ex.setTime(6, 30);
  check("script: time, unnamed", res.ok && world.hour === 6 && world.minute === 30 && last("time").script === "unnamed");
  res = await ex.setSeason(3);
  check("script: season", res.ok && world.season === 3 && last("season").label === "Winter");
  other.dead = true;
  res = await ex.revive(other, "medic");
  check("script: revive", res.ok && other.dead === false && last("revive").player === other);
  res = await ex.setNoclip(other, true, "fly");
  check("script: noclip for a non-admin", res.ok && ex.isNoclip(other) && other.last("latchadmin:self").noclip === true);
  await wait(350);
  const scriptReports = lp.reports.slice(reportsBefore).filter((x) => x.type === "action" && x.actor.script);
  check("script: game actions logged as the script", scriptReports.length >= 8 && scriptReports.every((x) => !x.actor.accountId) && scriptReports.some((x) => x.action === "godmode.on" && x.actor.script === "arena" && x.target.accountId === NOBODY) && scriptReports.some((x) => x.action === "teleport"), scriptReports);

  // Through the panel: actor { script }, events with source script.
  s.t.api.resetLimits();
  const callsBefore = lp.calls.length;
  res = await ex.kick(other, "  spamming  ", "anticheat");
  let c = lp.calls[lp.calls.length - 1];
  check("script: kick goes to the panel as the script", res.ok && c.op === "kick" && c.actor.script === "anticheat" && c.actor.accountId === undefined && c.args.accountId === NOBODY && c.args.reason === "spamming" && last("kick").script === "anticheat", [res, c]);
  res = await ex.ban(acc(0x55), { reason: "evading", hours: 0, by: "anticheat" });
  c = lp.calls[lp.calls.length - 1];
  check("script: ban an offline account", res.ok && c.op === "ban" && c.args.accountId === acc(0x55) && c.args.hours === 0 && c.args.idents.length === 0 && last("ban").player === null && last("ban").banId === "b7", [res, c]);
  res = await ex.warn(other, "language", "chatfilter");
  check("script: warn", res.ok && last("warn").warnId === "w7" && last("warn").script === "chatfilter");
  res = await ex.announce("Event", "Starts now", "events");
  check("script: announce", res.ok && lp.calls[lp.calls.length - 1].args.title === "Event" && last("announce").script === "events");
  res = await ex.whitelistAdd(acc(0x67), "Eve", "discord-sync");
  check("script: whitelistAdd", res.ok && lp.calls[lp.calls.length - 1].args.name === "Eve" && last("whitelistAdded").script === "discord-sync");
  s.t.api.resetLimits();
  const n = lp.calls.length;
  for (const [name, call] of [
    ["kick without reason", () => ex.kick(other, "   ")],
    ["kick offline", () => ex.kick(acc(0x55), "x")],
    ["ban without hours", () => ex.ban(other, { reason: "x" })],
    ["ban hours not whole", () => ex.ban(other, { reason: "x", hours: 1.5 })],
    ["ban too long", () => ex.ban(other, { reason: "x", hours: 9000 })],
    ["whitelist a bad id", () => ex.whitelistAdd("nothex", "x")],
    ["unban without id", () => ex.unban("")],
    ["announce nothing", () => ex.announce("", "")],
    ["bad label", () => ex.kick(other, "x", "<script>")],
  ]) {
    res = await call();
    check(`script: refused before the panel (${name})`, res && res.ok === false && res.error, res);
  }
  check("script: refused calls never reach the panel", lp.calls.length === n, lp.calls.slice(n));
  lp.answer = () => ({ ok: false, error: "This player is linked to a panel user with rights you don't have, so you can't do that to them." });
  const kicks = count("kick");
  s.t.api.resetLimits();
  res = await ex.kick(other, "x", "anticheat");
  check("script: the panel's refusal comes back, no event", !res.ok && /rights you don't have/.test(res.error) && count("kick") === kicks, res);
  lp.answer = () => ({ ok: true });
  s.t.api.resetLimits();
  const burst = async (n, call) => {
    let refused = 0;
    for (let i = 0; i < n; i++) if (/Too many/.test((await call(i)).error || "")) refused++;
    return refused;
  };
  const announced = lp.calls.length;
  let limited = await burst(8, (i) => ex.announce("t" + i, ""));
  check("script: panel calls limited, 5 at once", limited === 3 && lp.calls.length - announced === 5, limited);
  apiNow += 2000;
  limited = await burst(3, (i) => ex.announce("u" + i, ""));
  check("script: then 1 a second", limited === 1 && lp.calls.length - announced === 7, limited);
  s.t.api.resetLimits();
  limited = await burst(40, (i) => ex.setTime(i % 24, 0));
  check("script: game actions limited, 30 at once", limited === 10, limited);
  apiNow += 500;
  limited = await burst(8, (i) => ex.setTime(i % 24, 0));
  check("script: then 10 a second", limited === 3, limited);
  s.t.api.resetLimits();

  // Guards.
  s.t.forget("1");
  check("guards: bad input", ex.addGuard("bogus", () => false) === null && ex.addGuard("noclip", "x") === null);
  const g1 = ex.addGuard("noclip", (x) => (x.on && x.player === admin ? "No noclip in the arena." : undefined), "arena-res");
  r = await act(admin, 20, "noclip", { on: true });
  check("guards: refuse a menu action with the reason", r && !r.ok && r.error === "No noclip in the arena." && !ex.isNoclip(admin), r);
  res = await ex.setNoclip(other, false, "fly");
  check("guards: let others through", res.ok && !ex.isNoclip(other), res);
  ev.fire("resourceStop", "arena-res");
  r = await act(admin, 21, "noclip", { on: true });
  check("guards: dropped when their resource stops", r && r.ok && ex.isNoclip(admin) && ex.removeGuard(g1) === false, r);
  const g2 = ex.addGuard("*", (x) => x.action !== "weather");
  res = await ex.setWeather("Clear", "bot");
  check("guards: false refuses with the generic reason", !res.ok && res.error === "A server script refused that." && world.weather === "Snow_01", res);
  check("guards: removeGuard", ex.removeGuard(g2) === true && ex.removeGuard(g2) === false);
  const g3 = ex.addGuard("kick", async (x) => {
    await wait(5);
    return x.script === "anticheat" ? "Not during the tournament." : true;
  });
  const before = lp.calls.length;
  res = await ex.kick(other, "x", "anticheat");
  check("guards: async refusal stops a panel call", !res.ok && res.error === "Not during the tournament." && lp.calls.length === before, res);
  ex.removeGuard(g3);
  const g4 = ex.addGuard("heal", () => {
    throw new Error("broken guard");
  });
  res = await ex.heal(other, "medic");
  check("guards: one that throws is skipped", res.ok && s.logs.some((l) => l.includes("broken guard")), res);
  ex.removeGuard(g4);
  const g5 = ex.addGuard("heal", () => new Promise(() => {}));
  res = await ex.heal(other, "medic");
  check("guards: one that never answers is skipped after a second", res.ok && s.logs.some((l) => l.includes("took longer")), res);
  ex.removeGuard(g5);
  const seen = [];
  const g6 = ex.addGuard("bring", (x) => void seen.push(x));
  await ex.bring(other, admin, "tp");
  check("guards: see the event before it happens", seen.length === 1 && seen[0].action === "bring" && seen[0].to.player === admin && seen[0].position && Object.isFrozen(seen[0]), seen);
  ex.removeGuard(g6);
  // Guards are asked before something is switched on, never before it goes off: one that refuses everything can't
  // keep a player frozen or a tool on.
  res = await ex.freeze(other, true, "jail");
  const res2 = await ex.setInvisible(other, true, "hide");
  const no = ex.addGuard("*", () => false);
  s.t.forget("1");
  r = await act(admin, 22, "freeze", { accountId: NOBODY, on: false });
  check("guards: not asked for letting someone go", res.ok && r && r.ok && !ex.isFrozen(other) && last("freeze").on === false, r);
  res = await ex.setInvisible(other, false, "hide");
  check("guards: not asked for switching a tool off", res2.ok && res.ok && res.changed === true && !ex.isInvisible(other) && other.visible === true, res);
  res = await ex.setInvisible(other, true, "hide");
  r = await act(admin, 23, "freeze", { accountId: NOBODY, on: true });
  check("guards: still asked for switching on", !res.ok && res.error === "A server script refused that." && r && !r.ok && !ex.isInvisible(other) && !ex.isFrozen(other), [res, r]);
  ex.removeGuard(no);

  // A listener that throws breaks nothing.
  ev.on("latchadmin:heal", () => {
    throw new Error("listener boom");
  });
  res = await ex.heal(other, "medic");
  await wait(10);
  check("events: a failing listener is logged, the action stands", res.ok && s.logs.some((l) => l.includes("A listener of latchadmin:heal failed") && l.includes("listener boom")), s.logs.slice(-3));

  // From the panel: kicks, bans and warnings it sent raise events with source panel; the menu's and scripts' don't again.
  const k0 = count("kick");
  const b0 = count("ban");
  const w0 = count("warn");
  await lp.reply({
    notices: [
      { kind: "restart", label: "Scheduled restart", title: "Soon", seconds: 300 },
      { kind: "announce", label: "Announcement from owner", title: "Panel says", source: "panel", by: "owner" },
      { kind: "announce", label: "Announcement from deniz", title: "Menu said", source: "game", by: "deniz" },
    ],
    commands: [
      { id: "c1", type: "warn", accountId: NOBODY, warnId: "w8", reason: "be nice", by: "owner", source: "panel" },
      { id: "c2", type: "warn", accountId: NOBODY, warnId: "w9", reason: "old", by: "owner" },
      { id: "c3", type: "kick", accountId: NOBODY, reason: "Kicked: afk", why: "afk", by: "owner", source: "panel" },
      { id: "c4", type: "kick", accountId: NOBODY, reason: "Kicked: x", why: "x", by: "deniz", source: "game" },
      { id: "c5", type: "kick", accountId: NOBODY, reason: "Banned: cheats", by: "owner", source: "panel", ban: { id: "b5", reason: "cheats", hours: 0, until: "", auto: true } },
    ],
  });
  check("panel: one kick event", count("kick") === k0 + 1 && last("kick").source === "panel" && last("kick").user === "owner" && last("kick").reason === "afk" && last("kick").by === null && last("kick").player === other, last("kick"));
  check("panel: ban-kick raises ban", count("ban") === b0 + 1 && last("ban").banId === "b5" && last("ban").hours === 0 && last("ban").source === "panel" && last("ban").automatic === true, last("ban"));
  check("panel: only the panel's new warning", count("warn") === w0 + 1 && last("warn").warnId === "w8" && last("warn").source === "panel", last("warn"));
  check("panel: restart warning", count("restartWarning") === 1 && last("restartWarning").seconds === 300 && last("restartWarning").source === "panel");
  check("panel: only the panel's announcement", ev.got("latchadmin:announce").filter((x) => x.source === "panel").length === 1 && last("announce").title === "Panel says" && last("announce").user === "owner");
  await ev.client("latchadmin:warnSeen", other, { warnId: "w8" });
  check("event: warnAcknowledged", last("warnAcknowledged") && last("warnAcknowledged").warnId === "w8" && last("warnAcknowledged").player === other && last("warnAcknowledged").source === "game");

  // Joining, being turned away and linking.
  const mod = acc(0x88);
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "6d6d6d6d6d6d", admins: [{ accountId: ADMIN, user: "deniz", perms: all, protected: [] }, { accountId: mod, user: "mod", perms: ["players.kick"], protected: [] }] }) });
  check("sync: what a script switched on stays", ex.isNoclip(other) === false && other.invulnerable === true && ex.isGodmode(other));
  const third = new ArcanePlayer(3, mod, "Moe");
  list.push(third);
  // their client's hello can come before the game's own join event: the event is still raised, once
  await ev.client("latchadmin:hello", third, { caps: {} });
  check("event: no adminJoined before the game says they joined", count("adminJoined") === 0);
  await ev.fire("playerConnected", third);
  await ev.fire("playerConnect", third);
  e = last("adminJoined");
  check("event: adminJoined, also when their client was up first", count("adminJoined") === 1 && e && e.player === third && e.user === "mod" && e.perms.join() === "players.kick" && e.source === "game", e);
  const fourth = new ArcanePlayer(4, acc(0x89), "Nia");
  list.push(fourth);
  await ev.fire("playerConnected", fourth);
  check("event: no adminJoined for a player", count("adminJoined") === 1);
  await ev.fire("playerConnecting", conn(acc(0x99), { nickname: "Stranger" }));
  check("event: rejected by the whitelist", last("rejected").why === "whitelist" && last("rejected").accountId === acc(0x99) && last("rejected").name === "Stranger" && last("rejected").player === null, last("rejected"));
  await ev.fire("playerConnecting", conn(BANNED));
  check("event: rejected by a ban", last("rejected").why === "ban" && last("rejected").matchedBy === "accountId" && last("rejected").banId === "b1", last("rejected"));
  lp.answer = (b) => (b.op === "link" ? { ok: true, data: { user: "nia" } } : { ok: true });
  await ev.fire("chatCommand", fourth, "/latchadmin link ab2cd3", "latchadmin", ["link", "ab2cd3"]);
  await wait(30);
  check("event: linked", last("linked") && last("linked").player === fourth && last("linked").user === "nia", last("linked"));

  // menuClosed is raised whoever closes the menu: an admin who leaves with it open, and one whose rights are taken.
  s.t.forget("1");
  s.t.forget("3");
  const closedBefore = count("menuClosed");
  await act(third, 30, "open");
  await act(admin, 31, "open");
  list.splice(list.indexOf(third), 1);
  await ev.fire("playerDisconnected", third);
  check("event: menuClosed when the admin leaves", count("menuClosed") === closedBefore + 1 && last("menuClosed").player === third && last("menuClosed").source === "game" && last("menuClosed").by === null, last("menuClosed"));
  // Lost rights drop the menu's tools (with events from the panel), and the panel turned off stops script actions.
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "7e7e7e7e7e7e", admins: [] }) });
  check("event: menuClosed when the rights are taken", count("menuClosed") === closedBefore + 2 && last("menuClosed").player === admin && last("menuClosed").source === "panel" && last("menuClosed").by === null, last("menuClosed"));
  await ev.client("latchadmin:act", admin, { req: 32, op: "close" });
  check("event: menuClosed once each", count("menuClosed") === closedBefore + 2 && count("menuOpened") === 3, [count("menuClosed"), count("menuOpened")]);
  check("sync: lost rights drop the admin's tools, with events", !ex.isNoclip(admin) && !ex.isGodmode(admin) && last("noclip").on === false && last("noclip").source === "panel" && ex.isGodmode(other), last("noclip"));
  await lp.reply({}, 410);
  res = await ex.setGodmode(other, false, "arena");
  check("off: script actions refused", !res.ok && /turned off/.test(res.error) && !ex.isAdmin(admin), res);
  await ev.fire("resourceStop", "latchadmin");
  check("stop: script tools dropped too", other.invulnerable === false);
}

// The connection queue, on a clock the test moves: t.queue.setClock and t.queue.tick stand in for the 1 s timer.
async function queueTests() {
  const lp = panel();
  const ev = events();
  const list = [];
  const ex = {};
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => list }, Exports: { register: (n, f) => (ex[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
  );
  const q = s.t.queue;
  let now = 1_800_000_000_000;
  q.setClock(() => now);
  const pass = async (ms, step = 1000) => {
    for (let left = ms; left > 0; left -= step) {
      now += Math.min(step, left);
      q.tick();
    }
    await wait(0);
  };
  const VIP = acc(0x71);
  let rev = 0;
  const sync = (queue, over) => lp.reply({ notices: [], commands: [], sync: baseSync(Object.assign({ rev: "q" + ++rev, whitelist: { on: false, ids: [] }, queue: Object.assign({ on: true, slots: 3, reserved: 1, max: 3, priority: [VIP] }, queue) }, over)) });
  const all = [];
  const knock = async (account, extra) => {
    const k = { c: conn(account, Object.assign({ nickname: "P" + parseInt(account, 16) }, extra)), settled: false };
    all.push(k);
    k.p = ev.fire("playerConnecting", k.c).then(() => (k.settled = true));
    await wait(0);
    return k;
  };
  const waiting = (k) => !k.settled && k.c.rejected === null;
  const inside = (k) => k.settled && k.c.rejected === null;
  // the game lets in who settled: they become a player
  const join = async (k) => {
    k.c.pending = false;
    const p = new ArcanePlayer(100 + list.length + Math.floor(now % 1000), k.c.accountId, k.c.nickname);
    p.id = join.id = (join.id || 100) + 1;
    list.push(p);
    await ev.fire("playerConnected", p);
    return p;
  };
  const leave = async (p) => {
    list.splice(list.indexOf(p), 1);
    await ev.fire("playerDisconnected", p);
  };
  const last = (n) => ev.got("latchadmin:" + n).slice(-1)[0];
  const count = (n) => ev.got("latchadmin:" + n).length;

  await wait(300);
  await sync({});
  check("queue: state before anyone comes", JSON.stringify(ex.queue()) === JSON.stringify({ on: true, slots: 3, reserved: 1, waiting: 0 }) && ex.queuePosition(acc(1)) === 0, ex.queue());

  // 3 slots, 1 reserved: two may come in at once, and count as taken before they're online.
  const a = await knock(acc(1));
  const b = await knock(acc(2));
  const c = await knock(acc(3));
  check("queue: room lets them in at once, admitted ones count", inside(a) && inside(b) && waiting(c) && count("queued") === 1 && count("queueAdmitted") === 0 && a.c.updates.length === 0, [a.settled, b.settled, c.settled]);
  check("queue: waiting text and event", c.c.updates[0] === "You're 1 of 1 in line. Keep this window open." && last("queued").accountId === acc(3) && last("queued").position === 1 && last("queued").player === null && last("queued").source === "game", [c.c.updates, last("queued")]);
  const pa = await join(a);
  const pb = await join(b);
  const d = await knock(acc(4));
  await pass(1000);
  check("queue: online ones count, the reserved slot stays free", waiting(c) && waiting(d) && ex.queue().waiting === 2 && ex.queuePosition(acc(4)) === 2, ex.queue());

  // Privileged: the reserved slot at once, then the front of the line.
  const vip = await knock(VIP);
  check("queue: the priority list uses the reserved slot at once", inside(vip) && count("queued") === 2);
  const pv = await join(vip);
  const admin = await knock(ADMIN);
  check("queue: a linked admin goes ahead of the others", waiting(admin) && ex.queuePosition(ADMIN) === 1 && ex.queuePosition(acc(3)) === 2 && last("queued").priority === true, last("queued"));
  const fake = await knock(acc(5), { nickname: "P1", steamId: "1", discordId: VIP, hardwareId: ADMIN });
  check("queue: reported identifiers give no priority", waiting(fake) && ex.queuePosition(acc(5)) === 4);

  // Full: three normal players wait (max 3), the next one is refused; privileged ones aren't.
  const late = await knock(acc(6));
  check("queue: full", late.settled && late.c.rejected === "The server and its queue are full. Try again in a few minutes." && last("rejected").why === "queueFull", late.c.rejected);

  // Status line about every 4 s, and it follows the line.
  const updates = c.c.updates.length;
  await pass(12000);
  const more = c.c.updates.slice(updates);
  check("queue: a status line every 4 s", more.length === 3 && more[2] === "You're 2 of 4 in line. Keep this window open.", more);

  // A slot opens: the admin first (they may use every slot), then first come, first served.
  await leave(pa);
  await pass(1000);
  check("queue: the admin takes the first free slot", inside(admin) && waiting(c) && count("queueAdmitted") === 1 && last("queueAdmitted").accountId === ADMIN && last("queueAdmitted").waitedSeconds === 13, last("queueAdmitted"));
  const pAdmin = await join(admin);
  await leave(pb);
  await pass(1000);
  check("queue: the reserved slot isn't given to others", waiting(c) && list.length === 2);
  await leave(pAdmin);
  await pass(1000);
  check("queue: then first come, first served, one slot one player", inside(c) && waiting(d) && waiting(fake) && last("queueAdmitted").accountId === acc(3));

  // Admitted but never online: the slot is held 60 s, and the same account walks straight in meanwhile.
  await pass(30000);
  check("queue: an admitted player's slot is held", waiting(d));
  c.c.pending = false;
  const c2 = await knock(acc(3));
  check("queue: connecting again within the hold goes straight in", inside(c2) && waiting(d));
  await pass(59000);
  check("queue: held 60 s from then", waiting(d));
  await pass(1000);
  check("queue: then the next one gets it", inside(d) && waiting(fake));
  await join(d);

  // Dropped connections keep their place for 90 s.
  const e = await knock(acc(7));
  const f = await knock(acc(8));
  fake.c.pending = false;
  await pass(1000);
  check("queue: who left is dropped and their promise settles", fake.settled && ex.queue().waiting === 2 && ex.queuePosition(acc(7)) === 1);
  await pass(80000);
  const queuedBefore = count("queued");
  const back = await knock(acc(5));
  check("queue: back within 90 s, back in the same place", waiting(back) && ex.queuePosition(acc(5)) === 1 && ex.queuePosition(acc(7)) === 2 && count("queued") === queuedBefore, [ex.queuePosition(acc(5)), ex.queuePosition(acc(7))]);
  back.c.pending = false;
  await pass(92000);
  const tooLate = await knock(acc(5));
  check("queue: after 90 s, the end of the line", waiting(tooLate) && ex.queuePosition(acc(5)) === 3);
  const twin = await knock(acc(7));
  check("queue: a second connection replaces the first, in its place", e.settled && e.c.pending === false && waiting(twin) && ex.queuePosition(acc(7)) === 1 && ex.queue().waiting === 3, [e.settled, ex.queue()]);

  // What LatchAdmin hears: the line when it changed, at most every 5 s.
  await wait(300);
  const rep = lp.events("queue").slice(-1);
  check("queue: reported to the panel", rep.length === 1 && rep[0].total === 3 && rep[0].waiting[0].accountId === acc(7) && rep[0].waiting[0].position === 1 && rep[0].waiting[0].priority === false && !Number.isNaN(Date.parse(rep[0].waiting[0].since)) && Object.keys(rep[0].waiting[0]).sort().join() === "accountId,name,position,priority,since", rep);
  // the first player online changes what the game can say about itself: a hello, which makes LatchAdmin forget the line
  lp.reports.length = 0;
  s.t.queue.again();
  await wait(300);
  check("queue: told again after a hello", lp.events("queue").length === 1 && lp.events("queue")[0].total === 3, lp.reports);
  lp.reports.length = 0;
  await pass(20000);
  await wait(300);
  check("queue: an unchanged line isn't reported again", lp.events("queue").length === 0, lp.events("queue"));
  f.c.pending = false;
  await pass(1000);
  await wait(300);
  const first = lp.events("queue").length;
  const f2 = await knock(acc(8));
  await pass(3000);
  await wait(300);
  const soon = lp.events("queue").length;
  await pass(3000);
  await wait(300);
  check("queue: at most one report every 5 s", first === 1 && soon === 1 && lp.events("queue").length === 2 && lp.events("queue")[1].total === 3, [first, soon, lp.events("queue").length]);

  // A sync while waiting: someone banned meanwhile is turned away at once, a new priority entry moves up.
  await sync({ priority: [VIP, acc(5)] }, { bans: [{ id: "b9", accountId: acc(8), reason: "cheating", until: "" }] });
  check("queue: a ban reaches the ones waiting", f2.settled && f2.c.rejected === "Banned: cheating" && ex.queuePosition(acc(8)) === 0, f2.c.rejected);
  check("queue: put on the priority list while waiting", inside(tooLate) || ex.queuePosition(acc(5)) === 1, ex.queuePosition(acc(5)));

  // At most 2 h, and a game call that throws harms nobody.
  await join(tooLate);
  while (list.length < 3) list.push(new ArcanePlayer(900 + list.length, acc(0x900 + list.length), "Filler"));
  const patient = await knock(acc(9), { update() { throw new Error("gone"); } });
  patient.c.update = () => { throw new Error("gone"); };
  await pass(7100000, 4000);
  check("queue: still waiting before 2 h", waiting(patient));
  await pass(120000, 4000);
  check("queue: 2 h at most", patient.settled && twin.settled && patient.c.rejected !== null && ex.queue().waiting === 0, [patient.settled, twin.settled]);
  const broken = await knock(acc(0xa));
  broken.c.isPending = () => { throw new Error("gone"); };
  await pass(1000);
  check("queue: a dead handle is let go", broken.settled && ex.queue().waiting === 0);

  // Turned off, slots unknown, resource off: everyone goes to the game's own check.
  for (const [i, [name, off]] of [["turned off", { on: false }], ["slots unknown", { slots: 0 }]].entries()) {
    const x = await knock(acc(0x20 + i));
    const y = await knock(acc(0x30 + i));
    const held = waiting(x) && waiting(y);
    await sync(off);
    await wait(0);
    const after = await knock(acc(0x40 + i));
    check(`queue: ${name} lets the waiting ones through`, held && inside(x) && inside(y) && inside(after) && !ex.queue().on, [held, x.settled, y.settled, after.settled]);
    await sync({});
  }
  // A reservation as big as the server would lock everyone out: one slot stays open.
  await sync({ reserved: 64 });
  check("queue: never every slot reserved", ex.queue().reserved === 2);
  await sync({}, { whitelist: { on: true, ids: [] } });
  const outsider = await knock(acc(0x50));
  check("queue: who may not join never gets in line", outsider.c.rejected === "Not on the list." && ex.queue().waiting === 0);
  await sync({});

  // On the real timer: a free slot is taken within a second or so, without anyone calling tick.
  q.setClock(() => Date.now());
  const real = await knock(acc(0x51));
  const held = waiting(real);
  list.length = 0;
  await wait(1200);
  check("queue: runs on its own timer", held && inside(real));
  while (list.length < 3) list.push(new ArcanePlayer(950 + list.length, acc(0x950 + list.length), "Filler"));
  const x = await knock(acc(0x52));
  const heldOff = waiting(x);
  await lp.reply({}, 410);
  const afterOff = await knock(acc(0x53));
  check("queue: the resource turned off empties it", heldOff && inside(x) && inside(afterOff) && !ex.queue().on);
  check("queue: no promise left unsettled", all.every((k) => k.settled), all.filter((k) => !k.settled).map((k) => k.c.accountId));
  check("queue: nothing failed", !s.logs.some((l) => /failed/.test(l)), s.logs);

  // Stopping the resource settles them too.
  const lp2 = panel();
  const ev2 = events();
  const full = [new ArcanePlayer(1, acc(1), "One")];
  server({ fetch: lp2.fetch, Events: ev2, PlayerManager: { getAll: () => full }, Player: ArcanePlayer }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
  await wait(300);
  await lp2.reply({ notices: [], commands: [], sync: baseSync({ whitelist: { on: false, ids: [] }, queue: { on: true, slots: 1, reserved: 0, max: 10, priority: [] } }) });
  let done = false;
  const w = conn(acc(2));
  ev2.fire("playerConnecting", w).then(() => (done = true));
  await wait(20);
  const heldStop = !done;
  await ev2.fire("resourceStop", "latchadmin");
  await wait(20);
  check("queue: stopping the resource lets them through", heldStop && done && w.rejected === null);
}

// Holds and places: who was let through and didn't arrive, who arrives before the game says so, an account that never
// joins, and a queue or a re-check that fails.
async function queueHolds() {
  const lp = panel();
  const ev = events();
  const list = [];
  const ex = {};
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => list }, Exports: { register: (n, f) => (ex[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
  );
  const q = s.t.queue;
  let now = 1_800_000_000_000;
  q.setClock(() => now);
  const pass = async (ms, step = 1000) => {
    for (let left = ms; left > 0; left -= step) {
      now += Math.min(step, left);
      q.tick();
    }
    await wait(0);
  };
  let rev = 0;
  const sync = (queue, over) => lp.reply({ notices: [], commands: [], sync: baseSync(Object.assign({ rev: "h" + ++rev, whitelist: { on: false, ids: [] }, bans: [], queue: Object.assign({ on: true, slots: 2, reserved: 0, max: 10, priority: [] }, queue) }, over)) });
  const all = [];
  const knock = async (account) => {
    const k = { c: conn(account, { nickname: "P" + parseInt(account, 16) }), settled: false, thrown: null };
    all.push(k);
    k.p = ev.fire("playerConnecting", k.c).then(() => (k.settled = true), (e) => ((k.thrown = e), (k.settled = true)));
    await wait(0);
    return k;
  };
  const waiting = (k) => !k.settled && k.c.rejected === null;
  const inside = (k) => k.settled && k.c.rejected === null && !k.thrown;
  let ids = 200;
  const player = (k) => {
    k.c.pending = false;
    const p = new ArcanePlayer(++ids, k.c.accountId, k.c.nickname);
    list.push(p);
    return p;
  };
  const leave = async (p) => {
    list.splice(list.indexOf(p), 1);
    await ev.fire("playerDisconnected", p);
  };
  const last = (n) => ev.got("latchadmin:" + n).slice(-1)[0];
  const [A, B, C, D, E] = [1, 2, 3, 4, 5].map(acc);
  await wait(300);
  await sync({});

  // The game's join event after the player's client was up already: their hold still ends, so the slot isn't counted
  // twice.
  const a = await knock(A);
  const b = await knock(B);
  const c = await knock(C);
  const pa = player(a);
  await ev.fire("worldReady", pa);
  await ev.fire("playerConnected", pa);
  const pb = player(b);
  await ev.fire("playerConnected", pb);
  await pass(1000);
  const heldC = waiting(c);
  await leave(pa);
  await pass(1000);
  check("queue: a join seen after the player's world loaded still ends their hold", heldC && inside(c), [heldC, c.settled]);

  // Let through but not there in time (a slow load, or the game refused them as full): back in the place they had,
  // ahead of who came later, with the time they've waited.
  c.c.pending = false;
  const d = await knock(D);
  const e = await knock(E);
  await pass(59000);
  const heldD = waiting(d);
  await pass(1000);
  check("queue: a hold that runs out gives the slot to the next one", heldD && inside(d) && waiting(e));
  const pd = player(d);
  await ev.fire("playerConnected", pd);
  const back = await knock(C);
  check("queue: who was let through and didn't make it is back in their place", waiting(back) && ex.queuePosition(C) === 1 && ex.queuePosition(E) === 2, [ex.queuePosition(C), ex.queuePosition(E)]);
  await leave(pb);
  await pass(1000);
  check("queue: and is let through again first, with all the time they waited", inside(back) && waiting(e) && last("queueAdmitted").accountId === C && last("queueAdmitted").waitedSeconds >= 60, last("queueAdmitted"));
  const pc = player(back);
  await ev.fire("playerConnected", pc);

  // An account that connects again and again without ever joining keeps its slot 60 s a time, but not past 3 minutes
  // from when it was let through: then the next one gets it, and the account waits in line like everyone.
  await sync({ slots: 1 });
  await leave(pc);
  await leave(pd);
  await pass(1000);
  check("queue: the line moves on when a slot opens", inside(e));
  e.c.pending = false; // E never arrives, and keeps knocking
  const honest = await knock(D);
  let straight = 0;
  let pinnedAt = 0;
  for (let t = 50; t <= 250; t += 50) {
    await pass(50000);
    if (!pinnedAt && honest.settled) pinnedAt = t;
    const again = await knock(E);
    if (inside(again)) straight++;
    else if (pinnedAt) check("queue: after that it waits in line, in its old place", waiting(again) && ex.queuePosition(E) === 1, ex.queuePosition(E)), (t = 999);
    again.c.pending = false;
  }
  check("queue: an account that never joins can't hold a slot past 3 minutes", straight === 3 && pinnedAt === 200 && inside(honest), [straight, pinnedAt]);
  const ph = player(honest);
  await ev.fire("playerConnected", ph);
  await pass(1000);

  // The queue itself failing never turns away someone who passed the bans and who can join: the game's own check
  // takes over.
  const clock = () => now;
  q.setClock(() => {
    throw new Error("queue clock");
  });
  const lucky = await knock(acc(6));
  q.setClock(clock);
  check("queue: a queue that fails lets the player go on to the game's own check", inside(lucky) && s.logs.some((l) => /The queue failed for a connecting player/.test(l)), [lucky.settled, lucky.c.rejected]);

  // A sync while someone waits whose re-check fails: turned away while bans or a join mode are in force.
  const unsure = await knock(acc(7));
  const heldUnsure = waiting(unsure);
  vm.runInContext("var realNow = Date.now; Date.now = () => { throw new Error('clock') }", s.ctx);
  await sync({ slots: 1 }, { bans: [{ id: "b1", accountId: BANNED, reason: "cheating", until: "" }] });
  vm.runInContext("Date.now = realNow", s.ctx);
  check("queue: a re-check that fails turns the waiting player away while bans are in force", heldUnsure && unsure.settled && unsure.c.rejected === "Starting." && ex.queuePosition(acc(7)) === 0 && s.logs.some((l) => /Access check failed for a waiting player/.test(l)), [heldUnsure, unsure.c.rejected]);
  await ev.fire("resourceStop", "latchadmin");
  await wait(0);
  check("queue: holds and places leave no promise unsettled", all.every((k) => k.settled), all.filter((k) => !k.settled).map((k) => k.c.accountId));
}

// Player reports, alerts, tell, notes, presets and warnings that end in a ban.
async function reportTests() {
  const lp = panel();
  const ev = events();
  const ex = {};
  const admin = new ArcanePlayer(1, ADMIN, "Ada");
  const mod = new ArcanePlayer(2, acc(0x88), "Moe");
  const bram = new ArcanePlayer(3, NOBODY, "Bram");
  const at = (id, account, name, x, extra) => Object.assign(new ArcanePlayer(id, account, name), { position: { x, y: 0, z: 0 } }, extra);
  bram.position = { x: 0, y: 0, z: 0 };
  admin.position = { x: 1e6, y: 0, z: 0 };
  mod.position = { x: 1e6, y: 0, z: 0 };
  const list = [
    admin, mod, bram,
    at(10, acc(0xc1), "Far", 5100), at(11, acc(0xc2), "Second", 900), at(12, acc(0xc3), "First", 300),
    at(13, acc(0xc4), "OtherWorld", 100, { virtualWorld: 5 }), at(14, acc(0xc5), "OtherArea", 100, { location: () => ({ areaId: "Dungeon" }) }),
    at(15, acc(0xc6), "Edge", 5000), at(16, acc(0xc7), "Fourth", 2000), at(17, acc(0xc8), "Third", 1500), at(18, acc(0xc9), "Sixth", 4999),
  ];
  // a player on their way out, right next to the reporter: reading their handle fails
  const leaving = at(19, acc(0xca), "Leaving", 50);
  Object.defineProperty(leaving, "virtualWorld", { get() { throw new Error("gone"); } });
  list.push(leaving);
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => list }, Exports: { register: (n, f) => (ex[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
  );
  const last = (n) => ev.got("latchadmin:" + n).slice(-1)[0];
  const count = (n) => ev.got("latchadmin:" + n).length;
  const calls = (op) => lp.calls.filter((c) => c.op === op);
  const say = async (p, line) => {
    const words = line.replace(/^\//, "").split(" ");
    await ev.fire("chatCommand", p, line, words[0], words.slice(1));
    await wait(5);
    return p.chat[p.chat.length - 1];
  };
  const presets = [
    { id: "p1", label: "Insults", reason: "Insulting others", action: "warn", hours: 0 },
    { id: "p2", label: "Cheating", reason: "Cheating", action: "ban", hours: 48 },
    { id: "p3", label: "Broken", reason: "x", action: "explode", hours: 1 },
    { id: "p4", label: "", reason: "no label", action: "kick", hours: 0 },
  ];
  const admins = [
    { accountId: ADMIN, user: "deniz", perms: ["players.view", "players.kick", "players.reports", "ingame.self", "ingame.players"], protected: [] },
    { accountId: acc(0x88), user: "moe", perms: ["players.ban"], protected: [] },
  ];
  await wait(300);
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "r1", admins, presets, reports: { on: false, command: "report" } }) });
  await say(bram, "/report someone blocks the bridge");
  check("report: off, the command is left alone", lp.calls.length === 0 && bram.chat.length === 0, bram.chat);
  const texts = Object.assign({}, baseSync().texts, { reportFailed: "Gönderilemedi, birazdan tekrar dene." });
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "r2", admins, presets, texts, reports: { on: true, command: "yardim" } }) });
  await say(bram, "/report someone blocks the bridge");
  check("report: only the configured command", lp.calls.length === 0 && bram.chat.length === 0);
  lp.answer = (b) => (b.op === "report" ? { ok: true, data: { reportId: "r100" } } : { ok: true });
  check("report: usage with the command's name", (await say(bram, "/yardim")) === "Use /yardim and what happened, for example who and where.", bram.chat);
  check("report: too short", /little more/.test(await say(bram, "/yardim  hm  ")) && calls("report").length === 0, bram.chat);
  // What shows nothing doesn't count towards the five characters: zero-width characters, a pile of combining marks.
  const unseen = ["\u200b\u200c\u200d\u200e\u200f\u2060\ufeff\u200b", "ab\u200b\u2060\ufeff\u200b\u200bcd", "abcd" + "\u0301".repeat(40), "\u3164\u3164\u3164\u3164\u3164\u3164"];
  const shortLines = [];
  for (const u of unseen) shortLines.push(await say(bram, "/yardim " + u));
  check("report: invisible characters and stacked marks don't make a report long enough", shortLines.every((l) => /little more|^Use \/yardim/.test(l)) && /little more/.test(shortLines[1]) && /little more/.test(shortLines[2]) && calls("report").length === 0, [shortLines, calls("report").map((x) => x.args.text)]);
  const line = await say(bram, "/yardim Some\u200bone\u202e   blocks\n<b>the</b> bri\u0301\u0301\u0301\u0301\u0301\u0301\u0301dge");
  let c = calls("report")[0];
  check("report: sent as the player, on one line, without what can't be seen", line === "Your report was sent to the admins." && c && c.actor.accountId === NOBODY && c.actor.name === "Bram" && c.args.text === "Someone blocks <b>the</b> bri\u0301\u0301\u0301\u0301dge", c);
  check("report: nearby from the server, 50 m, same area and world, five nearest first; a handle that fails is left out", c.args.nearby.map((n) => n.name).join() === "First,Second,Third,Fourth,Sixth" && c.args.nearby[0].distance === 3 && c.args.nearby[4].distance === 50 && Object.keys(c.args).sort().join() === "nearby,text", c.args.nearby);
  check("report: event", count("reported") === 1 && last("reported").player === bram && last("reported").reportId === "r100" && last("reported").source === "game" && last("reported").by === null && last("reported").text === c.args.text, last("reported"));
  const alert = admin.last("latchadmin:alert");
  check("report: alert to admins who handle reports only", alert && alert.kind === "report" && alert.id === "r100" && alert.title === "New report from Bram" && alert.text === c.args.text && !mod.last("latchadmin:alert") && !bram.last("latchadmin:alert"), alert);
  // An admin who reports something themselves isn't alerted about it.
  const alertsBefore = admin.got.filter((g) => g[0] === "latchadmin:alert").length;
  const own = await say(admin, "/yardim the gate is stuck open");
  check("report: the admin who sent it gets no alert", own === "Your report was sent to the admins." && count("reported") === 2 && last("reported").player === admin && admin.got.filter((g) => g[0] === "latchadmin:alert").length === alertsBefore, admin.got.length);
  const adminReports = calls("report").length;
  await say(bram, "/yardim " + "x".repeat(900));
  check("report: cut to 300 characters", calls("report")[adminReports].args.text.length === 300);
  await say(bram, "/YARDIM third one here");
  check("report: 3 in 10 minutes per account", /Too many reports/.test(await say(bram, "/yardim fourth one here")) && calls("report").length === adminReports + 2, bram.chat);
  const again = at(30, NOBODY, "Bram", 0);
  list.push(again);
  await ev.fire("playerConnected", again);
  check("report: a new connection has no new reports", /Too many reports/.test(await say(again, "/yardim fifth one here")) && calls("report").length === adminReports + 2);
  const reportedBefore = count("reported");
  s.t.reports.resetLimits();
  lp.answer = () => ({ ok: false, error: "This server got too many reports.", code: "rateLimited" });
  check("report: the panel's limit in the server's language", (await say(bram, "/yardim one more here")) === "Too many reports. Wait a few minutes.");
  lp.answer = () => ({ ok: false, error: "LatchAdmin is busy.", code: "failed" });
  check("report: any other refusal reads as the server's own text, no event", (await say(bram, "/yardim one more here")) === "Gönderilemedi, birazdan tekrar dene." && count("reported") === reportedBefore, bram.chat.slice(-1));
  lp.answer = () => ({ ok: false, error: "You already have 5 reports waiting. You can send another when one is closed.", code: "tooManyOpen" });
  check("report: too many waiting, with the count filled in", (await say(bram, "/yardim one more here")) === "You already have 5 reports waiting. You can send another when one is closed.", bram.chat.slice(-1));
  lp.answer = () => ({ ok: false, error: "x", code: "tooManyOpen", data: { count: 8 } });
  check("report: the count is LatchAdmin's when it says one", (await say(bram, "/yardim one more here")) === "You already have 8 reports waiting. You can send another when one is closed.", bram.chat.slice(-1));
  s.t.reports.resetLimits();
  lp.answer = () => ({ ok: false, error: "LatchAdmin is busy.", code: "failed" });
  const reportCalls = calls("report").length;
  for (let i = 0; i < 9; i++) await say(bram, "/yardim one more here " + i);
  check("report: failing ones are bounded too", calls("report").length === reportCalls + 6, calls("report").length - reportCalls);

  // tell: one line for that player only; from the panel it raises the event as well.
  const chats = admin.chat.length;
  await lp.reply({
    notices: [],
    commands: [
      { id: "t1", type: "tell", accountId: NOBODY, text: "deniz is looking at your report.", source: "game", by: "deniz", reportId: "r100", event: "claimed" },
      { id: "t2", type: "tell", accountId: acc(0xdead), text: "nobody" },
      { id: "t3", type: "tell", accountId: NOBODY, text: "Your report was closed.", source: "panel", by: "owner", reportId: "r100", event: "closed" },
      { id: "t4", type: "tell", accountId: NOBODY },
    ],
  });
  check("tell: a chat line for that player only", bram.chat.slice(-2).join("|") === "deniz is looking at your report.|Your report was closed." && admin.chat.length === chats, bram.chat);
  check("tell: the panel's own raises the event once", count("reportClaimed") === 0 && count("reportClosed") === 1 && last("reportClosed").source === "panel" && last("reportClosed").user === "owner" && last("reportClosed").accountId === NOBODY && last("reportClosed").reportId === "r100", last("reportClosed"));

  // The menu.
  await ev.client("latchadmin:hello", admin, { caps: {} });
  await ev.client("latchadmin:hello", mod, { caps: {} });
  await ev.client("latchadmin:hello", bram, { caps: {} });
  const me = admin.last("latchadmin:me");
  const mm = mod.last("latchadmin:me");
  check("menu: reports only for who handles them", me.reports.on === true && me.reports.command === "yardim" && mm.reports === undefined && !("reports" in bram.last("latchadmin:me")), [me.reports, mm.reports]);
  check("menu: presets this admin may use, junk left out", me.presets.map((p) => p.id).join() === "p1" && mm.presets.map((p) => p.id).join() === "p2" && mm.presets[0].hours === 48, [me.presets, mm.presets]);
  const act = async (p, req, op, args) => {
    s.t.forget(String(p.id));
    await ev.client("latchadmin:act", p, { req, op, args });
    await wait(5);
    return p.got.filter((g) => g[0] === "latchadmin:result" && g[1].req === req).map((g) => g[1])[0];
  };
  const before = lp.calls.length;
  let r;
  for (const [i, [op, args]] of [["reports", {}], ["report.claim", { reportId: "r100" }], ["report.close", { reportId: "r100" }], ["report.reopen", { reportId: "r100" }], ["note.add", { accountId: NOBODY, text: "x" }]].entries()) {
    r = await act(mod, 50 + i, op, args);
    check(`menu: ${op} needs its permission`, r && !r.ok && /permission/.test(r.error), r);
    r = await act(bram, 50 + i, op, args);
    check(`menu: ${op} refused for a player`, r && !r.ok, r);
  }
  check("menu: none of those reached the panel", lp.calls.length === before);
  lp.answer = () => ({ ok: true });
  r = await act(mod, 60, "note.remove", { noteId: "n1" });
  check("menu: players.ban may delete notes, a player may not", r && r.ok && !(await act(bram, 60, "note.remove", { noteId: "n1" })).ok && calls("note.remove").length === 1, r);
  const row = { id: "r7", accountId: acc(0xc2), name: "Second", text: "Help", nearby: [], status: "open" };
  lp.answer = (b) => (b.op === "reports" ? { ok: true, data: { reports: [row] } } : { ok: true });
  r = await act(admin, 1, "reports", { status: "nonsense" });
  check("menu: reports", r && r.ok && r.data.reports[0].id === "r7" && calls("reports")[0].args.status === "all" && calls("reports")[0].actor.accountId === ADMIN, r);
  r = await act(admin, 2, "report.claim", { reportId: "r7", actor: { accountId: "x" } });
  check("menu: claim, with the reporter in the event", r && r.ok && calls("report.claim")[0].args.reportId === "r7" && calls("report.claim")[0].actor.name === "Ada" && last("reportClaimed").accountId === acc(0xc2) && last("reportClaimed").playerId === 11 && last("reportClaimed").by.user === "deniz" && last("reportClaimed").source === "menu", last("reportClaimed"));
  const claimedOnce = count("reportClaimed");
  const claimed = (at) => (lp.answer = () => ({ ok: true, data: { report: Object.assign({}, row, { status: "claimed", claimedBy: "deniz", claimedAt: at }) } }));
  claimed("2026-12-30T10:00:00Z");
  await act(admin, 70, "report.claim", { reportId: "r7" });
  r = await act(admin, 71, "report.claim", { reportId: "r7" });
  check("menu: claiming your own report again raises nothing", r && r.ok && count("reportClaimed") === claimedOnce + 1, count("reportClaimed"));
  claimed("2026-12-30T10:05:00Z");
  await act(admin, 72, "report.claim", { reportId: "r7" });
  check("menu: taking it over again later does", count("reportClaimed") === claimedOnce + 2);
  lp.answer = () => ({ ok: true });
  r = await act(admin, 3, "report.close", { reportId: "r7", outcome: "  " + "o".repeat(400) });
  check("menu: close with a note, which the event leaves out", r && r.ok && calls("report.close")[0].args.outcome.length === 200 && last("reportClosed").accountId === acc(0xc2) && !("outcome" in last("reportClosed")), last("reportClosed"));
  r = await act(admin, 4, "report.reopen", { reportId: "r7" });
  check("menu: reopen", r && r.ok && calls("report.reopen").length === 1);
  r = await act(admin, 5, "report.close", {});
  check("menu: a report id is needed", r && !r.ok && calls("report.close").length === 1);
  // A long list is cut to what the game can carry (it refuses a message over 1 MiB): the newest stay, the rest are
  // counted. An answer the game doesn't take at all comes back as a short error, not as silence.
  const many = (n, text) => Array.from({ length: n }, (_, i) => Object.assign({}, row, { id: "m" + i, text }));
  lp.answer = (b) => (b.op === "reports" ? { ok: true, data: { reports: many(260, "Help") } } : { ok: true });
  r = await act(admin, 80, "reports", {});
  check("menu: a long list of reports is cut, newest first, with a count of the rest", r && r.ok && r.data.reports.length === 200 && r.data.reports[0].id === "m0" && r.data.more === 60, r && [r.data.reports.length, r.data.more]);
  lp.answer = (b) => (b.op === "reports" ? { ok: true, data: { reports: many(150, "é".repeat(5000)) } } : { ok: true });
  r = await act(admin, 81, "reports", {});
  const sentBytes = Buffer.byteLength(JSON.stringify(r));
  check("menu: and by size, well under the game's limit", r && r.ok && r.data.reports.length > 20 && r.data.reports.length + r.data.more === 150 && sentBytes < 900 * 1024 && JSON.stringify(r).length * 2 < 900 * 1024, [r.data.reports.length, sentBytes]);
  const realEmit = admin.emit;
  admin.emit = function (e, payload) {
    if (payload.length > 2000) throw new RangeError("payload over 1 MiB");
    realEmit.call(this, e, payload);
  };
  lp.answer = () => ({ ok: true, data: { whitelist: { entries: many(100, "x") } } });
  r = await act(admin, 82, "lists", {});
  check("menu: an answer the game refuses comes back as a short error", r && r.ok === false && /too large/.test(r.error) && s.logs.some((l) => /answer to lists couldn't be sent/.test(l)), r);
  admin.emit = realEmit;
  lp.answer = () => ({ ok: false, error: "This report is closed already.", code: "invalid" });
  const closedEvents = count("reportClosed");
  r = await act(admin, 6, "report.close", { reportId: "r7" });
  check("menu: a refusal raises nothing", r && !r.ok && r.error === "This report is closed already." && count("reportClosed") === closedEvents, r);
  lp.answer = () => ({ ok: true, data: {} });
  r = await act(admin, 7, "note.add", { accountId: NOBODY, text: "  reliable  " });
  check("menu: add a note", r && r.ok && calls("note.add")[0].args.text === "reliable" && calls("note.add")[0].args.accountId === NOBODY, r);
  r = await act(admin, 8, "note.add", { accountId: NOBODY, text: "   " });
  check("menu: an empty note is refused", r && !r.ok && calls("note.add").length === 1);
  r = await act(admin, 9, "note.remove", { noteId: "n1" });
  check("menu: delete a note", r && r.ok && calls("note.remove").length === 2 && calls("note.remove")[1].args.noteId === "n1", r);
  check("notes: no event about them", !ev.emitted.some((e) => /note/.test(e[0]) || /note/.test(e[1].action || "")));

  // A warning that ends in the server's automatic ban.
  lp.answer = () => ({ ok: true, data: { warnId: "w1", banned: true, until: new Date(Date.now() + 24 * 3600000).toISOString() } });
  r = await act(admin, 10, "warn", { accountId: NOBODY, reason: "language" });
  check("warn: the menu says the rule banned them", r && r.ok && /banned/.test(r.message) && r.data.banned === true && last("warn").warnId === "w1" && last("ban").automatic === true && last("ban").hours === 24 && last("ban").accountId === NOBODY, [r, last("ban")]);
  const res = await ex.warn(bram, "language", "chatfilter");
  check("warn: a script hears it too", res.ok && res.banned === true && res.until && last("ban").script === "chatfilter", res);
  lp.answer = () => ({ ok: true, data: { warnId: "w2", banned: false } });
  const bans = count("ban");
  r = await act(admin, 11, "warn", { accountId: NOBODY, reason: "language" });
  check("warn: an ordinary one", r && r.ok && r.message === "Bram warned." && count("ban") === bans, r);

  // An account with two connections (one still dropping) is one player: one event. The menu's own ban isn't repeated.
  const kick = (id, source, ban) => ({ id, type: "kick", accountId: NOBODY, reason: "Banned", by: "owner", source, ban });
  const twice = count("ban");
  await lp.reply({ notices: [], commands: [kick("k1", "panel", { id: "b1", reason: "3 warnings: x", hours: 48, until: "2030-01-01T00:00:00Z", auto: true })] });
  check("kick: one ban event for two connections", bram.kicked && again.kicked && count("ban") === twice + 1 && last("ban").automatic === true && last("ban").source === "panel", count("ban") - twice);
  await lp.reply({ notices: [], commands: [kick("k2", "game", { id: "b2", reason: "x", hours: 48, until: "", auto: true }), kick("k3", "script", { id: "b3", reason: "x", hours: 48, until: "", auto: true })] });
  check("warn: the menu's and scripts' automatic bans aren't raised twice", count("ban") === twice + 1);

  // Off: reports stop with the resource, and an open menu closes with its event.
  s.t.reports.resetLimits();
  r = await act(admin, 90, "open");
  const closedMenus = count("menuClosed");
  await lp.reply({}, 410);
  check("off: an open menu is closed, with its event", r && r.ok && count("menuClosed") === closedMenus + 1 && last("menuClosed").player === admin && last("menuClosed").source === "panel" && last("menuClosed").by === null && admin.last("latchadmin:me").admin === false, last("menuClosed"));
  const n = lp.calls.length;
  const lines = bram.chat.length;
  await say(bram, "/yardim after it was turned off");
  check("report: nothing once the resource is off", lp.calls.length === n && bram.chat.length === lines);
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

async function gateFails() {
  // A check that throws turns the player away while bans or a join mode are in force, and only then.
  const lp = panel();
  const ev = events();
  const s = server({ fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => [] }, Player: ArcanePlayer }, { LATCHADMIN_BRIDGE_URL: "http://x/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN });
  await wait(50);
  const join = async (over) => {
    if (over) await lp.reply({ notices: [], commands: [], sync: baseSync(over) });
    vm.runInContext("var realNow = Date.now; Date.now = () => { throw new Error('clock') }", s.ctx);
    const c = conn(WL);
    await ev.fire("playerConnecting", c);
    vm.runInContext("Date.now = realNow", s.ctx);
    return c.rejected;
  };
  const none = { whitelist: { on: false, ids: [] }, bans: [] };
  const got = [
    await join(),
    await join({ rev: "000000000001" }),
    await join({ rev: "000000000002", whitelist: { on: false, ids: [] } }),
    await join({ rev: "000000000003", whitelist: { on: true, adminsOnly: true, ids: [] }, bans: [] }),
    await join({ rev: "000000000004", ...none }),
  ];
  const waiting = "The server is starting. Try again in a moment.";
  check("gate: a failing check turns players away while bans or a join mode are in force", got[0] === waiting && got[1] === "Starting." && got[2] === "Starting." && got[3] === "Starting.", got);
  check("gate: a failing check lets players in when everyone may join", got[4] === null && s.logs.filter((l) => l.includes("Access check failed")).length === 5, [got[4], s.logs]);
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
  const h = { on: {}, sent: [], local: [], page: [], views: 0, viewEvents: {}, lock: 0, locks: [], focus: [], notes: [], binds: {}, shown: 0, hidden: 0, collision: [], invuln: [] };
  const base = {
    console: { log() {}, warn() {}, error() {} },
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    Events: { on: (e, f) => (h.on[e] = f), emitServer: (e, p) => h.sent.push([e, JSON.parse(p)]), emit: (e, p) => (h.local.push([e, p]), Promise.resolve()) },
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

// A page that never loads: the menu key doesn't hold the controls, and after 5 s the menu closes again. Started first
// and awaited last, so its wait runs next to the other checks.
async function pageNeverLoads() {
  const c = client();
  c.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["ingame.self"], menuKey: "F9", caps: { menu: true } });
  c.binds.f9();
  await wait(4000);
  const before = { lock: c.lock, notes: c.notes.length, hidden: c.hidden };
  await wait(1300);
  const page = c.page.length;
  check(
    "client: a page that never comes up closes the menu again, with a notification",
    before.lock === 0 && before.notes === 0 && before.hidden === 0 && c.locks.length === 0 && c.focus.length === 0 && page === 0 && c.hidden === 1 && c.notes.join() === "[LatchAdmin] The admin menu could not be opened." && c.last("latchadmin:act")[1].op === "close",
    [before, c.locks, c.notes, c.hidden],
  );
  c.on.resourceStop("latchadmin");
}

// The page and the controls. Its waits are for the menu key's own guard against a double press, so it runs next to
// the other checks too.
async function pageFails() {
  // The menu takes focus and the controls only once the page is up; a page that fails to draw gives them back.
  const slow = client();
  slow.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["ingame.self"], menuKey: "F9", caps: { menu: true } });
  slow.binds.f9();
  check("client: no focus and no held controls before the page is up", slow.lock === 0 && slow.focus.length === 0 && slow.shown === 1 && slow.last("latchadmin:act")[1].op === "open", [slow.lock, slow.focus]);
  slow.pageAct("ready");
  check("client: they come when the page is ready", slow.lock === 1 && slow.focus.join() === "true" && slow.page.filter((p) => p[0] === "latchadmin:state").pop()[1].open === true, [slow.lock, slow.focus]);
  slow.fire("latchadmin:warn", { warnId: "w5", label: "Warning", title: "Warning from x", reason: "be nice", ack: "OK" });
  slow.pageAct("cardShown", { warnId: "w5" });
  slow.pageAct("crashed", { part: "menu", error: "TypeError: x is undefined" });
  check("client: a menu that fails to draw closes at once; a warning card on screen keeps the controls", slow.lock === 1 && slow.locks.join() === "true" && slow.last("latchadmin:act")[1].op === "close" && slow.notes.join() === "[LatchAdmin] The admin menu hit an error and was closed.", [slow.lock, slow.notes]);
  await wait(320);
  slow.binds.f9();
  slow.pageAct("crashed", { part: "cards" });
  slow.pageAct("crashed", { part: "cards" });
  check("client: a warning the page can't show any more lets go, and its text goes to the game's own notification", slow.lock === 1 && slow.notes.filter((n) => n === "Warning from x: be nice").length === 1 && slow.sent.filter((x) => x[0] === "latchadmin:act" && x[1].op === "open").length === 2, slow.notes);
  slow.pageAct("warnAck", { warnId: "w5" });
  await wait(320);
  slow.binds.f9();
  check("client: then only the menu holds them, and closing it gives them back", slow.lock === 0 && slow.locks.join() === "true,false", slow.locks);
  await wait(320);
  slow.binds.f9();
  const heldAgain = slow.lock;
  slow.pageAct("crashed", {});
  slow.fire("latchadmin:notice", { kind: "announce", label: "L", title: "After", text: "the page is gone" });
  await wait(320);
  slow.binds.f9();
  check("client: a page that fails altogether gives everything back, and notices go to the game's own notification", heldAgain === 1 && slow.lock === 0 && slow.hidden >= 1 && slow.notes.includes("After - the page is gone") && slow.notes.filter((n) => /could not be opened/.test(n)).length >= 1, slow.notes);
  slow.on.resourceStop("latchadmin");
}

// The script as it ships has no hook to reach inside through, and works without one.
async function shipped() {
  const lp = panel();
  const ev = events();
  const ex = {};
  const s = server(
    { fetch: lp.fetch, Events: ev, PlayerManager: { getAll: () => [] }, Exports: { register: (n, f) => (ex[n] = f) }, Player: ArcanePlayer },
    { LATCHADMIN_BRIDGE_URL: "http://127.0.0.1:1/bridge", LATCHADMIN_BRIDGE_TOKEN: TOKEN },
    shippedSrc,
  );
  check("shipped: no test hook, and nothing only the checks use", s.t === undefined && !("__latchadmin" in s.ctx) && !/__latchadmin|internals|setClock|resetLimits/.test(shippedSrc) && /__latchadmin/.test(serverSrc));
  await wait(300);
  await lp.reply({ notices: [], commands: [], sync: baseSync() });
  const banned = conn(BANNED);
  await ev.fire("playerConnecting", banned);
  const listed = conn(WL);
  await ev.fire("playerConnecting", listed);
  const hello = lp.events("hello")[0];
  check("shipped: starts, says hello, registers its exports and keeps the door", hello && hello.version === "2.3.0" && s.env.LATCHADMIN_BRIDGE_TOKEN === undefined && EXPORTS.every((n) => typeof ex[n] === "function") && banned.rejected === "Banned: cheating" && listed.rejected === null && !s.logs.some((l) => /failed/.test(l)), [hello, banned.rejected, s.logs]);
  await ev.fire("resourceStop", "latchadmin");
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

  // An alert shows over the game with the menu closed: the view appears, nothing is focused or held.
  const al = client();
  al.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["players.reports"], menuKey: "F9", caps: { menu: true }, reports: { on: true, command: "report" }, presets: [{ id: "p1", label: "L", reason: "R", action: "warn", hours: 0 }] });
  al.fire("latchadmin:alert", { kind: "report", id: "r1", title: "New report from Bram", text: "<b>help</b>" });
  check("client: an alert waits for the page", al.shown === 1 && al.page.length === 0);
  al.pageAct("ready");
  const shownAlert = al.page.find((p) => p[0] === "latchadmin:alert");
  const alState = al.page.filter((p) => p[0] === "latchadmin:state").pop()[1];
  check("client: alert drawn without focus or held controls", shownAlert && shownAlert[1].text === "<b>help</b>" && al.focus.length === 0 && al.locks.length === 0 && alState.open === false, [al.focus, al.locks]);
  check("client: reports and presets reach the page", alState.reports.on === true && alState.presets.length === 1);
  al.pageAct("idle", { seen: 1 });
  check("client: the view hides again once it's gone", al.hidden === 1);
  // The page says idle as its last card runs out; an alert or a notice sent meanwhile reaches it after that. The idle
  // says how much the page had got, so the view isn't hidden under what's still on its way.
  const race = client();
  race.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["players.reports"], menuKey: "F9", caps: { menu: true }, reports: { on: true, command: "report" } });
  race.fire("latchadmin:alert", { kind: "report", id: "r1", title: "first", text: "x" });
  race.pageAct("ready");
  race.fire("latchadmin:alert", { kind: "report", id: "r2", title: "second", text: "y" });
  race.pageAct("idle", { seen: 1 });
  const afterAlert = race.hidden;
  race.fire("latchadmin:notice", { kind: "announce", label: "L", title: "third" });
  race.pageAct("idle", { seen: 2 });
  const afterNotice = race.hidden;
  race.pageAct("idle", { seen: 3 });
  check("client: an idle from before the newest alert or notice doesn't hide the view", afterAlert === 0 && afterNotice === 0 && race.hidden === 1 && race.shown === 3, [afterAlert, afterNotice, race.hidden]);

  let threwAlert = false;
  try {
    for (const junk of ["{", "null", "42", "[]", "{}"]) al.fire("latchadmin:alert", junk);
  } catch (e) {
    threwAlert = e;
  }
  check("client: junk alerts ignored", !threwAlert && al.page.filter((p) => p[0] === "latchadmin:alert").length === 1, String(threwAlert));
  al.fire("latchadmin:me", { admin: false });
  const gone = al.page.filter((p) => p[0] === "latchadmin:state").pop()[1];
  check("client: a demoted admin loses them", gone.reports.on === false && gone.presets.length === 0);

  // What the server sends can be long: a full player list, a big whitelist.
  const big = client();
  big.fire("latchadmin:me", { admin: true, user: "deniz", perms: ["players.view"], menuKey: "F9", caps: { menu: true } });
  big.binds.f9();
  big.pageAct("ready");
  big.fire("latchadmin:data", { players: Array.from({ length: 128 }, (_, i) => ({ accountId: acc(i), name: "Player with a longer name " + i, discordName: "someone" + i, since: 1, frozen: false, admin: false, protected: false })) });
  big.pageAct("act", { req: 1, op: "lists", args: {} });
  big.fire("latchadmin:result", { req: 1, ok: true, data: { whitelist: { entries: Array.from({ length: 1000 }, (_, i) => ({ accountId: acc(i), name: "Name " + i, note: "", addedBy: "deniz" })) } } });
  check("client: long lists arrive", big.page.filter((p) => p[0] === "latchadmin:state").pop()[1].players.length === 128 && big.page.some((p) => p[0] === "latchadmin:result" && p[1].data.whitelist.entries.length === 1000));

  // No web view at all (another game's client): the game's own notification.
  const k = client(() => ({ Web: undefined }));
  k.fire("latchadmin:notice", { title: "A", text: "B" });
  check("client: no view falls back to Game.notify", k.notes[0] === "A - B");
  k.fire("latchadmin:alert", { kind: "report", id: "r1", title: "New report", text: "help" });
  check("client: an alert too", k.notes[1] === "New report - help");
  // createView throws: nothing escapes
  let threw2 = false;
  try {
    const t = client(() => ({ Web: { createView: () => { throw new Error("no"); } }, Game: {} }));
    t.fire("latchadmin:notice", { title: "A" });
    t.fire("latchadmin:warn", { warnId: "w", title: "t", reason: "r" });
    t.fire("latchadmin:alert", { kind: "report", id: "r", title: "t", text: "x" });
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

  // Local events for other client scripts: only what changed, for this player.
  const l = client();
  const locals = (e) => l.local.filter((x) => x[0] === e).map((x) => x[1]);
  l.fire("latchadmin:self", { noclip: false, godmode: false, invisible: false, speed: 5, frozen: false });
  check("client: no local events without a change", l.local.length === 0, l.local);
  l.fire("latchadmin:self", { noclip: false, godmode: true, invisible: true, speed: 5, frozen: true });
  check("client: local godmode, invisible and frozen", locals("latchadmin:godmode").length === 1 && locals("latchadmin:godmode")[0].on === true && locals("latchadmin:invisible")[0].on === true && locals("latchadmin:frozen")[0].on === true && locals("latchadmin:noclip").length === 0, l.local);
  l.fire("latchadmin:self", { noclip: true, godmode: true, invisible: true, speed: 6 });
  check("client: local noclip, frozen kept when not sent", locals("latchadmin:noclip").length === 1 && locals("latchadmin:noclip")[0].on === true && locals("latchadmin:frozen").length === 1 && locals("latchadmin:godmode").length === 1, l.local);
  l.fire("latchadmin:self", { noclip: false, godmode: false, invisible: true, speed: 6, frozen: false });
  check("client: local off events", locals("latchadmin:noclip").pop().on === false && locals("latchadmin:godmode").pop().on === false && locals("latchadmin:frozen").pop().on === false);
  l.fire("latchadmin:warn", { warnId: "w3", label: "Warning", title: "Warning from x", reason: "be nice", ack: "OK" });
  check("client: local warned", locals("latchadmin:warned")[0] && locals("latchadmin:warned")[0].warnId === "w3" && locals("latchadmin:warned")[0].reason === "be nice", locals("latchadmin:warned"));
  // A listener that throws inside emit breaks nothing.
  let threw4 = false;
  try {
    const f = client((h) => ({ Events: { on: (e, fn) => (h.on[e] = fn), emitServer() {}, emit: () => { throw new Error("listener"); } } }));
    f.fire("latchadmin:self", { noclip: false, godmode: true, invisible: false, speed: 5 });
    threw4 = f.invuln.includes(true) ? false : "godmode not applied";
  } catch (e) {
    threw4 = e;
  }
  check("client: a failing local listener, no throw", !threw4, String(threw4));
}

(async () => {
  try {
    // these keep to themselves (their own script, their own clock), so they run next to the rest
    const beside = [pageNeverLoads(), pageFails(), shipped(), queueHolds()].map((p) => p.catch((e) => out.push("FAIL harness threw: " + (e && e.stack ? e.stack : e))));
    await arcane();
    await scripting();
    await queueTests();
    await reportTests();
    await arcaneStartFails();
    await gateFails();
    await reportQueue();
    await others();
    m2o();
    await clientTests();
    await Promise.all(beside);
  } catch (e) {
    out.push("FAIL harness threw: " + (e && e.stack ? e.stack : e));
  }
  console.log(out.join("\n"));
  process.exit(0);
})();
