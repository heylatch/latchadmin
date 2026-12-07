import { Link, useOutletContext } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ArrowUpCircleIcon, FolderInputIcon, HourglassIcon, OctagonXIcon, PlayIcon, PlusIcon, RotateCwIcon, ServerIcon, SirenIcon, SquareIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { ConfirmButton, EmptyState, PageHeader, Query, StateBadge } from "@/components/common"
import { api } from "@/lib/api"
import { formatBytes, formatDuration, formatSoon } from "@/lib/format"
import { useCan, useSession } from "@/lib/session"
import { newer } from "@/lib/version"

export function ServerControls({ server, onChange, size = "sm" }) {
  const { t } = useTranslation()
  const can = useCan()
  if (!can("server.control")) return null
  const state = server.status.state
  const act = async (action) => {
    await api.serverAction(server.id, action)
    toast.success(t(`server.toast.${action}`, { name: server.name }))
    onChange?.()
  }
  const run = (action) => act(action).catch((err) => toast.error(err.message))
  const busy = state === "stopping" || state === "updating" || Boolean(server.job)
  if (state === "running" || state === "starting") {
    // Stopping or restarting a server people play on disconnects them: ask first (not while it's still starting).
    const players = server.status.players ?? 0
    const who = players > 0 ? t("server.playersKicked", { count: players }) : t("server.nobodyOnline")
    const button = (action, Icon, label) =>
      state === "running" ? (
        <ConfirmButton
          variant="outline"
          size={size}
          disabled={busy}
          title={t(`server.${action}Title`, { name: server.name })}
          description={who}
          confirmLabel={label}
          destructive={action === "stop" && players > 0}
          onConfirm={() => act(action)}
        >
          <Icon aria-hidden="true" />
          {label}
        </ConfirmButton>
      ) : (
        <Button variant="outline" size={size} disabled={busy} onClick={() => run(action)}>
          <Icon aria-hidden="true" />
          {label}
        </Button>
      )
    return (
      <>
        {button("restart", RotateCwIcon, t("server.restart"))}
        {button("stop", SquareIcon, t("server.stop"))}
      </>
    )
  }
  return (
    <Button size={size} disabled={busy} onClick={() => run("start")}>
      <PlayIcon aria-hidden="true" />
      {t("server.start")}
    </Button>
  )
}

function Stat({ label, value }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate text-sm font-medium tabular-nums">{value}</dd>
    </div>
  )
}

function ServerCard({ server, onChange }) {
  const { t } = useTranslation()
  const s = server.status
  const up = s.state === "running" || s.state === "starting"
  const latest = server.update?.latest
  const outdated = latest && server.version && newer(latest, server.version)
  const max = s.maxPlayers || s.health?.maxPlayers
  return (
    <Card className="gap-4">
      <CardHeader>
        <CardTitle className="truncate">
          <Link to={`/servers/${server.id}`} className="hover:underline">
            {server.name}
          </Link>
        </CardTitle>
        <CardDescription>
          {server.gameName} {server.version ? <span className="font-mono">{server.version}</span> : t("server.versionUnknown")}
        </CardDescription>
        <CardAction>
          <StateBadge state={s.state} />
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-3">
        <dl className="grid grid-cols-4 gap-3">
          <Stat label={t("server.uptime")} value={up ? formatDuration(s.startedAt) : "—"} />
          <Stat label="CPU" value={up && s.cpu != null ? `${Math.round(s.cpu)}%` : "—"} />
          <Stat label={t("server.memory")} value={up && s.memBytes ? formatBytes(s.memBytes) : "—"} />
          <Stat label={t("server.players")} value={up && s.players != null ? `${s.players}/${max || "?"}` : "—"} />
        </dl>
        {server.update?.urgent ? (
          <Badge variant="destructive" className="gap-1">
            <SirenIcon aria-hidden="true" />
            {t("server.urgentUpdate", { version: server.update.urgent.version })}
          </Badge>
        ) : outdated ? (
          <Badge variant="outline" className="gap-1 font-normal">
            <ArrowUpCircleIcon aria-hidden="true" />
            {t("server.updateAvailable", { version: latest })}
          </Badge>
        ) : null}
        {s.state === "crashed" && s.crashLoop && (
          <Badge variant="destructive" className="gap-1">
            <OctagonXIcon aria-hidden="true" />
            {t("server.crashLoopTitle", { count: s.crashLoop.crashes, minutes: s.crashLoop.minutes })}
          </Badge>
        )}
        {server.waiting && (
          <Badge variant="secondary" className="gap-1 font-normal">
            <HourglassIcon aria-hidden="true" />
            {t("wait.badge", { time: formatSoon(server.waiting.deadline) })}
          </Badge>
        )}
        {s.state === "crashed" && s.lastExit && <p className="text-sm text-destructive">{t("server.crashedNote", { exit: s.lastExit })}</p>}
      </CardContent>
      <CardFooter className="mt-auto flex-wrap gap-2">
        <ServerControls server={server} onChange={onChange} />
        <Button variant="ghost" size="sm" className="ml-auto" asChild>
          <Link to={`/servers/${server.id}`}>{t("server.open")}</Link>
        </Button>
      </CardFooter>
    </Card>
  )
}

// NoServers: the empty list. Someone limited to some servers may simply not have been given any yet.
export function NoServers({ text }) {
  const { t } = useTranslation()
  const can = useCan()
  const { user } = useSession()
  const all = Boolean(user?.allServers)
  return (
    <EmptyState
      icon={ServerIcon}
      title={t(all ? "overview.emptyTitle" : "overview.noAccessTitle")}
      description={!all ? t("overview.noAccessText") : can("server.add") ? (text ?? t("overview.emptyText")) : t("overview.emptyViewer")}
    >
      {can("server.add") && (
        <Button asChild>
          <Link to="/servers/new?mode=install">
            <PlusIcon aria-hidden="true" />
            {t("add.installTitle")}
          </Link>
        </Button>
      )}
      {can("all") && (
        <Button variant="outline" asChild>
          <Link to="/servers/new?mode=import">
            <FolderInputIcon aria-hidden="true" />
            {t("add.importTitle")}
          </Link>
        </Button>
      )}
    </EmptyState>
  )
}

export default function OverviewPage() {
  const { t } = useTranslation()
  const can = useCan()
  const { servers } = useOutletContext()
  return (
    <div className="space-y-6">
      <PageHeader
        title={t("overview.title")}
        description={t("overview.text")}
        actions={
          can("server.add") && (
            <Button asChild>
              <Link to="/servers/new">
                <PlusIcon aria-hidden="true" />
                {t("nav.addServer")}
              </Link>
            </Button>
          )
        }
      />
      <Query query={servers}>
        {(list) =>
          list.length ? (
            <div className="grid gap-4 md:grid-cols-2">
              {list.map((s) => (
                <ServerCard key={s.id} server={s} onChange={servers.reload} />
              ))}
            </div>
          ) : (
            <NoServers />
          )
        }
      </Query>
    </div>
  )
}
