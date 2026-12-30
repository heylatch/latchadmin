import { useEffect, useState } from 'react'
import { IDENT_KINDS, LIMITS, hasPerm, type Ident, type OnlinePlayer, type PageState, type Preset } from '../../src/shared/protocol'
import { act, run } from '../bridge'
import { BAN_LENGTHS, MAX_BAN_HOURS, ago, dateTime, duration, fa, fn, fs, hoursText, shortId, span, when, type Obj } from '../format'
import { Avatar, Callout, Checkbox, ConfirmButton, CopyButton, Counter, Empty, Icon, Section, Spinner, useBusy } from './ui'

export function PlayersTab({ state, detail, setDetail, backLabel }: { state: PageState; detail: string | null; setDetail: (id: string | null) => void; backLabel: string }) {
  const [q, setQ] = useState('')
  const p = detail ? state.players.find((x) => x.accountId === detail) : undefined
  if (detail) return <PlayerDetail state={state} accountId={detail} player={p} back={() => setDetail(null)} backLabel={backLabel} />
  const needle = q.trim().toLowerCase()
  const list = needle
    ? state.players.filter((x) => x.name.toLowerCase().includes(needle) || x.discordName.toLowerCase().includes(needle) || x.accountId.startsWith(needle))
    : state.players
  const now = Date.now()
  return (
    <div className="stack">
      <div className="search">
        <Icon name="search" />
        <input type="search" placeholder="Search by name, Discord or account ID" aria-label="Search players" value={q} onChange={(e) => setQ(e.target.value)} />
        {q ? (
          <button type="button" className="search-clear" aria-label="Clear the search" onClick={() => setQ('')}>
            <Icon name="x" />
          </button>
        ) : null}
      </div>
      <div className="list-head">
        <span className="list-title">Online</span>
        <span className="count">{state.players.length}</span>
        {needle ? <span className="list-note">{list.length} shown</span> : null}
      </div>
      {list.length === 0 ? (
        state.players.length ? (
          <Empty icon="search" title="No match">
            Nobody online matches "{q.trim()}". Try part of a name or an account ID.
          </Empty>
        ) : (
          <Empty icon="users" title="Nobody is online">
            Players show up here as soon as they join.
          </Empty>
        )
      ) : (
        <ul className="rows">
          {list.map((x) => (
            <li key={x.accountId}>
              <button type="button" className="row-btn" onClick={() => setDetail(x.accountId)}>
                <Avatar name={x.name} />
                <span className="row-main">
                  <span className="row-title">
                    <span className="cut" title={x.name}>
                      {x.name}
                    </span>
                  </span>
                  <span className="row-sub">
                    {x.discordName ? <span>{x.discordName}</span> : <span className="mono">{shortId(x.accountId)}</span>}
                    <span className="sep" />
                    <span className="nowrap">{span(now - x.since)}</span>
                  </span>
                </span>
                <span className="badges">
                  {x.accountId === state.me ? <span className="badge you">You</span> : null}
                  {x.admin ? <span className="badge">Admin</span> : null}
                  {x.protected ? (
                    <span className="badge" title="Protected">
                      <Icon name="lock" />
                    </span>
                  ) : null}
                  {x.frozen ? (
                    <span className="badge frozen">
                      <Icon name="snowflake" />
                      Frozen
                    </span>
                  ) : null}
                </span>
                <Icon name="chevron-right" className="chev" />
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Tile({ icon, label, onClick, disabled, busy, note }: { icon: string; label: string; onClick: () => void; disabled?: boolean; busy?: boolean; note?: string }) {
  return (
    <button type="button" className={busy ? 'tile busy' : 'tile'} disabled={disabled} onClick={onClick} title={note ? `${label}: ${note}` : undefined}>
      <span className="tile-icon">{busy ? <Spinner /> : <Icon name={icon} />}</span>
      <span className="tile-label">{label}</span>
      {note ? <span className="tile-note">{note}</span> : null}
    </button>
  )
}

const PRESET_ICON: Record<Preset['action'], string> = { warn: 'alert', kick: 'user-x', ban: 'gavel' }
const PRESETS_FIRST = 6

// The button a preset is for, as it's labelled below.
const PRESET_BUTTON: Record<Preset['action'], string> = { warn: 'Warn', kick: 'Kick', ban: 'Ban' }

// Ready-made reasons as chips. Picking one only fills the form: a line says which button it's for, and that button
// stands out (.suggested).
function Presets({ list, picked, disabled, onPick }: { list: Preset[]; picked: string; disabled: boolean; onPick: (p: Preset) => void }) {
  const [all, setAll] = useState(false)
  if (!list.length) return null
  const chosen = list.find((p) => p.id === picked)
  // the picked one stays in sight when it's among the folded ones
  const shown = all || list.length <= PRESETS_FIRST + 1 || (chosen && list.indexOf(chosen) >= PRESETS_FIRST) ? list : list.slice(0, PRESETS_FIRST)
  return (
    <div className="field">
      <span className="label" id="presets">
        Presets
      </span>
      <div className="chips" role="group" aria-labelledby="presets">
        {shown.map((p) => (
          <button
            key={p.id}
            type="button"
            className={picked === p.id ? 'chip preset on' : 'chip preset'}
            aria-pressed={picked === p.id}
            disabled={disabled}
            title={`For a ${p.action === 'warn' ? 'warning' : p.action}: ${p.reason}`}
            onClick={() => onPick(p)}
          >
            <Icon name={PRESET_ICON[p.action]} />
            <span className="cut">{p.label}</span>
          </button>
        ))}
        {shown.length < list.length ? (
          <button type="button" className="chip" onClick={() => setAll(true)}>
            {list.length - shown.length} more
          </button>
        ) : null}
      </div>
      {chosen ? (
        <span className="hint" role="status">
          {chosen.action === 'ban' ? 'Reason and ban length filled in.' : 'Reason filled in.'} Nothing happens until you press <strong>{PRESET_BUTTON[chosen.action]}</strong>.
        </span>
      ) : null}
    </div>
  )
}

function PlayerDetail({ state, accountId, player, back, backLabel }: { state: PageState; accountId: string; player: OnlinePlayer | undefined; back: () => void; backLabel: string }) {
  const perms = state.perms
  const c = state.caps
  const [busy, go] = useBusy()
  const [reason, setReason] = useState('')
  const [hours, setHours] = useState(24)
  const [custom, setCustom] = useState(false)
  const [customHours, setCustomHours] = useState('72')
  const [history, setHistory] = useState<Obj | null>(null)
  const [historyError, setHistoryError] = useState('')
  const [picked, setPicked] = useState<Record<string, boolean>>({})
  const [preset, setPreset] = useState('')
  const self = accountId === state.me
  const online = !!player
  const name = player?.name ?? 'Player'
  // linked to a panel user with rights this admin doesn't have: nothing here works on them
  const shielded = !!player?.protected
  const idents = identsOf(history)

  useEffect(() => {
    setHistory(null)
    setHistoryError('')
    setPicked({})
    setReason('')
    setPreset('')
    // players.ban alone gets the identifiers for the ban form
    if (!hasPerm(perms, 'players.history')) return
    let alive = true
    void act('history', { accountId }).then((r) => {
      if (!alive) return
      if (r.ok) {
        const data = r.data && typeof r.data === 'object' ? (r.data as Obj) : {}
        setHistory(data)
        // trusted identifiers start ticked; the rest are the admin's call
        setPicked(Object.fromEntries(identsOf(data).map((i) => [i.kind, i.trusted])))
      } else setHistoryError(r.error || "LatchAdmin didn't answer.")
    })
    return () => {
      alive = false
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [accountId])

  const doing = (key: string, op: string, args: Record<string, unknown> = {}, after?: () => void) =>
    go(key, async () => {
      const r = await run(op, { accountId, ...args })
      if (r.ok && after) after()
    })
  // picking a preset fills the reason and, for a ban, its length; the admin still presses the button
  const pick = (p: Preset) => {
    setPreset(p.id)
    setReason(p.reason)
    if (p.action !== 'ban') return
    const chip = BAN_LENGTHS.some((b) => b.hours === p.hours)
    setCustom(!chip)
    if (chip) setHours(p.hours)
    else setCustomHours(String(p.hours))
  }
  // notes changed: read them again, keeping what's on screen until the answer comes
  const reloadNotes = async () => {
    const r = await act('history', { accountId })
    if (r.ok && r.data && typeof r.data === 'object') setHistory(r.data as Obj)
  }
  const movePerm = hasPerm(perms, 'ingame.players')
  const why = reason.trim()
  const chosen = idents.filter((i) => picked[i.kind]).map((i) => ({ kind: i.kind, value: i.value }))
  const customN = Math.trunc(Number(customHours))
  const customOk = Number.isFinite(customN) && customN >= 1 && customN <= MAX_BAN_HOURS
  const banHours = custom ? customN : hours
  const banReady = !!why && (!custom || customOk)
  const note = shielded ? 'Protected' : undefined
  const warn = () =>
    go('warn', async () => {
      const r = await run('warn', { accountId, reason: why })
      if (!r.ok) return
      setReason('')
      setPreset('')
      // the server's rule for repeated warnings banned them: they're leaving
      if ((r.data as Obj | undefined)?.banned === true) return back()
      if (hasPerm(perms, 'players.view')) await reloadNotes()
    })
  const lock = !!busy || shielded
  // the button the picked preset is for stands out
  const suggested = state.presets.find((p) => p.id === preset)?.action

  return (
    <div className="stack detail">
      <div className="detail-nav">
        <button type="button" className="ghost small back-btn" onClick={back}>
          <Icon name="back" /> {backLabel}
        </button>
      </div>

      <section className="card hero">
        <div className="hero-top">
          <Avatar name={name} size="lg" />
          <div className="hero-text">
            <div className="hero-name">{name}</div>
            <div className="hero-status">
              <span className={online ? 'live-dot' : 'live-dot off'} />
              {online ? (
                <span title={`Online since ${dateTime(player!.since)}`}>Online · {span(Date.now() - player!.since)}</span>
              ) : (
                <span>Not online any more</span>
              )}
              {self ? <span className="badge you">You</span> : null}
              {player?.admin ? <span className="badge">Admin</span> : null}
              {player?.frozen ? (
                <span className="badge frozen">
                  <Icon name="snowflake" />
                  Frozen
                </span>
              ) : null}
            </div>
          </div>
        </div>
        <dl className="ids">
          <div className="id-row">
            <dt>Account ID</dt>
            <dd className="mono">{accountId}</dd>
            <CopyButton value={accountId} label="Copy the account ID" />
          </div>
          {player?.discordName ? (
            <div className="id-row">
              <dt>Discord</dt>
              <dd>
                {player.discordName}
                <span className="hint"> · reported by the client</span>
              </dd>
              <CopyButton value={player.discordName} label="Copy the Discord name" />
            </div>
          ) : null}
        </dl>
      </section>

      {shielded && !self ? (
        <Callout icon="lock">
          <strong>Protected.</strong> They're linked to a LatchAdmin user with rights you don't have, so you can't move, freeze, heal, warn, kick or
          ban them.
        </Callout>
      ) : null}

      {movePerm && online && !self ? (
        <Section title="Move and help" icon="map-pin">
          <div className="tiles">
            {c.teleport ? <Tile icon="arrow-up-right" label="Go to" busy={busy === 'goto'} disabled={lock} note={note} onClick={() => doing('goto', 'goto')} /> : null}
            {c.teleport ? <Tile icon="arrow-down-left" label="Bring" busy={busy === 'bring'} disabled={lock} note={note} onClick={() => doing('bring', 'bring')} /> : null}
            {c.heal ? <Tile icon="heart" label="Heal" busy={busy === 'heal'} disabled={lock} note={note} onClick={() => doing('heal', 'heal')} /> : null}
            {c.revive ? <Tile icon="heart-pulse" label="Revive" busy={busy === 'revive'} disabled={lock} note={note} onClick={() => doing('revive', 'revive')} /> : null}
            {c.freeze ? (
              <Tile
                icon="snowflake"
                label={player!.frozen ? 'Unfreeze' : 'Freeze'}
                busy={busy === 'freeze'}
                disabled={lock}
                note={note}
                onClick={() => doing('freeze', 'freeze', { on: !player!.frozen })}
              />
            ) : null}
          </div>
        </Section>
      ) : null}

      {(hasPerm(perms, 'players.kick') || hasPerm(perms, 'players.ban')) && online && !self ? (
        <Section title="Moderation" icon="gavel">
          <Presets list={state.presets} picked={preset} disabled={shielded} onPick={pick} />
          <div className="field">
            <div className="field-head">
              <label htmlFor="reason">Reason</label>
              <Counter value={reason.length} max={LIMITS.reason} />
            </div>
            <textarea id="reason" rows={3} maxLength={LIMITS.reason} value={reason} placeholder="What happened" disabled={shielded} onChange={(e) => {
                setReason(e.target.value)
                setPreset('')
              }}
            />
            <span className="hint">The player sees this. Needed for a warning, kick or ban.</span>
          </div>
          {hasPerm(perms, 'players.kick') ? (
            <div className="actions">
              <button type="button" className={suggested === 'warn' ? 'grow suggested' : 'grow'} disabled={!!busy || !why || shielded} onClick={warn}>
                {busy === 'warn' ? <Spinner /> : <Icon name="alert" />}
                Warn
              </button>
              {c.kick ? (
                <ConfirmButton
                  className={suggested === 'kick' ? 'danger grow suggested' : 'danger grow'}
                  confirm={
                    <>
                      <Icon name="user-x" />
                      Confirm kick
                    </>
                  }
                  disabled={!!busy || !why || shielded}
                  onConfirm={() => doing('kick', 'kick', { reason: why }, back)}
                >
                  <Icon name="user-x" />
                  Kick
                </ConfirmButton>
              ) : null}
            </div>
          ) : null}
          {hasPerm(perms, 'players.ban') ? (
            <div className="ban-box">
              <div className="field">
                <span className="label" id="ban-length">
                  Ban length
                </span>
                <div className="chips grid3" role="radiogroup" aria-labelledby="ban-length">
                  {BAN_LENGTHS.map((b) => (
                    <button
                      key={b.hours}
                      type="button"
                      role="radio"
                      aria-checked={!custom && hours === b.hours}
                      className={!custom && hours === b.hours ? 'chip on' : 'chip'}
                      disabled={shielded}
                      onClick={() => {
                        setCustom(false)
                        setHours(b.hours)
                      }}
                    >
                      {b.label}
                    </button>
                  ))}
                  <button type="button" role="radio" aria-checked={custom} className={custom ? 'chip on' : 'chip'} disabled={shielded} onClick={() => setCustom(true)}>
                    Custom
                  </button>
                </div>
                {custom ? (
                  <div className="unit-input">
                    <input
                      type="number"
                      min={1}
                      max={MAX_BAN_HOURS}
                      aria-label="Ban length in hours"
                      aria-invalid={!customOk}
                      value={customHours}
                      disabled={shielded}
                      onChange={(e) => setCustomHours(e.target.value)}
                    />
                    <span className="unit">hours</span>
                    <span className={customOk ? 'hint' : 'hint bad'}>{customOk ? `= ${hoursText(customN)}` : `1 to ${MAX_BAN_HOURS}`}</span>
                  </div>
                ) : null}
              </div>
              {idents.length ? (
                <fieldset className="idents" disabled={shielded}>
                  <legend>Also ban these identifiers</legend>
                  {idents.map((i) => (
                    <Checkbox key={i.kind} checked={!!picked[i.kind]} disabled={shielded} onChange={(v) => setPicked({ ...picked, [i.kind]: v })}>
                      <span className="ident-line">
                        <span className="ident-kind">{IDENT_LABELS[i.kind]}</span>
                        <span className="mono">{i.value}</span>
                      </span>
                      <span className={i.trusted ? 'trust ok' : 'trust'}>
                        <Icon name={i.trusted ? 'shield-check' : 'alert'} />
                        {i.trusted
                          ? `Trusted · seen in ${i.sessions} sessions`
                          : i.sharedWithOthers
                            ? 'Also reported by another account'
                            : 'Reported in fewer than 3 sessions'}
                      </span>
                    </Checkbox>
                  ))}
                  <span className="hint">They catch a banned player who comes back on a new account. Only trusted ones start ticked: the game reports them, so they can be faked.</span>
                </fieldset>
              ) : null}
              <ConfirmButton
                className={suggested === 'ban' ? 'danger solid wide suggested' : 'danger solid wide'}
                confirm={
                  <>
                    <Icon name="gavel" />
                    Confirm ban
                  </>
                }
                disabled={!!busy || !banReady || shielded}
                onConfirm={() => doing('ban', 'ban', { reason: why, hours: banHours, idents: chosen }, back)}
              >
                {busy === 'ban' ? <Spinner /> : <Icon name="gavel" />}
                {banHours > 0 ? `Ban for ${hoursText(banHours)}` : 'Ban permanently'}
              </ConfirmButton>
            </div>
          ) : null}
        </Section>
      ) : null}

      {hasPerm(perms, 'players.whitelist') ? (
        <Section title="Whitelist" icon="user-check">
          <button type="button" className="wide" disabled={!!busy} onClick={() => doing('wl', 'whitelist.add', { name })}>
            {busy === 'wl' ? <Spinner /> : <Icon name="user-plus" />}
            Add to the whitelist
          </button>
        </Section>
      ) : null}

      {hasPerm(perms, 'players.view') || hasPerm(perms, 'players.kick') ? (
        <Notes state={state} accountId={accountId} history={history} failed={!!historyError} shielded={shielded} reload={reloadNotes} />
      ) : null}

      {hasPerm(perms, 'players.view') ? (
        <Section title="History" icon="history">
          {historyError ? (
            <Callout tone="bad" icon="alert">
              {historyError}
            </Callout>
          ) : history === null ? (
            <div className="loading">
              <Spinner /> Loading history…
            </div>
          ) : (
            <History h={history} />
          )}
        </Section>
      ) : null}
    </div>
  )
}

// Staff notes: read with players.view, written with players.kick; your own can go, anyone's with players.ban, unless
// they're about a protected player (LatchAdmin refuses that, so the button isn't offered).
function Notes({ state, accountId, history, failed, shielded, reload }: { state: PageState; accountId: string; history: Obj | null; failed: boolean; shielded: boolean; reload: () => Promise<void> }) {
  const [busy, go] = useBusy()
  const [text, setText] = useState('')
  const canRead = hasPerm(state.perms, 'players.view')
  const canWrite = hasPerm(state.perms, 'players.kick')
  const canDeleteAny = hasPerm(state.perms, 'players.ban')
  const notes = fa(history, 'notes') as Obj[]
  const ready = history !== null
  const doing = (key: string, op: string, args: Record<string, unknown>, after?: () => void) =>
    go(key, async () => {
      const r = await run(op, args)
      if (!r.ok) return
      if (after) after()
      if (canRead) await reload()
    })
  return (
    <Section title="Notes" icon="note" aside={canRead && ready ? <span className="count">{notes.length}</span> : undefined}>
      {canRead ? (
        !ready ? (
          failed ? (
            <div className="none">The notes couldn't load.</div>
          ) : (
            <div className="loading">
              <Spinner /> Loading notes…
            </div>
          )
        ) : notes.length ? (
          <ul className="notes">
            {notes.map((n) => {
              const id = fs(n, 'id')
              const at = when(fs(n, 'at'))
              const mine = fs(n, 'by') === state.user
              return (
                <li key={id}>
                  <span className="note-body">
                    <span className="note-text">{fs(n, 'text')}</span>
                    <span className="hint" title={dateTime(at)}>
                      {mine ? 'You' : fs(n, 'by')} · {ago(at)}
                    </span>
                  </span>
                  {(mine && canWrite) || (canDeleteAny && !shielded) ? (
                    <ConfirmButton
                      className="icon-btn danger-icon"
                      label="Delete this note"
                      confirm={<span className="confirm-text">Delete?</span>}
                      disabled={!!busy}
                      onConfirm={() => doing(`d${id}`, 'note.remove', { noteId: id })}
                    >
                      <Icon name="trash" />
                    </ConfirmButton>
                  ) : null}
                </li>
              )
            })}
          </ul>
        ) : (
          <div className="none">No notes yet.</div>
        )
      ) : null}
      {canWrite && !shielded ? (
        <div className="note-form">
          <div className="field-head">
            <label htmlFor="note">Add a note</label>
            <Counter value={text.length} max={LIMITS.note} />
          </div>
          <textarea id="note" rows={2} maxLength={LIMITS.note} value={text} placeholder="What other staff should know" onChange={(e) => setText(e.target.value)} />
          <div className="note-actions">
            <span className="hint">Only staff see notes, never the player.</span>
            <button type="button" className="small" disabled={!!busy || !text.trim()} onClick={() => doing('add', 'note.add', { accountId, text: text.trim() }, () => setText(''))}>
              {busy === 'add' ? <Spinner /> : <Icon name="plus" />}
              Add
            </button>
          </div>
        </div>
      ) : null}
    </Section>
  )
}

const IDENT_LABELS: Record<string, string> = { steamId: 'Steam', discordId: 'Discord', hardwareId: 'Hardware' }

// identsOf reads the identifiers from a history answer, keeping only well-formed ones.
function identsOf(h: Obj | null): Ident[] {
  return (fa(h, 'idents') as Obj[]).filter(
    (i): i is Ident => !!i && (IDENT_KINDS as readonly string[]).includes(i.kind) && typeof i.value === 'string' && i.value !== '',
  )
}

function History({ h }: { h: Obj }) {
  const seen = (h.seen ?? h.Seen) as Obj | null | undefined
  const warnings = fa(h, 'warnings') as Obj[]
  const bans = fa(h, 'bans') as Obj[]
  const names = (fa(seen, 'names') as unknown[]).filter((n) => typeof n === 'string') as string[]
  const current = fs(seen, 'name')
  const others = names.length > 1 ? names.filter((n) => n !== current) : []
  return (
    <div className="history">
      {seen ? (
        <div className="stats">
          <div className="stat">
            <span className="stat-label">First seen</span>
            <span className="stat-value">{dateTime(when(fs(seen, 'firstAt'))).slice(0, 10) || '-'}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Last seen</span>
            <span className="stat-value">{ago(when(fs(seen, 'lastAt'))) || '-'}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Sessions</span>
            <span className="stat-value">{fn(seen, 'sessions')}</span>
          </div>
          <div className="stat">
            <span className="stat-label">Playtime</span>
            <span className="stat-value">{duration(fn(seen, 'playtimeSec'))}</span>
          </div>
        </div>
      ) : (
        <div className="hint">No history yet.</div>
      )}
      {others.length ? (
        <div className="aka">
          <span className="hint">Also known as</span>
          {others.map((n) => (
            <span key={n} className="badge">
              {n}
            </span>
          ))}
        </div>
      ) : null}
      <h3>
        Warnings <span className="count">{warnings.length}</span>
      </h3>
      {warnings.length ? (
        <ul className="mini">
          {warnings.map((w, i) => (
            <li key={fs(w, 'id') || i}>
              <span className="mini-icon warn">
                <Icon name="alert" />
              </span>
              <span className="mini-body">
                <span>{fs(w, 'reason')}</span>
                <span className="hint">
                  {fs(w, 'by')} · {ago(when(fs(w, 'at')))}
                  {when(fs(w, 'seenAt')) ? ' · seen' : ' · not seen yet'}
                </span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="none">No warnings.</div>
      )}
      <h3>
        Bans <span className="count">{bans.length}</span>
      </h3>
      {bans.length ? (
        <ul className="mini">
          {bans.map((b, i) => (
            <li key={fs(b, 'id') || i}>
              <span className="mini-icon bad">
                <Icon name="ban" />
              </span>
              <span className="mini-body">
                <span>{fs(b, 'reason')}</span>
                <span className="hint">
                  {fs(b, 'by')} · {dateTime(when(fs(b, 'at')))} · {when(fs(b, 'until')) ? `until ${dateTime(when(fs(b, 'until')))}` : 'permanent'}
                  {when(fs(b, 'liftedAt')) ? ` · lifted by ${fs(b, 'liftedBy')}` : ''}
                </span>
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="none">No bans.</div>
      )}
    </div>
  )
}
