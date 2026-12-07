// LatchAdmin bridge: shows the panel's announcements and restart warnings on players' screens.
// Installed and updated by LatchAdmin; edits here are overwritten. https://github.com/heylatch/latchadmin
//
// It only listens: it asks the panel (on this machine, address and key from the environment LatchAdmin starts the
// server with) for notices, and passes each one to every connected player. It sends nothing about players back.
"use strict";

const BASE = process.env.LATCHADMIN_BRIDGE_URL || "";
const KEY = process.env.LATCHADMIN_BRIDGE_TOKEN || "";
const EVENT = "latchadmin:notice";
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// list turns what a game hands back (an array, a collection with forEach, or anything iterable) into an array.
function list(all) {
  if (!all) return [];
  if (Array.isArray(all)) return all;
  const out = [];
  if (typeof all.forEach === "function") all.forEach((p) => out.push(p));
  else if (typeof all[Symbol.iterator] === "function") for (const p of all) out.push(p);
  return out;
}

// players finds the connected players; each MafiaHub game keeps them somewhere else. null means this game offers no
// way to list them.
function players() {
  const ways = [
    // Arcane MP
    () => (typeof PlayerManager !== "undefined" && typeof PlayerManager.getAll === "function" ? PlayerManager.getAll() : undefined),
    // Kingdoms Connected
    () => (typeof Player !== "undefined" && Player.all !== undefined ? (typeof Player.all === "function" ? Player.all() : Player.all) : undefined),
    // Mafia 2 Online
    () => (typeof World !== "undefined" && World.players !== undefined ? World.players : undefined),
  ];
  for (const way of ways) {
    try {
      const all = way();
      if (all !== undefined && all !== null) return list(all);
    } catch (e) {}
  }
  return null;
}

// broadcast hands the notice to every player and returns how many got it, or null when the game can't say. The
// notice goes as a JSON string: every game passes strings through as they are.
function broadcast(notice) {
  const payload = JSON.stringify(notice);
  const all = players();
  if (typeof Events !== "undefined" && typeof Events.emitAllClients === "function") {
    try {
      Events.emitAllClients(EVENT, payload);
      return all ? all.length : null;
    } catch (e) {}
  }
  let count = 0;
  for (const player of all || []) {
    try {
      player.emit(EVENT, payload);
      count++;
    } catch (e) {}
  }
  return count;
}

function show(notice) {
  const what = notice.kind === "restart" ? "Restart warning" : "Announcement";
  const count = broadcast(notice);
  if (count === null) console.log(`${what} sent to all players`);
  else console.log(`${what} shown to ${count} player${count === 1 ? "" : "s"}`);
}

async function listen() {
  if (!BASE || !KEY) {
    console.log("Not started by LatchAdmin; in-game notices are off.");
    return;
  }
  let failures = 0;
  for (;;) {
    try {
      // The panel holds this request open until there's a notice (or about 25 seconds pass).
      const res = await fetch(`${BASE}/poll?v=1`, { headers: { Authorization: `Bearer ${KEY}` }, signal: AbortSignal.timeout(40000) });
      if (res.status === 410) {
        console.log("In-game notices were turned off in LatchAdmin. They start again with the server's next start.");
        return;
      }
      if (res.status === 401) {
        console.log("The panel didn't accept this server's key. Restart the server from LatchAdmin.");
        await sleep(60000);
        continue;
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`);
      const body = await res.json();
      failures = 0;
      for (const notice of body.notices || []) show(notice);
    } catch (e) {
      failures++;
      await sleep(Math.min(30000, 1000 * 2 ** Math.min(failures, 5)));
    }
  }
}

listen();
