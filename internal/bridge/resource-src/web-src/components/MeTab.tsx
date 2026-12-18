import { useEffect, useRef, useState } from 'react'
import { SPEED_LEVELS, type PageState } from '../../src/shared/protocol'
import { run } from '../bridge'
import { Icon, Section, Slider, Spinner, useBusy } from './ui'

// A lit tile per toggle. Still a switch for assistive tech: role="switch" with aria-checked.
function Toggle({ icon, label, on, busy, onChange }: { icon: string; label: string; on: boolean; busy: boolean; onChange: (v: boolean) => void }) {
  return (
    <button type="button" role="switch" aria-checked={on} aria-label={label} className={on ? 'toggle on' : 'toggle'} disabled={busy} onClick={() => onChange(!on)}>
      <span className="toggle-icon">{busy ? <Spinner /> : <Icon name={icon} />}</span>
      <span className="toggle-label">{label}</span>
      <span className="toggle-state">
        <i />
        {on ? 'On' : 'Off'}
      </span>
    </button>
  )
}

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
  const hint = s.noclip
    ? 'Noclip is on: close the menu to fly.'
    : s.godmode
      ? 'Godmode is on: you take no damage.'
      : s.invisible
        ? "You're invisible: other players can't see you."
        : 'Each switch acts on you only.'
  return (
    <div className="stack">
      {noclip || c.godmode || c.invisible ? (
        <Section title="Movement and safety" icon="shield">
          <div className="toggles">
            {noclip ? <Toggle icon="feather" label="Noclip" on={s.noclip} busy={busy === 'noclip'} onChange={(on) => set('noclip', 'noclip', { on })} /> : null}
            {c.godmode ? <Toggle icon="shield" label="Godmode" on={s.godmode} busy={busy === 'godmode'} onChange={(on) => set('godmode', 'godmode', { on })} /> : null}
            {c.invisible ? <Toggle icon="eye-off" label="Invisible" on={s.invisible} busy={busy === 'invisible'} onChange={(on) => set('invisible', 'invisible', { on })} /> : null}
          </div>
          <div className="hint toggles-hint">{hint}</div>
        </Section>
      ) : null}
      {noclip ? (
        <Section
          title="Noclip speed"
          icon="wind"
          aside={
            <span className="readout">
              <b>{speed}</b>/{SPEED_LEVELS}
            </span>
          }
        >
          <Slider id="speed" label="noclip speed" min={1} max={SPEED_LEVELS} value={speed} steps valueText={`${speed} of ${SPEED_LEVELS}`} onChange={changeSpeed} />
          <div className="slider-legend">
            <span>Slow</span>
            <span>{s.noclip ? 'Mouse wheel changes it while flying' : 'Applies while noclip is on'}</span>
            <span>Fast</span>
          </div>
        </Section>
      ) : null}
      {c.heal || c.revive || waypoint ? (
        <Section title="Quick actions" icon="heart-pulse">
          <div className="quick">
            {c.heal ? (
              <button type="button" className="quick-btn" disabled={!!busy} onClick={() => set('heal', 'heal')}>
                <span className="quick-icon">{busy === 'heal' ? <Spinner /> : <Icon name="heart" />}</span>
                Heal
              </button>
            ) : null}
            {c.revive ? (
              <button type="button" className="quick-btn" disabled={!!busy} onClick={() => set('revive', 'revive')}>
                <span className="quick-icon">{busy === 'revive' ? <Spinner /> : <Icon name="heart-pulse" />}</span>
                Revive
              </button>
            ) : null}
            {waypoint ? (
              <button type="button" className="quick-btn wide-row" disabled={!!busy} onClick={() => set('waypoint', 'waypoint')}>
                <span className="quick-icon">{busy === 'waypoint' ? <Spinner /> : <Icon name="map-pin" />}</span>
                <span className="quick-text">
                  {busy === 'waypoint' ? 'Teleporting…' : 'Teleport to my waypoint'}
                  <span className="hint">Place the waypoint on the game map first.</span>
                </span>
                <Icon name="arrow-right" className="chev" />
              </button>
            ) : null}
          </div>
        </Section>
      ) : null}
    </div>
  )
}
