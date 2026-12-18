import { useEffect, useRef, useState } from 'react'
import { SPEED_LEVELS, type PageState } from '../../src/shared/protocol'
import { run } from '../bridge'
import { Section, Switch, useBusy } from './ui'

export function MeTab({ state }: { state: PageState }) {
  const c = state.caps
  const s = state.self
  const [busy, go] = useBusy()
  const set = (key: string, op: string, args: Record<string, unknown> = {}) => go(key, () => run(op, args))
  const noclip = c.noclip && state.client.noclip
  const waypoint = c.waypoint && state.client.waypoint
  // the slider moves at once; the server hears the value once it rests for a moment
  const [speed, setSpeed] = useState(s.speed)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => setSpeed(s.speed), [s.speed])
  useEffect(() => () => clearTimeout(timer.current), [])
  const changeSpeed = (v: number) => {
    setSpeed(v)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => void run('speed', { speed: v }), 250)
  }
  return (
    <>
      <Section title="Movement and safety">
        {noclip ? (
          <>
            <Switch label="Noclip" hint="Fly through walls. Close the menu to move." checked={s.noclip} disabled={busy === 'noclip'} onChange={(on) => set('noclip', 'noclip', { on })} />
            <div className={s.noclip ? 'speed' : 'speed disabled'}>
              <label htmlFor="speed">
                Speed <span className="mono">{speed}</span>/{SPEED_LEVELS}
              </label>
              <input
                id="speed"
                type="range"
                min={1}
                max={SPEED_LEVELS}
                step={1}
                value={speed}
                onChange={(e) => changeSpeed(Number(e.target.value))}
              />
            </div>
          </>
        ) : null}
        {c.godmode ? <Switch label="Godmode" hint="You take no damage." checked={s.godmode} disabled={busy === 'godmode'} onChange={(on) => set('godmode', 'godmode', { on })} /> : null}
        {c.invisible ? (
          <Switch label="Invisible" hint="Other players can't see you." checked={s.invisible} disabled={busy === 'invisible'} onChange={(on) => set('invisible', 'invisible', { on })} />
        ) : null}
      </Section>
      {c.heal || c.revive || waypoint ? (
        <Section title="Quick actions">
          <div className="grid2">
            {c.heal ? (
              <button type="button" disabled={!!busy} onClick={() => set('heal', 'heal')}>
                Heal
              </button>
            ) : null}
            {c.revive ? (
              <button type="button" disabled={!!busy} onClick={() => set('revive', 'revive')}>
                Revive
              </button>
            ) : null}
            {waypoint ? (
              <button type="button" className="span2" disabled={!!busy} onClick={() => set('waypoint', 'waypoint')}>
                {busy === 'waypoint' ? 'Teleporting…' : 'Teleport to my waypoint'}
              </button>
            ) : null}
          </div>
          {waypoint ? <div className="hint">Place the waypoint on the game map first.</div> : null}
        </Section>
      ) : null}
    </>
  )
}
