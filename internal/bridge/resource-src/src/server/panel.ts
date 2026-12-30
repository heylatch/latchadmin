// Talking to LatchAdmin over its loopback bridge (protocol v2): a held-open poll for notices, commands and the sync,
// a batched report queue, and calls that need the panel's answer. Address and key come from the environment LatchAdmin
// starts the server with; the key is removed from the environment right away (other resources share the process).
import { log } from './game'

declare const process: { env: Record<string, string | undefined> } | undefined

function fromEnv(): { base: string; key: string } {
  try {
    if (typeof process === 'undefined' || !process.env) return { base: '', key: '' }
    const base = process.env.LATCHADMIN_BRIDGE_URL || ''
    const key = process.env.LATCHADMIN_BRIDGE_TOKEN || ''
    delete process.env.LATCHADMIN_BRIDGE_TOKEN
    return { base: base.replace(/\/+$/, ''), key }
  } catch {
    return { base: '', key: '' }
  }
}
const { base: BASE, key: KEY } = fromEnv()

export const started = !!BASE && !!KEY

// Set once LatchAdmin answers 410: the resource is turned off for this server until its next start. The gate keeps
// the last sync's bans and whitelist until then; nothing is reported or asked any more.
export let off = false
const offListeners: Array<() => void> = []
export function onOff(fn: () => void) {
  offListeners.push(fn)
}
function turnOff() {
  if (off) return
  off = true
  log('The latchadmin resource was turned off in LatchAdmin. Notices and the admin menu stay off until the server starts again; bans and the whitelist from the last sync are still checked.')
  for (const fn of offListeners) {
    try {
      fn()
    } catch {}
  }
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms))
const auth = () => ({ Authorization: `Bearer ${KEY}` })
function timeout(ms: number): AbortSignal | undefined {
  try {
    return AbortSignal.timeout(ms)
  } catch {
    return undefined
  }
}

export interface PollBody {
  notices?: unknown[]
  commands?: unknown[]
  sync?: unknown
}

// poll keeps one request open with the panel; onBody gets each answer. onRecover runs after the panel was out of
// reach (or rejected the key) and answers again, so hello can be sent again (LatchAdmin may have restarted).
export async function pollLoop(rev: () => string, onBody: (body: PollBody) => void, onRecover: () => void) {
  let failures = 0
  let rejected = false
  for (;;) {
    if (off) return
    try {
      const url = `${BASE}/poll?v=2&rev=${encodeURIComponent(rev())}`
      const res = await fetch(url, { headers: auth(), signal: timeout(40000) })
      if (res.status === 410) return turnOff()
      if (res.status === 401) {
        if (!rejected) log("LatchAdmin didn't accept this server's key. Restart the server from LatchAdmin.")
        rejected = true
        await sleep(60000)
        continue
      }
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const body = (await res.json()) as PollBody
      if (failures > 0 || rejected) onRecover()
      failures = 0
      rejected = false
      onBody(body && typeof body === 'object' ? body : {})
    } catch {
      failures++
      await sleep(Math.min(30000, 1000 * 2 ** Math.min(failures, 5)))
    }
  }
}

// --- Reports: batched, retried with backoff, oldest dropped past a cap ---

const MAX_QUEUE = 500
const BATCH = 100
// what one report may weigh; LatchAdmin takes up to 512 KB
export const BATCH_BYTES = 256 * 1024
const queue: unknown[] = []
const sizes: number[] = []
let timer: ReturnType<typeof setTimeout> | null = null
let flushing = false
let reportFailures = 0
// after a 413 the next batches are cut to this many events, until the queue is empty
let splitTo = BATCH
// events at the front of the queue that a request in flight carries: never dropped or replaced meanwhile
let inflight = 0

const enc = typeof TextEncoder === 'function' ? new TextEncoder() : null
const byteSize = (s: string) => (enc ? enc.encode(s).length : s.length * 3)

export function report(event: Record<string, unknown>) {
  if (!started || off) return
  // a players or queue snapshot is the whole list: only the newest one is worth sending
  if (event.type === 'players' || event.type === 'queue')
    for (let i = queue.length - 1; i >= inflight; i--)
      if ((queue[i] as Record<string, unknown>).type === event.type) {
        queue.splice(i, 1)
        sizes.splice(i, 1)
      }
  queue.push(event)
  sizes.push(byteSize(JSON.stringify(event)) + 1)
  if (queue.length > MAX_QUEUE) {
    const drop = Math.min(queue.length - MAX_QUEUE, queue.length - inflight - 1)
    queue.splice(inflight, drop)
    sizes.splice(inflight, drop)
  }
  schedule(250)
}

function schedule(ms: number) {
  if (timer) return
  timer = setTimeout(() => {
    timer = null
    void flush()
  }, ms)
}

// nextBatch takes as many queued events as fit: at most splitTo events and BATCH_BYTES (always at least one).
function nextBatch(): number {
  let n = 0
  let bytes = 16
  while (n < queue.length && n < splitTo && (n === 0 || bytes + sizes[n]! <= BATCH_BYTES)) bytes += sizes[n++]!
  return n
}

async function flush() {
  if (flushing || off) return
  flushing = true
  try {
    while (queue.length && !off) {
      const count = nextBatch()
      const batch = queue.slice(0, count)
      let res: Response
      inflight = count
      try {
        res = await fetch(`${BASE}/report`, {
          method: 'POST',
          headers: { ...auth(), 'Content-Type': 'application/json' },
          body: JSON.stringify({ events: batch }),
          signal: timeout(15000),
        })
      } catch {
        inflight = 0
        reportFailures++
        schedule(Math.min(30000, 1000 * 2 ** Math.min(reportFailures, 5)))
        return
      }
      inflight = 0
      if (res.status === 410) {
        queue.length = 0
        sizes.length = 0
        turnOff()
        return
      }
      // too big for the panel: send it in halves; a single event that's still too big is dropped
      if (res.status === 413) {
        if (count > 1) {
          splitTo = Math.max(1, Math.ceil(count / 2))
          continue
        }
        log('LatchAdmin refused a report as too large; it was dropped.')
        queue.splice(0, 1)
        sizes.splice(0, 1)
        continue
      }
      // the panel didn't take it for a reason a retry fixes (key, rate, outage): try again later
      if (res.status === 401 || res.status === 429 || res.status >= 500) {
        reportFailures++
        schedule(Math.min(30000, 1000 * 2 ** Math.min(reportFailures, 5)))
        return
      }
      // 2xx, or a 4xx a retry can't fix: either way this batch is done
      reportFailures = 0
      queue.splice(0, count)
      sizes.splice(0, count)
      // smaller batches until the queue is through; the next burst starts at full size again
      if (!queue.length) splitTo = BATCH
    }
  } finally {
    flushing = false
  }
}

// --- Calls: the panel decides and answers ---

// Who asks: the admin's game account (from the server's own player object), or a script by the label it gave.
export type Actor = { accountId: string; name: string } | { script: string }
export interface CallResult {
  ok: boolean
  data?: unknown
  error?: string
  code?: string // LatchAdmin's stable name for the error
}

export async function call(op: string, actor: Actor, args: Record<string, unknown>): Promise<CallResult> {
  if (!started) return { ok: false, error: 'This server was not started by LatchAdmin.' }
  if (off) return { ok: false, error: 'The latchadmin resource is turned off in LatchAdmin.' }
  try {
    const res = await fetch(`${BASE}/call`, {
      method: 'POST',
      headers: { ...auth(), 'Content-Type': 'application/json' },
      body: JSON.stringify({ op, actor, args }),
      signal: timeout(10000),
    })
    if (res.status === 410) {
      turnOff()
      return { ok: false, error: 'The latchadmin resource is turned off in LatchAdmin.' }
    }
    if (res.status === 401) return { ok: false, error: "LatchAdmin didn't accept this server's key." }
    if (res.status === 429) return { ok: false, error: 'Too many requests. Try again in a moment.', code: 'rateLimited' }
    if (!res.ok) return { ok: false, error: "LatchAdmin didn't answer. Try again." }
    const body = (await res.json()) as CallResult
    if (!body || typeof body !== 'object') return { ok: false, error: "LatchAdmin didn't answer. Try again." }
    return { ok: body.ok === true, data: body.data, error: typeof body.error === 'string' ? body.error.slice(0, 300) : undefined, code: typeof body.code === 'string' ? body.code.slice(0, 64) : undefined }
  } catch {
    return { ok: false, error: "LatchAdmin didn't answer. Try again." }
  }
}
