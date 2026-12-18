import { actionWords, clock, fa, fs, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { Empty, IconButton, Section } from './ui'
import { ListsStatus } from './WhitelistTab'

export function LogTab({ lists }: { lists: Lists }) {
  const log = (fa(lists.data, 'log') as Obj[]).slice(0, 50)
  return (
    <>
      <ListsStatus lists={lists} />
      {lists.data ? (
        <Section title="Latest 50" aside={<IconButton icon="refresh" label="Refresh" onClick={lists.load} disabled={lists.loading} />}>
          {log.length === 0 ? (
            <Empty>Nothing logged yet.</Empty>
          ) : (
            <ol className="log">
              {log.map((e, i) => {
                const action = fs(e, 'action')
                const alert = action === 'ban.evade' || action === 'rejected'
                return (
                  <li key={i} className={alert ? 'log-row alert' : 'log-row'}>
                    <span className="log-time mono">{clock(when(fs(e, 'at')))}</span>
                    <span className="log-text">
                      <strong>{fs(e, 'actor') || 'Someone'}</strong> {actionWords(action)}
                      {fs(e, 'target') ? (
                        <>
                          {' '}
                          <strong>{fs(e, 'target')}</strong>
                        </>
                      ) : null}
                      {fs(e, 'detail') ? <span className="log-detail">{fs(e, 'detail')}</span> : null}
                    </span>
                    <span className="log-src">{fs(e, 'source') === 'panel' ? 'panel' : 'game'}</span>
                  </li>
                )
              })}
            </ol>
          )}
        </Section>
      ) : null}
    </>
  )
}
