// A connecting player (Arcane MP's PendingConnection), read and answered without ever throwing.
import { str, type Loose } from './game'

export interface Who {
  accountId: string
  name: string
  discordName: string
  steamId: string
  discordId: string
  hardwareId: string
}

export function who(c: Loose): Who {
  return {
    accountId: str(c, 'accountId', 64).trim().toLowerCase(),
    name: str(c, 'nickname', 64),
    discordName: str(c, 'discordName', 64),
    steamId: str(c, 'steamId', 128),
    discordId: str(c, 'discordId', 128),
    hardwareId: str(c, 'hardwareId', 256),
  }
}

// fit cuts a text to what the game shows: 512 bytes for a rejection, 256 for a status line.
function fit(text: string, bytes: number): string {
  let t = text
  try {
    const enc = new TextEncoder()
    while (enc.encode(t).length > bytes) t = t.slice(0, -8)
    return t
  } catch {
    return text.slice(0, Math.floor(bytes / 3))
  }
}

// pending is false once the player was let in, turned away or gave up. A game that doesn't say counts as still
// waiting; a handle that fails counts as `failed` says.
export function pending(c: Loose, failed = true): boolean {
  try {
    return typeof c.isPending === 'function' ? c.isPending() !== false : true
  } catch {
    return failed
  }
}

// Connections the game wouldn't take a rejection for. The gate throws for them when its handler ends, which turns
// the player away too.
const stuck = new WeakSet<object>()

// reject turns the player away; without a reason the game shows its own text. A rejection must never be lost: when the
// game doesn't take the reason, it's tried again without one, and when that fails too the connection is remembered.
export function reject(c: Loose, reason?: string) {
  try {
    if (reason === undefined) c.reject()
    else c.reject(fit(reason, 500))
    return
  } catch {}
  if (reason !== undefined) {
    try {
      c.reject()
      return
    } catch {}
  }
  try {
    stuck.add(c)
  } catch {}
}

// unrejected: reject() was called for this connection and the game took neither try.
export function unrejected(c: Loose): boolean {
  try {
    return stuck.has(c)
  } catch {
    return false
  }
}

export function update(c: Loose, text: string) {
  try {
    c.update(fit(text, 250))
  } catch {}
}
