import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card"
import { Field, FieldContent, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { LengthField, lengthHours, lengthOf } from "@/components/player-ui"
import { api } from "@/lib/api"
import { useCan } from "@/lib/session"

const MIN_WARNINGS = 2
const MAX_WARNINGS = 10
const MAX_DAYS = 365

// AutoBanCard: ban a player by themselves after a number of warnings. Off means 0 warnings, as the panel stores it.
export function AutoBanCard({ server, reload }) {
  const { t } = useTranslation()
  // The rule bans on its own, so setting it takes the right to ban.
  const allowed = useCan()("players.ban")
  const rule = server.autoBan ?? { warnings: 0, days: 0, hours: 0 }
  const wasOn = rule.warnings > 0
  const [on, setOn] = useState(wasOn)
  const [warnings, setWarnings] = useState(String(rule.warnings || 3))
  const [days, setDays] = useState(String(wasOn ? rule.days : 30))
  const [length, setLength] = useState(() => lengthOf(wasOn ? rule.hours : 168))
  const [pending, setPending] = useState(false)
  const hours = lengthHours(length)
  const next = on ? { warnings: Number(warnings), days: Number(days), hours } : { warnings: 0, days: 0, hours: 0 }
  const valid = !on || (next.warnings >= MIN_WARNINGS && next.warnings <= MAX_WARNINGS && Number.isInteger(next.warnings) && days !== "" && Number.isInteger(next.days) && next.days >= 0 && next.days <= MAX_DAYS && !Number.isNaN(hours))
  const dirty = on !== wasOn || (on && (next.warnings !== rule.warnings || next.days !== rule.days || next.hours !== rule.hours))

  async function save(e) {
    e.preventDefault()
    setPending(true)
    try {
      await api.patchServer(server.id, { autoBan: next })
      toast.success(t(on ? "autoBan.saved" : "autoBan.savedOff"))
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
          <CardTitle>{t("autoBan.title")}</CardTitle>
          <CardDescription>{t("autoBan.text")}</CardDescription>
        </CardHeader>
        <CardContent>
          <FieldGroup>
            <Field orientation="horizontal">
              <FieldContent>
                <FieldLabel htmlFor="ab-on">{t("autoBan.enable")}</FieldLabel>
                <FieldDescription>{t("autoBan.enableHelp")}</FieldDescription>
                {!allowed && <FieldDescription>{t("common.needsPermission", { permission: t("perm.items.players.ban.label") })}</FieldDescription>}
              </FieldContent>
              <Switch id="ab-on" checked={on} onCheckedChange={setOn} disabled={!allowed} />
            </Field>
            {on && (
              <fieldset disabled={!allowed} className="contents">
                <div className="space-y-3">
                  <div className="grid grid-cols-2 gap-4 sm:max-w-xs">
                    <Field>
                      <FieldLabel htmlFor="ab-warnings">{t("autoBan.warnings")}</FieldLabel>
                      <Input id="ab-warnings" type="number" inputMode="numeric" min={MIN_WARNINGS} max={MAX_WARNINGS} step={1} value={warnings} onChange={(e) => setWarnings(e.target.value)} required aria-describedby="ab-help" />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="ab-days">{t("autoBan.days")}</FieldLabel>
                      <Input id="ab-days" type="number" inputMode="numeric" min={0} max={MAX_DAYS} step={1} value={days} onChange={(e) => setDays(e.target.value)} required aria-describedby="ab-help" />
                    </Field>
                  </div>
                  <FieldDescription id="ab-help">{t("autoBan.countHelp")}</FieldDescription>
                </div>
                <LengthField id="ab-len" label={t("autoBan.length")} value={length} onChange={setLength} />
              </fieldset>
            )}
          </FieldGroup>
        </CardContent>
        <CardFooter className="justify-end border-t">
          <Button type="submit" disabled={pending || !dirty || !valid || !allowed}>
            {pending && <Spinner />}
            {t("common.save")}
          </Button>
        </CardFooter>
      </form>
    </Card>
  )
}
