import { Component, useEffect, useRef, useState, type ReactNode } from 'react'
import { crashed } from '../bridge'

// Lucide-style strokes, 24 grid, drawn with currentColor.
const CLOUD = 'M4 14.9A7 7 0 1 1 15.7 8h1.8a4.5 4.5 0 0 1 2.5 8.24'
const HEART = 'M19 14c1.49-1.46 3-3.21 3-5.5A5.5 5.5 0 0 0 16.5 3c-1.76 0-3 .5-4.5 2-1.5-1.5-2.74-2-4.5-2A5.5 5.5 0 0 0 2 8.5c0 2.3 1.5 4.05 3 5.5l7 7Z'
const PERSON = (
  <>
    <path d="M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2" />
    <circle cx="9" cy="7" r="4" />
  </>
)
const SHIELD = 'M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z'

const PATHS: Record<string, ReactNode> = {
  close: <path d="M18 6 6 18M6 6l12 12" />,
  x: <path d="M18 6 6 18M6 6l12 12" />,
  back: <path d="m15 18-6-6 6-6" />,
  'chevron-right': <path d="m9 18 6-6-6-6" />,
  check: <path d="M20 6 9 17l-5-5" />,
  plus: <path d="M5 12h14M12 5v14" />,
  minus: <path d="M5 12h14" />,
  info: (
    <>
      <circle cx="12" cy="12" r="10" />
      <path d="M12 16v-4M12 8h.01" />
    </>
  ),
  refresh: (
    <>
      <path d="M21 12a9 9 0 0 1-15.5 6.2L3 16" />
      <path d="M3 12a9 9 0 0 1 15.5-6.2L21 8" />
      <path d="M21 3v5h-5M3 21v-5h5" />
    </>
  ),
  search: (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </>
  ),
  announce: (
    <>
      <path d="m3 11 18-5v12L3 14v-3z" />
      <path d="M11.6 16.8a3 3 0 1 1-5.8-1.6" />
    </>
  ),
  send: (
    <>
      <path d="M14.54 21.69a.5.5 0 0 0 .94-.03l6.5-19a.5.5 0 0 0-.64-.63l-19 6.5a.5.5 0 0 0-.02.93l7.93 3.18a2 2 0 0 1 1.11 1.11z" />
      <path d="m21.85 2.15-10.94 10.94" />
    </>
  ),
  restart: (
    <>
      <path d="M3 12a9 9 0 1 0 3-6.7L3 8" />
      <path d="M3 3v5h5" />
      <path d="M12 7v5l3 2" />
    </>
  ),
  alert: (
    <>
      <path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" />
      <path d="M12 9v4M12 17h.01" />
    </>
  ),
  users: (
    <>
      {PERSON}
      <path d="M22 21v-2a4 4 0 0 0-3-3.87M16 3.13a4 4 0 0 1 0 7.75" />
    </>
  ),
  user: (
    <>
      <path d="M19 21v-2a4 4 0 0 0-4-4H9a4 4 0 0 0-4 4v2" />
      <circle cx="12" cy="7" r="4" />
    </>
  ),
  'user-check': (
    <>
      {PERSON}
      <path d="m16 11 2 2 4-4" />
    </>
  ),
  'user-x': (
    <>
      {PERSON}
      <path d="m17 8 5 5M22 8l-5 5" />
    </>
  ),
  'user-plus': (
    <>
      {PERSON}
      <path d="M19 8v6M22 11h-6" />
    </>
  ),
  shield: <path d={SHIELD} />,
  'shield-check': (
    <>
      <path d={SHIELD} />
      <path d="m9 12 2 2 4-4" />
    </>
  ),
  lock: (
    <>
      <rect width="18" height="11" x="3" y="11" rx="2" />
      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
    </>
  ),
  ban: (
    <>
      <circle cx="12" cy="12" r="10" />
      <path d="m4.9 4.9 14.2 14.2" />
    </>
  ),
  gavel: (
    <>
      <path d="m14.5 12.5-8 8a2.12 2.12 0 1 1-3-3l8-8" />
      <path d="m16 16 6-6M8 8l6-6M9 7l8 8M21 11l-8-8" />
    </>
  ),
  list: <path d="M3 6h.01M3 12h.01M3 18h.01M8 6h13M8 12h13M8 18h13" />,
  server: (
    <>
      <rect width="20" height="8" x="2" y="2" rx="2" />
      <rect width="20" height="8" x="2" y="14" rx="2" />
      <path d="M6 6h.01M6 18h.01" />
    </>
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="10" />
      <path d="M12 6v6l4 2" />
    </>
  ),
  calendar: (
    <>
      <rect width="18" height="18" x="3" y="4" rx="2" />
      <path d="M16 2v4M8 2v4M3 10h18" />
    </>
  ),
  copy: (
    <>
      <rect width="14" height="14" x="8" y="8" rx="2" />
      <path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2" />
    </>
  ),
  trash: <path d="M3 6h18M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2" />,
  'eye-off': (
    <>
      <path d="M10.73 5.08a10.74 10.74 0 0 1 11.2 6.57 1 1 0 0 1 0 .7 10.75 10.75 0 0 1-1.44 2.49" />
      <path d="M14.08 14.16a3 3 0 0 1-4.24-4.24" />
      <path d="M17.48 17.5a10.75 10.75 0 0 1-15.42-5.15 1 1 0 0 1 0-.7 10.75 10.75 0 0 1 4.45-5.14" />
      <path d="m2 2 20 20" />
    </>
  ),
  feather: (
    <>
      <path d="M12.67 19a2 2 0 0 0 1.42-.59l6.15-6.17a6 6 0 0 0-8.49-8.49L5.59 9.91A2 2 0 0 0 5 11.33V18a1 1 0 0 0 1 1z" />
      <path d="M16 8 2 22M17.5 15H9" />
    </>
  ),
  wind: <path d="M12.8 19.6A2 2 0 1 0 14 16H2M17.5 8a2.5 2.5 0 1 1 2 4H2M9.8 4.4A2 2 0 1 1 11 8H2" />,
  heart: <path d={HEART} />,
  'heart-pulse': (
    <>
      <path d={HEART} />
      <path d="M3.22 12H9.5l.5-1 2 4.5 2-7 1.5 3.5h5.27" />
    </>
  ),
  'map-pin': (
    <>
      <path d="M20 10c0 4.99-5.54 10.19-7.4 11.8a1 1 0 0 1-1.2 0C9.54 20.19 4 14.99 4 10a8 8 0 0 1 16 0" />
      <circle cx="12" cy="10" r="3" />
    </>
  ),
  'arrow-right': <path d="M5 12h14M12 5l7 7-7 7" />,
  'arrow-up-right': <path d="M7 7h10v10M7 17 17 7" />,
  'arrow-down-left': <path d="M17 7 7 17M17 17H7V7" />,
  snowflake: (
    <path d="m10 20-1.25-2.5L6 18M10 4 8.75 6.5 6 6M14 20l1.25-2.5L18 18M14 4l1.25 2.5L18 6M17 21l-3-6h-4M17 3l-3 6 1.5 3M2 12h6.5L10 9M20 10l-1.5 2 1.5 2M22 12h-6.5L14 15M4 10l1.5 2L4 14M7 21l3-6-1.5-3M7 3l3 6h4" />
  ),
  leaf: (
    <>
      <path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.48 19 2c1 2 2 4.18 2 8 0 5.5-4.78 10-10 10Z" />
      <path d="M2 21c0-3 1.85-5.36 5.08-6C9.5 14.52 12 13 13 12" />
    </>
  ),
  sprout: (
    <>
      <path d="M7 20h10" />
      <path d="M10 20c5.5-2.5.8-6.4 3-10" />
      <path d="M9.5 9.4c1.1.8 1.8 2.2 2.3 3.7-2 .4-3.5.4-4.8-.3-1.2-.6-2.3-1.9-3-4.2 2.8-.5 4.4 0 5.5.8z" />
      <path d="M14.1 6a7 7 0 0 0-1.1 4c1.9-.1 3.3-.6 4.3-1.4 1-1 1.6-2.3 1.7-4.6-2.7.1-4 1-4.9 2z" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41" />
    </>
  ),
  moon: <path d="M12 3a6 6 0 0 0 9 9 9 9 0 1 1-9-9Z" />,
  sunrise: (
    <>
      <path d="M12 2v8M4.93 10.93l1.41 1.41M2 18h2M20 18h2M19.07 10.93l-1.41 1.41M22 22H2M8 6l4-4 4 4M16 18a4 4 0 0 0-8 0" />
    </>
  ),
  sunset: (
    <>
      <path d="M12 10V2M4.93 10.93l1.41 1.41M2 18h2M20 18h2M19.07 10.93l-1.41 1.41M22 22H2M16 6l-4 4-4-4M16 18a4 4 0 0 0-8 0" />
    </>
  ),
  cloud: <path d="M17.5 19H9a7 7 0 1 1 6.71-9h1.79a4.5 4.5 0 1 1 0 9Z" />,
  'cloud-sun': (
    <>
      <path d="M12 2v2M4.93 4.93l1.41 1.41M20 12h2M19.07 4.93l-1.41 1.41M15.95 12.65a4 4 0 0 0-5.93-4.13" />
      <path d="M13 22H7a5 5 0 1 1 4.9-6H13a3 3 0 0 1 0 6Z" />
    </>
  ),
  'cloud-drizzle': (
    <>
      <path d={CLOUD} />
      <path d="M8 19v1M8 14v1M16 19v1M16 14v1M12 21v1M12 16v1" />
    </>
  ),
  'cloud-rain': (
    <>
      <path d={CLOUD} />
      <path d="M16 14v6M8 14v6M12 16v6" />
    </>
  ),
  'cloud-lightning': (
    <>
      <path d="M6 16.33A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 .5 8.97" />
      <path d="m13 12-3 5h4l-3 5" />
    </>
  ),
  'cloud-fog': (
    <>
      <path d={CLOUD} />
      <path d="M16 17H7M17 21H9" />
    </>
  ),
  'cloud-snow': (
    <>
      <path d={CLOUD} />
      <path d="M8 15h.01M8 19h.01M12 17h.01M12 21h.01M16 15h.01M16 19h.01" />
    </>
  ),
  'log-in': <path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4M10 17l5-5-5-5M15 12H3" />,
  'log-out': <path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4M16 17l5-5-5-5M21 12H9" />,
  link: (
    <>
      <path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71" />
      <path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71" />
    </>
  ),
  flag: <path d="M4 22V4a1 1 0 0 1 .4-.8A6 6 0 0 1 8 2c3 0 5 2 7.33 2q2 0 3.07-.8A1 1 0 0 1 20 4v10a1 1 0 0 1-.4.8A6 6 0 0 1 16 16c-3 0-5-2-8-2a6 6 0 0 0-4 1.53" />,
  hand: (
    <>
      <path d="M18 11V6a2 2 0 0 0-4 0M14 10V4a2 2 0 0 0-4 0v2M10 10.5V6a2 2 0 0 0-4 0v8" />
      <path d="M18 8a2 2 0 1 1 4 0v6a8 8 0 0 1-8 8h-2c-2.8 0-4.5-.86-5.99-2.34l-3.6-3.6a2 2 0 0 1 2.83-2.82L7 15" />
    </>
  ),
  note: (
    <>
      <path d="M16 3H5a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2V8z" />
      <path d="M15 3v4a2 2 0 0 0 2 2h4M7 13h8M7 17h5" />
    </>
  ),
  history: (
    <>
      <path d="M3 12a9 9 0 1 0 9-9 9.75 9.75 0 0 0-6.74 2.74L3 8" />
      <path d="M3 3v5h5M12 7v5l4 2" />
    </>
  ),
}

export function Icon({ name, className }: { name: string; className?: string }) {
  return (
    <svg className={className ? `icon ${className}` : 'icon'} viewBox="0 0 24 24" aria-hidden="true">
      {PATHS[name]}
    </svg>
  )
}

export function IconButton({ icon, label, onClick, disabled, className }: { icon: string; label: string; onClick: () => void; disabled?: boolean; className?: string }) {
  return (
    <button type="button" className={className ? `icon-btn ${className}` : 'icon-btn'} aria-label={label} title={label} onClick={onClick} disabled={disabled}>
      <Icon name={icon} />
    </button>
  )
}

export function Spinner() {
  return <span className="spinner" aria-hidden="true" />
}

// A muted tint per name that stays the same each time the name shows up.
export function tint(name: string): number {
  let h = 0
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0
  return h % 360
}

export function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  if (!parts.length) return '?'
  const first = Array.from(parts[0] ?? '')[0] ?? '?'
  const last = parts.length > 1 ? (Array.from(parts[parts.length - 1] ?? '')[0] ?? '') : ''
  return (first + last).toUpperCase()
}

export function Avatar({ name, size = 'md' }: { name: string; size?: 'sm' | 'md' | 'lg' }) {
  return (
    <span className={`avatar ${size}`} style={{ ['--h' as string]: tint(name || '?') }} aria-hidden="true">
      {initials(name)}
    </span>
  )
}

// Choices: a list of options where one is picked, as real radio inputs under drawn dots.
export function Choices<T extends string>({ name, label, value, options, onChange, disabled }: { name: string; label: string; value: T; options: Array<{ value: T; label: string; hint: string }>; onChange: (v: T) => void; disabled?: boolean }) {
  return (
    <div className="choices" role="radiogroup" aria-label={label}>
      {options.map((o) => (
        <label key={o.value} className={disabled ? 'check disabled' : 'check'}>
          <input type="radio" name={name} value={o.value} checked={value === o.value} disabled={disabled} onChange={() => onChange(o.value)} />
          <span className="check-box dot" aria-hidden="true" />
          <span className="check-text">
            <span className="label">{o.label}</span>
            <span className="hint">{o.hint}</span>
          </span>
        </label>
      ))}
    </div>
  )
}

// Custom checkbox: a real input (keyboard, forms, screen readers) under a drawn box.
export function Checkbox({
  checked,
  onChange,
  children,
  disabled,
  indeterminate,
}: {
  checked: boolean
  onChange: (v: boolean) => void
  children: ReactNode
  disabled?: boolean
  indeterminate?: boolean
}) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = !!indeterminate
  }, [indeterminate])
  return (
    <label className={disabled ? 'check disabled' : 'check'}>
      <input ref={ref} type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
      <span className={`check-box${indeterminate ? ' mixed' : ''}`} aria-hidden="true">
        <svg viewBox="0 0 24 24">
          <path className="tick" d="M5 12.5l4.5 4.5L19 7.5" />
          <path className="dash" d="M6 12h12" />
        </svg>
      </span>
      <span className="check-text">{children}</span>
    </label>
  )
}

// Custom slider: a styled native range carries pointer and keyboard input; the track, fill and thumb are drawn.
export function Slider({
  id,
  min,
  max,
  step = 1,
  value,
  onChange,
  label,
  ticks,
  marks,
  steps,
  disabled,
  valueText,
  nudge,
}: {
  id: string
  min: number
  max: number
  step?: number
  value: number
  onChange: (v: number) => void
  label: string
  ticks?: number
  marks?: Array<{ at: number; label: string }>
  steps?: boolean
  disabled?: boolean
  valueText?: string
  nudge?: number
}) {
  const by = nudge ?? step
  const pct = max > min ? ((value - min) / (max - min)) * 100 : 0
  const clamp = (v: number) => Math.min(max, Math.max(min, v))
  return (
    <div className={`slider${disabled ? ' disabled' : ''}${steps ? ' stepped' : ''}`}>
      <button type="button" className="slider-step" aria-label={`Lower ${label}`} disabled={disabled || value <= min} onClick={() => onChange(clamp(value - by))}>
        <Icon name="minus" />
      </button>
      <div className={marks ? 'slider-body marked' : 'slider-body'} style={{ ['--p' as string]: `${pct}%` }}>
        <input
          id={id}
          type="range"
          min={min}
          max={max}
          step={step}
          value={value}
          disabled={disabled}
          aria-label={label}
          aria-valuetext={valueText}
          onChange={(e) => onChange(Number(e.target.value))}
        />
        <div className="slider-track" aria-hidden="true">
          {steps ? (
            <div className="slider-segs">
              {Array.from({ length: Math.round((max - min) / step) + 1 }, (_, i) => (
                <i key={i} className={min + i * step === value ? 'on cur' : min + i * step < value ? 'on' : ''} />
              ))}
            </div>
          ) : (
            <>
              <div className="slider-rail" />
              <div className="slider-fill" />
              {ticks ? (
                <div className="slider-ticks">
                  {Array.from({ length: ticks + 1 }, (_, i) => (
                    <i key={i} style={{ left: `${(i / ticks) * 100}%` }} />
                  ))}
                </div>
              ) : null}
              <div className="slider-thumb" />
            </>
          )}
        </div>
        {marks ? (
          <div className="slider-marks" aria-hidden="true">
            {marks.map((m) => (
              <span key={m.at} style={{ left: `${((m.at - min) / (max - min)) * 100}%` }}>
                {m.label}
              </span>
            ))}
          </div>
        ) : null}
      </div>
      <button type="button" className="slider-step" aria-label={`Raise ${label}`} disabled={disabled || value >= max} onClick={() => onChange(clamp(value + by))}>
        <Icon name="plus" />
      </button>
    </div>
  )
}

// Copies a value; the icon turns into a tick for a moment. The game's web view may refuse the clipboard API, so a
// hidden textarea is the fallback.
export function CopyButton({ value, label }: { value: string; label: string }) {
  const [done, setDone] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const copy = async () => {
    let ok = false
    try {
      await navigator.clipboard.writeText(value)
      ok = true
    } catch {
      const t = document.createElement('textarea')
      t.value = value
      t.style.position = 'fixed'
      t.style.opacity = '0'
      document.body.appendChild(t)
      t.select()
      try {
        ok = document.execCommand('copy')
      } catch {
        ok = false
      }
      t.remove()
    }
    if (!ok) return
    setDone(true)
    clearTimeout(timer.current)
    timer.current = setTimeout(() => setDone(false), 1400)
  }
  return (
    <button type="button" className={done ? 'icon-btn copy done' : 'icon-btn copy'} aria-label={done ? 'Copied' : label} title={done ? 'Copied' : label} onClick={() => void copy()}>
      <Icon name={done ? 'check' : 'copy'} />
    </button>
  )
}

// Boundary keeps a part that fails to draw from taking the rest of the page with it, and tells the client script
// which part it was. That gives back what the part held (the menu closes, a warning card lets go of the controls): the
// player is never left with a blank, focused view. The part is tried again when `retry` changes (the menu opening or
// closing).
export class Boundary extends Component<{ part: string; children: ReactNode; retry?: unknown }, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  componentDidCatch(error: unknown) {
    crashed(this.props.part, error)
  }
  componentDidUpdate(before: { retry?: unknown }) {
    if (this.state.failed && before.retry !== this.props.retry) this.setState({ failed: false })
  }
  render() {
    return this.state.failed ? null : this.props.children
  }
}

// A button that asks once more: the first click arms it for 3 s, the second runs it.
export function ConfirmButton({
  children,
  confirm,
  onConfirm,
  disabled,
  className,
  label,
}: {
  children: ReactNode
  confirm: ReactNode
  onConfirm: () => void
  disabled?: boolean
  className?: string
  label?: string
}) {
  const [armed, setArmed] = useState(false)
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  return (
    <button
      type="button"
      className={`${className ?? 'danger'}${armed ? ' confirm' : ''}`}
      disabled={disabled}
      aria-label={label && !armed ? label : undefined}
      title={label && !armed ? label : undefined}
      onClick={() => {
        if (armed) {
          clearTimeout(timer.current)
          setArmed(false)
          return onConfirm()
        }
        setArmed(true)
        timer.current = setTimeout(() => setArmed(false), 3000)
      }}
    >
      {armed ? confirm : children}
    </button>
  )
}

// busy() wraps an async action so its buttons are disabled until it answers.
export function useBusy(): [string | null, (key: string, work: () => Promise<unknown>) => void] {
  const [busy, setBusy] = useState<string | null>(null)
  const alive = useRef(true)
  useEffect(
    () => () => {
      alive.current = false
    },
    [],
  )
  return [
    busy,
    (key, work) => {
      if (busy) return
      setBusy(key)
      void work().finally(() => {
        if (alive.current) setBusy(null)
      })
    },
  ]
}

export function Empty({ icon = 'info', title, children }: { icon?: string; title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <span className="empty-icon">
        <Icon name={icon} />
      </span>
      <div className="empty-title">{title}</div>
      {children ? <div className="empty-text">{children}</div> : null}
    </div>
  )
}

export function Section({ title, icon, children, aside, className }: { title: string; icon?: string; children: ReactNode; aside?: ReactNode; className?: string }) {
  return (
    <section className={className ? `card ${className}` : 'card'}>
      <div className="card-head">
        <h2>
          {icon ? <Icon name={icon} /> : null}
          {title}
        </h2>
        {aside}
      </div>
      {children}
    </section>
  )
}

export function Callout({ tone = 'neutral', icon, children }: { tone?: 'neutral' | 'warn' | 'bad'; icon: string; children: ReactNode }) {
  return (
    <div className={`callout ${tone}`} role={tone === 'bad' ? 'alert' : undefined}>
      <Icon name={icon} />
      <div>{children}</div>
    </div>
  )
}

export function Counter({ value, max }: { value: number; max: number }) {
  return (
    <span className={value >= max ? 'counter full' : value >= max * 0.9 ? 'counter near' : 'counter'} aria-hidden="true">
      {value}/{max}
    </span>
  )
}

// Placeholder rows while a list loads.
export function Skeleton({ rows = 3 }: { rows?: number }) {
  return (
    <div className="skeleton" aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }, (_, i) => (
        <div key={i} className="skeleton-row">
          <i className="sk-avatar" />
          <span>
            <i className="sk-line" style={{ width: `${62 - i * 9}%` }} />
            <i className="sk-line short" />
          </span>
        </div>
      ))}
    </div>
  )
}
