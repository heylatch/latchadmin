import { useCallback, useEffect, useRef, useState } from "react"

// useApi loads data and reloads it on demand or every `poll` ms (while the tab is visible). With `enabled: false`
// nothing is loaded (and `loading` is false) until it turns true. A failed reload keeps the last data next to the
// error; `updatedAt` is when that data arrived.
export function useApi(fn, deps = [], { poll, enabled = true } = {}) {
  const [state, setState] = useState({ data: undefined, error: null, loading: enabled, updatedAt: 0 })
  const fnRef = useRef(fn)
  fnRef.current = fn
  const [nonce, setNonce] = useState(0)
  const key = JSON.stringify(deps)

  useEffect(() => {
    if (!enabled) {
      setState((s) => (s.loading ? { ...s, loading: false } : s))
      return
    }
    let cancelled = false
    setState((s) => (s.data === undefined && !s.loading ? { ...s, loading: true } : s))
    fnRef
      .current()
      .then((data) => !cancelled && setState({ data, error: null, loading: false, updatedAt: Date.now() }))
      .catch((error) => !cancelled && setState((s) => ({ ...s, error, loading: false })))
    return () => {
      cancelled = true
    }
  }, [key, nonce, enabled])

  useEffect(() => {
    if (!poll || !enabled) return
    const t = setInterval(() => document.visibilityState === "visible" && setNonce((n) => n + 1), poll)
    return () => clearInterval(t)
  }, [poll, enabled])

  const reload = useCallback(() => setNonce((n) => n + 1), [])
  // Right after `enabled` turns true, the first load hasn't started yet: that's loading too.
  const loading = enabled && (state.loading || (state.data === undefined && !state.error))
  return { ...state, loading, reload, setData: (data) => setState((s) => ({ ...s, data, updatedAt: Date.now() })) }
}

// useAction wraps a mutation with a pending flag.
export function useAction(fn) {
  const [pending, setPending] = useState(false)
  const fnRef = useRef(fn)
  fnRef.current = fn
  const run = useCallback(async (...args) => {
    setPending(true)
    try {
      return await fnRef.current(...args)
    } finally {
      setPending(false)
    }
  }, [])
  return [run, pending]
}
