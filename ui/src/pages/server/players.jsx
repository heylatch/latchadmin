import { useEffect, useRef, useState } from "react"
import { Link, useSearchParams } from "react-router"
import { useTranslation } from "react-i18next"
import { CircleAlertIcon, EllipsisIcon, GavelIcon, HandIcon, InfoIcon, LockIcon, LogOutIcon, PlugZapIcon, PowerOffIcon, ShieldCheckIcon, SquareIcon, UsersIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Kbd } from "@/components/ui/kbd"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { EmptyState, Query, StaleNote } from "@/components/common"
import { AccountId, ActionDialog, ListDialog, PlayerSheet, capable } from "@/components/player-ui"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { formatDateTime, formatDuration } from "@/lib/format"
import { useCan, useSession } from "@/lib/session"
import { BansSection, HistorySection, LogSection, WhitelistSection } from "@/pages/server/players-lists"
import { QueueSection } from "@/pages/server/players-queue"
import { ReportsSection } from "@/pages/server/players-reports"

// The sub-tabs. A tab with several views shows a second switch above them; ?view= names the view, so links and
// messages can point at any of them.
const SECTIONS = [
  { id: "online", perm: "players.view" },
  { id: "reports", perm: "players.reports" },
  { id: "joining", perm: "players.whitelist", views: ["whitelist", "queue"] },
  { id: "bans", perm: "players.ban" },
  { id: "history", perm: "players.view" },
  { id: "log", perm: "players.view" },
]
const viewsOf = (s) => s.views ?? [s.id]

// The permissions that open this tab (any one of them).
export const PLAYER_PERMS = ["players.view", "players.whitelist", "players.kick", "players.ban", "players.reports"]
const INGAME_PERMS = [...PLAYER_PERMS, "ingame.self", "ingame.players", "ingame.world", "console.write"]

// resourceState: where the latchadmin resource stands on this server.
function resourceState(server, enabled, connected) {
  const st = server.status.state
  if (!enabled) return "off"
  if (st === "stopped" || st === "crashed") return "stopped"
  if (connected) return "connected"
  return "waiting"
}

const TONES = { connected: "bg-success", waiting: "bg-warning", stopped: "bg-muted-foreground/50", off: "bg-muted-foreground/50" }

// Strip: the resource's state, the menu key, who can join and whether the user's own in-game account is linked.
function Strip({ server, state, menuKey, joinMode }) {
  const { t } = useTranslation()
  const { user } = useSession()
  const can = useCan()
  const needsLink = !user.game && INGAME_PERMS.some(can)
  return (
    <Card className="flex flex-row flex-wrap items-center gap-x-6 gap-y-2 px-4 py-3 text-sm">
      <span className="flex items-center gap-2">
        <span className="text-muted-foreground">{t("players.strip.resource")}</span>
        <Badge variant="outline" className="gap-1.5 font-normal">
          <span className={`size-1.5 rounded-full ${TONES[state]}`} aria-hidden="true" />
          {t(`players.state.${state}`)}
        </Badge>
      </span>
      <span className="flex items-center gap-2">
        <span className="text-muted-foreground">{t("players.strip.menu")}</span>
        <Kbd className="font-mono">{menuKey}</Kbd>
      </span>
      {joinMode && (
        <span className="flex items-center gap-2">
          <span className="text-muted-foreground">{t("players.strip.whitelist")}</span>
          <span>{t(`players.wl.mode.${joinMode}`)}</span>
        </span>
      )}
      <span className="flex items-center gap-2 sm:ml-auto">
        {user.game ? (
          <span className="text-muted-foreground">{t("players.strip.linkedAs", { name: user.game.name || user.game.accountId })}</span>
        ) : needsLink ? (
          <>
            <span className="text-muted-foreground">{t("players.strip.notLinked")}</span>
            <Button size="xs" variant="outline" asChild>
              <Link to="/settings#in-game">{t("players.strip.linkAction")}</Link>
            </Button>
          </>
        ) : null}
      </span>
    </Card>
  )
}

// CapsNote lists what this game can't do, so the panel never offers a button that does nothing.
function CapsNote({ server, caps }) {
  const { t } = useTranslation()
  if (!caps) return null
  const missing = []
  if (caps.connecting === false) missing.push("connecting")
  if (caps.kick === false) missing.push("kick")
  if (caps.menu === false) missing.push("menu")
  if (!missing.length) return null
  return (
    <Alert>
      <InfoIcon aria-hidden="true" />
      <AlertTitle>{t("players.caps.title", { game: server.gameName })}</AlertTitle>
      <AlertDescription>
        <ul className="list-disc space-y-0.5 pl-4">
          {missing.map((m) => (
            <li key={m}>{t(`players.caps.${m}`)}</li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}

function OnlineSection({ server, query, state, caps, listed, onAction, onOpen }) {
  const { t } = useTranslation()
  const can = useCan()
  if (state === "off")
    return (
      <EmptyState icon={PowerOffIcon} title={t("players.online.offTitle")} description={t("players.online.offText")}>
        {can("server.settings") && (
          <Button size="sm" variant="outline" asChild>
            <Link to={`/servers/${server.id}/settings`}>{t("players.openSettings")}</Link>
          </Button>
        )}
      </EmptyState>
    )
  if (state === "stopped") return <EmptyState icon={SquareIcon} title={t("players.online.stoppedTitle")} description={t("players.online.stoppedText")} />
  return (
    <Query query={query}>
      {(d) => {
        if (!d.connected) return <EmptyState icon={PlugZapIcon} title={t("players.online.waitingTitle")} description={t("players.online.waitingText")} />
        const list = d.online ?? []
        if (!list.length) return <EmptyState icon={UsersIcon} title={t("players.online.emptyTitle")} description={t("players.online.emptyText")} />
        const items = (p) =>
          [
            can("players.kick") && capable(caps, "kick") && { kind: "kick", icon: LogOutIcon },
            can("players.kick") && capable(caps, "menu") && { kind: "warn", icon: HandIcon },
            can("players.ban") && (capable(caps, "kick") || capable(caps, "connecting")) && { kind: "ban", icon: GavelIcon, destructive: true },
            can("players.whitelist") && capable(caps, "connecting") && !listed.has(p.accountId) && { kind: "whitelist", icon: ShieldCheckIcon },
          ].filter(Boolean)
        return (
          <div className="space-y-2">
            <p className="text-sm text-muted-foreground" aria-live="polite">
              {t("players.online.count", { count: list.length })}
            </p>
            <div className="rounded-xl border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("players.name")}</TableHead>
                    <TableHead>{t("players.accountId")}</TableHead>
                    <TableHead className="hidden md:table-cell">
                      <span className="inline-flex items-center gap-1">
                        {t("players.ids.discordName")}
                        <Tooltip>
                          <TooltipTrigger asChild>
                            <button type="button" className="rounded-sm text-muted-foreground hover:text-foreground" aria-label={t("players.clientReported")}>
                              <CircleAlertIcon className="size-3.5" aria-hidden="true" />
                            </button>
                          </TooltipTrigger>
                          <TooltipContent className="max-w-64">{t("players.clientReportedHelp")}</TooltipContent>
                        </Tooltip>
                      </span>
                    </TableHead>
                    <TableHead className="hidden sm:table-cell">{t("players.online.since")}</TableHead>
                    <TableHead className="w-10">
                      <span className="sr-only">{t("common.actions")}</span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {list.map((p) => {
                    const acts = items(p)
                    return (
                      <TableRow key={p.accountId}>
                        <TableCell className="font-medium">
                          {can("players.view") ? (
                            <button type="button" className="rounded-sm text-left underline-offset-4 hover:underline" onClick={() => onOpen(p)}>
                              {p.name || "—"}
                            </button>
                          ) : (
                            p.name || "—"
                          )}
                        </TableCell>
                        <TableCell>
                          <AccountId value={p.accountId} />
                        </TableCell>
                        <TableCell className="hidden max-w-48 truncate text-muted-foreground md:table-cell" title={p.discordName ? t("players.reportedValue", { value: p.discordName }) : undefined}>
                          {p.discordName || "—"}
                        </TableCell>
                        <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell" title={formatDateTime(p.since)}>
                          {formatDuration(p.since)}
                        </TableCell>
                        <TableCell>
                          {acts.length > 0 && (
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <Button variant="ghost" size="icon-sm" aria-label={t("players.actionsFor", { name: p.name })}>
                                  <EllipsisIcon aria-hidden="true" />
                                </Button>
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end" className="w-52">
                                {acts.map((a) => (
                                  <DropdownMenuItem key={a.kind} variant={a.destructive ? "destructive" : undefined} onSelect={() => onAction(a.kind, p)}>
                                    <a.icon aria-hidden="true" />
                                    {t(`players.act.${a.kind}`)}
                                  </DropdownMenuItem>
                                ))}
                              </DropdownMenuContent>
                            </DropdownMenu>
                          )}
                        </TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            </div>
          </div>
        )
      }}
    </Query>
  )
}

// CountBadge is a number next to a tab's name; label says what it counts.
export function CountBadge({ n, label, variant }) {
  if (!n) return null
  return (
    <Badge variant={variant} className="tabular-nums">
      <span aria-hidden="true">{n}</span>
      <span className="sr-only">{label}</span>
    </Badge>
  )
}

export default function PlayersTab({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const [params, setParams] = useSearchParams()
  const sections = SECTIONS.filter((s) => can(s.perm))
  const wanted = params.get("view")
  const section = sections.find((s) => viewsOf(s).includes(wanted)) ?? sections[0]
  // A link to a view this user may not open lands on their first tab: say why, instead of showing another view as
  // if it were the one asked for.
  const denied = SECTIONS.find((s) => viewsOf(s).includes(wanted) && !can(s.perm))
  const view = section && (viewsOf(section).includes(wanted) ? wanted : viewsOf(section)[0])
  const players = useApi(() => api.players(server.id), [server.id], { poll: 5000, enabled: can("players.view") })
  const whitelist = useApi(() => api.whitelist(server.id), [server.id], { poll: 5000, enabled: can("players.whitelist") })
  const queue = useApi(() => api.queue(server.id), [server.id], { poll: 5000, enabled: section?.id === "joining" })
  const presets = useApi(api.presets, [], { poll: 60000, enabled: can("players.kick") || can("players.ban") })
  // dialog: {kind: kick|warn|ban|whitelist|priority, player, after}; sheet: the player whose details are open.
  const [dialog, setDialog] = useState(null)
  const [sheet, setSheet] = useState(null)
  // bump makes the lists below load again after an action taken here.
  const [bump, setBump] = useState(0)

  // caps stay null until the resource has said hello: then everything is offered.
  const caps = players.data?.caps ?? server.ingame?.caps ?? null
  const enabled = players.data?.enabled ?? server.notices?.enabled
  const connected = players.data?.connected ?? server.notices?.connected
  const state = resourceState(server, enabled, connected)
  const menuKey = players.data?.menuKey || server.menuKey || "F10"
  const joinMode = whitelist.data?.mode ?? players.data?.joinMode ?? server.ingame?.joinMode
  const requests = whitelist.data?.requests?.length ?? 0
  const onlineCount = state === "connected" ? (players.data?.online?.length ?? 0) : 0
  const openReports = server.ingame?.reports?.open ?? 0
  const reloadAll = () => (players.reload(), whitelist.reload(), setBump((n) => n + 1))
  const listed = new Set((whitelist.data?.entries ?? []).map((e) => e.accountId))
  const onAction = (kind, player, after) => setDialog({ kind, player, after })
  const openPlayer = (p) => setSheet({ accountId: p.accountId, name: p.name })

  // On a narrow screen the tabs scroll sideways: keep the current one in sight, also when a count makes them wider.
  // Only the bar moves, never the page.
  const bar = useRef(null)
  const setView = (v) => setParams((p) => (p.set("view", v), p), { replace: true })
  useEffect(() => {
    const box = bar.current?.getBoundingClientRect()
    const tab = bar.current?.querySelector("[data-state=active]")?.getBoundingClientRect()
    if (box && tab) bar.current.scrollLeft += tab.left + tab.width / 2 - (box.left + box.width / 2)
  }, [section?.id, openReports, requests, onlineCount])

  if (!sections.length) return <EmptyState icon={UsersIcon} title={t("players.noViewTitle")} description={t("players.noViewText")} />
  return (
    <div className="space-y-4">
      <Strip server={server} state={state} menuKey={menuKey} joinMode={joinMode} />
      <StaleNote query={players} />
      <CapsNote server={server} caps={caps} />
      {denied && (
        <Alert>
          <LockIcon aria-hidden="true" />
          <AlertDescription>{t("players.viewDenied", { view: t(`players.tabs.${wanted}`), permission: t(`perm.items.${denied.perm}.label`), shown: t(`players.tabs.${view}`) })}</AlertDescription>
        </Alert>
      )}
      <Tabs value={section.id} onValueChange={(id) => setView(viewsOf(sections.find((s) => s.id === id))[0])}>
        <div ref={bar} className="-mx-1 overflow-x-auto px-1 pb-1.5 [scrollbar-width:none]">
          <TabsList variant="line">
            {sections.map((s) => (
              <TabsTrigger key={s.id} value={s.id}>
                {t(`players.tabs.${s.id}`)}
                {s.id === "online" && <CountBadge variant="secondary" n={onlineCount} label={t("players.online.count", { count: onlineCount })} />}
                {s.id === "reports" && <CountBadge n={openReports} label={t("players.reports.badge", { n: openReports })} />}
                {s.id === "joining" && <CountBadge n={requests} label={t("players.wl.requestsBadge", { n: requests })} />}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>
      </Tabs>
      {section.views && (
        <ToggleGroup type="single" variant="outline" size="sm" value={view} onValueChange={(v) => v && setView(v)} aria-label={t(`players.tabs.${section.id}`)}>
          {section.views.map((v) => (
            <ToggleGroupItem key={v} value={v} className="gap-1.5 data-[state=on]:bg-muted">
              {t(`players.tabs.${v}`)}
              {v === "whitelist" && <CountBadge n={requests} label={t("players.wl.requestsBadge", { n: requests })} />}
              {v === "queue" && queue.data?.on && <CountBadge variant="outline" n={queue.data.total} label={t("players.queue.waiting", { n: queue.data.total })} />}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
      )}
      {view === "online" && <OnlineSection server={server} query={players} state={state} caps={caps} listed={listed} onAction={onAction} onOpen={openPlayer} />}
      {view === "reports" && <ReportsSection server={server} reload={reload} onOpen={can("players.view") ? openPlayer : null} />}
      {view === "queue" && <QueueSection server={server} reload={reload} query={queue} caps={caps} onAdd={() => setDialog({ kind: "priority", player: null })} onOpen={can("players.view") ? openPlayer : null} />}
      {view === "whitelist" && <WhitelistSection server={server} query={whitelist} caps={caps} onAdd={() => setDialog({ kind: "whitelist", player: null })} onOpen={can("players.view") ? openPlayer : null} />}
      {view === "bans" && <BansSection server={server} bump={bump} onBan={() => setDialog({ kind: "ban", player: null })} onOpen={can("players.view") ? openPlayer : null} />}
      {view === "history" && <HistorySection server={server} bump={bump} onOpen={openPlayer} />}
      {view === "log" && <LogSection server={server} bump={bump} />}
      {sheet && <PlayerSheet server={server} player={sheet} caps={caps} onClose={() => setSheet(null)} onAction={onAction} onChanged={reloadAll} />}
      {dialog && (dialog.kind === "whitelist" || dialog.kind === "priority") && (
        <ListDialog
          server={server}
          list={dialog.kind}
          player={dialog.player}
          onClose={() => setDialog(null)}
          onDone={() => {
            reloadAll()
            if (dialog.kind === "priority") queue.reload()
            dialog.after?.()
          }}
        />
      )}
      {dialog && dialog.kind !== "whitelist" && dialog.kind !== "priority" && (
        <ActionDialog server={server} kind={dialog.kind} player={dialog.player} presets={presets.data} onClose={() => setDialog(null)} onDone={() => (reloadAll(), dialog.after?.())} />
      )}
    </div>
  )
}
