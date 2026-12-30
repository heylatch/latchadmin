import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { MegaphoneIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldContent, FieldDescription, FieldLabel } from "@/components/ui/field"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { AnnounceDialog } from "@/components/announce-dialog"
import { ConfirmDialog } from "@/components/common"
import { api } from "@/lib/api"
import { LANGUAGES } from "@/lib/i18n"
import { useCan } from "@/lib/session"

const CHOICES = [30, 15, 10, 5, 3, 1]
// The panel keeps at most this many warnings per server.
const MAX_WARNINGS = 5
// Keys that open the in-game admin menu.
const MENU_KEYS = Array.from({ length: 12 }, (_, i) => `F${i + 1}`)

// NoticesCard: the latchadmin resource of one server: whether it runs at all (notices, the in-game admin menu, the
// whitelist and bans), the restart warnings, the language of its texts and the key that opens the menu.
export function NoticesCard({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const n = server.notices ?? { enabled: true, warnings: [10, 5, 1], lang: "en" }
  const menuKey = server.menuKey || "F10"
  const [form, setForm] = useState({ enabled: n.enabled, warnings: (n.warnings ?? []).map(String), lang: n.lang || "en", menuKey })
  const [pending, setPending] = useState(false)
  const [announce, setAnnounce] = useState(false)
  // Turning the resource off while there are bans, not everyone may join or the queue is on asks first: nothing else
  // checks the first two or runs the third.
  const [confirmOff, setConfirmOff] = useState(false)
  const doorGuarded = (server.ingame?.joinMode ?? "everyone") !== "everyone" || (server.ingame?.activeBans ?? 0) > 0
  const queueOn = Boolean(server.queue?.on)
  const guarded = doorGuarded || queueOn
  // Turning it off lifts the bans, opens the door and stops the queue, so it also takes the permissions for those (as
  // the panel checks). Ban, Join and Queue are what stands in the way for this user.
  const unread = Boolean(server.ingame?.error)
  const needs = [
    (unread || (server.ingame?.activeBans ?? 0) > 0) && !can("players.ban") && "Ban",
    (unread || (server.ingame?.joinMode ?? "everyone") !== "everyone") && !can("players.whitelist") && "Join",
    queueOn && !can("players.whitelist") && "Queue",
  ].filter(Boolean)
  const locked = n.enabled && form.enabled && needs.length > 0
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }))
  const setEnabled = (v) => (!v && guarded && n.enabled ? setConfirmOff(true) : set("enabled", v))
  const running = server.status.state === "running"
  const dirty = form.enabled !== n.enabled || form.lang !== (n.lang || "en") || form.menuKey !== menuKey || [...form.warnings].sort().join() !== (n.warnings ?? []).map(String).sort().join()
  const editable = can("server.settings")
  const starting = server.status.state === "starting"
  const status = !n.enabled ? null : starting ? { tone: "warning", text: t("notices.statusWaiting") } : !running ? { tone: "outline", text: t("notices.statusStopped") } : n.connected ? { tone: "success", text: t("notices.statusOn") } : { tone: "warning", text: t("notices.statusWaiting") }

  async function save(e) {
    e.preventDefault()
    setPending(true)
    try {
      const body = { NoticesOff: !form.enabled, Warnings: form.warnings.map(Number), NoticeLang: form.lang }
      if (form.menuKey !== menuKey) body.MenuKey = form.menuKey
      await api.patchServer(server.id, body)
      toast.success(form.enabled !== n.enabled ? t("notices.savedRestart") : t("notices.saved"))
      reload()
    } catch (err) {
      toast.error(err.message)
    } finally {
      setPending(false)
    }
  }

  return (
    <Card>
      <form onSubmit={save} className="contents">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            {t("notices.title")}
            {status && (
              <Badge variant="outline" className="gap-1.5 font-normal">
                <span className={status.tone === "success" ? "size-1.5 rounded-full bg-success" : status.tone === "warning" ? "size-1.5 rounded-full bg-warning" : "size-1.5 rounded-full bg-muted-foreground/50"} aria-hidden="true" />
                {status.text}
              </Badge>
            )}
          </CardTitle>
          <CardDescription>{t("notices.text")}</CardDescription>
          {can("console.write") && n.enabled && (
            <CardAction>
              <Button type="button" size="sm" variant="outline" onClick={() => setAnnounce(true)} disabled={!running}>
                <MegaphoneIcon aria-hidden="true" />
                {t("announce.open")}
              </Button>
            </CardAction>
          )}
        </CardHeader>
        <CardContent className="space-y-5">
          {["whitelistResourceOff", "bansResourceOff"]
            .filter((w) => server.warnings?.includes(w))
            .map((w) => (
              <Alert key={w} variant="destructive">
                <TriangleAlertIcon aria-hidden="true" />
                <AlertDescription>{t(`serverSettings.${w}`)}</AlertDescription>
              </Alert>
            ))}
          <Field orientation="horizontal">
            <FieldContent>
              <FieldLabel htmlFor="nt-on">{t("notices.enable")}</FieldLabel>
              <FieldDescription>{t("notices.enableHelp")}</FieldDescription>
              {editable && locked && <FieldDescription id="nt-locked">{t(`notices.offNeeds${needs.join("")}`)}</FieldDescription>}
            </FieldContent>
            <Switch id="nt-on" checked={form.enabled} onCheckedChange={setEnabled} disabled={!editable || locked} aria-describedby={editable && locked ? "nt-locked" : undefined} />
          </Field>
          {form.enabled && (
            <>
              <Field>
                <FieldLabel>{t("notices.warnings")}</FieldLabel>
                <ToggleGroup type="multiple" variant="outline" size="sm" value={form.warnings} onValueChange={(v) => set("warnings", v)} disabled={!editable} className="flex-wrap justify-start">
                  {CHOICES.map((m) => (
                    <ToggleGroupItem
                      key={m}
                      value={String(m)}
                      disabled={!form.warnings.includes(String(m)) && form.warnings.length >= MAX_WARNINGS}
                      className="min-w-14 tabular-nums data-[state=on]:border-foreground data-[state=on]:bg-foreground data-[state=on]:text-background">
                      {t("notices.minutes", { count: m })}
                    </ToggleGroupItem>
                  ))}
                </ToggleGroup>
                <FieldDescription>
                  {server.restarts?.length ? t("notices.warningsHelp", { times: server.restarts.map((r) => r.at).join(", ") }) : t("notices.noRestarts")} {t("notices.warningsMax", { max: MAX_WARNINGS })}
                </FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="nt-lang">{t("notices.lang")}</FieldLabel>
                <Select value={form.lang} onValueChange={(v) => set("lang", v)} disabled={!editable}>
                  <SelectTrigger id="nt-lang" className="w-48">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    {LANGUAGES.map((l) => (
                      <SelectItem key={l.id} value={l.id}>
                        {l.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>{t("notices.langHelp")}</FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="nt-key">{t("notices.menuKey")}</FieldLabel>
                <Select value={form.menuKey} onValueChange={(v) => set("menuKey", v)} disabled={!editable}>
                  <SelectTrigger id="nt-key" className="w-32 font-mono">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent position="popper">
                    {MENU_KEYS.map((k) => (
                      <SelectItem key={k} value={k} className="font-mono">
                        {k}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <FieldDescription>{t("notices.menuKeyHelp")}</FieldDescription>
              </Field>
            </>
          )}
        </CardContent>
        {editable && (
          <CardFooter className="justify-end border-t">
            <Button type="submit" disabled={pending || !dirty}>
              {pending && <Spinner />}
              {t("common.save")}
            </Button>
          </CardFooter>
        )}
      </form>
      {announce && <AnnounceDialog server={server} open={announce} onOpenChange={setAnnounce} />}
      <ConfirmDialog
        open={confirmOff}
        onOpenChange={setConfirmOff}
        title={t("notices.offTitle")}
        description={[doorGuarded && t("notices.offText"), queueOn && t("notices.offTextQueue")].filter(Boolean).join(" ")}
        confirmLabel={t("notices.offConfirm")}
        destructive
        onConfirm={() => set("enabled", false)}
      />
    </Card>
  )
}
