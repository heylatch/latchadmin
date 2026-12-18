import { useEffect, useState } from 'react'
import { IDENT_KINDS, LIMITS, hasPerm, type Ident, type OnlinePlayer, type PageState } from '../../src/shared/protocol'
import { act, run } from '../bridge'
import { BAN_LENGTHS, ago, dateTime, duration, fa, fn, fs, shortId, when, type Obj } from '../format'
import { ConfirmButton, Empty, Icon, Section, useBusy } from './ui'

export function PlayersTab({ state, detail, setDetail }: { state: PageState; detail: string | null; setDetail: (id: string | null) => void }) {
  const [q, setQ] = useState('')
  const p = detail ? state.players.find((x) => x.accountId === detail) : undefined
  if (detail) return <PlayerDetail state={state} accountId={detail} player={p} back={() => setDetail(null)} />
  const needle = q.trim().toLowerCase()
  const list = needle
    ? state.players.filter((x) => x.name.toLowerCase().includes(needle) || x.discordName.toLowerCase().includes(needle) || x.accountId.startsWith(needle))
    : state.players
  return (
    <>
      <div className="search">
        <Icon name="search" />
        <input type="search" placeholder="Search by name, Discord or account ID" aria-label="Search players" value={q} onChange={(e) => setQ(e.target.value)} />
      </div>
      <div className="list-head">
        <span>
          {state.players.length} online{needle ? `, ${list.length} shown` : ''}
        </span>
      </div>
      {list.length === 0 ? (
        <Empty>{state.players.length ? 'No player matches that search.' : 'Nobody is online right now.'}</Empty>
      ) : (
        <ul className="rows">
          {list.map((x) => (
            <li key={x.accountId}>
              <button type="button" className="row-btn" onClick={() => setDetail(x.accountId)}>
                <span className="row-main">
                  <span className="row-title">{x.name}</span>
                  <span className="row-sub">{x.discordName ? x.discordName : <span className="mono">{shortId(x.accountId)}</span>}</span>
                </span>
                <span className="badges">
                  {x.accountId === state.me ? <span className="badge">You</span> : null}
                  {x.admin ? <span className="badge">Admin</span> : null}
                  {x.protected ? <span className="badge">Protected</span> : null}
                  {x.frozen ? <span className="badge info">Frozen</span> : null}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </>
  )
}

function PlayerDetail({ state, accountId, player, back }: { state: PageState; accountId: string; player: OnlinePlayer | undefined; back: () => void }) {
  const perms = state.perms
  const c = state.caps
  const [busy, go] = useBusy()
  const [reason, setReason] = useState('')
  const [hours, setHours] = useState(24)
  const [history, setHistory] = useState<Obj | null>(null)
  const [historyError, setHistoryError] = useState('')
  const [picked, setPicked] = useState<Record<string, boolean>>({})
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
  const movePerm = hasPerm(perms, 'ingame.players')
  const why = reason.trim()
  const chosen = idents.filter((i) => picked[i.kind]).map((i) => ({ kind: i.kind, value: i.value }))

  return (
    <>
      <div className="detail-head">
        <button type="button" className="ghost small" onClick={back}>
          <Icon name="back" /> All players
        </button>
      </div>
      <div className="who">
        <div className="who-name">{name}</div>
        <dl className="details">
          <dt>Account ID</dt>
          <dd className="mono">{accountId}</dd>
          {player?.discordName ? (
            <>
              <dt>Discord</dt>
              <dd>
                {player.discordName} <span className="hint">reported by the client</span>
              </dd>
            </>
          ) : null}
          <dt>Status</dt>
          <dd>{online ? `Online since ${dateTime(player!.since)}${player!.frozen ? ', frozen' : ''}` : 'Not online any more'}</dd>
        </dl>
      </div>
      {shielded && !self ? (
        <div className="status">They're linked to a LatchAdmin user with rights you don't have, so you can't move, freeze, heal, warn, kick or ban them.</div>
      ) : null}

      {movePerm && online && !self ? (
        <Section title="Move and help">
          <div className="grid2">
            {c.teleport ? (
              <button type="button" disabled={!!busy || shielded} onClick={() => doing('goto', 'goto')}>
                Go to
              </button>
            ) : null}
            {c.teleport ? (
              <button type="button" disabled={!!busy || shielded} onClick={() => doing('bring', 'bring')}>
                Bring
              </button>
            ) : null}
            {c.heal ? (
              <button type="button" disabled={!!busy || shielded} onClick={() => doing('heal', 'heal')}>
                Heal
              </button>
            ) : null}
            {c.revive ? (
              <button type="button" disabled={!!busy || shielded} onClick={() => doing('revive', 'revive')}>
                Revive
              </button>
            ) : null}
            {c.freeze ? (
              <button type="button" className="span2" disabled={!!busy || shielded} onClick={() => doing('freeze', 'freeze', { on: !player!.frozen })}>
                {player!.frozen ? 'Unfreeze' : 'Freeze in place'}
              </button>
            ) : null}
          </div>
        </Section>
      ) : null}

      {(hasPerm(perms, 'players.kick') || hasPerm(perms, 'players.ban')) && online && !self ? (
        <Section title="Moderation">
          <div className="field">
            <label htmlFor="reason">Reason</label>
            <textarea id="reason" rows={2} maxLength={LIMITS.reason} value={reason} placeholder="What happened" disabled={shielded} onChange={(e) => setReason(e.target.value)} />
            <span className="hint">The player sees this. Needed for a warning, kick or ban.</span>
          </div>
          {hasPerm(perms, 'players.kick') ? (
            <div className="actions">
              <button type="button" className="grow" disabled={!!busy || !why || shielded} onClick={() => doing('warn', 'warn', { reason: why }, () => setReason(''))}>
                Warn
              </button>
              {c.kick ? (
                <ConfirmButton className="danger grow" confirm="Confirm kick" disabled={!!busy || !why || shielded} onConfirm={() => doing('kick', 'kick', { reason: why }, back)}>
                  Kick
                </ConfirmButton>
              ) : null}
            </div>
          ) : null}
          {hasPerm(perms, 'players.ban') ? (
            <>
              {idents.length ? (
                <fieldset className="idents" disabled={shielded}>
                  <legend>Also ban these identifiers</legend>
                  {idents.map((i) => (
                    <label key={i.kind} className="ident">
                      <input type="checkbox" checked={!!picked[i.kind]} onChange={(e) => setPicked({ ...picked, [i.kind]: e.target.checked })} />
                      <span className="ident-text">
                        <span>
                          {IDENT_LABELS[i.kind]} <span className="mono">{i.value}</span>
                        </span>
                        {i.trusted ? null : <span className="hint">{i.sharedWithOthers ? 'Also reported by another account' : 'Reported in fewer than 3 sessions'}</span>}
                      </span>
                    </label>
                  ))}
                  <span className="hint">They catch a banned player who comes back on a new account. Only trusted ones are ticked: the player's game reports them, so they can be faked.</span>
                </fieldset>
              ) : null}
              <div className="row ban-row">
                <div className="field">
                  <label htmlFor="ban-length">Ban length</label>
                  <select id="ban-length" value={hours} disabled={shielded} onChange={(e) => setHours(Number(e.target.value))}>
                    {BAN_LENGTHS.map((b) => (
                      <option key={b.hours} value={b.hours}>
                        {b.label}
                      </option>
                    ))}
                  </select>
                </div>
                <ConfirmButton confirm="Confirm ban" disabled={!!busy || !why || shielded} onConfirm={() => doing('ban', 'ban', { reason: why, hours, idents: chosen }, back)}>
                  Ban
                </ConfirmButton>
              </div>
            </>
          ) : null}
        </Section>
      ) : null}

      {hasPerm(perms, 'players.whitelist') ? (
        <Section title="Whitelist">
          <div className="actions">
            <button type="button" className="grow" disabled={!!busy} onClick={() => doing('wl', 'whitelist.add', { name })}>
              Add to the whitelist
            </button>
          </div>
        </Section>
      ) : null}

      {hasPerm(perms, 'players.view') ? (
        <Section title="History">
          {historyError ? <div className="status bad">{historyError}</div> : history === null ? <div className="hint">Loading…</div> : <History h={history} />}
        </Section>
      ) : null}
    </>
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
  return (
    <>
      {seen ? (
        <dl className="details">
          <dt>First seen</dt>
          <dd>{dateTime(when(fs(seen, 'firstAt')))}</dd>
          <dt>Last seen</dt>
          <dd>{ago(when(fs(seen, 'lastAt')))}</dd>
          <dt>Sessions</dt>
          <dd>{fn(seen, 'sessions')}</dd>
          <dt>Playtime</dt>
          <dd>{duration(fn(seen, 'playtimeSec'))}</dd>
          {names.length > 1 ? (
            <>
              <dt>Other names</dt>
              <dd>{names.join(', ')}</dd>
            </>
          ) : null}
        </dl>
      ) : (
        <div className="hint">No history yet.</div>
      )}
      <h3>Warnings ({warnings.length})</h3>
      {warnings.length ? (
        <ul className="mini">
          {warnings.map((w, i) => (
            <li key={fs(w, 'id') || i}>
              <span>{fs(w, 'reason')}</span>
              <span className="hint">
                {fs(w, 'by')} · {dateTime(when(fs(w, 'at')))}
                {when(fs(w, 'seenAt')) ? ' · seen' : ' · not seen yet'}
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="hint">None.</div>
      )}
      <h3>Bans ({bans.length})</h3>
      {bans.length ? (
        <ul className="mini">
          {bans.map((b, i) => (
            <li key={fs(b, 'id') || i}>
              <span>{fs(b, 'reason')}</span>
              <span className="hint">
                {fs(b, 'by')} · {dateTime(when(fs(b, 'at')))} · {when(fs(b, 'until')) ? `until ${dateTime(when(fs(b, 'until')))}` : 'permanent'}
                {when(fs(b, 'liftedAt')) ? ` · lifted by ${fs(b, 'liftedBy')}` : ''}
              </span>
            </li>
          ))}
        </ul>
      ) : (
        <div className="hint">None.</div>
      )}
    </>
  )
}
