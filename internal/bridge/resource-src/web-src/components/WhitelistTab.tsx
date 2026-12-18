import { useState } from 'react'
import { run } from '../bridge'
import { ago, dateTime, f, fa, fn, fs, shortId, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { ConfirmButton, Empty, IconButton, Section, Switch, useBusy } from './ui'

export function ListsStatus({ lists }: { lists: Lists }) {
  if (lists.error) return <div className="status bad">{lists.error}</div>
  if (!lists.data) return <div className="hint">{lists.loading ? 'Loading…' : ''}</div>
  return null
}

export function WhitelistTab({ lists }: { lists: Lists }) {
  const [busy, go] = useBusy()
  const [q, setQ] = useState('')
  const wl = (f(lists.data, 'whitelist') ?? {}) as Obj
  const on = f(wl, 'on') === true
  const entries = fa(wl, 'entries') as Obj[]
  const requests = fa(lists.data, 'requests') as Obj[]
  const doing = (key: string, op: string, args: Record<string, unknown>) =>
    go(key, async () => {
      const r = await run(op, args)
      if (r.ok) lists.load()
    })
  const needle = q.trim().toLowerCase()
  const shown = needle ? entries.filter((e) => fs(e, 'name').toLowerCase().includes(needle) || fs(e, 'accountId').startsWith(needle)) : entries

  return (
    <>
      <ListsStatus lists={lists} />
      {lists.data ? (
        <>
          <Section title="Whitelist" aside={<IconButton icon="refresh" label="Refresh" onClick={lists.load} disabled={lists.loading} />}>
            <Switch
              label={on ? 'On: only listed players get in' : 'Off: everyone gets in'}
              hint="Linked admins always get in."
              checked={on}
              disabled={!!busy}
              onChange={(v) => doing('set', 'whitelist.set', { on: v })}
            />
          </Section>
          <Section title={`Requests (${requests.length})`}>
            {requests.length === 0 ? (
              <Empty>No one is waiting. Players turned away by the whitelist show up here.</Empty>
            ) : (
              <ul className="rows">
                {requests.map((r) => {
                  const id = fs(r, 'accountId')
                  const tries = fn(r, 'tries')
                  return (
                    <li key={id} className="row-static">
                      <span className="row-main">
                        <span className="row-title">{fs(r, 'name') || shortId(id)}</span>
                        <span className="row-sub">
                          {fs(r, 'discordName') ? `${fs(r, 'discordName')} · ` : ''}
                          {tries > 1 ? `${tries} tries, ` : ''}last {ago(when(fs(r, 'lastAt')))}
                        </span>
                      </span>
                      <span className="row-actions">
                        <button type="button" className="primary small" disabled={!!busy} onClick={() => doing(`a${id}`, 'request.approve', { accountId: id })}>
                          Approve
                        </button>
                        <button type="button" className="small" disabled={!!busy} onClick={() => doing(`d${id}`, 'request.deny', { accountId: id })}>
                          Deny
                        </button>
                      </span>
                    </li>
                  )
                })}
              </ul>
            )}
          </Section>
          <Section title={`On the list (${entries.length})`}>
            {entries.length > 6 ? (
              <input type="search" className="filter" placeholder="Filter by name or account ID" aria-label="Filter the whitelist" value={q} onChange={(e) => setQ(e.target.value)} />
            ) : null}
            {shown.length === 0 ? (
              <Empty>{entries.length ? 'Nothing matches.' : 'The whitelist is empty.'}</Empty>
            ) : (
              <ul className="rows">
                {shown.map((e) => {
                  const id = fs(e, 'accountId')
                  return (
                    <li key={id} className="row-static">
                      <span className="row-main">
                        <span className="row-title">{fs(e, 'name') || shortId(id)}</span>
                        <span className="row-sub">
                          {fs(e, 'addedBy') ? `added by ${fs(e, 'addedBy')}, ` : ''}
                          {dateTime(when(fs(e, 'addedAt')))}
                          {fs(e, 'note') ? ` · ${fs(e, 'note')}` : ''}
                        </span>
                      </span>
                      <ConfirmButton className="danger small" confirm="Remove?" disabled={!!busy} onConfirm={() => doing(`r${id}`, 'whitelist.remove', { accountId: id })}>
                        Remove
                      </ConfirmButton>
                    </li>
                  )
                })}
              </ul>
            )}
          </Section>
        </>
      ) : null}
    </>
  )
}
