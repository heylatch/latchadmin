import { useState } from "react"
import { useNavigate, useOutletContext } from "react-router"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { PlusIcon, TriangleAlertIcon, XIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldContent, FieldDescription, FieldGroup, FieldLabel, FieldLegend, FieldSet } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ConfirmButton, ErrorNote } from "@/components/common"
import { api } from "@/lib/api"
import { formatRelative, formatSoon, isZeroTime, weekdays } from "@/lib/format"
import { useCan } from "@/lib/session"
import { AutoBanCard } from "@/pages/server/auto-ban"
import { NoticesCard } from "@/pages/server/notices"
import { ReportSettings } from "@/pages/server/players-reports"

const ALL_DAYS = ["0", "1", "2", "3", "4", "5", "6"]

// RestartRow: one daily restart time and the weekdays it runs on (none picked in the data = every day).
function RestartRow({ restart, onDays, onRemove }) {
  const { t } = useTranslation()
  const short = weekdays("short")
  const long = weekdays("long")
  const value = restart.days?.length ? restart.days.map(String) : ALL_DAYS
  return (
    <div className="flex flex-wrap items-center gap-2">
      <span className="w-12 font-mono text-sm tabular-nums">{restart.at}</span>
      <ToggleGroup
        type="multiple"
        variant="outline"
        size="sm"
        spacing={0}
        value={value}
        // At least one day stays on; all seven is stored as every day.
        onValueChange={(v) => v.length && onDays(v.length === 7 ? [] : v.map(Number).sort())}
        aria-label={t("serverSettings.daysFor", { time: restart.at })}>
        {short.map((d, i) => (
          <ToggleGroupItem key={d.day} value={String(d.day)} aria-label={long[i].label} className="h-7 min-w-9 px-1.5 text-xs capitalize data-[state=on]:bg-foreground data-[state=on]:text-background">
            {d.label}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <Button type="button" variant="ghost" size="icon-sm" onClick={onRemove} aria-label={t("serverSettings.removeTime", { time: restart.at })}>
        <XIcon aria-hidden="true" />
      </Button>
    </div>
  )
}

// restartsKey compares restart lists the way they're saved (no days = every day).
const restartsKey = (list) => JSON.stringify((list ?? []).map((r) => [r.at, r.days ?? []]))

// Upcoming: the next restart, skipping it, and a one-off restart. Its own card, outside the settings form: these
// apply right away and read the saved restart times, not the rows being edited. unsaved says the rows differ.
function Upcoming({ server, reload, unsaved }) {
  const { t } = useTranslation()
  const [mode, setMode] = useState("in")
  const [at, setAt] = useState("05:00")
  const [mins, setMins] = useState("30")
  const [pending, setPending] = useState(null)
  const skipping = !isZeroTime(server.skipRestart)
  const hasOnce = !isZeroTime(server.restartOnce)
  const minsOk = Number(mins) >= 5 && Number(mins) <= 1440
  const st = server.status
  const down = st.state === "stopped" || (st.state === "crashed" && isZeroTime(st.nextStart))

  async function run(key, fn, done) {
    setPending(key)
    try {
      const res = await fn()
      if (done) toast.success(done(res))
      reload()
    } catch (err) {
      toast.error(err.message)
    } finally {
      setPending(null)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("serverSettings.upcoming")}</CardTitle>
        <CardDescription>{t("serverSettings.upcomingText")}</CardDescription>
      </CardHeader>
      <CardContent>
        <FieldGroup>
          {unsaved && (
            <Alert>
              <TriangleAlertIcon aria-hidden="true" />
              <AlertDescription>{t("serverSettings.upcomingUnsaved")}</AlertDescription>
            </Alert>
          )}
          {down && <p className="text-sm text-muted-foreground">{t("serverSettings.upcomingStopped")}</p>}
          <Field orientation="horizontal">
            <FieldContent>
              <FieldLabel htmlFor="sv-skip">{t("serverSettings.skipNext")}</FieldLabel>
              <FieldDescription>
                {skipping
                  ? t("serverSettings.skipNextOn", { when: formatSoon(server.skipRestart) })
                  : server.nextDaily
                    ? t("serverSettings.skipNextHelp", { when: formatSoon(server.nextDaily) })
                    : t("serverSettings.skipNextNone")}
              </FieldDescription>
            </FieldContent>
            <Switch
              id="sv-skip"
              checked={skipping}
              disabled={pending === "skip" || (!skipping && !server.nextDaily)}
              onCheckedChange={(v) =>
                run("skip", () => api.skipRestart(server.id, v), (res) => (v ? t("serverSettings.skipOn", { when: formatSoon(res.skipRestart) }) : t("serverSettings.skipOff")))
              }
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="sv-once">{t("serverSettings.once")}</FieldLabel>
            {hasOnce && (
              <div>
                <Badge variant="secondary" className="gap-1">
                  {t("serverSettings.onceSet", { when: formatSoon(server.restartOnce), rel: formatRelative(server.restartOnce) })}
                  <button
                    type="button"
                    disabled={pending === "cancel"}
                    onClick={() => run("cancel", () => api.cancelRestartOnce(server.id))}
                    aria-label={t("serverSettings.removeOnce")}
                    className="rounded-sm hover:text-foreground">
                    <XIcon className="size-3" aria-hidden="true" />
                  </button>
                </Badge>
              </div>
            )}
            <div className="flex flex-wrap items-center gap-2">
              <Select value={mode} onValueChange={setMode}>
                <SelectTrigger size="sm" className="w-36" aria-label={t("serverSettings.onceMode")}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent position="popper">
                  <SelectItem value="in">{t("serverSettings.onceIn")}</SelectItem>
                  <SelectItem value="at">{t("serverSettings.onceAt")}</SelectItem>
                </SelectContent>
              </Select>
              {mode === "at" ? (
                <Input id="sv-once" type="time" value={at} onChange={(e) => setAt(e.target.value)} className="h-8 w-32" />
              ) : (
                <Input id="sv-once" type="number" inputMode="numeric" min={5} max={1440} step={1} value={mins} onChange={(e) => setMins(e.target.value)} className="h-8 w-24" aria-describedby="sv-once-help" />
              )}
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={pending === "once" || (mode === "at" ? !at : !minsOk)}
                onClick={() => run("once", () => api.restartOnce(server.id, mode === "at" ? { At: at } : { In: Number(mins) }), (res) => t("serverSettings.onceToast", { when: formatSoon(res.restartOnce) }))}>
                {pending === "once" ? <Spinner /> : <PlusIcon aria-hidden="true" />}
                {t(hasOnce ? "serverSettings.onceReplace" : "serverSettings.addTime")}
              </Button>
            </div>
            <FieldDescription id="sv-once-help">{t("serverSettings.onceHelp")}</FieldDescription>
          </Field>
        </FieldGroup>
      </CardContent>
    </Card>
  )
}

function General({ server, reload }) {
  const { t } = useTranslation()
  const [form, setForm] = useState({
    name: server.name,
    autoStart: server.autoStart,
    autoRestart: server.autoRestart,
    crashLimit: String(server.crashLimit ?? 5),
    crashWindow: String(server.crashWindow ?? 15),
    restarts: server.restarts ?? [],
    minUptime: String(server.restartMinUptime ?? 0),
    whenEmpty: Boolean(server.restartWhenEmpty),
    emptyWait: String(server.emptyWait ?? 2),
  })
  const [time, setTime] = useState("06:00")
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }))
  // The wait limit matters to restarts that wait, and to game and script updates set to apply when it's empty.
  const usesEmpty = form.whenEmpty || server.gameUpdate === "empty" || Object.values(server.scriptPolicy ?? {}).includes("empty")

  async function save(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      const body = { Name: form.name, AutoStart: form.autoStart, AutoRestart: form.autoRestart, Restarts: form.restarts, MinUptime: Number(form.minUptime), WhenEmpty: form.whenEmpty }
      if (usesEmpty) body.EmptyWait = Number(form.emptyWait)
      // The limit is only shown (and checked) while crash restarts are on.
      if (form.autoRestart) Object.assign(body, { CrashLimit: Number(form.crashLimit), CrashWindow: Number(form.crashWindow) })
      await api.patchServer(server.id, body)
      toast.success(t("config.saved"))
      reload()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }

  return (
    <>
      <Card>
        <form onSubmit={save} className="contents">
          <CardHeader>
            <CardTitle>{t("serverSettings.title")}</CardTitle>
          </CardHeader>
          <CardContent>
            <FieldGroup>
              <Field>
                <FieldLabel htmlFor="sv-name">{t("add.name")}</FieldLabel>
                <Input id="sv-name" value={form.name} onChange={(e) => set("name", e.target.value)} maxLength={60} required />
              </Field>
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="sv-autostart">{t("serverSettings.autoStart")}</FieldLabel>
                  <FieldDescription>{t("serverSettings.autoStartHelp")}</FieldDescription>
                </FieldContent>
                <Switch id="sv-autostart" checked={form.autoStart} onCheckedChange={(v) => set("autoStart", v)} />
              </Field>
              <Field orientation="horizontal">
                <FieldContent>
                  <FieldLabel htmlFor="sv-autorestart">{t("serverSettings.autoRestart")}</FieldLabel>
                  <FieldDescription>{t("serverSettings.autoRestartHelp")}</FieldDescription>
                </FieldContent>
                <Switch id="sv-autorestart" checked={form.autoRestart} onCheckedChange={(v) => set("autoRestart", v)} />
              </Field>
              {form.autoRestart && (
                <FieldSet className="gap-3">
                  <FieldLegend variant="label" className="mb-0">
                    {t("serverSettings.crashLoop")}
                  </FieldLegend>
                  <div className="grid grid-cols-2 gap-4 sm:max-w-xs">
                    <Field>
                      <FieldLabel htmlFor="sv-crashlimit" className="font-normal text-muted-foreground">
                        {t("serverSettings.crashLimit")}
                      </FieldLabel>
                      <Input id="sv-crashlimit" type="number" inputMode="numeric" min={2} max={20} step={1} value={form.crashLimit} onChange={(e) => set("crashLimit", e.target.value)} required />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="sv-crashwindow" className="font-normal text-muted-foreground">
                        {t("serverSettings.crashWindow")}
                      </FieldLabel>
                      <Input id="sv-crashwindow" type="number" inputMode="numeric" min={5} max={120} step={1} value={form.crashWindow} onChange={(e) => set("crashWindow", e.target.value)} required />
                    </Field>
                  </div>
                  <FieldDescription>{t("serverSettings.crashLoopHelp")}</FieldDescription>
                </FieldSet>
              )}
              <FieldSet className="gap-3">
                <FieldLegend variant="label" className="mb-0">
                  {t("serverSettings.restarts")}
                </FieldLegend>
                {form.restarts.map((r) => (
                  <RestartRow
                    key={r.at}
                    restart={r}
                    onDays={(days) => set("restarts", form.restarts.map((x) => (x.at === r.at ? { ...x, days } : x)))}
                    onRemove={() => set("restarts", form.restarts.filter((x) => x.at !== r.at))}
                  />
                ))}
                <div className="flex flex-wrap items-center gap-2">
                  <Input id="sv-time" type="time" value={time} onChange={(e) => setTime(e.target.value)} className="h-8 w-32" aria-label={t("serverSettings.newTime")} />
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    disabled={!time || form.restarts.length >= 12 || form.restarts.some((x) => x.at === time)}
                    onClick={() => set("restarts", [...form.restarts, { at: time, days: [] }].sort((a, b) => a.at.localeCompare(b.at)))}>
                    <PlusIcon aria-hidden="true" />
                    {t("serverSettings.addTime")}
                  </Button>
                </div>
                <FieldDescription>{t("serverSettings.restartsHelp")}</FieldDescription>
                {!form.restarts.length &&
                  server.warnings
                    ?.filter((w) => w.startsWith("noRestartFor"))
                    .map((w) => (
                      <Alert key={w}>
                        <TriangleAlertIcon aria-hidden="true" />
                        <AlertDescription>{t(`serverSettings.${w}`)}</AlertDescription>
                      </Alert>
                    ))}
                <Field className="sm:max-w-xs">
                  <FieldLabel htmlFor="sv-minuptime" className="font-normal text-muted-foreground">
                    {t("serverSettings.minUptime")}
                  </FieldLabel>
                  <Input id="sv-minuptime" type="number" inputMode="numeric" min={0} max={12} step={1} value={form.minUptime} onChange={(e) => set("minUptime", e.target.value)} className="w-24" required />
                </Field>
                <FieldDescription>{t("serverSettings.minUptimeHelp")}</FieldDescription>
                <Field orientation="horizontal">
                  <FieldContent>
                    <FieldLabel htmlFor="sv-whenempty">{t("serverSettings.whenEmpty")}</FieldLabel>
                    <FieldDescription>{t("serverSettings.whenEmptyHelp")}</FieldDescription>
                  </FieldContent>
                  <Switch id="sv-whenempty" checked={form.whenEmpty} onCheckedChange={(v) => set("whenEmpty", v)} />
                </Field>
                {usesEmpty && (
                  <Field className="sm:max-w-xs">
                    <FieldLabel htmlFor="sv-emptywait" className="font-normal text-muted-foreground">
                      {t("serverSettings.emptyWait")}
                    </FieldLabel>
                    <Input id="sv-emptywait" type="number" inputMode="numeric" min={1} max={12} step={1} value={form.emptyWait} onChange={(e) => set("emptyWait", e.target.value)} className="w-24" aria-describedby="sv-emptywait-help" required />
                    <FieldDescription id="sv-emptywait-help">{t("serverSettings.emptyWaitHelp")}</FieldDescription>
                  </Field>
                )}
              </FieldSet>
              <ErrorNote error={error} />
            </FieldGroup>
          </CardContent>
          <CardFooter className="justify-end">
            <Button type="submit" disabled={pending}>
              {pending && <Spinner />}
              {t("common.save")}
            </Button>
          </CardFooter>
        </form>
      </Card>
      <Upcoming server={server} reload={reload} unsaved={restartsKey(form.restarts) !== restartsKey(server.restarts)} />
    </>
  )
}

export default function SettingsTab({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const navigate = useNavigate()
  const { servers } = useOutletContext()
  const stopped = server.status.state === "stopped" || server.status.state === "crashed"
  return (
    <div className="grid items-start gap-6 lg:grid-cols-2">
      <div className="space-y-6">
        <General server={server} reload={reload} />
      </div>
      <div className="space-y-6">
        <NoticesCard server={server} reload={reload} />
        {/* Also in Players > Reports, which someone with only the settings permission can't open. */}
        <ReportSettings server={server} reload={reload} elsewhere />
        <AutoBanCard server={server} reload={reload} />
        {can("server.remove") && (
          <Card>
            <CardHeader>
              <CardTitle>{t("serverSettings.removeTitle")}</CardTitle>
              <CardDescription className="wrap-anywhere">{t("serverSettings.removeText", { dir: server.dir })}</CardDescription>
            </CardHeader>
            <CardFooter className="justify-between gap-3">
              {!stopped && <p className="text-xs text-muted-foreground">{t("serverSettings.stopFirst")}</p>}
              <ConfirmButton
                variant="destructive"
                className="ml-auto"
                disabled={!stopped}
                title={t("serverSettings.removeConfirm", { name: server.name })}
                description={t("serverSettings.removeText", { dir: server.dir })}
                confirmLabel={t("serverSettings.remove")}
                destructive
                onConfirm={async () => {
                  await api.deleteServer(server.id)
                  servers.reload()
                  navigate("/")
                }}
              >
                {t("serverSettings.remove")}
              </ConfirmButton>
            </CardFooter>
          </Card>
        )}
      </div>
    </div>
  )
}
