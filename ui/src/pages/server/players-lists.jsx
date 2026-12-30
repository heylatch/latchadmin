import { useEffect, useState } from "react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { CheckIcon, GavelIcon, HistoryIcon, ListChecksIcon, PlusIcon, ScrollTextIcon, SearchIcon, TriangleAlertIcon, XIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Input } from "@/components/ui/input"
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ConfirmDialog, EmptyState, ErrorNote, Query, Section } from "@/components/common"
import { AccountId, Actor, AutoBadge, Covers, LiftDialog, LogAction, banEnd, bannedBy, capable, pastLine, shortId, shownDetail } from "@/components/player-ui"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { formatDateTime, formatRelative, formatSeconds } from "@/lib/format"
import { useCan, useSession } from "@/lib/session"
import { cn } from "@/lib/utils"

// useDebounced follows a value after it stopped changing for `ms`.
function useDebounced(value, ms = 300) {
  const [v, setV] = useState(value)
  useEffect(() => {
    const id = setTimeout(() => setV(value), ms)
    return () => clearTimeout(id)
  }, [value, ms])
  return v
}

export const matches = (q, ...fields) => !q || fields.some((f) => String(f ?? "").toLowerCase().includes(q))

// PlayerName is the player's name, a button opening their details when the user may see them.
export function PlayerName({ entry, onOpen }) {
  const name = entry.name || shortId(entry.accountId)
  if (!onOpen) return <span className="font-medium">{name}</span>
  return (
    <button type="button" className="rounded-sm text-left font-medium underline-offset-4 hover:underline" onClick={() => onOpen(entry)}>
      {name}
    </button>
  )
}

function SearchBox({ value, onChange, label, className }) {
  return (
    <div className={cn("relative max-w-xs flex-1", className)}>
      <SearchIcon className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
      <Input value={value} onChange={(e) => onChange(e.target.value)} placeholder={label} aria-label={label} className="h-8 pl-8" />
    </div>
  )
}

// EntryList is a list of players staff put together by hand (the whitelist, the queue's priority list): search, add,
// remove. ns is where its texts are.
export function EntryList({ ns, entries, description, onAdd, onOpen, onRemove }) {
  const { t } = useTranslation()
  const [filter, setFilter] = useState("")
  const f = filter.trim().toLowerCase()
  const rows = entries.filter((e) => matches(f, e.name, e.accountId, e.note))
  return (
    <Section
      title={t(`${ns}.entries`, { n: entries.length })}
      description={description}
      action={
        <Button size="sm" variant="outline" onClick={onAdd}>
          <PlusIcon aria-hidden="true" />
          {t("players.wl.addPlayer")}
        </Button>
      }>
      {entries.length > 0 && <SearchBox value={filter} onChange={setFilter} label={t(`${ns}.search`)} />}
      {!entries.length ? (
        <EmptyState icon={ListChecksIcon} title={t(`${ns}.emptyTitle`)} description={t(`${ns}.emptyText`)} />
      ) : !rows.length ? (
        <EmptyState icon={SearchIcon} title={t("players.noMatch", { query: filter })}>
          <Button variant="outline" size="sm" onClick={() => setFilter("")}>
            {t("players.clearSearch")}
          </Button>
        </EmptyState>
      ) : (
        <div className="rounded-xl border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead>{t("players.name")}</TableHead>
                <TableHead>{t("players.accountId")}</TableHead>
                <TableHead className="hidden md:table-cell">{t("players.wl.note")}</TableHead>
                <TableHead className="hidden lg:table-cell">{t("players.wl.addedCol")}</TableHead>
                <TableHead className="w-10">
                  <span className="sr-only">{t("common.actions")}</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((e) => (
                <TableRow key={e.accountId}>
                  <TableCell>
                    <PlayerName entry={e} onOpen={onOpen} />
                  </TableCell>
                  <TableCell>
                    <AccountId value={e.accountId} />
                  </TableCell>
                  <TableCell className="hidden max-w-64 truncate text-muted-foreground md:table-cell" title={e.note || undefined}>
                    {e.note || "—"}
                  </TableCell>
                  <TableCell className="hidden text-muted-foreground lg:table-cell">{t("players.detail.byAt", { by: e.addedBy || "?", when: formatDateTime(e.addedAt) })}</TableCell>
                  <TableCell>
                    <Button variant="ghost" size="icon-sm" onClick={() => onRemove(e)} aria-label={t(`${ns}.removeFor`, { name: e.name || e.accountId })}>
                      <XIcon aria-hidden="true" />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </Section>
  )
}

// ---------- Who can join ----------

const JOIN_MODES = ["everyone", "admins", "whitelist"]

export function WhitelistSection({ server, query, caps, onAdd, onOpen }) {
  const { t } = useTranslation()
  const can = useCan()
  const { user } = useSession()
  // asking: the stricter mode waiting for a yes; switching: the mode being saved.
  const [asking, setAsking] = useState(null)
  const [switching, setSwitching] = useState(null)
  const [removing, setRemoving] = useState(null)
  const [busy, setBusy] = useState(null)

  async function setMode(mode) {
    setSwitching(mode)
    try {
      query.setData(await api.setJoinMode(server.id, mode))
      toast.success(t("players.wl.saved", { mode: t(`players.wl.mode.${mode}`) }))
    } catch (err) {
      toast.error(err.message)
    } finally {
      setSwitching(null)
    }
  }

  async function answer(r, approve) {
    setBusy(r.accountId)
    try {
      query.setData(await (approve ? api.approveRequest(server.id, r.accountId) : api.denyRequest(server.id, r.accountId)))
      toast.success(t(approve ? "players.wl.approved" : "players.wl.denied", { name: r.name || shortId(r.accountId) }))
    } catch (err) {
      toast.error(err.message)
    } finally {
      setBusy(null)
    }
  }

  return (
    <Query query={query}>
      {(wl) => {
        const entries = wl.entries ?? []
        const requests = wl.requests ?? []
        const admins = wl.admins ?? []
        const limited = wl.mode !== "everyone"
        const resourceOff = server.notices?.enabled === false
        const requestsSection = (
          <Section title={t("players.wl.requests", { n: requests.length })} description={t("players.wl.requestsText")}>
            {requests.length ? (
              <div className="rounded-xl border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("players.name")}</TableHead>
                      <TableHead>{t("players.accountId")}</TableHead>
                      <TableHead className="hidden md:table-cell">{t("players.ids.discordName")}</TableHead>
                      <TableHead className="hidden sm:table-cell">{t("players.wl.lastTry")}</TableHead>
                      <TableHead className="text-right">
                        <span className="sr-only">{t("common.actions")}</span>
                      </TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {requests.map((r) => (
                      <TableRow key={r.accountId}>
                        <TableCell>
                          <PlayerName entry={r} onOpen={onOpen} />
                        </TableCell>
                        <TableCell>
                          <AccountId value={r.accountId} />
                        </TableCell>
                        <TableCell className="hidden max-w-48 truncate text-muted-foreground md:table-cell" title={r.discordName ? t("players.reportedValue", { value: r.discordName }) : undefined}>
                          {r.discordName || "—"}
                        </TableCell>
                        <TableCell className="hidden text-muted-foreground sm:table-cell" title={formatDateTime(r.lastAt)}>
                          {formatRelative(r.lastAt)}
                          {r.tries > 1 && <span className="text-xs"> · {t("players.wl.tries", { count: r.tries })}</span>}
                        </TableCell>
                        <TableCell>
                          <div className="flex justify-end gap-1.5">
                            <Button size="sm" variant="outline" disabled={busy === r.accountId} onClick={() => answer(r, true)}>
                              {busy === r.accountId ? <Spinner /> : <CheckIcon aria-hidden="true" />}
                              {t("players.wl.approve")}
                            </Button>
                            <Button size="sm" variant="ghost" disabled={busy === r.accountId} onClick={() => answer(r, false)}>
                              {t("players.wl.deny")}
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            ) : (
              <p className="rounded-xl border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">{t(wl.mode === "whitelist" ? "players.wl.noRequests" : "players.wl.noRequestsOff")}</p>
            )}
          </Section>
        )
        return (
          <div className="space-y-6">
            {wl.mode === "whitelist" && requests.length > 0 && requestsSection}
            <Card>
              <CardHeader>
                <CardTitle id="join-title">{t("players.wl.title")}</CardTitle>
                <CardDescription>{t("players.wl.text")}</CardDescription>
              </CardHeader>
              <CardContent className="space-y-4">
                <RadioGroup value={switching ?? wl.mode} onValueChange={(v) => (v === "everyone" ? setMode(v) : setAsking(v))} aria-labelledby="join-title" className="gap-2" disabled={Boolean(switching)}>
                  {JOIN_MODES.map((m) => (
                    <label key={m} htmlFor={`join-${m}`} className="flex items-start gap-3 rounded-lg border p-3 has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-ring has-data-[state=checked]:border-foreground/40 has-data-[state=checked]:bg-muted/50">
                      <RadioGroupItem id={`join-${m}`} value={m} className="mt-0.5" />
                      <span className="min-w-0">
                        <span className="block text-sm font-medium">{t(`players.wl.mode.${m}`)}</span>
                        <span className="block text-sm text-muted-foreground">{t(`players.wl.mode.${m}Help`)}</span>
                      </span>
                    </label>
                  ))}
                </RadioGroup>
                {resourceOff && (
                  <Alert variant={limited ? "destructive" : "default"}>
                    <TriangleAlertIcon aria-hidden="true" />
                    <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                      <span>{t("players.wl.resourceOff")}</span>
                      {can("server.settings") && (
                        <Button size="sm" variant="outline" asChild>
                          <Link to={`/servers/${server.id}/settings`}>{t("players.openSettings")}</Link>
                        </Button>
                      )}
                    </AlertDescription>
                  </Alert>
                )}
                {!capable(caps, "connecting") && (
                  <Alert variant={limited ? "destructive" : "default"}>
                    <TriangleAlertIcon aria-hidden="true" />
                    <AlertDescription>{t("players.wl.noConnecting", { game: server.gameName })}</AlertDescription>
                  </Alert>
                )}
                {limited && admins.length > 0 && <p className="text-sm break-words text-muted-foreground">{t("players.wl.alwaysIn", { names: admins.join(", ") })}</p>}
                {wl.mode === "admins" && !admins.includes(user.username) && (
                  <Alert variant={admins.length ? "default" : "destructive"}>
                    <TriangleAlertIcon aria-hidden="true" />
                    <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                      <span>{t(admins.length ? "players.wl.notYou" : "players.wl.noAdmins")}</span>
                      {!user.game && (
                        <Button size="sm" variant="outline" asChild>
                          <Link to="/settings#in-game">{t("players.strip.linkAction")}</Link>
                        </Button>
                      )}
                    </AlertDescription>
                  </Alert>
                )}
                {wl.mode === "whitelist" && !entries.length && (
                  <Alert>
                    <TriangleAlertIcon aria-hidden="true" />
                    <AlertDescription>{t("players.wl.emptyOn")}</AlertDescription>
                  </Alert>
                )}
              </CardContent>
            </Card>

            {(wl.mode !== "whitelist" || !requests.length) && requestsSection}
            <EntryList ns="players.wl" entries={entries} description={wl.mode !== "whitelist" && entries.length ? t("players.wl.listUnused") : undefined} onAdd={onAdd} onOpen={onOpen} onRemove={setRemoving} />

            <ConfirmDialog
              open={asking === "admins"}
              onOpenChange={(o) => !o && setAsking(null)}
              title={t("players.wl.adminsTitle")}
              description={t("players.wl.adminsText", { n: admins.length })}
              confirmLabel={t("players.wl.onConfirm")}
              onConfirm={() => setMode("admins")}>
              {!admins.includes(user.username) && <p className="text-sm text-warning">{t(admins.length ? "players.wl.notYou" : "players.wl.noAdmins")}</p>}
            </ConfirmDialog>
            <ConfirmDialog
              open={asking === "whitelist"}
              onOpenChange={(o) => !o && setAsking(null)}
              title={t("players.wl.onTitle")}
              description={t("players.wl.onText", { n: entries.length })}
              confirmLabel={t("players.wl.onConfirm")}
              onConfirm={() => setMode("whitelist")}
            />
            <ConfirmDialog
              open={Boolean(removing)}
              onOpenChange={(o) => !o && setRemoving(null)}
              title={t("players.wl.removeTitle", { name: removing?.name || shortId(removing?.accountId) })}
              description={t("players.wl.removeText")}
              confirmLabel={t("players.wl.remove")}
              destructive
              onConfirm={async () => {
                query.setData(await api.removeWhitelist(server.id, removing.accountId))
              }}
            />
          </div>
        )
      }}
    </Query>
  )
}

// ---------- Bans ----------

export function BansSection({ server, bump, onBan, onOpen }) {
  const { t } = useTranslation()
  const query = useApi(() => api.bans(server.id), [server.id, bump], { poll: 15000 })
  const [show, setShow] = useState("active")
  const [lifting, setLifting] = useState(null)
  const [filter, setFilter] = useState("")
  const f = filter.trim().toLowerCase()

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center gap-3">
        <ToggleGroup type="single" variant="outline" size="sm" value={show} onValueChange={(v) => v && setShow(v)} aria-label={t("players.bans.show")}>
          <ToggleGroupItem value="active" className="data-[state=on]:bg-muted">
            {t("players.bans.activeN", { n: query.data?.filter((b) => b.active).length ?? 0 })}
          </ToggleGroupItem>
          <ToggleGroupItem value="past" className="data-[state=on]:bg-muted">
            {t("players.bans.pastN", { n: query.data?.filter((b) => !b.active).length ?? 0 })}
          </ToggleGroupItem>
        </ToggleGroup>
        {query.data?.length > 0 && <SearchBox value={filter} onChange={setFilter} label={t("players.bans.search")} />}
        <Button size="sm" variant="outline" className="ml-auto" onClick={onBan}>
          <GavelIcon aria-hidden="true" />
          {t("players.bans.add")}
        </Button>
      </div>
      <p className="text-sm text-muted-foreground">{t("players.bans.idsNote")}</p>
      <Query query={query}>
        {(all) => {
          const list = all.filter((b) => (show === "active" ? b.active : !b.active))
          const rows = list.filter((b) => matches(f, b.name, b.accountId, b.reason, b.by))
          if (!list.length)
            return show === "active" ? (
              <EmptyState icon={GavelIcon} title={t("players.bans.emptyTitle")} description={t("players.bans.emptyText")} />
            ) : (
              <EmptyState icon={HistoryIcon} title={t("players.bans.pastEmpty")} />
            )
          if (!rows.length)
            return (
              <EmptyState icon={SearchIcon} title={t("players.noMatch", { query: filter })}>
                <Button variant="outline" size="sm" onClick={() => setFilter("")}>
                  {t("players.clearSearch")}
                </Button>
              </EmptyState>
            )
          return (
            <div className="rounded-xl border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("players.name")}</TableHead>
                    <TableHead>{t("players.bans.reason")}</TableHead>
                    <TableHead className="hidden lg:table-cell">{t("players.bans.covers")}</TableHead>
                    <TableHead className="hidden md:table-cell">{t("players.bans.bannedCol")}</TableHead>
                    <TableHead>{show === "active" ? t("players.bans.ends") : t("players.bans.endedCol")}</TableHead>
                    {show === "active" && (
                      <TableHead className="w-10">
                        <span className="sr-only">{t("common.actions")}</span>
                      </TableHead>
                    )}
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rows.map((b) => (
                    <TableRow key={b.id}>
                      <TableCell>
                        <PlayerName entry={b} onOpen={onOpen} />
                        <div>
                          <AccountId value={b.accountId} className="text-muted-foreground" />
                        </div>
                      </TableCell>
                      <TableCell className="max-w-64 text-sm break-words whitespace-normal">
                        {b.reason || "—"}
                        {b.auto && (
                          <div className="mt-1">
                            <AutoBadge />
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="hidden lg:table-cell">
                        <Covers ban={b} />
                      </TableCell>
                      <TableCell className="hidden text-muted-foreground md:table-cell">{bannedBy(t, b)}</TableCell>
                      <TableCell className="text-sm whitespace-normal">{show === "active" ? banEnd(t, b) : pastLine(t, b)}</TableCell>
                      {show === "active" && (
                        <TableCell>
                          <Button size="sm" variant="outline" onClick={() => setLifting(b)}>
                            {t("players.bans.lift")}
                          </Button>
                        </TableCell>
                      )}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )
        }}
      </Query>
      <LiftDialog server={server} ban={lifting} onClose={() => setLifting(null)} onDone={query.reload} />
    </div>
  )
}

// ---------- History ----------

export function HistorySection({ server, bump, onOpen }) {
  const { t } = useTranslation()
  const [q, setQ] = useState("")
  const dq = useDebounced(q.trim())
  const query = useApi(() => api.playerHistory(server.id, dq), [server.id, dq, bump], { poll: 30000 })

  return (
    <div className="space-y-4">
      <SearchBox value={q} onChange={setQ} label={t("players.history.search")} />
      <Query query={query}>
        {(list) => {
          if (!list.length)
            return dq ? (
              <EmptyState icon={SearchIcon} title={t("players.noMatch", { query: dq })}>
                <Button variant="outline" size="sm" onClick={() => setQ("")}>
                  {t("players.clearSearch")}
                </Button>
              </EmptyState>
            ) : (
              <EmptyState icon={HistoryIcon} title={t("players.history.emptyTitle")} description={t("players.history.emptyText")} />
            )
          return (
            <div className="rounded-xl border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("players.name")}</TableHead>
                    <TableHead className="hidden sm:table-cell">{t("players.accountId")}</TableHead>
                    <TableHead>{t("players.history.lastSeen")}</TableHead>
                    <TableHead className="hidden md:table-cell">{t("players.history.playtime")}</TableHead>
                    <TableHead className="hidden lg:table-cell">{t("players.history.sessions")}</TableHead>
                    <TableHead>{t("players.history.flags")}</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {list.map((p) => (
                    <TableRow key={p.accountId}>
                      <TableCell>
                        <PlayerName entry={p} onOpen={onOpen} />
                        {p.names?.length > 1 && <p className="max-w-48 truncate text-xs text-muted-foreground" title={p.names.join(", ")}>{t("players.history.aka", { names: p.names.filter((n) => n !== p.name).join(", ") })}</p>}
                      </TableCell>
                      <TableCell className="hidden sm:table-cell">
                        <AccountId value={p.accountId} />
                      </TableCell>
                      <TableCell className="text-muted-foreground" title={formatDateTime(p.lastAt)}>
                        {p.online ? (
                          <Badge variant="outline" className="gap-1.5 font-normal text-foreground">
                            <span className="size-1.5 rounded-full bg-success" aria-hidden="true" />
                            {t("players.online.badge")}
                          </Badge>
                        ) : (
                          formatRelative(p.lastAt)
                        )}
                      </TableCell>
                      <TableCell className="hidden tabular-nums md:table-cell">{formatSeconds(p.playtimeSec)}</TableCell>
                      <TableCell className="hidden tabular-nums lg:table-cell">{p.sessions ?? 0}</TableCell>
                      <TableCell>
                        <span className="flex flex-wrap gap-1">
                          {p.whitelisted && <Badge variant="secondary">{t("players.flags.whitelisted")}</Badge>}
                          {p.banned && <Badge variant="destructive">{t("players.flags.banned")}</Badge>}
                          {p.warnings > 0 && (
                            <Badge variant="outline" className="font-normal">
                              {t("players.flags.warnings", { count: p.warnings })}
                            </Badge>
                          )}
                          {p.notes > 0 && (
                            <Badge variant="outline" className="font-normal">
                              {t("players.flags.notes", { count: p.notes })}
                            </Badge>
                          )}
                          {!p.whitelisted && !p.banned && !p.warnings && !p.notes && <span className="text-muted-foreground">—</span>}
                        </span>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )
        }}
      </Query>
    </div>
  )
}

// ---------- Log ----------

const PAGE = 100
const entryKey = (e) => `${e.at}|${e.action}|${e.actorId ?? e.actor}|${e.targetId ?? e.target ?? ""}`

export function LogSection({ server, bump }) {
  const { t } = useTranslation()
  const [q, setQ] = useState("")
  const dq = useDebounced(q.trim())
  const key = `${server.id}|${dq}|${bump}`
  const first = useApi(() => api.playerLog(server.id, { q: dq, limit: PAGE }), [server.id, dq, bump], { poll: 10000 })
  // Older pages, loaded on request; they belong to one filter (key) and are dropped when it changes.
  const [older, setOlder] = useState({ key: "", entries: [], done: false })
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(null)
  const mine = older.key === key ? older : { entries: [], done: false }

  const seen = new Set()
  const entries = [...(first.data ?? []), ...mine.entries].filter((e) => {
    const k = entryKey(e)
    if (seen.has(k)) return false
    seen.add(k)
    return true
  })
  const more = !mine.done && (mine.entries.length ? true : (first.data?.length ?? 0) >= PAGE)

  async function loadMore() {
    const last = entries[entries.length - 1]
    if (!last) return
    setLoading(true)
    setError(null)
    try {
      const page = await api.playerLog(server.id, { before: last.at, q: dq, limit: PAGE })
      setOlder({ key, entries: [...mine.entries, ...page], done: page.length < PAGE })
    } catch (err) {
      setError(err)
    } finally {
      setLoading(false)
    }
  }

  return (
    <div className="space-y-4">
      <SearchBox value={q} onChange={setQ} label={t("players.log.search")} />
      <Query query={first}>
        {() =>
          !entries.length ? (
            dq ? (
              <EmptyState icon={SearchIcon} title={t("players.noMatch", { query: dq })}>
                <Button variant="outline" size="sm" onClick={() => setQ("")}>
                  {t("players.clearSearch")}
                </Button>
              </EmptyState>
            ) : (
              <EmptyState icon={ScrollTextIcon} title={t("players.log.emptyTitle")} description={t("players.log.emptyText")} />
            )
          ) : (
            <div className="space-y-3">
              <div className="rounded-xl border">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>{t("players.log.when")}</TableHead>
                      <TableHead>{t("players.log.by")}</TableHead>
                      <TableHead className="hidden md:table-cell">{t("players.log.sourceCol")}</TableHead>
                      <TableHead>{t("players.log.action")}</TableHead>
                      <TableHead>{t("players.log.player")}</TableHead>
                      <TableHead className="hidden lg:table-cell">{t("players.log.details")}</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {entries.map((e) => (
                      <TableRow key={entryKey(e)} className={e.action === "ban.evade" ? "bg-destructive/5 hover:bg-destructive/10" : undefined}>
                        <TableCell className="whitespace-nowrap text-muted-foreground tabular-nums" title={formatDateTime(e.at)}>
                          {formatDateTime(e.at)}
                        </TableCell>
                        <TableCell>
                          <Actor entry={e} />
                        </TableCell>
                        <TableCell className="hidden text-muted-foreground md:table-cell">{t(`players.log.source.${e.source}`, { defaultValue: e.source })}</TableCell>
                        <TableCell>
                          <LogAction entry={e} />
                        </TableCell>
                        <TableCell>{e.target || <span className="text-muted-foreground">—</span>}</TableCell>
                        <TableCell className="hidden max-w-sm truncate text-muted-foreground lg:table-cell" title={shownDetail(t, e) || undefined}>
                          {shownDetail(t, e)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
              <ErrorNote error={error} />
              {more ? (
                <div className="flex justify-center">
                  <Button variant="outline" size="sm" onClick={loadMore} disabled={loading}>
                    {loading && <Spinner />}
                    {t("players.log.more")}
                  </Button>
                </div>
              ) : (
                <p className="text-center text-xs text-muted-foreground">{t("players.log.end")}</p>
              )}
            </div>
          )
        }
      </Query>
    </div>
  )
}

