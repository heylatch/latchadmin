package bridge

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The resource scripts run inside the game, so they're checked here under Node with each game's globals stubbed:
// Arcane MP (PlayerManager.getAll), Kingdoms Connected (Player.all, no Game.notify) and Mafia 2 Online
// (World.players). Skipped when Node isn't installed.
const harness = `
"use strict";
const vm = require("vm");
const fs = require("fs");
const [serverSrc, clientSrc] = [fs.readFileSync(process.argv[2], "utf8"), fs.readFileSync(process.argv[3], "utf8")];
const out = [];
const check = (name, ok) => out.push((ok ? "ok " : "FAIL ") + name);

function server(globals) {
  const logs = [];
  const ctx = vm.createContext(Object.assign({ console: { log: (m) => logs.push(m) }, process: { env: {} }, setTimeout, fetch() {}, AbortSignal }, globals));
  vm.runInContext(serverSrc, ctx);
  logs.length = 0; // drop the "not started by LatchAdmin" line
  return { ctx, logs };
}
const notice = { kind: "restart", label: "Scheduled restart", title: "Soon", seconds: 60 };
const player = (got) => ({ emit: (e, p) => got.push([e, p]) });

// Arcane MP without emitAllClients: per player, as a string.
{
  const got = [];
  const { ctx, logs } = server({ PlayerManager: { getAll: () => [player(got), player(got)] } });
  ctx.show(notice);
  check("arcane per-player", got.length === 2 && typeof got[0][1] === "string" && JSON.parse(got[0][1]).seconds === 60);
  check("arcane log", logs[0] === "Restart warning shown to 2 players");
}
// Kingdoms Connected: emitAllClients preferred, Player.all() counts.
{
  const got = [], all = [];
  const { ctx, logs } = server({ Events: { emitAllClients: (e, p) => all.push([e, p]) }, Player: { all: () => [player(got)] } });
  ctx.show({ kind: "announce", label: "Announcement", title: "Hi" });
  check("kc emitAllClients", all.length === 1 && all[0][0] === "latchadmin:notice" && JSON.parse(all[0][1]).title === "Hi" && got.length === 0);
  check("kc log", logs[0] === "Announcement shown to 1 player");
}
// Mafia 2 Online: World.players is a collection with forEach.
{
  const got = [];
  const coll = { forEach: (f) => [player(got), player(got), player(got)].forEach(f) };
  const { ctx, logs } = server({ World: { players: coll } });
  ctx.show(notice);
  check("m2o forEach", got.length === 3 && logs[0] === "Restart warning shown to 3 players");
}
// emitAllClients that throws falls back to per-player.
{
  const got = [];
  const { ctx } = server({ Events: { emitAllClients: () => { throw new Error("x"); } }, PlayerManager: { getAll: () => [player(got)] } });
  ctx.show(notice);
  check("fallback after throw", got.length === 1);
}
// Only emitAllClients, no way to list players: count unknown.
{
  const all = [];
  const { ctx, logs } = server({ Events: { emitAllClients: (e, p) => all.push(p) } });
  ctx.show(notice);
  check("unknown count", all.length === 1 && logs[0] === "Restart warning sent to all players");
}
// Nothing at all: no throw, zero players.
{
  const { ctx, logs } = server({});
  ctx.show(notice);
  check("bare", logs[0] === "Restart warning shown to 0 players");
}

function client(globals) {
  const handlers = {}, shown = [];
  const ctx = vm.createContext(Object.assign({
    console: { log() {} },
    Events: { on: (e, f) => { handlers[e] = f; } },
  }, globals(shown)));
  vm.runInContext(clientSrc, ctx);
  return { fire: (p) => handlers["latchadmin:notice"](p), shown };
}
const web = (shown) => ({ Web: { createView: () => 1, on: (v, e, f) => { if (e === "ui:ready") f(); }, showView() {}, hideView() {}, emit: (v, e, p) => shown.push(p) } });
// String and object payloads both reach the view as objects; junk is dropped.
{
  const c = client(web);
  c.fire(JSON.stringify(notice));
  c.fire(notice);
  c.fire("not json");
  c.fire(42);
  check("client payloads", c.shown.length === 2 && c.shown.every((n) => n.seconds === 60));
}
// No web view and no Game.notify (Kingdoms Connected without a view): nothing throws.
{
  let threw = false;
  const c = client(() => ({ Web: { createView: () => { throw new Error("no"); } } }));
  try { c.fire(JSON.stringify(notice)); } catch (e) { threw = true; }
  check("client no view no notify", !threw);
}
// No web view but Game.notify: the game's own notification is used.
{
  const notes = [];
  const c = client(() => ({ Web: { createView: () => -1 }, Game: { notify: (t) => notes.push(t) } }));
  c.fire(JSON.stringify({ title: "A", text: "B" }));
  check("client Game.notify", notes[0] === "A - B");
}
console.log(out.join("\n"));
`

func TestResourceScripts(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	for _, f := range []string{"server.js", "client.js"} {
		raw, err := files.ReadFile("resource/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := filepath.Join(dir, "harness.js")
	if err := os.WriteFile(h, []byte(harness), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, h, filepath.Join(dir, "server.js"), filepath.Join(dir, "client.js")).CombinedOutput()
	if err != nil {
		t.Fatalf("node: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "FAIL") || !strings.Contains(string(out), "ok ") {
		t.Fatalf("resource scripts:\n%s", out)
	}
}
