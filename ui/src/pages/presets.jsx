import { useEffect, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ArrowDownIcon, ArrowUpIcon, EllipsisIcon, PencilIcon, PlusIcon, Trash2Icon } from "lucide-react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardAction, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Field, FieldDescription, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { Textarea } from "@/components/ui/textarea"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ConfirmDialog, ErrorNote, Query } from "@/components/common"
import { LengthField, MAX_REASON, lengthHours, lengthOf, lengthText } from "@/components/player-ui"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"

const ACTIONS = ["warn", "kick", "ban"]
const MAX_PRESETS = 50
const MAX_LABEL = 40

function PresetDialog({ preset, onClose, onSave }) {
  const { t } = useTranslation()
  const [form, setForm] = useState({ label: preset?.label ?? "", action: preset?.action ?? "warn", reason: preset?.reason ?? "" })
  const [length, setLength] = useState(() => lengthOf(preset?.action === "ban" ? preset.hours : 24))
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }))
  const hours = lengthHours(length)
  const valid = form.label.trim() && form.reason.trim() && (form.action !== "ban" || !Number.isNaN(hours))

  async function submit(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await onSave({ id: preset?.id ?? "", label: form.label.trim(), action: form.action, reason: form.reason.trim(), hours: form.action === "ban" ? hours : 0 })
      toast.success(t("presets.saved"))
      onClose()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && !pending && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
        <form onSubmit={submit} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>{t(preset ? "presets.editTitle" : "presets.addTitle")}</DialogTitle>
            <DialogDescription>{t("presets.dialogText")}</DialogDescription>
          </DialogHeader>
          <FieldGroup>
            <Field>
              <FieldLabel htmlFor="ps-label">{t("presets.label")}</FieldLabel>
              <Input id="ps-label" value={form.label} onChange={(e) => set("label", e.target.value)} maxLength={MAX_LABEL} placeholder={t("presets.labelPlaceholder")} autoComplete="off" required autoFocus />
              <FieldDescription>{t("presets.labelHelp")}</FieldDescription>
            </Field>
            <Field>
              <FieldLabel id="ps-action">{t("presets.action")}</FieldLabel>
              <ToggleGroup type="single" variant="outline" size="sm" value={form.action} onValueChange={(v) => v && set("action", v)} aria-labelledby="ps-action" className="flex-wrap justify-start">
                {ACTIONS.map((a) => (
                  <ToggleGroupItem key={a} value={a} className="data-[state=on]:border-foreground data-[state=on]:bg-foreground data-[state=on]:text-background">
                    {t(`players.act.${a}`)}
                  </ToggleGroupItem>
                ))}
              </ToggleGroup>
            </Field>
            <Field>
              <FieldLabel htmlFor="ps-reason">{t("players.dlg.reason")}</FieldLabel>
              <Textarea id="ps-reason" value={form.reason} onChange={(e) => set("reason", e.target.value)} maxLength={MAX_REASON} rows={2} placeholder={t(`players.dlg.${form.action}Placeholder`)} required />
              <FieldDescription>{t(`players.dlg.${form.action}ReasonHelp`)}</FieldDescription>
            </Field>
            {form.action === "ban" && <LengthField id="ps-len" label={t("players.dlg.duration")} value={length} onChange={setLength} />}
            <ErrorNote error={error} />
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={pending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={pending || !valid}>
              {pending && <Spinner />}
              {t(preset ? "common.save" : "presets.add")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// PresetsCard edits the ready-made reasons offered when someone warns, kicks or bans a player. The panel keeps them as
// one list for everyone, in the order they're offered, and a change saves the whole list.
export function PresetsCard() {
  const { t } = useTranslation()
  const query = useApi(api.presets, [])
  const [editing, setEditing] = useState(null) // {preset} or {} for a new one
  const [removing, setRemoving] = useState(null)
  const list = query.data ?? []

  // Another admin may have changed the list while this window was in the background.
  const { reload } = query
  useEffect(() => {
    window.addEventListener("focus", reload)
    return () => window.removeEventListener("focus", reload)
  }, [reload])

  // change makes one edit to the list as the panel has it right now, not to the copy this page loaded: saving an old
  // copy would silently undo what someone else did since. edit gets the current list and returns the new one, or null
  // when the preset it is about is no longer there (the list on screen is brought up to date and the user is told).
  async function change(edit) {
    const current = await api.presets()
    const next = edit(current)
    if (!next) {
      query.setData(current)
      throw new Error(t("presets.gone"))
    }
    query.setData(await api.savePresets(next))
  }

  const has = (l, p) => l.some((x) => x.id === p.id)
  const add = (p) => change((l) => [...l, p])
  const replace = (old, p) => change((l) => has(l, old) && l.map((x) => (x.id === old.id ? p : x)))
  const remove = (p) => change((l) => l.filter((x) => x.id !== p.id))

  async function move(p, by) {
    try {
      await change((l) => {
        const i = l.findIndex((x) => x.id === p.id)
        if (i < 0) return null
        const next = [...l]
        // At the edge of the current list there is nowhere to move to.
        if (next[i + by]) [next[i], next[i + by]] = [next[i + by], next[i]]
        return next
      })
    } catch (err) {
      toast.error(err.message)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t("presets.title")}</CardTitle>
        <CardDescription>{t("presets.text")}</CardDescription>
        <CardAction>
          <Button size="sm" variant="outline" onClick={() => setEditing({})} disabled={!query.data || list.length >= MAX_PRESETS}>
            <PlusIcon aria-hidden="true" />
            {t("presets.add")}
          </Button>
        </CardAction>
      </CardHeader>
      <CardContent>
        <Query query={query} rows={2}>
          {() =>
            list.length ? (
              <ul className="divide-y rounded-lg border">
                {list.map((p, i) => (
                  <li key={p.id} className="flex items-start gap-3 py-2.5 pr-2 pl-3">
                    <div className="min-w-0 flex-1 space-y-0.5">
                      <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium">
                        <span className="wrap-anywhere">{p.label}</span>
                        <Badge variant={p.action === "ban" ? "destructive" : "secondary"}>
                          {t(`players.act.${p.action}`)}
                          {p.action === "ban" && ` · ${lengthText(t, p.hours)}`}
                        </Badge>
                      </p>
                      <p className="text-sm wrap-anywhere text-muted-foreground">{p.reason}</p>
                    </div>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon-sm" aria-label={t("players.actionsFor", { name: p.label })}>
                          <EllipsisIcon aria-hidden="true" />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="w-44">
                        <DropdownMenuItem onSelect={() => setEditing({ preset: p })}>
                          <PencilIcon aria-hidden="true" />
                          {t("presets.edit")}
                        </DropdownMenuItem>
                        <DropdownMenuItem disabled={i === 0} onSelect={() => move(p, -1)}>
                          <ArrowUpIcon aria-hidden="true" />
                          {t("presets.up")}
                        </DropdownMenuItem>
                        <DropdownMenuItem disabled={i === list.length - 1} onSelect={() => move(p, 1)}>
                          <ArrowDownIcon aria-hidden="true" />
                          {t("presets.down")}
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem variant="destructive" onSelect={() => setRemoving(p)}>
                          <Trash2Icon aria-hidden="true" />
                          {t("presets.remove")}
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="rounded-lg border border-dashed px-4 py-6 text-center text-sm text-muted-foreground">{t("presets.empty")}</p>
            )
          }
        </Query>
      </CardContent>
      {editing && (
        <PresetDialog
          preset={editing.preset}
          onClose={() => setEditing(null)}
          onSave={(p) => (editing.preset ? replace(editing.preset, p) : add(p))}
        />
      )}
      <ConfirmDialog
        open={Boolean(removing)}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={t("presets.removeTitle", { name: removing?.label })}
        description={t("presets.removeText")}
        confirmLabel={t("presets.remove")}
        destructive
        onConfirm={() => remove(removing)}
      />
    </Card>
  )
}
