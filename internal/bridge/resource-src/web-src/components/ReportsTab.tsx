import { useState } from 'react'
import { LIMITS, hasPerm, type PageState } from '../../src/shared/protocol'
import { initial, run } from '../bridge'
import { ago, dateTime, fa, fn, fs, shortId, when, type Obj } from '../format'
import type { Reports } from './Panel'
import { Avatar, Counter, Empty, Icon, Section, Spinner, useBusy } from './ui'
import { ListsStatus, RefreshButton } from './WhitelistTab'

const CLOSED_FIRST = 5

export const isClosed = (r: Obj) => fs(r, 'status') === 'closed'

export function ReportsTab({ state, reports, openPlayer }: { state: PageState; reports: Reports; openPlayer: (accountId: string) => void }) {
  const [allClosed, setAllClosed] = useState(false)
  // the list refreshes by itself while the menu is open (useReports in Panel.tsx)
  const { poll } = reports
  const open = reports.list.filter((r) => !isClosed(r))
  const closed = reports.list.filter(isClosed)
  const shown = allClosed ? closed : closed.slice(0, CLOSED_FIRST)
  const row = (r: Obj) => <ReportCard key={fs(r, 'id')} r={r} state={state} done={poll} openPlayer={openPlayer} />
  return (
    <div className="stack">
      <ListsStatus lists={reports} />
      {reports.data ? (
        <>
          <Section
            title="To handle"
            icon="flag"
            aside={
              <span className="head-tools">
                <span className={open.length ? 'count hot' : 'count'}>{open.length}</span>
                <RefreshButton lists={reports} />
              </span>
            }
          >
            {open.length === 0 ? (
              <Empty icon="check" title="Nothing to handle">
                Players send a report with /{state.reports.command} in chat. New ones show up here.
              </Empty>
            ) : (
              <ul className="rows">{open.map(row)}</ul>
            )}
          </Section>
          {closed.length ? (
            <Section title="Closed" icon="history" aside={<span className="count">{closed.length}</span>}>
              <ul className="rows">{shown.map(row)}</ul>
              {closed.length > shown.length ? (
                <button type="button" className="wide small more" onClick={() => setAllClosed(true)}>
                  Show all {closed.length}
                </button>
              ) : null}
            </Section>
          ) : null}
          {reports.more ? (
            <p className="hint list-cut">
              {reports.more === 1 ? '1 older report isn’t shown here.' : `${reports.more} older reports aren’t shown here.`} The LatchAdmin panel has them all.
            </p>
          ) : null}
        </>
      ) : null}
    </div>
  )
}

function ReportCard({ r, state, done, openPlayer }: { r: Obj; state: PageState; done: () => void; openPlayer: (accountId: string) => void }) {
  const [busy, go] = useBusy()
  const id = fs(r, 'id')
  const [closing, setClosing] = useState(initial.closing === id)
  const [outcome, setOutcome] = useState('')
  const accountId = fs(r, 'accountId')
  const name = fs(r, 'name') || shortId(accountId)
  const closed = isClosed(r)
  const claimedBy = fs(r, 'status') === 'claimed' ? fs(r, 'claimedBy') : ''
  const mine = !!claimedBy && claimedBy === state.user
  const at = when(fs(r, 'at'))
  const nearby = fa(r, 'nearby') as Obj[]
  const reporter = state.players.find((p) => p.accountId === accountId)
  const canGo = !closed && !!reporter && !reporter.protected && accountId !== state.me && state.caps.teleport && hasPerm(state.perms, 'ingame.players')
  // whatever came back, the list says how it stands now: another admin may have been faster
  const doing = (key: string, op: string, args: Record<string, unknown>, after?: () => void) =>
    go(key, async () => {
      const res = await run(op, args)
      if (res.ok && after) after()
      done()
    })
  const person = (acc: string, label: string, className: string, extra?: string) =>
    state.players.some((p) => p.accountId === acc) ? (
      <button type="button" className={`${className} link`} aria-label={`Open ${label}'s page`} onClick={() => openPlayer(acc)}>
        <span className="cut">{label}</span>
        {extra ? <span className="far">{extra}</span> : null}
      </button>
    ) : (
      <span className={className} title="Not online any more">
        <span className="cut">{label}</span>
        {extra ? <span className="far">{extra}</span> : null}
      </span>
    )

  return (
    <li className={closed ? 'report closed' : 'report'}>
      <div className="report-head">
        <Avatar name={name} />
        <span className="row-main">
          <span className="report-who">{person(accountId, name, 'report-name')}</span>
          <span className="row-sub">
            <span title={dateTime(at)}>{ago(at)}</span>
            <span className="sep" />
            <span className="nowrap">{reporter ? 'online' : 'offline'}</span>
          </span>
        </span>
        {closed ? null : claimedBy ? (
          <span className={mine ? 'badge you' : 'badge claimed'} title={`Claimed by ${claimedBy} ${ago(when(fs(r, 'claimedAt')))}`}>
            <span className="cut">{mine ? 'Yours' : `Claimed by ${claimedBy}`}</span>
          </span>
        ) : (
          <span className="badge new">New</span>
        )}
      </div>
      <p className="report-text">{fs(r, 'text')}</p>
      {nearby.length ? (
        <div className="near">
          <span className="hint">Nearby</span>
          {nearby.map((n) => (
            <span key={fs(n, 'accountId')} className="near-item">
              {person(fs(n, 'accountId'), fs(n, 'name') || shortId(fs(n, 'accountId')), 'badge', `${fn(n, 'distance')} m`)}
            </span>
          ))}
        </div>
      ) : null}
      {closed ? (
        <div className="report-foot">
          <span className="hint">
            {fs(r, 'closedBy') ? `Closed by ${fs(r, 'closedBy')}` : 'Closed'} · {ago(when(fs(r, 'closedAt')))}
            {fs(r, 'outcome') ? <span className="outcome">{fs(r, 'outcome')}</span> : null}
          </span>
          <button type="button" className="small" disabled={!!busy} onClick={() => doing('reopen', 'report.reopen', { reportId: id })}>
            {busy === 'reopen' ? <Spinner /> : <Icon name="restart" />}
            Reopen
          </button>
        </div>
      ) : closing ? (
        <div className="report-close">
          <div className="field-head">
            <label htmlFor={`outcome-${id}`}>How it ended (optional)</label>
            <Counter value={outcome.length} max={LIMITS.outcome} />
          </div>
          <textarea id={`outcome-${id}`} rows={2} maxLength={LIMITS.outcome} value={outcome} placeholder="Warned both players" onChange={(e) => setOutcome(e.target.value)} />
          <span className="hint">Only staff see this. The player hears that the report was closed.</span>
          <div className="actions">
            <button type="button" className="small" disabled={!!busy} onClick={() => setClosing(false)}>
              Cancel
            </button>
            <button type="button" className="small primary grow" disabled={!!busy} onClick={() => doing('close', 'report.close', { reportId: id, outcome: outcome.trim() }, () => setClosing(false))}>
              {busy === 'close' ? <Spinner /> : <Icon name="check" />}
              Close report
            </button>
          </div>
        </div>
      ) : (
        <div className="actions">
          {mine ? null : (
            <button type="button" className={claimedBy ? 'small grow' : 'small primary grow'} disabled={!!busy} onClick={() => doing('claim', 'report.claim', { reportId: id })}>
              {busy === 'claim' ? <Spinner /> : <Icon name="hand" />}
              {claimedBy ? 'Take over' : 'Claim'}
            </button>
          )}
          {canGo ? (
            <button type="button" className="small grow" disabled={!!busy} onClick={() => doing('goto', 'goto', { accountId })}>
              {busy === 'goto' ? <Spinner /> : <Icon name="arrow-up-right" />}
              Go to
            </button>
          ) : null}
          <button type="button" className="small grow" disabled={!!busy} onClick={() => setClosing(true)}>
            <Icon name="check" />
            Close
          </button>
        </div>
      )}
    </li>
  )
}
