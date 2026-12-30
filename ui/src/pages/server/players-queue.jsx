import { useState } from "react"
import { Link } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { StarIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { ConfirmDialog, Query, Section } from "@/components/common"
import { AccountId, capable, shortId } from "@/components/player-ui"
import { api } from "@/lib/api"
import { formatDateTime, formatDuration } from "@/lib/format"
import { useCan } from "@/lib/session"
import { cn } from "@/lib/utils"
import { EntryList, PlayerName } from "@/pages/server/players-lists"

const MAX_RESERVED = 64
const MAX_LINE = 1000
const DEFAULT_LINE = 300

const whole = (v, min, max) => v !== "" && Number.isInteger(Number(v)) && Number(v) >= min && Number(v) <= max

// QueueSettings: the switch applies at once, the two numbers have their own Save (server settings, so only for users
// who may change those; others see the values).
function QueueSettings({ server, queue: q, status, blocked, onSaved }) {
  const { t } = useTranslation()
  const can = useCan()
  const editable = can("server.settings")
  const line = q.max || DEFAULT_LINE
  const [form, setForm] = useState({ reserved: String(q.reserved ?? 0), max: String(line) })
  const [pending, setPending] = useState(false)
  const reservedOk = whole(form.reserved, 0, MAX_RESERVED)
  const tooMany = reservedOk && q.slots > 0 && Number(form.reserved) >= q.slots
  const maxOk = whole(form.max, 1, MAX_LINE)
  const dirty = form.reserved !== String(q.reserved ?? 0) || form.max !== String(line)

  async function save(patch, done) {
    setPending(true)
    try {
      await api.patchServer(server.id, { queue: { on: q.on, reserved: q.reserved ?? 0, max: q.max ?? 0, ...patch } })
      toast.success(done)
      onSaved()
    } catch (err) {
      toast.error(err.message)
    } finally {
      setPending(false)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          {t("players.queue.title")}
          <Badge variant="outline" className="gap-1.5 font-normal">
            <span className={cn("size-1.5 rounded-full", { on: "bg-success", blocked: "bg-warning", off: "bg-muted-foreground/50" }[status])} aria-hidden="true" />
            {t(`players.queue.state.${status}`)}
          </Badge>
        </CardTitle>
        <CardDescription className="space-y-2">
          <p>{t("players.queue.text")}</p>
          <p>{t("players.queue.reservedText")}</p>
        </CardDescription>
      </CardHeader>
      <CardContent>
        {editable ? (
          <FieldGroup>
            <Field orientation="horizontal">
              <FieldLabel htmlFor="qu-on">{t("players.queue.enable")}</FieldLabel>
              <Switch id="qu-on" checked={q.on} disabled={pending || (!q.on && blocked)} onCheckedChange={(v) => save({ on: v }, t(v ? "players.queue.turnedOn" : "players.queue.turnedOff"))} />
            </Field>
            <form
              onSubmit={(e) => {
                e.preventDefault()
                save({ reserved: Number(form.reserved), max: Number(form.max) }, t("players.queue.saved"))
              }}>
              <FieldGroup>
                <Field>
                  <FieldLabel htmlFor="qu-reserved">{t("players.queue.reserved")}</FieldLabel>
                  <Input id="qu-reserved" type="number" inputMode="numeric" min={0} max={MAX_RESERVED} step={1} value={form.reserved} onChange={(e) => setForm((f) => ({ ...f, reserved: e.target.value }))} className="w-24" aria-invalid={!reservedOk || tooMany} aria-describedby="qu-reserved-help" />
                  {tooMany ? (
                    <FieldError id="qu-reserved-help">{t("players.queue.reservedTooMany", { n: q.slots })}</FieldError>
                  ) : (
                    <FieldDescription id="qu-reserved-help">{q.slots > 0 ? t("players.queue.reservedOf", { max: MAX_RESERVED, n: q.slots }) : t("players.queue.range", { min: 0, max: MAX_RESERVED })}</FieldDescription>
                  )}
                </Field>
                <Field>
                  <FieldLabel htmlFor="qu-max">{t("players.queue.max")}</FieldLabel>
                  <Input id="qu-max" type="number" inputMode="numeric" min={1} max={MAX_LINE} step={1} value={form.max} onChange={(e) => setForm((f) => ({ ...f, max: e.target.value }))} className="w-24" aria-invalid={!maxOk} aria-describedby="qu-max-help" />
                  <FieldDescription id="qu-max-help">{t("players.queue.maxHelp", { max: MAX_LINE })}</FieldDescription>
                </Field>
                <div className="flex justify-end">
                  <Button type="submit" variant="outline" disabled={pending || !dirty || !reservedOk || tooMany || !maxOk}>
                    {pending && <Spinner />}
                    {t("common.save")}
                  </Button>
                </div>
              </FieldGroup>
            </form>
          </FieldGroup>
        ) : (
          <div className="space-y-3">
            <dl className="grid grid-cols-2 gap-3 text-sm">
              <div>
                <dt className="text-xs text-muted-foreground">{t("players.queue.reserved")}</dt>
                <dd className="tabular-nums">{q.reserved ?? 0}</dd>
              </div>
              <div>
                <dt className="text-xs text-muted-foreground">{t("players.queue.max")}</dt>
                <dd className="tabular-nums">{line}</dd>
              </div>
            </dl>
            <p className="text-sm text-muted-foreground">{t("players.queue.readOnly")}</p>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function WaitingTable({ waiting, listed, onOpen, onPrioritize }) {
  const { t } = useTranslation()
  const [busy, setBusy] = useState(null)
  return (
    <div className="rounded-xl border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="w-10">{t("players.queue.place")}</TableHead>
            <TableHead>{t("players.name")}</TableHead>
            <TableHead className="hidden sm:table-cell">{t("players.accountId")}</TableHead>
            <TableHead className="hidden sm:table-cell">{t("players.queue.since")}</TableHead>
            <TableHead className="text-right">
              <span className="sr-only">{t("common.actions")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {waiting.map((p) => (
            <TableRow key={p.accountId}>
              <TableCell className="tabular-nums">{p.position}</TableCell>
              <TableCell className="whitespace-normal">
                <PlayerName entry={p} onOpen={onOpen} />
                <p className="text-xs text-muted-foreground tabular-nums sm:hidden">{formatDuration(p.since)}</p>
              </TableCell>
              <TableCell className="hidden sm:table-cell">
                <AccountId value={p.accountId} />
              </TableCell>
              <TableCell className="hidden text-muted-foreground tabular-nums sm:table-cell" title={formatDateTime(p.since)}>
                {formatDuration(p.since)}
              </TableCell>
              <TableCell className="text-right">
                {p.priority || listed.has(p.accountId) ? (
                  <Badge variant="secondary">{t("players.queue.priority")}</Badge>
                ) : (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={busy === p.accountId}
                    onClick={async () => {
                      setBusy(p.accountId)
                      await onPrioritize(p)
                      setBusy(null)
                    }}>
                    {busy === p.accountId ? <Spinner /> : <StarIcon aria-hidden="true" />}
                    {t("players.queue.prioritize")}
                  </Button>
                )}
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </div>
  )
}

// QueueSection: the line players wait in while the server is full, the slots kept free and who gets them.
export function QueueSection({ server, reload, query, caps, onAdd, onOpen }) {
  const { t } = useTranslation()
  const can = useCan()
  const [removing, setRemoving] = useState(null)

  async function prioritize(p) {
    try {
      query.setData(await api.addPriority(server.id, { accountId: p.accountId, name: p.name, note: "" }))
      toast.success(t("players.prio.added", { name: p.name || shortId(p.accountId) }))
    } catch (err) {
      toast.error(err.message)
    }
  }

  return (
    <Query query={query}>
      {(q) => {
        const waiting = q.waiting ?? []
        const total = Math.max(q.total ?? 0, waiting.length) // the panel lists the first 50
        const priority = q.priority ?? []
        const resourceOff = server.notices?.enabled === false
        const unsupported = q.supported === false || !capable(caps, "connecting")
        // Why the queue can't work, each with where to fix it. In a game without the check nothing else matters.
        const why = [
          unsupported && { key: "unsupported", text: t("players.queue.unsupported", { game: server.gameName }) },
          !unsupported && resourceOff && { key: "off", text: t("players.queue.resourceOff"), to: can("server.settings") && "settings", action: t("players.openSettings") },
          !unsupported && !q.slots && { key: "slots", text: t("players.queue.noSlots"), to: can("config.view") && "config", action: t("players.queue.openConfig") },
        ].filter(Boolean)
        const status = !q.on ? "off" : why.length ? "blocked" : "on"
        return (
          <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_20rem]">
            {why.length > 0 && (
              <div className="space-y-3 lg:col-span-2">
                {why.map((w) => (
                  <Alert key={w.key} variant={q.on ? "destructive" : "default"}>
                    <TriangleAlertIcon aria-hidden="true" />
                    <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
                      <span>{w.text}</span>
                      {w.to && (
                        <Button size="sm" variant="outline" asChild>
                          <Link to={`/servers/${server.id}/${w.to}`}>{w.action}</Link>
                        </Button>
                      )}
                    </AlertDescription>
                  </Alert>
                ))}
              </div>
            )}
            <div className={cn("min-w-0 space-y-6", status !== "on" && "max-lg:order-last")}>
              {status === "on" && (
                <Section title={t("players.queue.waiting", { n: total })} description={total > waiting.length ? t("players.queue.firstOnly", { n: waiting.length }) : undefined}>
                  {waiting.length ? (
                    <WaitingTable waiting={waiting} listed={new Set(priority.map((e) => e.accountId))} onOpen={onOpen} onPrioritize={prioritize} />
                  ) : (
                    <p className="rounded-xl border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">{t("players.queue.noWaiting")}</p>
                  )}
                </Section>
              )}
              <EntryList ns="players.prio" entries={priority} description={status === "on" ? t("players.prio.text") : priority.length ? t("players.prio.unused") : undefined} onAdd={onAdd} onOpen={onOpen} onRemove={setRemoving} />
            </div>
            <QueueSettings server={server} queue={q} status={status} blocked={unsupported} onSaved={() => (query.reload(), reload())} />
            <ConfirmDialog
              open={Boolean(removing)}
              onOpenChange={(o) => !o && setRemoving(null)}
              title={t("players.prio.removeTitle", { name: removing?.name || shortId(removing?.accountId) })}
              description={t("players.prio.removeText")}
              confirmLabel={t("players.prio.remove")}
              destructive
              onConfirm={async () => {
                query.setData(await api.removePriority(server.id, removing.accountId))
              }}
            />
          </div>
        )
      }}
    </Query>
  )
}
