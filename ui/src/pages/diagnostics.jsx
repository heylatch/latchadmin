import { useState } from "react"
import { Link, Navigate } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { CheckIcon, ChevronDownIcon, CircleAlertIcon, CircleCheckIcon, ClipboardCopyIcon, CopyIcon, RefreshCwIcon, ServerIcon, TriangleAlertIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { EmptyState, PageHeader, Query, Section, StateBadge } from "@/components/common"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { formatBytes, formatDateTime, formatDuration, formatRelative, formatTime, isZeroTime } from "@/lib/format"
import { useCan } from "@/lib/session"
import { cn } from "@/lib/utils"

// Diagnostics: checks that run when the page opens (and on "Run again"), never on a timer.
export default function DiagnosticsPage() {
  const { t } = useTranslation()
  const can = useCan()
  const diag = useApi(api.diagnostics, [], { enabled: can("panel.settings") })
  if (!can("panel.settings")) return <Navigate to="/" replace />
  const d = diag.data
  return (
    <div className="space-y-8">
      <PageHeader
        title={t("diag.title")}
        description={t("diag.text")}
        actions={
          <>
            <Button variant="outline" onClick={diag.reload} disabled={diag.loading}>
              {diag.loading ? <Spinner /> : <RefreshCwIcon aria-hidden="true" />}
              {t("diag.refresh")}
            </Button>
            <CopySummary text={d?.summary} />
          </>
        }
      />
      <Query query={diag} rows={4}>
        {(d) => (
          <>
            <p className="-mt-4 text-xs text-muted-foreground" role="status">
              {t("diag.checkedAt", { time: formatTime(d.at) })}
            </p>
            <PanelSection panel={d.panel} />
            <LoopsSection loops={d.loops} />
            <ServersSection servers={d.servers} firewall={d.firewall} />
            <ErrorsSection errors={d.errors} />
            <SummarySection text={d.summary} />
          </>
        )}
      </Query>
    </div>
  )
}

function CopySummary({ text }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await copyText(text)
      setCopied(true)
      toast.success(t("diag.copied"))
      setTimeout(() => setCopied(false), 2000)
    } catch {
      toast.error(t("diag.copyFailed"))
    }
  }
  return (
    <Button onClick={copy} disabled={!text}>
      {copied ? <CheckIcon aria-hidden="true" /> : <ClipboardCopyIcon aria-hidden="true" />}
      {t("diag.copy")}
    </Button>
  )
}

// Fact is one label and value in a card's grid.
function Fact({ label, children, hint }) {
  return (
    <div className="min-w-0 space-y-0.5">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="text-sm font-medium break-words">{children}</dd>
      {hint && <dd className="text-xs text-muted-foreground">{hint}</dd>}
    </div>
  )
}

function PanelSection({ panel }) {
  const { t } = useTranslation()
  const disk = panel.diskKnown
    ? t(panel.drive ? "diag.panel.diskOn" : "diag.panel.diskValue", { free: formatBytes(panel.diskFree), total: formatBytes(panel.diskTotal), drive: panel.drive })
    : t("diag.unknown")
  return (
    <Section title={t("diag.panel.title")}>
      <Card>
        <CardContent>
          <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
            <Fact label={t("diag.panel.version")}>{panel.version}</Fact>
            <Fact label={t("diag.panel.system")}>
              {panel.os} / {panel.arch}
            </Fact>
            <Fact label={t("diag.panel.uptime")} hint={t("diag.panel.since", { time: formatDateTime(panel.startedAt) })}>
              {formatDuration(panel.startedAt)}
            </Fact>
            <Fact label={t("diag.panel.disk")}>{disk}</Fact>
          </dl>
        </CardContent>
      </Card>
    </Section>
  )
}

// loopState is how a background task's last run reads: a label, and whether it needs attention.
function loopState(t, l) {
  if (l.late) return { label: t("diag.loops.late"), bad: true }
  if (isZeroTime(l.lastRun)) return { label: isZeroTime(l.runningSince) ? t("diag.loops.notYet") : t("diag.loops.running") }
  if (!l.ok) return { label: t("diag.loops.failed"), bad: true }
  if (l.off) return { label: t(`diag.loops.off.${l.off}`) }
  return { label: t("diag.loops.ok"), good: true }
}

function LoopsSection({ loops }) {
  const { t } = useTranslation()
  return (
    <Section title={t("diag.loops.title")} description={t("diag.loops.text")}>
      <div className="rounded-xl border">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>{t("diag.loops.task")}</TableHead>
              <TableHead>{t("diag.loops.status")}</TableHead>
              <TableHead>{t("diag.loops.lastRun")}</TableHead>
              <TableHead className="hidden md:table-cell">{t("diag.loops.lastError")}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {loops.map((l) => {
              const s = loopState(t, l)
              return (
                <TableRow key={l.id}>
                  <TableCell>
                    <p className="font-medium">{t(`diag.loops.names.${l.id}`)}</p>
                    <p className="text-xs text-muted-foreground">{t(`diag.loops.hints.${l.id}`)}</p>
                  </TableCell>
                  <TableCell>
                    <Badge variant={s.bad ? "destructive" : "outline"} className="font-normal">
                      {s.bad ? <CircleAlertIcon aria-hidden="true" /> : s.good ? <CircleCheckIcon className="text-success" aria-hidden="true" /> : null}
                      {s.label}
                    </Badge>
                  </TableCell>
                  <TableCell className="whitespace-nowrap text-muted-foreground">
                    {isZeroTime(l.lastRun) ? "—" : formatRelative(l.lastRun)}
                    {l.late && <p className="max-w-xs text-xs whitespace-normal text-destructive">{t("diag.loops.lateText")}</p>}
                  </TableCell>
                  <TableCell className="hidden max-w-md md:table-cell">
                    {l.lastError ? (
                      <>
                        <p className="font-mono text-xs [overflow-wrap:anywhere]">{l.lastError}</p>
                        <p className="text-xs text-muted-foreground">{formatDateTime(l.errorAt)}</p>
                      </>
                    ) : (
                      <span className="text-muted-foreground">—</span>
                    )}
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </div>
    </Section>
  )
}

function ServersSection({ servers, firewall }) {
  const { t } = useTranslation()
  return (
    <Section title={t("diag.servers.title")} description={t("diag.servers.text")}>
      {!servers.length ? (
        <EmptyState icon={ServerIcon} title={t("diag.servers.empty")} />
      ) : (
        <div className="space-y-4">
          {servers.map((s) => (
            <ServerCard key={s.id} s={s} firewall={firewall} />
          ))}
        </div>
      )}
    </Section>
  )
}

// clashName names the other user of a port: a server the user sees, the web panel, or "another server".
function clashName(t, c) {
  if (c.panel) return t("diag.servers.webPanel")
  if (c.hidden) return t("diag.servers.otherServer")
  return c.name
}

function issueText(t, s, i) {
  const clash = s.clashes.find((c) => c.port === i.port)
  const name = clash ? clashName(t, clash) : t("diag.servers.otherServer")
  return t(`diag.issue.${i.key}`, { port: i.port, proto: i.proto, name, panel: s.port, files: i.with })
}

// issueLink points to where an issue is fixed, when that's a page of this panel.
function issueLink(s, key) {
  switch (key) {
    case "portMismatch":
    case "configInvalid":
    case "noToken":
      return `/servers/${s.id}/config`
    case "crashLoop":
    case "noAnswer":
    case "bridgeWaiting":
      return `/servers/${s.id}/console`
    case "visualCpp":
    case "dllMissing":
    case "dllUnknown":
      return `/servers/${s.id}`
    default:
      return null
  }
}

function ServerCard({ s, firewall }) {
  const { t } = useTranslation()
  const game = [s.gameName, s.version].filter(Boolean).join(" ")
  const free = (v) => t(`diag.servers.bind.${v}`)
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <Link to={`/servers/${s.id}`} className="hover:underline">
            {s.name}
          </Link>
          <StateBadge state={s.state} />
        </CardTitle>
        <CardDescription>{game}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-6">
        {s.issues.length === 0 ? (
          <p className="flex items-center gap-2 text-sm text-success">
            <CircleCheckIcon className="size-4" aria-hidden="true" />
            {t("diag.servers.fine")}
          </p>
        ) : (
          <div className="space-y-2" role="list" aria-label={t("diag.servers.issues", { count: s.issues.length })}>
            {s.issues.map((i, n) => {
              const bad = i.key !== "noToken" && i.key !== "bridgeWaiting"
              const to = issueLink(s, i.key)
              return (
                <div key={n} role="listitem" className={cn("flex items-start gap-2 text-sm", bad ? "text-destructive" : "text-warning")}>
                  {bad ? <CircleAlertIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" /> : <TriangleAlertIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />}
                  <span>
                    {issueText(t, s, i)}
                    {to && (
                      <>
                        {" "}
                        <Link to={to} className="text-foreground underline underline-offset-4">
                          {t(`diag.fix.${i.key}`)}
                        </Link>
                      </>
                    )}
                  </span>
                </div>
              )
            })}
          </div>
        )}
        <dl className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          <Fact
            label={t("diag.servers.port")}
            hint={
              s.config === "ok"
                ? s.configPort !== s.port
                  ? t("diag.servers.portBoth", { panel: s.port, config: s.configPort })
                  : t("diag.servers.portSame")
                : t(`diag.servers.config.${s.config}`, { port: s.port })
            }>
            {s.gamePort}
          </Fact>
          <Fact label={t("diag.servers.answer")}>{s.answer ? t(`diag.servers.answers.${s.answer}`) : <Muted>{t("diag.servers.onlyRunning")}</Muted>}</Fact>
          <Fact label={t("diag.servers.free")}>{s.tcp ? t("diag.servers.freeValue", { tcp: free(s.tcp), udp: free(s.udp) }) : <Muted>{t("diag.servers.onlyStopped")}</Muted>}</Fact>
          <Fact label={t("diag.servers.shared")}>
            {s.clashes.length ? (
              <span className="text-destructive">{[...new Set(s.clashes.map((c) => clashName(t, c)))].join(", ")}</span>
            ) : (
              t("diag.servers.notShared")
            )}
          </Fact>
          <Fact label={t("diag.servers.token")} hint={s.token ? t("diag.servers.browserListed") : null}>
            {t(s.token ? "diag.servers.tokenSet" : "diag.servers.tokenMissing")}
          </Fact>
          <Fact label={t("diag.servers.bridge")}>{t(`diag.servers.bridges.${s.bridge}`)}</Fact>
          <Fact label={t("diag.servers.resmon")}>{t(`diag.servers.resmons.${s.resmon}`)}</Fact>
          <Fact label={t("diag.servers.files")} hint={s.crashes > 0 ? t("diag.servers.crashes", { count: s.crashes }) : null}>
            {t(`diag.servers.filesState.${s.files}`)}
          </Fact>
        </dl>
        {s.state === "crashed" && s.lastExit && (
          <p className="text-sm text-muted-foreground">
            {t("diag.servers.lastExit")} <span className="font-mono text-foreground [overflow-wrap:anywhere]">{s.lastExit}</span>
          </p>
        )}
        <Firewall commands={s.firewall} kind={firewall} port={s.gamePort} />
      </CardContent>
    </Card>
  )
}

const Muted = ({ children }) => <span className="font-normal text-muted-foreground">{children}</span>

function Firewall({ commands, kind, port }) {
  const { t } = useTranslation()
  if (!commands?.length) return null
  return (
    <Collapsible>
      <CollapsibleTrigger asChild>
        <Button variant="ghost" size="sm" className="group -ml-2">
          <ChevronDownIcon className="transition-transform group-data-[state=open]:rotate-180" aria-hidden="true" />
          {t("diag.firewall.toggle", { port })}
        </Button>
      </CollapsibleTrigger>
      <CollapsibleContent className="mt-2 space-y-3">
        <p className="text-sm text-muted-foreground">{t(`diag.firewall.${kind}`)}</p>
        <div className="space-y-2">
          {commands.map((c) => (
            <CommandLine key={c} text={c} />
          ))}
        </div>
        <p className="text-sm text-muted-foreground">{t("diag.firewall.host")}</p>
      </CollapsibleContent>
    </Collapsible>
  )
}

function CommandLine({ text }) {
  const { t } = useTranslation()
  const [copied, setCopied] = useState(false)
  async function copy() {
    try {
      await copyText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      toast.error(t("diag.copyFailed"))
    }
  }
  return (
    <div className="flex items-start gap-2 rounded-lg border bg-muted/40 py-1.5 pr-1.5 pl-3">
      <code className="min-w-0 flex-1 py-1 font-mono text-xs [overflow-wrap:anywhere]">{text}</code>
      <Button variant="ghost" size="icon-sm" onClick={copy} aria-label={t("diag.firewall.copy")}>
        {copied ? <CheckIcon aria-hidden="true" /> : <CopyIcon aria-hidden="true" />}
      </Button>
    </div>
  )
}

function ErrorsSection({ errors }) {
  const { t } = useTranslation()
  return (
    <Section title={t("diag.errors.title")} description={t("diag.errors.text")}>
      {!errors.length ? (
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <CircleCheckIcon className="size-4 text-success" aria-hidden="true" />
          {t("diag.errors.none")}
        </p>
      ) : (
        <ul className="divide-y rounded-xl border">
          {errors.map((e, i) => (
            <li key={i} className="space-y-1 px-4 py-3">
              <p className="flex flex-wrap items-baseline gap-x-2 text-sm">
                <span className="font-medium">{e.source === "gameUpdate" ? t("diag.errors.gameUpdate", { server: e.server }) : t(`diag.loops.names.${e.source}`)}</span>
                <span className="text-xs text-muted-foreground">{formatDateTime(e.at)}</span>
              </p>
              <p className="font-mono text-xs text-muted-foreground [overflow-wrap:anywhere]">{e.text}</p>
            </li>
          ))}
        </ul>
      )}
    </Section>
  )
}

function SummarySection({ text }) {
  const { t } = useTranslation()
  return (
    <Section title={t("diag.summary.title")} description={t("diag.summary.text")}>
      <Collapsible>
        <CollapsibleTrigger asChild>
          <Button variant="outline" size="sm" className="group">
            <ChevronDownIcon className="transition-transform group-data-[state=open]:rotate-180" aria-hidden="true" />
            {t("diag.summary.show")}
          </Button>
        </CollapsibleTrigger>
        <CollapsibleContent>
          <pre className="mt-3 max-h-96 overflow-auto rounded-lg border bg-muted/40 p-4 font-mono text-xs whitespace-pre-wrap [overflow-wrap:anywhere]">{text}</pre>
        </CollapsibleContent>
      </Collapsible>
    </Section>
  )
}
