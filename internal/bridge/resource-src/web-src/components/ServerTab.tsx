import { useEffect, useState } from 'react'
import { LIMITS, WEATHERS, hasPerm, type PageState } from '../../src/shared/protocol'
import { run } from '../bridge'
import { Section, useBusy } from './ui'

const pad = (n: number) => String(n).padStart(2, '0')

export function ServerTab({ state }: { state: PageState }) {
  const p = state.perms
  const c = state.caps
  const [busy, go] = useBusy()
  const [title, setTitle] = useState('')
  const [text, setText] = useState('')
  const w = state.world
  const [weather, setWeather] = useState(w?.weather && WEATHERS.some((x) => x.id === w.weather) ? w.weather : 'Clear')
  const [hour, setHour] = useState(w && w.hour >= 0 ? w.hour : 12)
  const [minute, setMinute] = useState(w && w.minute >= 0 ? w.minute : 0)
  useEffect(() => {
    if (w?.weather && WEATHERS.some((x) => x.id === w.weather)) setWeather(w.weather)
  }, [w?.weather])
  const current = w ? WEATHERS.find((x) => x.id === w.weather)?.label ?? w.weather : ''
  const world = hasPerm(p, 'ingame.world')
  const validTime = Number.isInteger(hour) && hour >= 0 && hour <= 23 && Number.isInteger(minute) && minute >= 0 && minute <= 59

  return (
    <>
      {hasPerm(p, 'console.write') ? (
        <Section title="Announcement">
          <div className="field">
            <label htmlFor="a-title">Title</label>
            <input id="a-title" maxLength={LIMITS.title} value={title} placeholder="Event tonight" onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div className="field">
            <label htmlFor="a-text">Message</label>
            <textarea id="a-text" rows={3} maxLength={LIMITS.text} value={text} placeholder="Shown at the top of every player's screen" onChange={(e) => setText(e.target.value)} />
          </div>
          <button
            type="button"
            className="primary wide"
            disabled={!!busy || (!title.trim() && !text.trim())}
            onClick={() =>
              go('announce', async () => {
                const r = await run('announce', { title: title.trim(), text: text.trim() })
                if (r.ok) {
                  setTitle('')
                  setText('')
                }
              })
            }
          >
            {busy === 'announce' ? 'Sending…' : 'Send to everyone'}
          </button>
        </Section>
      ) : null}
      {world && c.weather ? (
        <Section title="Weather" aside={current ? <span className="hint">Now: {current}</span> : undefined}>
          <div className="row">
            <div className="field">
              <label htmlFor="weather">Weather</label>
              <select id="weather" value={weather} onChange={(e) => setWeather(e.target.value)}>
                {WEATHERS.map((x) => (
                  <option key={x.id} value={x.id}>
                    {x.label}
                  </option>
                ))}
              </select>
            </div>
            <button type="button" className="fit" disabled={!!busy} onClick={() => go('weather', () => run('weather', { name: weather }))}>
              Apply
            </button>
          </div>
        </Section>
      ) : null}
      {world && c.time ? (
        <Section title="Time of day" aside={w && w.hour >= 0 ? <span className="hint mono">Now: {`${pad(w.hour)}:${pad(Math.max(0, w.minute))}`}</span> : undefined}>
          <div className="row">
            <div className="field">
              <label htmlFor="hour">Hour</label>
              <input id="hour" type="number" min={0} max={23} value={hour} onChange={(e) => setHour(Math.trunc(Number(e.target.value)))} />
            </div>
            <div className="field">
              <label htmlFor="minute">Minute</label>
              <input id="minute" type="number" min={0} max={59} value={minute} onChange={(e) => setMinute(Math.trunc(Number(e.target.value)))} />
            </div>
            <button type="button" className="fit" disabled={!!busy || !validTime} onClick={() => go('time', () => run('time', { hour, minute }))}>
              Set
            </button>
          </div>
          <div className="presets">
            {[
              [7, 0, 'Morning'],
              [12, 0, 'Noon'],
              [18, 30, 'Evening'],
              [23, 0, 'Night'],
            ].map(([h, m, label]) => (
              <button
                key={label as string}
                type="button"
                className="small"
                disabled={!!busy}
                onClick={() => {
                  setHour(h as number)
                  setMinute(m as number)
                  go('time', () => run('time', { hour: h, minute: m }))
                }}
              >
                {label}
              </button>
            ))}
          </div>
        </Section>
      ) : null}
    </>
  )
}
