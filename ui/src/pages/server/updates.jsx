import { useState } from "react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ArrowUpCircleIcon, CheckCircle2Icon, HourglassIcon, SirenIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Progress } from "@/components/ui/progress"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ConfirmButton, ConfirmDialog, JobLost, Query } from "@/components/common"
import { useApi } from "@/hooks/use-api"
import { useJob } from "@/hooks/use-job"
import { api } from "@/lib/api"
import { useCan } from "@/lib/session"
import { formatBytes, formatDateTime, formatSoon } from "@/lib/format"
import { newer } from "@/lib/version"

export default function UpdatesTab({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const backups = useApi(() => api.backups(server.id), [server.id])
  const latest = server.update?.latest
  const urgent = server.update?.urgent
  const outdated = latest && server.version && newer(latest, server.version)
  const running = server.status.state === "running" || server.status.state === "starting"
  // Follows updates started here, by the scheduler or by someone else (server.job), never other kinds of job.
  const { job, busy, lost, start } = useJob(server.job?.kind === "gameUpdate" ? server.job : null, (done) => {
    reload()
    backups.reload()
    if (done.error) toast.error(done.error)
    else if (done.result?.kept) toast.success(t(done.result.updatesOff ? "updates.switchedUpdatesOff" : "updates.switched", { version: done.result.version }))
    else toast.success(t("updates.done", { version: done.result?.version }))
  })
  const canPolicy = can("server.settings")

  async function setPolicy(v) {
    try {
      await api.patchServer(server.id, { GameUpdate: v })
      reload()
    } catch (err) {
      toast.error(err.message)
    }
  }

  const pct = job?.total ? Math.round((job.done / job.total) * 100) : 0
  return (
    <div className="space-y-6">
      <Card>
        <CardHeader>
          <CardTitle>{t("updates.title", { game: server.gameName })}</CardTitle>
          <CardDescription>{t("updates.text")}</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <dl className="grid grid-cols-2 gap-4 sm:grid-cols-3">
            <div>
              <dt className="text-xs text-muted-foreground">{t("updates.installed")}</dt>
              <dd className="font-mono text-lg">{server.version || "—"}</dd>
            </div>
            <div>
              <dt className="text-xs text-muted-foreground">{t("updates.latest")}</dt>
              <dd className="font-mono text-lg">{latest || "—"}</dd>
            </div>
          </dl>
          {urgent ? (
            <Alert variant="destructive">
              <SirenIcon aria-hidden="true" />
              <AlertTitle>{t("updates.urgentTitle", { version: urgent.version })}</AlertTitle>
              <AlertDescription>{urgent.note || t("banner.noNote")}</AlertDescription>
            </Alert>
          ) : outdated ? (
            <Alert>
              <ArrowUpCircleIcon aria-hidden="true" />
              <AlertTitle>{t("updates.availableTitle", { version: latest })}</AlertTitle>
              <AlertDescription>{t("updates.availableText")}</AlertDescription>
            </Alert>
          ) : latest && server.version ? (
            <p className="flex items-center gap-2 text-sm text-muted-foreground">
              <CheckCircle2Icon className="size-4 text-success" aria-hidden="true" />
              {t("updates.upToDate")}
            </p>
          ) : !server.version ? (
            <p className="text-sm text-muted-foreground">{t("updates.unknownVersion")}</p>
          ) : null}
          {server.waiting?.game && !busy && (
            <p className="flex items-center gap-2 text-sm text-muted-foreground">
              <HourglassIcon className="size-4 shrink-0" aria-hidden="true" />
              {t("updates.waiting", { version: server.waiting.game, time: formatSoon(server.waiting.deadline) })}
            </p>
          )}
          {lost && <JobLost />}
          {busy && (
            <div className="space-y-2" aria-live="polite">
              <Progress value={job.stage === "download" ? pct : 100} />
              <p className="text-sm text-muted-foreground">
                {job.stage === "download" && job.total ? t("add.progress", { done: formatBytes(job.done), total: formatBytes(job.total) }) : t(`updates.stage.${job.stage}`, { defaultValue: job.stage })}
              </p>
            </div>
          )}
        </CardContent>
        <CardFooter className="flex-wrap justify-between gap-3">
          <div className="flex flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <span className="text-sm text-muted-foreground">{t("updates.policy")}</span>
              <Select value={server.gameUpdate || "manual"} onValueChange={setPolicy} disabled={!canPolicy}>
                <SelectTrigger size="sm" className="w-64" aria-label={t("updates.policy")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent position="popper">
                  <SelectItem value="manual">{t("updates.policies.manual")}</SelectItem>
                  <SelectItem value="restart">{t("updates.policies.restart")}</SelectItem>
                  <SelectItem value="empty">{t("updates.policies.empty")}</SelectItem>
                </SelectContent>
              </Select>
              {!canPolicy && <span className="text-xs text-muted-foreground">{t("updates.policyNoPerm")}</span>}
            </div>
            {server.gameUpdate === "empty" && <p className="max-w-md text-xs text-muted-foreground">{t("updates.emptyHelp", { count: server.emptyWait ?? 2 })}</p>}
          </div>
          {latest && (outdated || !server.version) && (
            <ConfirmButton
              disabled={busy || Boolean(server.job)}
              title={t("updates.confirmTitle", { version: latest })}
              description={t(running ? "updates.confirmRunning" : "updates.confirmStopped")}
              confirmLabel={t("updates.update")}
              onConfirm={async () => start(await api.serverAction(server.id, "update", { Version: latest }))}
            >
              {t("updates.updateTo", { version: latest })}
            </ConfirmButton>
          )}
        </CardFooter>
      </Card>
      {server.warnings?.includes("noRestartForUpdates") && (
        <Alert>
          <TriangleAlertIcon aria-hidden="true" />
          <AlertTitle>{t("updates.needsSchedule")}</AlertTitle>
          <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
            <span>{t("serverSettings.noRestartForUpdates")}</span>
            {can("server.settings") && (
              <Button size="sm" variant="outline" asChild>
                <Link to={`/servers/${server.id}/settings`}>{t("updates.setSchedule")}</Link>
              </Button>
            )}
          </AlertDescription>
        </Alert>
      )}
      <Versions server={server} backups={backups} busy={busy || Boolean(server.job)} running={running} canKeep={canPolicy && can("updates.game")} onStart={start} reload={reload} />
    </div>
  )
}

const KEEP_CHOICES = [2, 3, 4, 5, 6, 8, 10]

// Versions lists the game versions kept in backups/ (each update keeps the one it replaced) and switches between
// them. Switching keeps the version being left, so it can be switched back to.
function Versions({ server, backups, busy, running, canKeep, onStart, reload }) {
  const { t } = useTranslation()
  const keep = server.keepVersions || 5

  async function setKeep(v) {
    try {
      await api.patchServer(server.id, { Keep: Number(v) })
      reload()
      backups.reload()
    } catch (err) {
      toast.error(err.message)
    }
  }

  return (
    <section className="space-y-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h2 className="text-sm font-medium">{t("updates.versions")}</h2>
          <p className="max-w-2xl text-sm text-muted-foreground">{t("updates.versionsText")}</p>
        </div>
        <div className="flex items-center gap-2">
          <span className="text-sm text-muted-foreground">{t("updates.keep")}</span>
          <Select value={String(keep)} onValueChange={setKeep} disabled={!canKeep}>
            <SelectTrigger size="sm" className="w-32" aria-label={t("updates.keepLabel")}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent position="popper">
              {KEEP_CHOICES.map((n) => (
                <SelectItem key={n} value={String(n)}>
                  {t("updates.keepCount", { count: n })}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </div>
      <Query query={backups}>
        {(list) =>
          !list.length ? (
            <p className="rounded-xl border border-dashed p-6 text-center text-sm text-muted-foreground">{t("updates.noVersions")}</p>
          ) : (
            <div className="rounded-xl border">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>{t("updates.versionCol")}</TableHead>
                    <TableHead>{t("updates.keptOn")}</TableHead>
                    <TableHead className="text-right">
                      <span className="sr-only">{t("common.actions")}</span>
                    </TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {list.map((b) => (
                    <TableRow key={b.name}>
                      <TableCell>
                        <span className="font-mono">{b.version}</span>
                        {b.version === server.version && (
                          <Badge variant="secondary" className="ml-2 font-normal">
                            {t("updates.installedBadge")}
                          </Badge>
                        )}
                      </TableCell>
                      <TableCell>{formatDateTime(b.createdAt)}</TableCell>
                      <TableCell className="text-right">
                        {b.version !== server.version && <SwitchButton server={server} backup={b} disabled={busy} running={running} onStart={onStart} />}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )
        }
      </Query>
    </section>
  )
}

function SwitchButton({ server, backup, disabled, running, onStart }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const [withData, setWithData] = useState(false)
  const latest = server.update?.latest
  // Switching below the latest turns automatic game updates off (the backend does it); say so before it happens.
  const turnsOff = server.gameUpdate && server.gameUpdate !== "manual" && latest && newer(latest, backup.version)
  const current = server.version || t("updates.thisVersion")
  return (
    <>
      <Button size="sm" variant="outline" disabled={disabled} onClick={() => (setWithData(false), setOpen(true))}>
        {t("updates.switchTo", { version: backup.version })}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t("updates.switchTitle", { version: backup.version })}
        description={t(running ? "updates.switchRunning" : "updates.switchStopped", { version: backup.version, current })}
        confirmLabel={t("updates.switchConfirm")}
        onConfirm={async () => onStart(await api.switchVersion(server.id, backup.name, { WithData: withData }))}
      >
        <div className="space-y-3">
          <div className="flex items-start gap-2.5">
            <Checkbox id={`wd-${backup.name}`} checked={withData} onCheckedChange={(v) => setWithData(v === true)} className="mt-0.5" />
            <label htmlFor={`wd-${backup.name}`} className="space-y-0.5 text-sm">
              <span className="block font-medium">{t("updates.withData", { date: formatDateTime(backup.createdAt) })}</span>
              <span className="block text-muted-foreground">{t("updates.withDataHelp")}</span>
            </label>
          </div>
          {turnsOff && <p className="text-sm text-muted-foreground">{t("updates.updatesOffNote", { latest })}</p>}
        </div>
      </ConfirmDialog>
    </>
  )
}
