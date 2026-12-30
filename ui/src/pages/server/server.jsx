import { Link, Navigate, useOutletContext, useParams } from "react-router"
import { useTranslation } from "react-i18next"
import { useState } from "react"
import { toast } from "sonner"
import { ArrowUpCircleIcon, CalendarClockIcon, CircleCheckIcon, CpuIcon, FolderIcon, MemoryStickIcon, NetworkIcon, OctagonXIcon, PackageIcon, PlayIcon, SirenIcon, TimerIcon, TriangleAlertIcon, UsersIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card } from "@/components/ui/card"
import { Spinner } from "@/components/ui/spinner"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Query, StateBadge } from "@/components/common"
import { useVisualCpp, VisualCppNotice } from "@/components/visual-cpp"
import { WaitBanner } from "@/components/wait-banner"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { formatBytes, formatDuration, formatRelative, formatSoon, isZeroTime } from "@/lib/format"
import { useCan } from "@/lib/session"
import { cn } from "@/lib/utils"
import { newer } from "@/lib/version"
import { ServerControls } from "@/pages/overview"
import ConfigTab from "@/pages/server/config"
import ConsoleTab from "@/pages/server/console"
import PerformanceTab from "@/pages/server/performance"
import PlayersTab, { CountBadge, PLAYER_PERMS } from "@/pages/server/players"
import ResourcesTab from "@/pages/server/resources"
import ScriptsTab from "@/pages/server/scripts"
import SettingsTab from "@/pages/server/settings"
import UpdatesTab from "@/pages/server/updates"

const TABS = [
  { id: "console", perm: "console.view", el: ConsoleTab },
  { id: "players", any: PLAYER_PERMS, el: PlayersTab },
  { id: "performance", el: PerformanceTab },
  { id: "resources", el: ResourcesTab },
  { id: "scripts", el: ScriptsTab },
  { id: "config", perm: "config.view", el: ConfigTab },
  { id: "updates", perm: "updates.game", el: UpdatesTab },
  { id: "settings", perm: "server.settings", el: SettingsTab },
]

function Stat({ icon: Icon, label, children, hint, className }) {
  return (
    <div className={cn("min-w-0 px-4 py-3", className)}>
      <p className="flex items-center gap-1.5 text-xs text-muted-foreground">
        <Icon className="size-3.5" aria-hidden="true" />
        {label}
      </p>
      <div className="mt-1 truncate text-lg font-semibold tracking-tight tabular-nums">{children}</div>
      <p className="truncate text-xs text-muted-foreground">{hint || " "}</p>
    </div>
  )
}

function StatusStrip({ server }) {
  const { t } = useTranslation()
  const s = server.status
  const up = s.state === "running" || s.state === "starting" || s.state === "stopping"
  const latest = server.update?.latest
  const outdated = latest && server.version && newer(latest, server.version)
  const players = s.players
  const max = s.maxPlayers || s.health?.maxPlayers
  return (
    <Card className="grid grid-cols-2 gap-0 divide-y p-0 sm:grid-cols-3 sm:divide-y-0 lg:grid-cols-6 lg:divide-x [&>*]:border-border">
      <Stat icon={UsersIcon} label={t("server.players")} hint={up && max ? t("server.slots", { count: max }) : ""}>
        {up && players != null ? (
          <>
            {players}
            <span className="text-sm font-normal text-muted-foreground">/{max ?? "?"}</span>
          </>
        ) : (
          "—"
        )}
      </Stat>
      <Stat icon={TimerIcon} label={t("server.uptime")} hint={!up && s.lastExit ? s.lastExit : up && s.crashes ? t("server.crashesSinceStart", { count: s.crashes }) : ""}>
        {up ? formatDuration(s.startedAt) : t(`state.${s.state}`)}
      </Stat>
      <Stat icon={CpuIcon} label="CPU" hint={t("server.cpuHint")}>
        {up && s.cpu != null ? `${Math.round(s.cpu)}%` : "—"}
      </Stat>
      <Stat icon={MemoryStickIcon} label={t("server.memory")}>
        {up && s.memBytes ? formatBytes(s.memBytes) : "—"}
      </Stat>
      <Stat icon={NetworkIcon} label={t("server.port")} hint={t("server.portHint")}>
        {server.port}
      </Stat>
      <Stat icon={PackageIcon} label={t("server.version")} hint={server.gameName}>
        <span className="inline-flex items-center gap-2">
          {server.version || "—"}
          {server.update?.urgent ? (
            <Badge variant="destructive" className="gap-1 text-[11px]">
              <SirenIcon aria-hidden="true" />
              {server.update.urgent.version}
            </Badge>
          ) : outdated ? (
            <Badge variant="outline" className="gap-1 text-[11px] font-normal">
              <ArrowUpCircleIcon aria-hidden="true" />
              {latest}
            </Badge>
          ) : null}
        </span>
      </Stat>
    </Card>
  )
}

// NextRestartLine: when the server restarts next, and whether that one is skipped.
function NextRestartLine({ server }) {
  const { t } = useTranslation()
  const n = server.nextRestart
  // Restarts only run while the server runs; a crashed one counts when a crash restart is coming.
  const st = server.status
  const down = st.state === "stopped" || (st.state === "crashed" && isZeroTime(st.nextStart))
  if (!n || down) return null
  const when = (o) => ({ when: formatSoon(o.at), rel: formatRelative(o.at) })
  let text
  if (n.skip) {
    text = t("server.nextSkipped", { when: formatSoon(n.at), reason: t(`server.skipReasons.${n.skip}`) })
    if (n.then) text += " " + t(n.then.kind === "once" ? "server.thenOnce" : "server.then", when(n.then))
  } else {
    text = t(n.kind === "once" ? "server.nextOnce" : "server.nextRestart", when(n))
  }
  return (
    <p className="flex min-w-0 items-center gap-1.5 text-sm text-muted-foreground">
      <CalendarClockIcon className="size-3.5 shrink-0" aria-hidden="true" />
      <span className="truncate" title={text}>
        {text}
      </span>
    </p>
  )
}

// StartButton starts a crashed server from its banner.
function StartButton({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const [pending, setPending] = useState(false)
  if (!can("server.control")) return null
  async function start() {
    setPending(true)
    try {
      await api.serverAction(server.id, "start")
      toast.success(t("server.toast.start", { name: server.name }))
      reload()
    } catch (err) {
      toast.error(err.message)
    } finally {
      setPending(false)
    }
  }
  return (
    <Button size="sm" variant="outline" disabled={pending || Boolean(server.job)} onClick={start}>
      {pending ? <Spinner /> : <PlayIcon aria-hidden="true" />}
      {t("server.start")}
    </Button>
  )
}

// CrashLoopBanner: crash restarts stopped because the server kept crashing. Starting it clears the mark.
function CrashLoopBanner({ server, reload }) {
  const { t } = useTranslation()
  const loop = server.status.crashLoop
  if (server.status.state !== "crashed" || !loop) return null
  return (
    <Alert variant="destructive">
      <OctagonXIcon aria-hidden="true" />
      <AlertTitle>{t("server.crashLoopTitle", { count: loop.crashes, minutes: loop.minutes })}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>{t("server.crashLoopText")}</span>
        <StartButton server={server} reload={reload} />
      </AlertDescription>
    </Alert>
  )
}

// LoadFailureBanner: Windows couldn't load the server because a file is missing. It names the file, and installs
// Visual C++ when that's what is missing.
function LoadFailureBanner({ server, reload }) {
  const failure = server.status.state === "crashed" ? server.status.loadFailure : null
  if (!failure) return null
  return failure.visualCpp ? <VisualCppFailure server={server} reload={reload} /> : <MissingFile server={server} reload={reload} files={failure.dlls} />
}

function VisualCppFailure({ server, reload }) {
  const { t } = useTranslation()
  const vc = useVisualCpp()
  if (!vc.known) return null
  if (vc.needed) return <VisualCppNotice vc={vc} variant="destructive" />
  return (
    <Alert>
      <CircleCheckIcon aria-hidden="true" />
      <AlertTitle>{t("vcpp.readyTitle")}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>{t("vcpp.readyText")}</span>
        <StartButton server={server} reload={reload} />
      </AlertDescription>
    </Alert>
  )
}

function MissingFile({ server, reload, files }) {
  const { t } = useTranslation()
  const known = files?.length > 0
  return (
    <Alert variant="destructive">
      <OctagonXIcon aria-hidden="true" />
      <AlertTitle className="[overflow-wrap:anywhere]">{known ? t("vcpp.fileTitle", { files: files.join(", ") }) : t("vcpp.unknownTitle")}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>{t(known ? "vcpp.fileText" : "vcpp.unknownText")}</span>
        <StartButton server={server} reload={reload} />
      </AlertDescription>
    </Alert>
  )
}

export default function ServerPage() {
  const { t } = useTranslation()
  const can = useCan()
  const { id, tab = "console" } = useParams()
  const { servers } = useOutletContext()
  const query = useApi(() => api.server(id), [id], { poll: 4000 })
  const tabs = TABS.filter((x) => (!x.perm || can(x.perm)) && (!x.any || x.any.some(can)))
  const current = tabs.find((x) => x.id === tab) ?? (tab === "console" ? tabs[0] : null)
  if (!current) return <Navigate to={`/servers/${id}`} replace />
  const reload = () => (query.reload(), servers.reload())

  return (
    <Query query={query}>
      {(server) => {
        const openReports = server.ingame?.reports?.open ?? 0
        return (
        <div className="space-y-6">
          <div className="flex flex-col gap-4 sm:flex-row sm:items-start sm:justify-between">
            <div className="min-w-0 space-y-1">
              <h1 className="flex flex-wrap items-center gap-3 text-2xl font-semibold tracking-tight break-words">
                {server.name}
                <StateBadge state={server.status.state} />
              </h1>
              <p className="flex min-w-0 items-center gap-1.5 text-sm text-muted-foreground">
                <FolderIcon className="size-3.5 shrink-0" aria-hidden="true" />
                <span className="truncate font-mono text-xs" title={server.dir}>
                  {server.dir}
                </span>
              </p>
              <NextRestartLine server={server} />
            </div>
            <div className="flex shrink-0 flex-wrap items-center gap-2">
              <ServerControls server={server} onChange={reload} />
            </div>
          </div>
          <StatusStrip server={server} />
          <CrashLoopBanner server={server} reload={reload} />
          <LoadFailureBanner server={server} reload={reload} />
          <WaitBanner server={server} reload={reload} />
          {!server.tokenSet && can("config.edit") && (
            <Alert>
              <TriangleAlertIcon aria-hidden="true" />
              <AlertTitle>{t("token.bannerTitle")}</AlertTitle>
              <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                <span>{t("token.bannerText")}</span>
                <Button size="sm" variant="outline" asChild>
                  <Link to={`/servers/${server.id}/config`}>{t("token.bannerAction")}</Link>
                </Button>
              </AlertDescription>
            </Alert>
          )}
          <Tabs value={current.id}>
            <TabsList className="flex-wrap group-data-horizontal/tabs:h-auto">
              {tabs.map((x) => (
                <TabsTrigger key={x.id} value={x.id} asChild>
                  <Link to={x.id === tabs[0].id ? `/servers/${id}` : `/servers/${id}/${x.id}`}>
                    {t(`server.tabs.${x.id}`)}
                    {x.id === "players" && <CountBadge n={openReports} label={t("players.reports.badge", { n: openReports })} />}
                  </Link>
                </TabsTrigger>
              ))}
            </TabsList>
          </Tabs>
          <current.el key={id} server={server} reload={reload} />
        </div>
        )
      }}
    </Query>
  )
}
