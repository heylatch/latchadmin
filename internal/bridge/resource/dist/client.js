(() => {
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
  var PAGE = {
    state: "latchadmin:state",
    // PageState
    notice: "latchadmin:notice",
    warn: "latchadmin:warn",
    alert: "latchadmin:alert",
    result: "latchadmin:result",
    toast: "latchadmin:toast",
    action: "latchadmin:page"
    // page -> client: { action, payload }
  };
  var CLIENT_EVENTS = {
    godmode: "latchadmin:godmode",
    noclip: "latchadmin:noclip",
    invisible: "latchadmin:invisible",
    frozen: "latchadmin:frozen",
    warned: "latchadmin:warned"
  };
  var SPEED_LEVELS = 10;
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

  // src/client/main.ts
  var G = globalThis;
  var PAGE_URL = `fw://resources/${RESOURCE}/web/index.html`;
  var NO_CAPS = {
    connecting: false,
    kick: false,
    teleport: false,
    godmode: false,
    noclip: false,
    freeze: false,
    invisible: false,
    heal: false,
    revive: false,
    weather: false,
    time: false,
    season: false,
    waypoint: false,
    menu: false
  };
  var log = (text) => {
    try {
      console.log(`[${RESOURCE}] ${text}`);
    } catch {
    }
  };
  function step(name, work) {
    try {
      work();
    } catch (error) {
      log(`${name} failed: ${String(error)}`);
    }
  }
  var fn = (obj, method) => {
    try {
      return !!obj && typeof obj[method] === "function";
    } catch {
      return false;
    }
  };
  var fromServer = (raw) => parse(raw, FROM_SERVER_MAX);
  var toServer = (event, payload) => step("send", () => G.Events.emitServer(event, JSON.stringify(payload)));
  function local(event, payload) {
    try {
      if (!fn(G.Events, "emit")) return;
      const r = G.Events.emit(event, payload);
      if (r && typeof r.then === "function") r.then(void 0, (error) => log(`A listener of ${event} failed: ${String(error)}`));
    } catch (error) {
      log(`A listener of ${event} failed: ${String(error)}`);
    }
  }
  var clientCaps = {
    view: fn(G.Web, "createView"),
    noclip: fn(G.LocalPlayer, "getPosition") && fn(G.LocalPlayer, "setPosition") && fn(G.LocalPlayer, "setCollision") && fn(G.Key, "isDown"),
    waypoint: fn(G.Blips, "waypoint")
  };
  var me = { admin: false };
  var open = false;
  var myAccount = "";
  var state = {
    open: false,
    user: "",
    perms: [],
    caps: NO_CAPS,
    client: clientCaps,
    keys: { menu: "F10", close: "Esc" },
    players: [],
    self: { noclip: false, godmode: false, invisible: false, speed: Math.ceil(SPEED_LEVELS / 2) },
    world: null,
    reports: { on: false, command: "report" },
    presets: [],
    me: ""
  };
  var cards = /* @__PURE__ */ new Map();
  var drawn = /* @__PURE__ */ new Set();
  var view = -1;
  var pageReady = false;
  var backlog = [];
  var warnBacklog = [];
  var PAGE_WAIT_MS = 15e3;
  var MENU_WAIT_MS = 5e3;
  var CONTENT = [PAGE.notice, PAGE.warn, PAGE.alert, PAGE.toast];
  var contentSent = 0;
  function ensureView() {
    if (view >= 0) return true;
    if (view === -2 || !clientCaps.view) return false;
    try {
      view = G.Web.createView(PAGE_URL, { visible: false, focus: false, zIndex: 900 });
    } catch (error) {
      log(`Can't open the page: ${String(error)}`);
      view = -2;
      return false;
    }
    if (typeof view !== "number" || view < 0) {
      view = -2;
      return false;
    }
    pageReady = false;
    step("page events", () => G.Web.on(view, PAGE.action, (raw) => step("page action", () => onPage(parse(raw)))));
    return true;
  }
  function showView() {
    if (ensureView()) step("show view", () => G.Web.showView(view));
  }
  function toPage(event, payload) {
    if (!ensureView()) return;
    if (!pageReady) {
      if (event === PAGE.warn) {
        warnBacklog.push(payload);
        if (warnBacklog.length > 20) warnBacklog.shift();
        return;
      }
      backlog.push([event, payload]);
      if (backlog.length > 20) backlog.shift();
      return;
    }
    step("page emit", () => {
      G.Web.emit(view, event, payload);
      if (CONTENT.includes(event)) contentSent++;
    });
  }
  var notify = (text) => step("notify", () => fn(G.Game, "notify") && G.Game.notify(text));
  var push = () => {
    state.open = open;
    if (view >= 0) toPage(PAGE.state, state);
  };
  var locked = false;
  var menuRelease = null;
  function updateFocus() {
    const want = view >= 0 && (open && pageReady || drawn.size > 0);
    if (want === locked) return;
    locked = want;
    if (view >= 0) step("focus", () => G.Web.focusView(view, want));
    step("controls", () => G.Game.lockControls(want));
    if (menuRelease) clearTimeout(menuRelease);
    menuRelease = null;
    if (want) step("pause menu", () => fn(G.Game, "setPauseMenuEnabled") && G.Game.setPauseMenuEnabled(false));
    else
      menuRelease = setTimeout(() => {
        menuRelease = null;
        step("pause menu", () => fn(G.Game, "setPauseMenuEnabled") && G.Game.setPauseMenuEnabled(true));
      }, 400);
  }
  var OPEN_REQ = -1;
  var SPEED_REQ = -2;
  var CLOSE_REQ = -3;
  var pageReqs = /* @__PURE__ */ new Set();
  function act(op, args, id) {
    toServer(NET.act, { req: id, op, args });
  }
  function pageAct(op, args, id) {
    pageReqs.add(id);
    if (pageReqs.size > 200) pageReqs.delete(pageReqs.values().next().value);
    act(op, args, id);
  }
  var CANT_OPEN = "[LatchAdmin] The admin menu could not be opened.";
  var menuWait = null;
  function openMenu() {
    if (!me.admin || open) return;
    if (!ensureView()) return notify(CANT_OPEN);
    open = true;
    showView();
    updateFocus();
    push();
    act("open", void 0, OPEN_REQ);
    if (pageReady) return;
    if (menuWait) clearTimeout(menuWait);
    menuWait = setTimeout(
      () => step("menu wait", () => {
        menuWait = null;
        if (!open || pageReady) return;
        closeMenu();
        notify(CANT_OPEN);
      }),
      MENU_WAIT_MS
    );
  }
  function closeMenu() {
    if (!open) return;
    open = false;
    if (menuWait) clearTimeout(menuWait);
    menuWait = null;
    updateFocus();
    push();
    act("close", void 0, CLOSE_REQ);
    if (!pageReady && view >= 0 && cards.size === 0 && !backlog.some(([event]) => CONTENT.includes(event))) step("hide view", () => G.Web.hideView(view));
  }
  var toggledAt = 0;
  function toggle() {
    const now = Date.now();
    if (now - toggledAt < 300) return;
    toggledAt = now;
    if (open) closeMenu();
    else openMenu();
  }
  var boundKey = "";
  function bindMenuKey(key) {
    const k = key.toLowerCase();
    if (k === boundKey || !fn(G.Key, "bind")) return;
    if (boundKey) step("unbind", () => G.Key.unbind(boundKey, "down", onMenuKey));
    boundKey = k;
    step("bind", () => G.Key.bind(k, "down", onMenuKey));
    let label = key.toUpperCase();
    try {
      label = G.Key.getLabel(k) || label;
    } catch {
    }
    state.keys.menu = label;
  }
  function onMenuKey() {
    if (me.admin) toggle();
  }
  function onPage(msg) {
    if (!msg || typeof msg.action !== "string") return;
    const p = msg.payload && typeof msg.payload === "object" ? msg.payload : {};
    switch (msg.action) {
      case "ready": {
        pageReady = true;
        const queued = backlog.splice(0);
        const warns = warnBacklog.splice(0);
        push();
        for (const [event, payload] of queued) toPage(event, payload);
        for (const card of warns) toPage(PAGE.warn, card);
        return updateFocus();
      }
      case "cardShown": {
        const warnId = typeof p.warnId === "string" ? p.warnId : "";
        if (!cards.has(warnId) || drawn.has(warnId)) return;
        drawn.add(warnId);
        return updateFocus();
      }
      case "idle":
        if (typeof p.seen === "number" && p.seen < contentSent) return;
        if (!open && cards.size === 0 && view >= 0) step("hide view", () => G.Web.hideView(view));
        return;
      case "crashed": {
        const part = typeof p.part === "string" ? p.part : "page";
        log(`The page failed to draw (${part}): ${String(p.error ?? "").slice(0, 200)}`);
        if (part === "cards" || part === "page") {
          for (const text of cards.values()) notify(text);
          cards.clear();
          drawn.clear();
        }
        if (part === "menu" || part === "page") {
          const was = open;
          closeMenu();
          if (was) notify("[LatchAdmin] The admin menu hit an error and was closed.");
        }
        updateFocus();
        if (part !== "page") return;
        if (view >= 0) step("hide view", () => G.Web.hideView(view));
        view = -2;
        return;
      }
      case "close":
        if (Date.now() - toggledAt < 300) return;
        toggledAt = Date.now();
        return closeMenu();
      case "act": {
        if (!open || typeof p.op !== "string" || typeof p.req !== "number" || p.req < 1) return;
        const args = p.args && typeof p.args === "object" ? p.args : {};
        if (p.op === "waypoint") {
          let wp = null;
          try {
            wp = clientCaps.waypoint ? G.Blips.waypoint() : null;
          } catch {
          }
          if (!wp) return toPage(PAGE.result, { req: p.req, ok: false, error: "Place a waypoint on the map first." });
          return pageAct("waypoint", { x: wp.x, y: wp.y, z: wp.z, target: wp.target ?? null }, p.req);
        }
        return pageAct(p.op, args, p.req);
      }
      case "warnAck": {
        const warnId = typeof p.warnId === "string" ? p.warnId : "";
        drawn.delete(warnId);
        if (!cards.delete(warnId)) return;
        toServer(NET.warnSeen, { warnId });
        return updateFocus();
      }
    }
  }
  var SPEEDS = [300, 600, 1e3, 1600, 2400, 3400, 4600, 6200, 8500, 12e3];
  var TICK_MS = 15;
  var TELEPORTED_CM = 1500;
  var flying = false;
  var pos = null;
  var lastTick = 0;
  var flight = null;
  var landing = null;
  var landingOn = false;
  var down = (key) => {
    try {
      return !!G.Key.isDown(key);
    } catch {
      return false;
    }
  };
  function applyProtection() {
    const on = state.self.godmode || flying || landingOn;
    step("invulnerable", () => fn(G.LocalPlayer?.stateInfo, "setInvulnerableToDamage") && G.LocalPlayer.stateInfo.setInvulnerableToDamage(on));
  }
  function view3() {
    try {
      const r = G.Camera.capture()?.rotation;
      if (r && Number.isFinite(r.yaw)) return { yaw: Number(r.yaw), pitch: Number(r.pitch) || 0 };
    } catch {
    }
    try {
      const r = G.LocalPlayer.getControlRotation();
      return { yaw: Number(r?.yaw) || 0, pitch: Number(r?.pitch) || 0 };
    } catch {
    }
    return { yaw: 0, pitch: 0 };
  }
  function controlsLocked() {
    try {
      return !!G.Game.areControlsLocked();
    } catch {
      return locked;
    }
  }
  function tick() {
    if (!flying || !pos) return;
    try {
      const now = Date.now();
      const dt = lastTick ? Math.min(0.05, (now - lastTick) / 1e3) : TICK_MS / 1e3;
      lastTick = now;
      const actual = G.LocalPlayer.getPosition();
      if (actual && Math.hypot(actual.x - pos.x, actual.y - pos.y, actual.z - pos.z) > TELEPORTED_CM) {
        pos = { x: actual.x, y: actual.y, z: actual.z };
        return;
      }
      let x = 0;
      let y = 0;
      let z = 0;
      if (!controlsLocked()) {
        const { yaw, pitch } = view3();
        const cy = Math.cos(yaw * Math.PI / 180);
        const sy = Math.sin(yaw * Math.PI / 180);
        const cp = Math.cos(pitch * Math.PI / 180);
        const sp = Math.sin(pitch * Math.PI / 180);
        if (down("w")) x += cy * cp, y += sy * cp, z += sp;
        if (down("s")) x -= cy * cp, y -= sy * cp, z -= sp;
        if (down("d")) x -= sy, y += cy;
        if (down("a")) x += sy, y -= cy;
        if (down("space")) z += 1;
        if (down("ctrl")) z -= 1;
      }
      const len = Math.hypot(x, y, z);
      if (len > 0) {
        const level = Math.max(1, Math.min(SPEED_LEVELS, state.self.speed));
        const boost = down("shift") ? 3 : down("alt") ? 0.3 : 1;
        const d = SPEEDS[level - 1] * boost * dt / len;
        pos.x += x * d;
        pos.y += y * d;
        pos.z += z * d;
      }
      if (fn(G.LocalPlayer, "clearVelocity")) G.LocalPlayer.clearVelocity();
      G.LocalPlayer.setPosition(pos.x, pos.y, pos.z);
    } catch (error) {
      log(`noclip tick failed: ${String(error)}`);
      stopFlight(true);
    }
  }
  function startFlight() {
    if (flying || !clientCaps.noclip) return;
    let p = null;
    try {
      p = G.LocalPlayer.getPosition();
    } catch {
    }
    if (!p) return;
    if (landing) clearInterval(landing);
    landing = null;
    landingOn = false;
    pos = { x: p.x, y: p.y, z: p.z };
    lastTick = 0;
    flying = true;
    step("collision", () => G.LocalPlayer.setCollision(false));
    step("gravity", () => fn(G.LocalPlayer, "suspendGravity") && G.LocalPlayer.suspendGravity());
    applyProtection();
    if (flight) clearInterval(flight);
    flight = setInterval(tick, TICK_MS);
  }
  function stopFlight(land) {
    const was = flying;
    flying = false;
    pos = null;
    if (flight) clearInterval(flight);
    flight = null;
    if (was) {
      step("gravity", () => fn(G.LocalPlayer, "restoreGravity") && G.LocalPlayer.restoreGravity());
      step("fall", () => fn(G.LocalPlayer, "resetFall") && G.LocalPlayer.resetFall());
    }
    step("collision", () => fn(G.LocalPlayer, "setCollision") && G.LocalPlayer.setCollision(true));
    if (!was || !land) return applyProtection();
    landingOn = true;
    applyProtection();
    let lastZ = null;
    let still = 0;
    let elapsed = 0;
    if (landing) clearInterval(landing);
    landing = setInterval(() => {
      elapsed += 100;
      let z;
      try {
        z = G.LocalPlayer.getPosition()?.z;
      } catch {
      }
      if (z !== void 0) {
        still = lastZ !== null && Math.abs(z - lastZ) < 2 ? still + 1 : 0;
        lastZ = z;
      }
      if (still >= 5 || elapsed >= 1e4) {
        if (landing) clearInterval(landing);
        landing = null;
        landingOn = false;
        applyProtection();
      }
    }, 100);
  }
  var speedTimer = null;
  function wheel(delta) {
    if (!flying || controlsLocked()) return;
    const next = Math.max(1, Math.min(SPEED_LEVELS, state.self.speed + delta));
    if (next === state.self.speed) return;
    state.self.speed = next;
    push();
    toPage(PAGE.toast, { tone: "info", text: `Noclip speed ${next}/${SPEED_LEVELS}` });
    if (view >= 0) showView();
    if (speedTimer) clearTimeout(speedTimer);
    speedTimer = setTimeout(() => {
      speedTimer = null;
      act("speed", { speed: state.self.speed }, SPEED_REQ);
    }, 400);
  }
  var frozenNow = false;
  function applySelf(s) {
    const before = state.self;
    const { frozen, ...rest } = s;
    state.self = { ...state.self, ...rest };
    if (s.noclip && !flying) startFlight();
    else if (!s.noclip && flying) stopFlight(true);
    if (before.godmode !== state.self.godmode) applyProtection();
    push();
    for (const k of ["godmode", "noclip", "invisible"]) if (before[k] !== state.self[k]) local(CLIENT_EVENTS[k], { on: state.self[k] });
    if (typeof frozen === "boolean" && frozen !== frozenNow) {
      frozenNow = frozen;
      local(CLIENT_EVENTS.frozen, { on: frozen });
    }
  }
  function notice(raw) {
    const n = fromServer(raw);
    if (!n || typeof n !== "object") return;
    if (!ensureView()) {
      notify(String(n.title || "") + (n.text ? " - " + n.text : ""));
      return;
    }
    showView();
    toPage(PAGE.notice, n);
  }
  function alert(raw) {
    const a = fromServer(raw);
    if (!a || typeof a !== "object") return;
    const card = { kind: String(a.kind ?? ""), id: String(a.id ?? ""), title: String(a.title ?? ""), text: String(a.text ?? "") };
    if (!card.title && !card.text) return;
    if (!ensureView()) {
      notify(card.title + (card.text ? " - " + card.text : ""));
      return;
    }
    showView();
    toPage(PAGE.alert, card);
  }
  function warn(raw) {
    const c = fromServer(raw);
    if (!c || typeof c.warnId !== "string" || !c.warnId) return;
    local(CLIENT_EVENTS.warned, { warnId: c.warnId, title: String(c.title ?? ""), reason: String(c.reason ?? "") });
    const line = `${String(c.title ?? "")}: ${String(c.reason ?? "")}`;
    if (!ensureView()) {
      notify(line);
      return;
    }
    cards.set(c.warnId, line);
    showView();
    toPage(PAGE.warn, c);
    if (!pageReady)
      setTimeout(
        () => step("warn fallback", () => {
          if (pageReady || !cards.has(c.warnId)) return;
          notify(line);
        }),
        PAGE_WAIT_MS
      );
  }
  function onMe(raw) {
    const m = fromServer(raw);
    if (!m || typeof m !== "object") return;
    me = m;
    if (!m.admin) {
      closeMenu();
      state.user = "";
      state.perms = [];
      state.caps = NO_CAPS;
      state.reports = { on: false, command: "report" };
      state.presets = [];
      if (flying) stopFlight(true);
      return push();
    }
    state.user = typeof m.user === "string" ? m.user : "";
    state.perms = Array.isArray(m.perms) ? m.perms : [];
    state.caps = { ...NO_CAPS, ...m.caps ?? {} };
    state.reports = m.reports && typeof m.reports === "object" ? m.reports : { on: false, command: "report" };
    state.presets = Array.isArray(m.presets) ? m.presets : [];
    bindMenuKey(typeof m.menuKey === "string" && m.menuKey ? m.menuKey : "F10");
    push();
  }
  function onData(raw) {
    const d = fromServer(raw);
    if (!d || typeof d !== "object") return;
    if (Array.isArray(d.players)) state.players = d.players;
    if (d.world !== void 0) state.world = d.world;
    if (d.self) return applySelf(d.self);
    push();
  }
  function onResult(raw) {
    const r = fromServer(raw);
    if (!r || typeof r.req !== "number") return;
    if (r.req === OPEN_REQ) return r.ok ? onData(r.data) : toPage(PAGE.toast, { tone: "error", text: r.error || "The menu couldn't load." });
    if (r.req === SPEED_REQ || r.req === CLOSE_REQ) return;
    if (r.req === 0) {
      if (view >= 0 || ensureView()) {
        showView();
        toPage(PAGE.toast, { tone: r.ok ? "success" : "error", text: String(r.message || r.error || "") });
      } else notify(String(r.message || r.error || ""));
      return;
    }
    if (r.req < 0 || !pageReqs.delete(r.req)) return;
    const data = r.data;
    if (r.ok && data && typeof data === "object" && data.world) state.world = data.world;
    toPage(PAGE.result, r);
  }
  function main() {
    try {
      myAccount = String(G.LocalPlayer?.accountId ?? "");
    } catch {
    }
    state.me = myAccount;
    const on = (event, handler) => step(
      `listen ${event}`,
      () => G.Events.on(event, (raw) => {
        try {
          handler(raw);
        } catch (error) {
          log(`${event} failed: ${String(error)}`);
        }
      })
    );
    on(NET.notice, notice);
    on(NET.warn, warn);
    on(NET.alert, alert);
    on(NET.me, onMe);
    on(NET.data, onData);
    on(NET.result, onResult);
    on(NET.self, (raw) => {
      const s = parse(raw);
      if (s && typeof s === "object") applySelf(s);
    });
    if (fn(G.Key, "bind")) {
      step("wheel", () => G.Key.bind("wheelup", "down", () => step("wheel", () => wheel(1))));
      step("wheel", () => G.Key.bind("wheeldown", "down", () => step("wheel", () => wheel(-1))));
    }
    step(
      "resourceStop",
      () => G.Events.on("resourceStop", (name) => {
        if (name && name !== RESOURCE) return;
        if (flying) stopFlight(false);
        landingOn = false;
        if (landing) clearInterval(landing);
        if (state.self.godmode) {
          state.self.godmode = false;
          applyProtection();
        }
        open = false;
        if (menuWait) clearTimeout(menuWait);
        cards.clear();
        drawn.clear();
        updateFocus();
        if (menuRelease) clearTimeout(menuRelease);
        step("pause menu", () => fn(G.Game, "setPauseMenuEnabled") && G.Game.setPauseMenuEnabled(true));
      })
    );
    toServer(NET.hello, { caps: clientCaps });
  }
  try {
    main();
  } catch (error) {
    log(`start failed: ${String(error)}`);
  }
})();
