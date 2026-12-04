import { useEffect, useRef, useState } from "react"
import { api } from "@/lib/api"

// useJob follows a background job (game update, Foundations install, server install) until it finishes.
//
// `seed` is a job the server reports as running (server.job, already filtered by kind), so a job started elsewhere
// (by the scheduler, or by someone else) shows its progress too. A failed poll is retried; a job the panel no longer
// knows (it restarted mid-way) is reported as `lost`. `onFinish` runs once per finished job.
export function useJob(seed, onFinish) {
  const [job, setJob] = useState(null)
  const [lost, setLost] = useState(false)
  const [retry, setRetry] = useState(0)
  const done = useRef(new Set()) // finished or lost jobs: a stale server.job never brings them back
  const failures = useRef(0)
  const onFinishRef = useRef(onFinish)
  onFinishRef.current = onFinish

  const seedId = seed && !seed.finished ? seed.id : null
  const seedRef = useRef(seed)
  seedRef.current = seed
  useEffect(() => {
    if (!seedId || done.current.has(seedId)) return
    setJob((j) => (j?.id === seedId ? j : seedRef.current))
    setLost(false)
  }, [seedId])

  useEffect(() => {
    if (!job || job.finished) return
    let cancelled = false
    const timer = setTimeout(
      async () => {
        try {
          const next = await api.job(job.id)
          if (cancelled) return
          failures.current = 0
          if (next.finished && !done.current.has(next.id)) {
            done.current.add(next.id)
            onFinishRef.current?.(next)
          }
          setJob(next)
        } catch (err) {
          if (cancelled) return
          if (err.status === 404) {
            done.current.add(job.id)
            setJob(null)
            setLost(true)
            return
          }
          failures.current++
          setRetry((n) => n + 1)
        }
      },
      failures.current ? Math.min(10000, 1000 * 2 ** failures.current) : 1000,
    )
    return () => {
      cancelled = true
      clearTimeout(timer)
    }
  }, [job, retry])

  return {
    job,
    busy: Boolean(job && !job.finished),
    lost,
    start: (j) => {
      setLost(false)
      setJob(j)
    },
  }
}
