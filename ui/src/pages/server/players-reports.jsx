import { useState } from "react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { CheckIcon, FlagIcon, FlagOffIcon, HandIcon, HistoryIcon, RotateCcwIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Field, FieldContent, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { EmptyState, ErrorNote, Query } from "@/components/common"
import { shortId } from "@/components/player-ui"
import { useApi } from "@/hooks/use-api"
import { useSeeded } from "@/hooks/use-seeded"
import { api } from "@/lib/api"
import { formatDateTime, formatRelative } from "@/lib/format"
import { useCan, useSession } from "@/lib/session"
import { cn } from "@/lib/utils"
import { PlayerName } from "@/pages/server/players-lists"

const MAX_OUTCOME = 200
const COMMAND_RE = /^[a-z0-9_-]{2,20}$/

// ReportSettings turns reports on or off and names the chat command. The switch applies at once; a changed name has
// its own Save, and goes along when the switch is turned on. It's a server setting, shown next to the reports and on
// the server's Settings tab (elsewhere says so: the reports themselves aren't on that page).
export function ReportSettings({ server, reload, onChanged, elsewhere }) {
  const { t } = useTranslation()
  const on = Boolean(server.ingame?.reports?.on)
  const saved = server.reportCommand || "report"
  // A name being typed stays when the switch is used or the page loads the server again.
  const [{ command }, set] = useSeeded({ command: saved })
  const [pending, setPending] = useState(false)
  const name = command.trim().replace(/^\//, "").toLowerCase()
  const nameOk = COMMAND_RE.test(name) && name !== "latchadmin"

  async function save(patch, done) {
    setPending(true)
    try {
      await api.patchServer(server.id, patch)
      toast.success(done)
      // The name as the panel stored it (no slash, lower case).
      if (patch.reportCommand) set("command", patch.reportCommand)
      reload()
      onChanged?.()
    } catch (err) {
      toast.error(err.message)
    } finally {
      setPending(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("players.reports.settings")}</CardTitle>
        <CardDescription>{t(elsewhere ? "players.reports.textElsewhere" : "players.reports.text")}</CardDescription>
      </CardHeader>
      <CardContent>
        <FieldGroup>
          <Field orientation="horizontal">
            <FieldLabel htmlFor="rp-on">{t("players.reports.enable")}</FieldLabel>
            <Switch
              id="rp-on"
              checked={on}
              disabled={pending || (!on && !nameOk)}
              onCheckedChange={(v) => save(v ? { reports: true, reportCommand: name } : { reports: false }, v ? t("players.reports.turnedOn", { command: name }) : t("players.reports.turnedOff"))}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="rp-cmd">{t("players.reports.command")}</FieldLabel>
            <form
              className="flex max-w-sm gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                save({ reportCommand: name }, t("players.reports.commandSaved", { command: name }))
              }}>
              <InputGroup>
                <InputGroupAddon className="font-mono">/</InputGroupAddon>
                <InputGroupInput id="rp-cmd" value={command} onChange={(e) => set("command", e.target.value)} maxLength={21} className="font-mono" spellCheck={false} autoComplete="off" aria-invalid={!nameOk} aria-describedby="rp-cmd-help" />
              </InputGroup>
              <Button type="submit" variant="outline" disabled={pending || !nameOk || name === saved}>
                {t("common.save")}
              </Button>
            </form>
            {!nameOk && <FieldError>{t("players.reports.commandBad")}</FieldError>}
            <FieldDescription id="rp-cmd-help">{t("players.reports.commandHelp")}</FieldDescription>
          </Field>
        </FieldGroup>
      </CardContent>
    </Card>
  )
}

function CloseDialog({ server, report, onClose, onDone }) {
  const { t } = useTranslation()
  const [outcome, setOutcome] = useState("")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  async function submit(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await api.closeReport(server.id, report.id, outcome.trim())
      toast.success(t("players.reports.closed"))
      onDone()
      onClose()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }
  return (
    <Dialog open onOpenChange={(o) => !o && !pending && onClose()}>
      <DialogContent className="sm:max-w-lg">
        <form onSubmit={submit} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>{t("players.reports.closeTitle", { name: report.name || shortId(report.accountId) })}</DialogTitle>
            <DialogDescription>{t("players.reports.closeText")}</DialogDescription>
          </DialogHeader>
          <Field>
            <FieldLabel htmlFor="rp-out">
              {t("players.reports.outcome")}
              <span className="font-normal text-muted-foreground">{t("players.dlg.optional")}</span>
            </FieldLabel>
            <Textarea id="rp-out" value={outcome} onChange={(e) => setOutcome(e.target.value)} maxLength={MAX_OUTCOME} rows={2} autoFocus placeholder={t("players.reports.outcomePlaceholder")} />
          </Field>
          <ErrorNote error={error} />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={pending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={pending}>
              {pending && <Spinner />}
              {t("players.reports.close")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

const TONES = { open: "bg-warning", claimed: "bg-info", closed: "bg-muted-foreground/50" }

function ReportItem({ report: r, busy, onOpen, onClaim, onClose, onReopen }) {
  const { t } = useTranslation()
  const { user } = useSession()
  const mine = r.claimedBy === user.username
  const status = r.status === "claimed" ? (mine ? t("players.reports.claimedYou") : t("players.reports.claimedBy", { by: r.claimedBy })) : t(`players.reports.status.${r.status}`)
  return (
    <li className="flex flex-col gap-3 p-4 sm:flex-row sm:items-start sm:justify-between sm:gap-6">
      <div className="min-w-0 flex-1 space-y-2">
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-sm">
          <PlayerName entry={r} onOpen={onOpen} />
          <span className="text-muted-foreground" title={formatDateTime(r.at)}>
            {formatRelative(r.at)}
          </span>
          <Badge variant="outline" className="max-w-full gap-1.5 font-normal" title={r.status === "claimed" ? formatDateTime(r.claimedAt) : undefined}>
            <span className={cn("size-1.5 shrink-0 rounded-full", TONES[r.status])} aria-hidden="true" />
            <span className="truncate">{status}</span>
          </Badge>
        </div>
        <p className="max-w-prose text-sm wrap-anywhere whitespace-pre-wrap">{r.text}</p>
        {r.nearby?.length > 0 && (
          <p className="flex flex-wrap items-baseline gap-x-3 gap-y-1 text-sm">
            <span className="text-muted-foreground">{t("players.reports.nearby")}</span>
            {r.nearby.map((n) => (
              <span key={n.accountId} className="inline-flex items-baseline gap-1">
                <PlayerName entry={n} onOpen={onOpen} />
                <span className="text-xs text-muted-foreground tabular-nums">{t("players.reports.metres", { n: n.distance })}</span>
              </span>
            ))}
          </p>
        )}
        {r.status === "closed" && (
          <p className="text-sm wrap-anywhere text-muted-foreground">
            {t("players.reports.closedBy", { by: r.closedBy || "?", when: formatDateTime(r.closedAt) })}
            {r.outcome && <span className="text-foreground"> {r.outcome}</span>}
          </p>
        )}
      </div>
      <div className="flex shrink-0 flex-wrap gap-2">
        {r.status === "closed" ? (
          <Button size="sm" variant="outline" disabled={busy} onClick={onReopen}>
            {busy ? <Spinner /> : <RotateCcwIcon aria-hidden="true" />}
            {t("players.reports.reopen")}
          </Button>
        ) : (
          <>
            {!(r.status === "claimed" && mine) && (
              <Button size="sm" variant={r.status === "open" ? "default" : "outline"} disabled={busy} onClick={onClaim}>
                {busy ? <Spinner /> : <HandIcon aria-hidden="true" />}
                {t(r.status === "open" ? "players.reports.claim" : "players.reports.takeOver")}
              </Button>
            )}
            <Button size="sm" variant="outline" disabled={busy} onClick={onClose}>
              <CheckIcon aria-hidden="true" />
              {t("players.reports.close")}
            </Button>
          </>
        )}
      </div>
    </li>
  )
}

// ReportsSection: what players reported with the chat command, for staff to claim and close.
export function ReportsSection({ server, reload, onOpen }) {
  const { t } = useTranslation()
  const can = useCan()
  const query = useApi(() => api.reports(server.id), [server.id], { poll: 5000 })
  const [show, setShow] = useState("open")
  const [busy, setBusy] = useState(null)
  const [closing, setClosing] = useState(null)
  const on = Boolean(server.ingame?.reports?.on)
  const editable = can("server.settings")
  const changed = () => (query.reload(), reload())

  async function act(r, fn, done) {
    setBusy(r.id)
    try {
      await fn(server.id, r.id)
      toast.success(done)
    } catch (err) {
      toast.error(err.message)
    } finally {
      setBusy(null)
      changed()
    }
  }

  const settings = editable && <ReportSettings server={server} reload={reload} onChanged={query.reload} />
  return (
    <Query query={query}>
      {(all) => {
        const groups = { open: all.filter((r) => r.status !== "closed"), closed: all.filter((r) => r.status === "closed") }
        if (!on && !all.length)
          return (
            settings || <EmptyState icon={FlagOffIcon} title={t("players.reports.offTitle")} description={`${t("players.reports.text")} ${t("players.reports.offText")}`} />
          )
        const rows = groups[show]
        const list = (
          <div className="min-w-0 space-y-4">
            {on && server.notices?.enabled === false && (
              <Alert>
                <TriangleAlertIcon aria-hidden="true" />
                <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                  <span>{t("players.reports.resourceOff")}</span>
                  {editable && (
                    <Button size="sm" variant="outline" asChild>
                      <Link to={`/servers/${server.id}/settings`}>{t("players.openSettings")}</Link>
                    </Button>
                  )}
                </AlertDescription>
              </Alert>
            )}
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
              <ToggleGroup type="single" variant="outline" size="sm" value={show} onValueChange={(v) => v && setShow(v)} aria-label={t("players.bans.show")}>
                {["open", "closed"].map((v) => (
                  <ToggleGroupItem key={v} value={v} className="data-[state=on]:bg-muted">
                    {t(`players.reports.${v}N`, { n: groups[v].length })}
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
              {!on && <p className="text-sm text-muted-foreground">{t("players.reports.offNote")}</p>}
            </div>
            {rows.length ? (
              <ul className="divide-y rounded-xl border">
                {rows.map((r) => (
                  <ReportItem
                    key={r.id}
                    report={r}
                    busy={busy === r.id}
                    onOpen={onOpen}
                    onClaim={() => act(r, api.claimReport, t("players.reports.claimed"))}
                    onClose={() => setClosing(r)}
                    onReopen={() => act(r, api.reopenReport, t("players.reports.reopened"))}
                  />
                ))}
              </ul>
            ) : show === "open" ? (
              <EmptyState icon={FlagIcon} title={t("players.reports.emptyTitle")} description={on ? t("players.reports.emptyText", { command: server.reportCommand || "report" }) : undefined} />
            ) : (
              <EmptyState icon={HistoryIcon} title={t("players.reports.closedEmpty")} />
            )}
          </div>
        )
        return (
          <div className={cn("grid items-start gap-6", settings && "lg:grid-cols-[minmax(0,1fr)_20rem]")}>
            {list}
            {settings}
            {closing && <CloseDialog server={server} report={closing} onClose={() => setClosing(null)} onDone={changed} />}
          </div>
        )
      }}
    </Query>
  )
}
