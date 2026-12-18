import { run } from '../bridge'
import { dateTime, fa, fs, shortId, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { ConfirmButton, Empty, IconButton, Section, useBusy } from './ui'
import { ListsStatus } from './WhitelistTab'

const COVERS: Array<[string, string]> = [
  ['steamId', 'Steam'],
  ['discordId', 'Discord'],
  ['hardwareId', 'Hardware'],
]

export function BansTab({ lists }: { lists: Lists }) {
  const [busy, go] = useBusy()
  const now = Date.now()
  // the panel sends active bans; anything already over is left out here as well
  const bans = (fa(lists.data, 'bans') as Obj[]).filter((b) => {
    const until = when(fs(b, 'until'))
    return !when(fs(b, 'liftedAt')) && (until === null || until > now)
  })
  return (
    <>
      <ListsStatus lists={lists} />
      {lists.data ? (
        <Section title={`Active bans (${bans.length})`} aside={<IconButton icon="refresh" label="Refresh" onClick={lists.load} disabled={lists.loading} />}>
          {bans.length === 0 ? (
            <Empty>No active bans.</Empty>
          ) : (
            <ul className="rows">
              {bans.map((b) => {
                const id = fs(b, 'id')
                const until = when(fs(b, 'until'))
                const covers = COVERS.filter(([k]) => fs(b, k))
                return (
                  <li key={id} className="row-static ban">
                    <span className="row-main">
                      <span className="row-title">
                        {fs(b, 'name') || shortId(fs(b, 'accountId'))}
                        <span className={until ? 'badge' : 'badge danger'}>{until ? `until ${dateTime(until)}` : 'Permanent'}</span>
                      </span>
                      <span className="row-text">{fs(b, 'reason')}</span>
                      <span className="row-sub">
                        by {fs(b, 'by') || 'unknown'}, {dateTime(when(fs(b, 'at')))}
                        {covers.length ? ` · also covers ${covers.map(([, l]) => l).join(', ')}` : ''}
                      </span>
                    </span>
                    <ConfirmButton className="small" confirm="Lift it?" disabled={!!busy} onConfirm={() => go(id, async () => (await run('unban', { banId: id })).ok && lists.load())}>
                      Lift
                    </ConfirmButton>
                  </li>
                )
              })}
            </ul>
          )}
        </Section>
      ) : null}
    </>
  )
}
