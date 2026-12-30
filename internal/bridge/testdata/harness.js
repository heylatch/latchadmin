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
  check("arcane: hello with caps", hello && hello.game === "arcane-mp" && hello.version === "2.2.1" && hello.caps.connecting && hello.caps.menu && hello.caps.freeze && hello.caps.noclip && hello.caps.season, hello);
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
  "setSeason", "kick", "warn", "ban", "unban", "announce", "whitelistAdd", "whitelistRemove", "addGuard", "removeGuard",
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
  check("exports: queries", ex.isAdmin(admin) && !ex.isAdmin(other) && ex.isGodmode(admin) && !ex.isGodmode(other) && ex.isGodmode(1) && ex.isGodmode(ADMIN) && !ex.isFrozen(other) && ex.version() === "2.2.1");
  check("exports: hasPermission", ex.hasPermission(admin, "players.ban") && !ex.hasPermission(admin, "nonsense") && !ex.hasPermission(other, "ingame.self"));
  const ad = ex.adminOf(admin);
  check("exports: adminOf", ad && ad.user === "deniz" && ad.perms.length === all.length && ex.adminOf(other) === null, ad);
  ad.perms.push("x");
  check("exports: adminOf hands out a copy", ex.adminOf(admin).perms.length === all.length);
  const admins = ex.admins();
  check("exports: admins", admins.length === 1 && admins[0].player === admin && admins[0].user === "deniz", admins);
  check("exports: lists", ex.permissions().length === 8 && ex.menuKey() === "F9" && ex.caps().godmode === true && ex.weathers().some((w) => w.id === "Rainy") && ex.seasons().length === 4 && ex.guardable().includes("noclip"));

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
  let limited = 0;
  for (let i = 0; i < 8; i++) if (!(await ex.announce("t" + i, "")).ok) limited++;
  check("script: panel calls limited", limited >= 2 && lp.calls.length - callsBefore < 20, limited);
  s.t.api.resetLimits();
  limited = 0;
  for (let i = 0; i < 40; i++) if (/Too many/.test((await ex.setTime(i % 24, 0)).error || "")) limited++;
  check("script: game actions limited", limited >= 5, limited);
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
      { id: "c5", type: "kick", accountId: NOBODY, reason: "Banned: cheats", by: "owner", source: "panel", ban: { id: "b5", reason: "cheats", hours: 0, until: "" } },
    ],
  });
  check("panel: one kick event", count("kick") === k0 + 1 && last("kick").source === "panel" && last("kick").user === "owner" && last("kick").reason === "afk" && last("kick").by === null && last("kick").player === other, last("kick"));
  check("panel: ban-kick raises ban", count("ban") === b0 + 1 && last("ban").banId === "b5" && last("ban").hours === 0 && last("ban").source === "panel", last("ban"));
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
  await ev.fire("playerConnected", third);
  e = last("adminJoined");
  check("event: adminJoined", e && e.player === third && e.user === "mod" && e.perms.join() === "players.kick" && e.source === "game", e);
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

  // Lost rights drop the menu's tools (with events from the panel), and the panel turned off stops script actions.
  await lp.reply({ notices: [], commands: [], sync: baseSync({ rev: "7e7e7e7e7e7e", admins: [] }) });
  check("sync: lost rights drop the admin's tools, with events", !ex.isNoclip(admin) && !ex.isGodmode(admin) && last("noclip").on === false && last("noclip").source === "panel" && ex.isGodmode(other), last("noclip"));
  await lp.reply({}, 410);
  res = await ex.setGodmode(other, false, "arena");
  check("off: script actions refused", !res.ok && /turned off/.test(res.error) && !ex.isAdmin(admin), res);
  await ev.fire("resourceStop", "latchadmin");
  check("stop: script tools dropped too", other.invulnerable === false);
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
    await arcane();
    await scripting();
    await arcaneStartFails();
    await gateFails();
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
