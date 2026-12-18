import { useEffect, useState } from 'react'
import { LIMITS, SEASONS, WEATHERS, hasPerm, type PageState } from '../../src/shared/protocol'
import { run } from '../bridge'
import { Counter, Icon, Section, Slider, Spinner, useBusy } from './ui'

const pad = (n: number) => String(n).padStart(2, '0')
const hhmm = (m: number) => `${pad(Math.floor(m / 60) % 24)}:${pad(m % 60)}`

const WEATHER_ICONS: Record<string, string> = {
  Clear: 'sun',
  LightClouds_01: 'cloud-sun',
  Overcast_01: 'cloud',
  Overcast_Windy_01: 'wind',
  LightRain_01: 'cloud-drizzle',
  Rainy: 'cloud-rain',
  Stormy_01: 'cloud-lightning',
  StormyLarge_01: 'cloud-lightning',
  Misty_01: 'cloud-fog',
  SnowLight_01: 'cloud-snow',
  Snow_01: 'snowflake',
}

const PRESETS: Array<{ at: number; label: string; icon: string }> = [
  { at: 6 * 60, label: 'Dawn', icon: 'sunrise' },
  { at: 12 * 60, label: 'Noon', icon: 'sun' },
  { at: 19 * 60, label: 'Dusk', icon: 'sunset' },
  { at: 0, label: 'Midnight', icon: 'moon' },
]

const DAY_END = 24 * 60 - 5

const SEASON_ICONS = ['sprout', 'sun', 'leaf', 'snowflake']

export function ServerTab({ state }: { state: PageState }) {
  const p = state.perms
  const c = state.caps
  const [busy, go] = useBusy()
  const [title, setTitle] = useState('')
  const [text, setText] = useState('')
  const w = state.world
  const worldAt = w && w.hour >= 0 ? w.hour * 60 + Math.max(0, w.minute) : null
  const [at, setAt] = useState(worldAt ?? 12 * 60)
  useEffect(() => {
    if (worldAt !== null) setAt(Math.min(DAY_END, Math.round(worldAt / 5) * 5))
  }, [worldAt])
  const world = hasPerm(p, 'ingame.world')
  const players = state.players.length
  const setTime = (m: number) => go('time', () => run('time', { hour: Math.floor(m / 60), minute: m % 60 }))

  return (
    <div className="stack">
      {hasPerm(p, 'console.write') ? (
        <Section title="Announcement" icon="announce">
          <div className="field">
            <div className="field-head">
              <label htmlFor="a-title">Title</label>
              <Counter value={title.length} max={LIMITS.title} />
            </div>
            <input id="a-title" maxLength={LIMITS.title} value={title} placeholder="Event tonight" onChange={(e) => setTitle(e.target.value)} />
          </div>
          <div className="field">
            <div className="field-head">
              <label htmlFor="a-text">Message</label>
              <Counter value={text.length} max={LIMITS.text} />
            </div>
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
            {busy === 'announce' ? <Spinner /> : <Icon name="send" />}
            {busy === 'announce' ? 'Sending…' : players === 1 ? 'Send to 1 player' : `Send to ${players} players`}
          </button>
        </Section>
      ) : null}
      {world && c.weather ? (
        <Section title="Weather" icon="cloud">
          <div className="weather" role="radiogroup" aria-label="Weather">
            {WEATHERS.map((x) => {
              const on = w?.weather === x.id
              const pending = busy === `weather:${x.id}`
              return (
                <button
                  key={x.id}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  className={on ? 'wx on' : 'wx'}
                  disabled={!!busy && !pending}
                  onClick={() => (on ? undefined : go(`weather:${x.id}`, () => run('weather', { name: x.id })))}
                >
                  {pending ? <Spinner /> : <Icon name={WEATHER_ICONS[x.id] ?? 'cloud'} />}
                  <span>{x.label}</span>
                </button>
              )
            })}
          </div>
        </Section>
      ) : null}
      {world && c.season ? (
        <Section title="Season" icon="leaf">
          <div className="weather seasons" role="radiogroup" aria-label="Season">
            {SEASONS.map((x) => {
              const on = w?.season === x.id
              const pending = busy === `season:${x.id}`
              return (
                <button
                  key={x.id}
                  type="button"
                  role="radio"
                  aria-checked={on}
                  className={on ? 'wx on' : 'wx'}
                  disabled={!!busy && !pending}
                  onClick={() => (on ? undefined : go(`season:${x.id}`, () => run('season', { season: x.id })))}
                >
                  {pending ? <Spinner /> : <Icon name={SEASON_ICONS[x.id] ?? 'leaf'} />}
                  <span>{x.label}</span>
                </button>
              )
            })}
          </div>
        </Section>
      ) : null}
      {world && c.time ? (
        <Section
          title="Time of day"
          icon="clock"
          aside={worldAt !== null ? <span className="hint">Now <span className="mono">{hhmm(worldAt)}</span></span> : undefined}
        >
          <div className="time-readout">
            <span className="big mono">{hhmm(at)}</span>
            <button type="button" className="primary small" disabled={!!busy || at === worldAt} onClick={() => setTime(at)}>
              {busy === 'time' ? <Spinner /> : <Icon name="check" />}
              Set time
            </button>
          </div>
          <Slider
            id="time"
            label="time of day"
            min={0}
            max={DAY_END}
            step={5}
            nudge={30}
            value={at}
            valueText={hhmm(at)}
            onChange={setAt}
            marks={[
              { at: 0, label: '00' },
              { at: 360, label: '06' },
              { at: 720, label: '12' },
              { at: 1080, label: '18' },
              { at: DAY_END, label: '24' },
            ]}
          />
          <div className="presets">
            {PRESETS.map((x) => (
              <button
                key={x.label}
                type="button"
                className={worldAt === x.at ? 'chip on' : 'chip'}
                disabled={!!busy}
                onClick={() => {
                  setAt(x.at)
                  setTime(x.at)
                }}
              >
                <Icon name={x.icon} />
                <span className="chip-text">
                  {x.label}
                  <span className="mono">{hhmm(x.at)}</span>
                </span>
              </button>
            ))}
          </div>
        </Section>
      ) : null}
    </div>
  )
}
