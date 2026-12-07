import { useEffect, useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ChevronDownIcon, CircleAlertIcon, InfoIcon, RepeatIcon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardFooter } from "@/components/ui/card"
import { DropdownMenu, DropdownMenuCheckboxItem, DropdownMenuContent, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Field, FieldLabel } from "@/components/ui/field"
import { InputGroup, InputGroupAddon, InputGroupInput, InputGroupText } from "@/components/ui/input-group"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { ErrorNote, Query } from "@/components/common"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { formatRelative } from "@/lib/format"
import { cn } from "@/lib/utils"

// Unit shown next to each rule's limit. The fields take any value in range (step "any"); the server checks it.
const UNITS = {
  serverCpu: { unit: "%" },
  serverMem: { unit: "GB" },
  resourceMs: { unit: "ms" },
  hostMem: { unit: "%" },
  diskFree: { unit: "GB" },
}

// value writes a measured value with its rule's unit, the way the Discord message does.
function value(kind, v) {
  if (kind === "serverCpu" || kind === "hostMem") return `${Math.round(v)}%`
  if (kind === "resourceMs") return `${v.toFixed(1)} ms`
  return `${v.toFixed(1)} GB`
}

const toForm = (rules) => rules.map((r) => ({ ...r, threshold: String(r.threshold), minutes: String(r.minutes), cooldown: String(r.cooldown) }))

function ServerScope({ rule, servers, disabled, onChange }) {
  const { t } = useTranslation()
  const all = rule.servers.length === 0
  // A rule that watches only servers this user can't see comes with none listed: it isn't "All servers".
  const label = rule.hiddenOnly ? t("alerts.hiddenServers") : all ? t("alerts.allServers") : t("alerts.someServers", { count: rule.servers.length })
  // The last chosen server stays ticked: an empty list means every server, so unticking it would quietly widen the
  // rule. Pick another server first, or "All servers".
  const last = !all && rule.servers.length === 1
  const toggle = (id, on) => {
    if (!on && last) return
    onChange(on ? [...rule.servers, id] : rule.servers.filter((x) => x !== id))
  }
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="outline" className="w-full justify-between font-normal" disabled={disabled || !servers.length} aria-label={t("alerts.servers")}>
          <span className="truncate">{label}</span>
          <ChevronDownIcon aria-hidden="true" className="opacity-60" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="w-56">
        <DropdownMenuCheckboxItem checked={all} onCheckedChange={() => onChange([])} onSelect={(e) => e.preventDefault()}>
          {t("alerts.allServers")}
        </DropdownMenuCheckboxItem>
        <DropdownMenuSeparator />
        {servers.map((s) => (
          <DropdownMenuCheckboxItem
            key={s.id}
            checked={!all && rule.servers.includes(s.id)}
            disabled={last && rule.servers.includes(s.id)}
            onCheckedChange={(v) => toggle(s.id, v === true)}
            onSelect={(e) => e.preventDefault()}
          >
            {s.name}
          </DropdownMenuCheckboxItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function RuleRow({ rule, limits, cooldown, servers, disabled, onChange }) {
  const { t } = useTranslation()
  const id = `ar-${rule.kind}`
  const u = UNITS[rule.kind]
  const set = (k, v) => onChange({ ...rule, [k]: v })
  return (
    <div className="space-y-3 p-4">
      <div className="flex items-start justify-between gap-4">
        <label htmlFor={id} className="min-w-0 space-y-0.5">
          <span className="block text-sm font-medium">{t(`alerts.rules.${rule.kind}.label`)}</span>
          <span className="block text-sm text-muted-foreground">{t(`alerts.rules.${rule.kind}.help`)}</span>
        </label>
        <Switch id={id} checked={rule.enabled} onCheckedChange={(v) => set("enabled", v)} disabled={disabled} />
      </div>
      {rule.enabled && (
        <div className={cn("grid gap-3 sm:grid-cols-3", limits.perServer && "lg:grid-cols-4")}>
          <Field>
            <FieldLabel htmlFor={`${id}-limit`} className="font-normal text-muted-foreground">
              {t(`alerts.rules.${rule.kind}.limit`)}
            </FieldLabel>
            <InputGroup>
              <InputGroupInput
                id={`${id}-limit`}
                type="number"
                inputMode="decimal"
                min={limits.min}
                max={limits.max}
                step="any"
                value={rule.threshold}
                onChange={(e) => set("threshold", e.target.value)}
                disabled={disabled}
                required
              />
              <InputGroupAddon align="inline-end">
                <InputGroupText>{u.unit}</InputGroupText>
              </InputGroupAddon>
            </InputGroup>
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-minutes`} className="font-normal text-muted-foreground">
              {t("alerts.for")}
            </FieldLabel>
            <InputGroup>
              <InputGroupInput
                id={`${id}-minutes`}
                type="number"
                inputMode="numeric"
                min={limits.minMinutes}
                max={limits.maxMinutes}
                step={1}
                value={rule.minutes}
                onChange={(e) => set("minutes", e.target.value)}
                disabled={disabled}
                required
              />
              <InputGroupAddon align="inline-end">
                <InputGroupText>{t("alerts.min")}</InputGroupText>
              </InputGroupAddon>
            </InputGroup>
          </Field>
          <Field>
            <FieldLabel htmlFor={`${id}-cooldown`} className="font-normal text-muted-foreground">
              {t("alerts.cooldown")}
            </FieldLabel>
            <InputGroup>
              <InputGroupInput
                id={`${id}-cooldown`}
                type="number"
                inputMode="numeric"
                min={cooldown.min}
                max={cooldown.max}
                step={1}
                value={rule.cooldown}
                onChange={(e) => set("cooldown", e.target.value)}
                disabled={disabled}
                required
              />
              <InputGroupAddon align="inline-end">
                <InputGroupText>{t("alerts.min")}</InputGroupText>
              </InputGroupAddon>
            </InputGroup>
          </Field>
          {limits.perServer && (
            <Field>
              <span className="text-sm text-muted-foreground">{t("alerts.servers")}</span>
              <ServerScope rule={rule} servers={servers} disabled={disabled} onChange={(v) => set("servers", v)} />
            </Field>
          )}
        </div>
      )}
    </div>
  )
}

// AlertRules is the "Alert rules" card on the Notifications page: fixed presets, sent to webhooks that tick "Alerts".
export function AlertRules({ servers, webhooks }) {
  const { t } = useTranslation()
  // Polled, so "active now" stays current.
  const query = useApi(api.alerts, [], { poll: 60000 })
  const [form, setForm] = useState(null)
  const [dirty, setDirty] = useState(false)
  const dirtyRef = useRef(false)
  dirtyRef.current = dirty
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  // Fill the form from the server, but don't overwrite changes that aren't saved yet when the data refreshes.
  useEffect(() => {
    if (query.data && !dirtyRef.current) setForm(toForm(query.data.rules))
  }, [query.data])

  const change = (rule) => {
    setForm((f) => f.map((r) => (r.kind === rule.kind ? rule : r)))
    setDirty(true)
  }

  async function save(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      const Rules = form.map((r) => ({
        Kind: r.kind,
        Enabled: r.enabled,
        Threshold: Number(r.threshold),
        Minutes: Number(r.minutes),
        Cooldown: Number(r.cooldown),
        Servers: r.servers,
      }))
      const saved = await api.saveAlerts({ Rules })
      setForm(toForm(saved.rules))
      setDirty(false)
      toast.success(t("alerts.saved"))
      query.reload()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }

  const listening = webhooks.some((h) => h.enabled && h.events.includes("alert"))
  const nameOf = (id) => servers.find((s) => s.id === id)?.name

  return (
    <section className="space-y-4" aria-labelledby="rules-title">
      <div className="space-y-1">
        <h2 id="rules-title" className="text-lg font-semibold">
          {t("alerts.title")}
        </h2>
        <p className="max-w-2xl text-sm text-muted-foreground">{t("alerts.text")}</p>
      </div>
      <Query query={query}>
        {(d) =>
          form && (
            <Card className="gap-0 py-0">
              <form onSubmit={save} className="contents">
                <CardContent className="px-0">
                  {d.active.length > 0 && (
                    <div className="space-y-2 border-b bg-destructive/5 p-4">
                      <p className="flex items-center gap-1.5 text-sm font-medium text-destructive">
                        <CircleAlertIcon className="size-4" aria-hidden="true" />
                        {t("alerts.activeTitle", { count: d.active.length })}
                      </p>
                      <ul className="flex flex-wrap gap-1.5">
                        {d.active.map((a) => (
                          <li key={`${a.kind}-${a.serverId}-${a.subject}`}>
                            <Badge variant="outline" className="font-normal">
                              {a.kind === "diskFree" && !a.subject
                                ? t("alerts.rules.diskFree.shortNetwork")
                                : t(`alerts.rules.${a.kind}.short`, { server: a.server || nameOf(a.serverId) || "", subject: a.subject ?? "" })}{" "}
                              · {value(a.kind, a.value)} ·{" "}
                              {formatRelative(a.since)}
                            </Badge>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )}
                  {!d.canEdit && (
                    <p className="flex items-start gap-1.5 border-b p-4 text-sm text-muted-foreground">
                      <InfoIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                      {t("alerts.readOnly")}
                    </p>
                  )}
                  {!listening && (
                    <p className="flex items-start gap-1.5 border-b p-4 text-sm text-muted-foreground">
                      <InfoIcon className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
                      {t("alerts.noListener")}
                    </p>
                  )}
                  <div className="divide-y">
                    {form.map((r) => (
                      <RuleRow key={r.kind} rule={r} limits={d.limits[r.kind]} cooldown={d.cooldown} servers={servers} disabled={!d.canEdit} onChange={change} />
                    ))}
                    <div className="flex items-start gap-3 p-4">
                      <RepeatIcon className="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
                      <div className="space-y-0.5">
                        <p className="text-sm font-medium">{t("notify.events.server.crashLoop.label")}</p>
                        <p className="text-sm text-muted-foreground">{t("alerts.crashLoop.help")}</p>
                      </div>
                    </div>
                  </div>
                </CardContent>
                {d.canEdit && (
                  <CardFooter className="flex-col items-end gap-3 border-t py-4">
                    <ErrorNote error={error} className="w-full" />
                    <Button type="submit" disabled={pending || !dirty}>
                      {pending && <Spinner />}
                      {t("common.save")}
                    </Button>
                  </CardFooter>
                )}
              </form>
            </Card>
          )
        }
      </Query>
    </section>
  )
}
