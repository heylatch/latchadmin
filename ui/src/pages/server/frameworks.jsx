import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ArrowUpRightIcon, BookOpenIcon, CircleAlertIcon, DatabaseIcon, DownloadIcon, LayersIcon, LinkIcon, PencilIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { ConfirmDialog, ErrorNote, JobLost } from "@/components/common"
import { DatabaseFields, databaseRequest, emptyDatabase } from "@/components/database-fields"
import { useApi } from "@/hooks/use-api"
import { useJob } from "@/hooks/use-job"
import { api } from "@/lib/api"
import { useCan } from "@/lib/session"
import { newer } from "@/lib/version"

function DatabaseDialog({ server, fw, onClose, onSaved }) {
  const { t } = useTranslation()
  const [value, setValue] = useState(() => emptyDatabase(fw.id))
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  async function submit(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await api.setDatabase(server.id, fw.id, databaseRequest(value))
      toast.success(t("db.saved"))
      onSaved()
      onClose()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-xl">
        <form onSubmit={submit} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>{t("db.titleFor", { name: fw.name })}</DialogTitle>
            <DialogDescription>{fw.databaseFile ? t("db.textFile", { name: fw.name, file: fw.databaseFile }) : t("db.text")}</DialogDescription>
          </DialogHeader>
          <DatabaseFields value={value} onChange={setValue} disabled={pending} idPrefix={`srv-db-${fw.id}`} inFile={Boolean(fw.databaseFile)} />
          <ErrorNote error={error} />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner />}
              {value.mode === "create" ? t("db.createSubmit") : t("db.saveSubmit")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function Author({ fw }) {
  const { t } = useTranslation()
  if (!fw.author) return null
  return (
    <a href={fw.authorUrl} target="_blank" rel="noreferrer" className="text-sm font-normal text-muted-foreground underline-offset-4 hover:text-foreground hover:underline">
      {t("found.by", { author: fw.author })}
    </a>
  )
}

function BetaBadge({ fw }) {
  const { t } = useTranslation()
  if (!fw.beta) return null
  return (
    <Badge variant="outline" className="font-normal">
      {t("found.beta")}
    </Badge>
  )
}

// FrameworkCard: one ready-made framework (HMP Foundations, Spell-Box) on an Arcane MP server, installed and
// updated as one pack, and the database it needs. With `compact`, it's a single row with an Install button behind a
// confirmation, for the framework that isn't the one this server runs.
function FrameworkCard({ server, reload, fw: s, list, compact, onChanged }) {
  const { t } = useTranslation()
  const can = useCan()
  const [dialog, setDialog] = useState(false)
  const [confirm, setConfirm] = useState(false)
  const kind = `framework.${s.id}`
  // Follows installs started here or by someone else (server.job), never other kinds of job.
  const { job, busy, lost, start } = useJob(server.job?.kind === kind ? server.job : null, (done) => {
    onChanged()
    reload()
    if (done.error) toast.error(done.error)
    else toast.success(t("found.done", { name: s.name, version: done.result?.version }))
  })

  async function install() {
    try {
      start(await api.installFramework(server.id, s.id))
    } catch (err) {
      toast.error(err.message)
    }
  }

  const others = s.others.map((id) => list.find((f) => f.id === id)).filter(Boolean)
  const otherInstalled = list.find((f) => f.id !== s.id && f.installed)

  if (compact && !busy && !lost) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border px-4 py-3">
        <div className="flex min-w-0 items-center gap-3">
          <LayersIcon className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
          <div className="min-w-0">
            <p className="flex flex-wrap items-center gap-2 font-medium">
              {s.name}
              <BetaBadge fw={s} />
              <Author fw={s} />
            </p>
            <p className="text-sm text-muted-foreground">{t("found.otherRuns", { other: otherInstalled?.name ?? "" })}</p>
          </div>
        </div>
        {can("resources.manage") && (
          <Button variant="outline" size="sm" onClick={() => setConfirm(true)} disabled={!s.latest || Boolean(server.job)}>
            <DownloadIcon aria-hidden="true" />
            {t("found.install")}
          </Button>
        )}
        <ConfirmDialog
          open={confirm}
          onOpenChange={setConfirm}
          title={t("found.confirmTitle", { name: s.name, version: s.latest })}
          description={t("found.confirmText", { name: s.name, other: otherInstalled?.name ?? "" })}
          confirmLabel={t("found.install")}
          onConfirm={async () => start(await api.installFramework(server.id, s.id))}
        />
      </div>
    )
  }

  // Only an older install is outdated: a checkout can be ahead of the latest release.
  const outdated = s.installed && s.latest && newer(s.latest, s.installed)
  const linked = s.linked.length > 0
  const running = server.status.state === "running" || server.status.state === "starting"
  // Folders of the other framework are named in their own alert, not in the list of single resources.
  const rivalPrefixes = others.map((o) => o.prefix)
  const conflicts = s.conflicts.filter((c) => !rivalPrefixes.some((p) => c.toLowerCase().startsWith(p)))
  const showDatabase = !s.databaseFile || s.installed || s.database
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex flex-wrap items-center gap-2">
          <LayersIcon className="size-4 text-muted-foreground" aria-hidden="true" />
          {s.name}
          {s.installed && <Badge variant="secondary" className="font-mono font-normal">{s.installed}</Badge>}
          <BetaBadge fw={s} />
          <Author fw={s} />
        </CardTitle>
        <CardDescription>
          {t(`found.text_${s.id}`, { defaultValue: "" })}
          {s.beta && <span className="mt-1 block">{t("found.betaNote")}</span>}
        </CardDescription>
        <CardAction className="flex flex-wrap justify-end gap-1">
          {s.docsUrl && s.docsUrl !== `https://github.com/${s.repo}` && (
            <Button variant="ghost" size="sm" asChild>
              <a href={s.docsUrl} target="_blank" rel="noreferrer">
                <BookOpenIcon data-icon="inline-start" aria-hidden="true" />
                {t("found.docs")}
              </a>
            </Button>
          )}
          <Button variant="ghost" size="sm" asChild>
            <a href={s.url || `https://github.com/${s.repo}`} target="_blank" rel="noreferrer">
              {t("found.notes")}
              <ArrowUpRightIcon data-icon="inline-end" aria-hidden="true" />
            </a>
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4">
          <div className="space-y-0.5">
            <p className="font-medium">{!s.installed ? t("found.notInstalled") : outdated ? t("found.available", { version: s.latest }) : t("found.upToDate", { version: s.installed })}</p>
            <p className="text-sm text-muted-foreground">
              {s.error
                ? t("found.checkFailed")
                : linked
                  ? t("found.linkedHelp")
                  : !s.installed
                    ? t(`found.installHelp_${s.id}`, { version: s.latest })
                    : outdated
                      ? t("found.updateHelp")
                      : t("found.latestHelp")}
            </p>
          </div>
          {can("resources.manage") && !linked && (!s.installed || outdated) && (
            <Button onClick={install} disabled={busy || !s.latest || Boolean(server.job)}>
              {busy ? <Spinner /> : <DownloadIcon aria-hidden="true" />}
              {s.installed ? t("found.update") : t("found.install")}
            </Button>
          )}
        </div>
        {lost && <JobLost />}
        {busy && (
          <p className="text-sm text-muted-foreground" aria-live="polite">
            {t(`found.stage.${job.stage}`, { defaultValue: t("found.working") })}
            {running ? ` ${t("found.restarts")}` : ""}
          </p>
        )}

        {linked && (
          <Alert>
            <LinkIcon aria-hidden="true" />
            <AlertTitle>{t("found.linkedTitle", { name: s.name })}</AlertTitle>
            <AlertDescription>
              <p className="[overflow-wrap:anywhere]">{t("found.linkedText", { count: s.linked.length, name: s.name, folder: s.linkedTo || "…" })}</p>
            </AlertDescription>
          </Alert>
        )}

        {others.length > 0 && (
          <Alert>
            <CircleAlertIcon aria-hidden="true" />
            <AlertTitle>{t("found.rivalTitle")}</AlertTitle>
            <AlertDescription>
              <p>{t("found.rivalText", { name: s.name, other: others.map((o) => o.name).join(", ") })}</p>
              <p className="font-mono text-xs">{others.map((o) => `${o.prefix}*`).join(", ")}</p>
            </AlertDescription>
          </Alert>
        )}

        {conflicts.length > 0 && (
          <Alert>
            <CircleAlertIcon aria-hidden="true" />
            <AlertTitle>{t("found.conflictsTitle", { name: s.name })}</AlertTitle>
            <AlertDescription>
              <p>{t("found.conflictsText")}</p>
              <p className="font-mono text-xs">{conflicts.join(", ")}</p>
            </AlertDescription>
          </Alert>
        )}

        {showDatabase && (
          <>
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4">
              <div className="flex min-w-0 items-start gap-3">
                <DatabaseIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                <div className="min-w-0 space-y-0.5">
                  <p className="font-medium">{t("found.database")}</p>
                  {s.database ? (
                    <p className="truncate font-mono text-xs text-muted-foreground">
                      {s.database.user}@{s.database.host}:{s.database.port || 3306}/{s.database.database}
                    </p>
                  ) : (
                    <p className="text-sm text-muted-foreground">{t(`found.noDatabase_${s.id}`, { name: s.name })}</p>
                  )}
                </div>
              </div>
              {can("all") && (
                <Button variant={s.database ? "outline" : "default"} size="sm" onClick={() => setDialog(true)}>
                  {s.database ? <PencilIcon aria-hidden="true" /> : <DatabaseIcon aria-hidden="true" />}
                  {s.database ? t("found.changeDatabase") : t("found.setupDatabase")}
                </Button>
              )}
            </div>
            {(s.database || s.databaseFile) && (
              <p className="text-xs text-muted-foreground">
                {s.database && t("found.restartNote")} {s.databaseFile && t("found.fileNote", { name: s.name, file: s.databaseFile })}
              </p>
            )}
          </>
        )}
        {s.id === "spellbox" && <p className="text-xs text-muted-foreground">{t("found.counterNote")}</p>}
      </CardContent>
      {dialog && <DatabaseDialog server={server} fw={s} onClose={() => setDialog(false)} onSaved={onChanged} />}
    </Card>
  )
}

// FrameworkCards: every framework for the server's game. When one is installed it gets the focus and the others
// fold into a single row each, since two full frameworks clash.
export function FrameworkCards({ server, reload }) {
  // Polled, because the folder can change outside the panel (a git pull in a linked checkout).
  const status = useApi(() => api.frameworks(server.id), [server.id], { poll: 30000 })
  const list = status.data
  if (!list) {
    return status.error ? <ErrorNote error={status.error} /> : <Skeleton className="h-40 w-full rounded-xl" />
  }
  if (!list.length) return null
  const anyInstalled = list.some((f) => f.installed)
  const ordered = [...list.filter((f) => f.installed), ...list.filter((f) => !f.installed)]
  return (
    <div className="space-y-3">
      {ordered.map((f) => (
        <FrameworkCard key={f.id} server={server} reload={reload} fw={f} list={list} compact={anyInstalled && !f.installed} onChanged={status.reload} />
      ))}
    </div>
  )
}
