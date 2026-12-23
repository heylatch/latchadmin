import { useState } from 'react'
import { run } from '../bridge'
import { ago, dateTime, f, fa, fn, fs, shortId, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { Avatar, Callout, Choices, ConfirmButton, Empty, Icon, IconButton, Section, Skeleton, useBusy } from './ui'

export function ListsStatus({ lists }: { lists: Lists }) {
  if (lists.error)
    return (
      <Callout tone="bad" icon="alert">
        <div className="callout-row">
          <span>{lists.error}</span>
          <button type="button" className="small" onClick={lists.load} disabled={lists.loading}>
            <Icon name="refresh" />
            Retry
          </button>
        </div>
      </Callout>
    )
  if (!lists.data) return <Section title="Loading" icon="refresh">{<Skeleton rows={4} />}</Section>
  return null
}

export function RefreshButton({ lists }: { lists: Lists }) {
  return <IconButton icon="refresh" label="Refresh" className={lists.loading ? 'spinning' : undefined} onClick={lists.load} disabled={lists.loading} />
}

const MODES = [
  { value: 'everyone', label: 'Everyone', hint: 'Anyone who isn’t banned gets in.' },
  { value: 'admins', label: 'Admins only', hint: 'Only linked admins get in.' },
  { value: 'whitelist', label: 'Whitelist', hint: 'Listed players and linked admins get in.' },
]

export function WhitelistTab({ lists }: { lists: Lists }) {
  const [busy, go] = useBusy()
  const [q, setQ] = useState('')
  const wl = (f(lists.data, 'whitelist') ?? {}) as Obj
  const mode = fs(wl, 'mode')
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
    <div className="stack">
      <ListsStatus lists={lists} />
      {lists.data ? (
        <>
          <Section title="Who can join" icon="shield" aside={<RefreshButton lists={lists} />}>
            <Choices name="join-mode" label="Who can join" value={mode} options={MODES} disabled={!!busy} onChange={(v) => doing('set', 'whitelist.set', { mode: v })} />
          </Section>
          <Section title="Requests" icon="clock" aside={<span className={requests.length ? 'count hot' : 'count'}>{requests.length}</span>}>
            {requests.length === 0 ? (
              <Empty icon="user-check" title="No one is waiting">
                Players the whitelist turns away show up here to approve.
              </Empty>
            ) : (
              <ul className="rows">
                {requests.map((r) => {
                  const id = fs(r, 'accountId')
                  const tries = fn(r, 'tries')
                  const name = fs(r, 'name') || shortId(id)
                  return (
                    <li key={id} className="row-static">
                      <Avatar name={name} />
                      <span className="row-main">
                        <span className="row-title">{name}</span>
                        <span className="row-sub">
                          {fs(r, 'discordName') ? (
                            <>
                              <span>{fs(r, 'discordName')}</span>
                              <span className="sep" />
                            </>
                          ) : null}
                          {tries > 1 ? (
                            <>
                              <span className="nowrap">{tries} tries</span>
                              <span className="sep" />
                            </>
                          ) : null}
                          <span className="nowrap">{ago(when(fs(r, 'lastAt')))}</span>
                        </span>
                      </span>
                      <span className="row-actions">
                        <IconButton icon="check" label={`Approve ${name}`} className="approve" disabled={!!busy} onClick={() => doing(`a${id}`, 'request.approve', { accountId: id })} />
                        <IconButton icon="x" label={`Deny ${name}`} className="deny" disabled={!!busy} onClick={() => doing(`d${id}`, 'request.deny', { accountId: id })} />
                      </span>
                    </li>
                  )
                })}
              </ul>
            )}
          </Section>
          <Section title="On the list" icon="list" aside={<span className="count">{entries.length}</span>}>
            {entries.length > 6 ? (
              <div className="search filter">
                <Icon name="search" />
                <input type="search" placeholder="Filter by name or account ID" aria-label="Filter the whitelist" value={q} onChange={(e) => setQ(e.target.value)} />
              </div>
            ) : null}
            {shown.length === 0 ? (
              entries.length ? (
                <Empty icon="search" title="Nothing matches">
                  Try part of a name or an account ID.
                </Empty>
              ) : (
                <Empty icon="user-plus" title="The whitelist is empty">
                  Add players from their page in the Players tab, or approve a request.
                </Empty>
              )
            ) : (
              <ul className="rows">
                {shown.map((e) => {
                  const id = fs(e, 'accountId')
                  const name = fs(e, 'name') || shortId(id)
                  const added = when(fs(e, 'addedAt'))
                  return (
                    <li key={id} className="row-static">
                      <Avatar name={name} />
                      <span className="row-main">
                        <span className="row-title">
                          {name}
                          {fs(e, 'note') ? <span className="badge">{fs(e, 'note')}</span> : null}
                        </span>
                        <span className="row-sub" title={dateTime(added)}>
                          {fs(e, 'addedBy') ? `Added by ${fs(e, 'addedBy')} · ` : 'Added '}
                          {ago(added)}
                        </span>
                      </span>
                      <ConfirmButton
                        className="icon-btn danger-icon"
                        label={`Remove ${name} from the whitelist`}
                        confirm={<span className="confirm-text">Remove?</span>}
                        disabled={!!busy}
                        onConfirm={() => doing(`r${id}`, 'whitelist.remove', { accountId: id })}
                      >
                        <Icon name="trash" />
                      </ConfirmButton>
                    </li>
                  )
                })}
              </ul>
            )}
          </Section>
        </>
      ) : null}
    </div>
  )
}
