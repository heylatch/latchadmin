import { actionWords, ago, clock, fa, fs, when, type Obj } from '../format'
import type { Lists } from './Panel'
import { Empty, Icon, Section } from './ui'
import { ListsStatus, RefreshButton } from './WhitelistTab'

// An icon per kind of entry; anything unknown gets a plain dot.
function iconFor(action: string): string {
  if (action === 'join' || action === 'link') return action === 'link' ? 'link' : 'log-in'
  if (action === 'leave') return 'log-out'
  if (action === 'rejected' || action === 'ban.evade') return 'alert'
  if (action === 'kick') return 'user-x'
  if (action === 'warn') return 'alert'
  if (action === 'ban') return 'gavel'
  if (action === 'unban') return 'shield-check'
  if (action.startsWith('whitelist.') || action.startsWith('request.')) return 'user-check'
  if (action === 'announce') return 'announce'
  if (action.startsWith('noclip.')) return 'feather'
  if (action.startsWith('godmode.')) return 'shield'
  if (action.startsWith('invisible.')) return 'eye-off'
  if (action === 'heal') return 'heart'
  if (action === 'revive') return 'heart-pulse'
  if (action === 'freeze' || action === 'unfreeze') return 'snowflake'
  if (action === 'goto') return 'arrow-up-right'
  if (action === 'bring') return 'arrow-down-left'
  if (action === 'waypoint') return 'map-pin'
  if (action === 'weather') return 'cloud'
  if (action === 'season') return 'leaf'
  if (action === 'time') return 'clock'
  if (action === 'report' || action.startsWith('report.')) return 'flag'
  if (action.startsWith('note.')) return 'note'
  if (action.startsWith('priority.')) return 'list'
  return 'history'
}

export function LogTab({ lists }: { lists: Lists }) {
  const log = (fa(lists.data, 'log') as Obj[]).slice(0, 50)
  const now = Date.now()
  return (
    <div className="stack">
      <ListsStatus lists={lists} />
      {lists.data ? (
        <Section title="Latest activity" icon="history" aside={<RefreshButton lists={lists} />}>
          {log.length === 0 ? (
            <Empty icon="list" title="Nothing logged yet">
              Joins, moderation and admin actions show up here as they happen.
            </Empty>
          ) : (
            <ol className="log">
              {log.map((e, i) => {
                const action = fs(e, 'action')
                const alert = action === 'ban.evade' || action === 'rejected'
                const bad = action === 'ban' || action === 'kick'
                const t = when(fs(e, 'at'))
                return (
                  <li key={i} className={alert ? 'log-row alert' : bad ? 'log-row bad' : 'log-row'}>
                    <span className="log-icon">
                      <Icon name={iconFor(action)} />
                    </span>
                    <span className="log-text">
                      <span className="log-line">
                        <strong>{fs(e, 'actor') || 'Someone'}</strong> {actionWords(action)}
                        {fs(e, 'target') ? (
                          <>
                            {' '}
                            <strong>{fs(e, 'target')}</strong>
                          </>
                        ) : null}
                      </span>
                      {fs(e, 'detail') && !action.startsWith('report') ? <span className="log-detail">{fs(e, 'detail') === 'adminsOnly' ? 'admins only' : fs(e, 'detail')}</span> : null}
                    </span>
                    <span className="log-meta">
                      <span className="log-time" title={clock(t)}>
                        {ago(t, now).replace(' ago', '')}
                      </span>
                      <span className="log-src">{fs(e, 'source') === 'panel' ? 'panel' : 'game'}</span>
                    </span>
                  </li>
                )
              })}
            </ol>
          )}
        </Section>
      ) : null}
    </div>
  )
}
