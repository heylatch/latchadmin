import { run } from '../bridge'
import { ago, ahead, dateTime, fa, fs, shortId, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { ConfirmButton, Empty, Icon, Section, useBusy } from './ui'
import { ListsStatus, RefreshButton } from './WhitelistTab'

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
    <div className="stack">
      <ListsStatus lists={lists} />
      {lists.data ? (
        <Section
          title="Active bans"
          icon="ban"
          aside={
            <span className="head-tools">
              <span className="count">{bans.length}</span>
              <RefreshButton lists={lists} />
            </span>
          }
        >
          {bans.length === 0 ? (
            <Empty icon="shield-check" title="No active bans">
              Ban a player from their page in the Players tab. Bans from the panel show up here too.
            </Empty>
          ) : (
            <ul className="rows">
              {bans.map((b) => {
                const id = fs(b, 'id')
                const until = when(fs(b, 'until'))
                const at = when(fs(b, 'at'))
                const covers = COVERS.filter(([k]) => fs(b, k))
                return (
                  <li key={id} className="row-static ban">
                    <span className="ban-icon">
                      <Icon name="ban" />
                    </span>
                    <span className="row-main">
                      <span className="row-title">
                        {fs(b, 'name') || shortId(fs(b, 'accountId'))}
                        <span className={until ? 'badge' : 'badge danger'} title={until ? `Until ${dateTime(until)}` : undefined}>
                          {until ? `Ends ${ahead(until, now)}` : 'Permanent'}
                        </span>
                      </span>
                      <span className="row-text">{fs(b, 'reason')}</span>
                      <span className="row-sub" title={dateTime(at)}>
                        By {fs(b, 'by') || 'unknown'} · {ago(at)}
                      </span>
                      {covers.length ? (
                        <span className="covers">
                          <span className="hint">Also covers</span>
                          {covers.map(([, l]) => (
                            <span key={l} className="badge">
                              {l}
                            </span>
                          ))}
                        </span>
                      ) : null}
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
    </div>
  )
}
