import { useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { ChevronDownIcon, CopyIcon, GavelIcon, HandIcon, InfoIcon, LogOutIcon, PlusIcon, ShieldCheckIcon, ShieldMinusIcon, Trash2Icon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog"
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet"
import { Spinner } from "@/components/ui/spinner"
import { Textarea } from "@/components/ui/textarea"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ConfirmDialog, ErrorNote, Query } from "@/components/common"
import { useApi } from "@/hooks/use-api"
import { api } from "@/lib/api"
import { copyText } from "@/lib/clipboard"
import { formatDateTime, formatHours, formatRelative, formatSeconds, isZeroTime } from "@/lib/format"
import { useCan, useSession } from "@/lib/session"
import { cn } from "@/lib/utils"

// An Arcane MP account ID is 32 hex characters (the panel lowercases it).
export const ACCOUNT_RE = /^[0-9a-fA-F]{32}$/
export const MAX_REASON = 200
export const MAX_NOTE = 200
export const MAX_NAME = 64
const MAX_PLAYER_NOTE = 500
const MAX_HOURS = 8760

// The identifiers a ban can match besides the account ID. All of them are reported by the player's game client.
export const EXTRA_IDS = [
  { key: "steamId", label: "players.ids.steam" },
  { key: "discordId", label: "players.ids.discord" },
  { key: "hardwareId", label: "players.ids.hardware" },
]

const ID_LABELS = Object.fromEntries(EXTRA_IDS.map((x) => [x.key, x.label]))

// identWhy says why an identifier isn't trusted enough to be pre-selected for a ban ("" when it is).
export function identWhy(t, ident) {
  if (ident.trusted) return ""
  return ident.sharedWithOthers ? t("players.idents.shared") : t("players.idents.few")
}

// can(features) reads the game's capabilities from the resource's hello: a missing value (or no hello yet) counts as
// available, so only an explicit false hides a feature.
export const capable = (caps, key) => !caps || caps[key] !== false

export const shortId = (v) => (v && v.length > 14 ? `${v.slice(0, 6)}…${v.slice(-4)}` : v || "—")

// AccountId shows an ID shortened, with the full value on hover and a copy button.
export function AccountId({ value, className }) {
  const { t } = useTranslation()
  if (!value) return <span className="text-muted-foreground">—</span>
  async function copy(e) {
    e.stopPropagation()
    try {
      await copyText(value)
      toast.success(t("players.idCopied"))
    } catch {
      toast.error(t("players.copyFailed"))
    }
  }
  return (
    <span className={cn("inline-flex items-center gap-1", className)}>
      <span className="font-mono text-xs" title={value}>
        {shortId(value)}
      </span>
      <Button type="button" variant="ghost" size="icon-xs" onClick={copy} aria-label={t("players.copyId", { id: value })}>
        <CopyIcon aria-hidden="true" />
      </Button>
    </span>
  )
}

// Covers lists which identifiers a ban matches.
export function Covers({ ban }) {
  const { t } = useTranslation()
  return (
    <span className="flex flex-wrap gap-1">
      <Badge variant="outline" className="font-normal">
        {t("players.ids.account")}
      </Badge>
      {EXTRA_IDS.filter((x) => ban[x.key]).map((x) => (
        <Badge key={x.key} variant="outline" className="font-normal" title={ban[x.key]}>
          {t(x.label)}
        </Badge>
      ))}
    </span>
  )
}

// AutoBadge marks a ban the server's warning rule made, so it doesn't read as the admin's own decision.
export function AutoBadge() {
  const { t } = useTranslation()
  return (
    <Badge variant="outline" className="font-normal" title={t("players.bans.autoHelp")}>
      {t("players.bans.auto")}
    </Badge>
  )
}

// bannedBy says who banned and when. An automatic ban names the admin whose warning set it off.
export const bannedBy = (t, ban) => t(ban.auto ? "players.bans.autoBy" : "players.detail.byAt", { by: ban.by || "?", when: formatDateTime(ban.at) })

export function banEnd(t, ban) {
  if (isZeroTime(ban.until)) return t("players.bans.permanent")
  return t("players.bans.untilDate", { when: formatDateTime(ban.until) })
}

const DURATIONS = [
  { v: "1", label: "players.dlg.d1h" },
  { v: "24", label: "players.dlg.d1d" },
  { v: "168", label: "players.dlg.d7d" },
  { v: "720", label: "players.dlg.d30d" },
  { v: "0", label: "players.dlg.dPerm" },
  { v: "custom", label: "players.dlg.dCustom" },
]

// A ban's length as the form holds it: one of DURATIONS, or "custom" with the hours typed. lengthOf makes it from a
// number of hours, lengthHours turns it back (NaN when what was typed isn't a valid length).
export const lengthOf = (hours) => (DURATIONS.some((d) => d.v === String(hours)) ? { duration: String(hours), hours: "48" } : { duration: "custom", hours: String(hours) })

export function lengthHours({ duration, hours }) {
  if (duration !== "custom") return Number(duration)
  const n = Number(hours)
  return Number.isInteger(n) && n >= 1 && n <= MAX_HOURS ? n : NaN
}

export const lengthText = (t, hours) => (hours === 0 ? t("players.bans.permanent") : formatHours(hours))

// LengthField picks how long a ban lasts. With showUntil it also says when a ban given now would end.
export function LengthField({ id, label, value, onChange, showUntil }) {
  const { t } = useTranslation()
  const hours = lengthHours(value)
  let help = null
  if (hours === 0) help = t("players.dlg.permHelp")
  else if (hours > 0) help = showUntil ? t("players.dlg.untilHelp", { when: formatDateTime(new Date(Date.now() + hours * 3600000)) }) : null
  else help = t("players.dlg.hoursHelp", { max: MAX_HOURS })
  return (
    <Field>
      <FieldLabel id={id}>{label}</FieldLabel>
      <ToggleGroup type="single" variant="outline" size="sm" value={value.duration} onValueChange={(v) => v && onChange({ ...value, duration: v })} aria-labelledby={id} className="flex-wrap justify-start">
        {DURATIONS.map((d) => (
          <ToggleGroupItem key={d.v} value={d.v} className="data-[state=on]:border-foreground data-[state=on]:bg-foreground data-[state=on]:text-background">
            {t(d.label)}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      {value.duration === "custom" && (
        <div className="flex items-center gap-2">
          <Input type="number" inputMode="numeric" min={1} max={MAX_HOURS} step={1} value={value.hours} onChange={(e) => onChange({ ...value, hours: e.target.value })} className="h-8 w-28" aria-label={t("players.dlg.hours")} />
          <span className="text-sm text-muted-foreground">{t("players.dlg.hours")}</span>
        </div>
      )}
      {help && <FieldDescription>{help}</FieldDescription>}
    </Field>
  )
}

// ActionDialog asks for the reason (and for bans, the length) of a kick, warning or ban. Presets for that action fill
// both in; the admin still confirms. With no player given, a ban asks for the account ID and name too (banning someone
// who isn't online).
export function ActionDialog({ server, kind, player, presets, onClose, onDone }) {
  const { t } = useTranslation()
  const free = !player
  // The player's known identifiers (player.idents, from the panel): trusted ones start ticked, the rest are the
  // admin's call. Nothing else is added to the ban.
  const known = (player?.idents ?? []).filter((i) => ID_LABELS[i.kind] && i.value)
  const [picked, setPicked] = useState(() => Object.fromEntries(known.map((i) => [i.kind, Boolean(i.trusted)])))
  const [form, setForm] = useState({ accountId: "", name: "", reason: "", steamId: "", discordId: "", hardwareId: "" })
  const [length, setLength] = useState(() => lengthOf(24))
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  // Where typing starts: the reason, or the account ID when banning someone who isn't in a list. Left to itself the
  // dialog would start on its first button, a preset.
  const first = useRef(null)
  // The server's automatic ban rule, said before a warning is sent: this one may be the warning that bans.
  const rule = kind === "warn" && server.autoBan?.warnings > 0 ? server.autoBan : null
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }))
  const accountId = free ? form.accountId.trim().toLowerCase() : player.accountId
  const name = free ? form.name.trim() : player.name
  const hours = lengthHours(length)
  const choices = (presets ?? []).filter((p) => p.action === kind)
  const chosen = (p) => form.reason === p.reason && (kind !== "ban" || hours === p.hours)
  function pick(p) {
    set("reason", p.reason)
    if (kind === "ban") setLength(lengthOf(p.hours))
  }
  // The identifiers the ban covers: the ticked known ones and whatever was typed under "Other identifiers". A ban
  // takes one value per kind.
  const idents = [...known.filter((i) => picked[i.kind]).map((i) => ({ kind: i.kind, value: i.value })), ...EXTRA_IDS.filter((x) => form[x.key].trim()).map((x) => ({ kind: x.key, value: form[x.key].trim() }))]
  const clash = idents.some((a, i) => idents.some((b, j) => j > i && a.kind === b.kind && a.value !== b.value))
  const valid = ACCOUNT_RE.test(accountId) && form.reason.trim() && (kind !== "ban" || (!Number.isNaN(hours) && !clash))
  const shown = name || shortId(accountId)

  async function submit(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      const reason = form.reason.trim()
      let done = t(`players.dlg.${kind}Done`, { name: shown })
      if (kind === "kick") await api.kickPlayer(server.id, accountId, reason)
      else if (kind === "warn") {
        // A warning for someone who isn't online waits for their next join.
        const res = await api.warnPlayer(server.id, accountId, reason)
        if (res?.delivered === false) done = t("players.dlg.warnQueued", { name: shown })
        // The server's automatic ban rule may have banned the player for it.
        if (res?.banned) done = isZeroTime(res.until) ? t("players.dlg.warnBannedPerm", { name: shown }) : t("players.dlg.warnBanned", { name: shown, when: formatDateTime(res.until) })
      } else {
        // the same value ticked and typed counts once
        const unique = idents.filter((a, i) => idents.findIndex((b) => b.kind === a.kind) === i)
        await api.ban(server.id, { accountId, name, reason, hours, idents: unique })
      }
      toast.success(done)
      onDone?.()
      onClose()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && !pending && onClose()}>
      <DialogContent
        className="max-h-[90dvh] overflow-y-auto sm:max-w-lg"
        onOpenAutoFocus={(e) => {
          e.preventDefault()
          first.current?.focus()
        }}>
        <form onSubmit={submit} className="grid gap-5">
          <DialogHeader>
            <DialogTitle>{free ? t("players.dlg.banNew") : t(`players.dlg.${kind}Title`, { name: shown })}</DialogTitle>
            <DialogDescription>{t(`players.dlg.${kind}Text`, { name: shown })}</DialogDescription>
          </DialogHeader>
          <FieldGroup>
            {free && (
              <div className="grid gap-4 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
                <Field>
                  <FieldLabel htmlFor="pa-acc">{t("players.accountId")}</FieldLabel>
                  <Input id="pa-acc" ref={first} value={form.accountId} onChange={(e) => set("accountId", e.target.value)} className="font-mono" spellCheck={false} autoComplete="off" maxLength={32} required aria-invalid={form.accountId !== "" && !ACCOUNT_RE.test(form.accountId.trim())} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="pa-name">{t("players.name")}</FieldLabel>
                  <Input id="pa-name" value={form.name} onChange={(e) => set("name", e.target.value)} maxLength={MAX_NAME} autoComplete="off" />
                </Field>
                <FieldDescription className="sm:col-span-2">{t("players.accountIdHelp")}</FieldDescription>
              </div>
            )}
            {choices.length > 0 && (
              <Field>
                <FieldLabel id="pa-presets">{t("players.dlg.presets")}</FieldLabel>
                <div role="group" aria-labelledby="pa-presets" className="flex max-h-32 flex-wrap gap-2 overflow-y-auto">
                  {choices.map((p) => (
                    <Button key={p.id} type="button" size="sm" variant="outline" aria-pressed={chosen(p)} title={p.reason} onClick={() => pick(p)} className="max-w-full aria-pressed:border-foreground aria-pressed:bg-muted">
                      <span className="truncate">{p.label}</span>
                      {kind === "ban" && <span className="font-normal text-muted-foreground">{lengthText(t, p.hours)}</span>}
                    </Button>
                  ))}
                </div>
              </Field>
            )}
            <Field>
              <FieldLabel htmlFor="pa-reason">{t("players.dlg.reason")}</FieldLabel>
              <Textarea id="pa-reason" ref={free ? undefined : first} value={form.reason} onChange={(e) => set("reason", e.target.value)} maxLength={MAX_REASON} rows={2} required placeholder={t(`players.dlg.${kind}Placeholder`)} />
              <FieldDescription>{t(`players.dlg.${kind}ReasonHelp`)}</FieldDescription>
            </Field>
            {rule && (
              <Alert>
                <InfoIcon aria-hidden="true" />
                <AlertDescription>{rule.days > 0 ? t("players.dlg.autoBanWithin", { warnings: rule.warnings, count: rule.days }) : t("players.dlg.autoBanEver", { warnings: rule.warnings })}</AlertDescription>
              </Alert>
            )}
            {kind === "ban" && <LengthField id="pa-dur" label={t("players.dlg.duration")} value={length} onChange={setLength} showUntil />}
            {kind === "ban" && known.length > 0 && (
              <Field>
                <FieldLabel id="pa-ids">{t("players.idents.title")}</FieldLabel>
                <div role="group" aria-labelledby="pa-ids" className="divide-y rounded-lg border">
                  {known.map((i) => {
                    const why = identWhy(t, i)
                    return (
                      <label key={i.kind} htmlFor={`pa-id-${i.kind}`} className="flex items-start gap-2.5 px-3 py-2.5">
                        <Checkbox id={`pa-id-${i.kind}`} checked={Boolean(picked[i.kind])} onCheckedChange={(v) => setPicked((p) => ({ ...p, [i.kind]: v === true }))} className="mt-0.5" />
                        <span className="min-w-0 flex-1">
                          <span className="flex flex-wrap items-baseline gap-x-2 text-sm leading-tight">
                            <span>{t(ID_LABELS[i.kind])}</span>
                            <span className="min-w-0 truncate font-mono text-xs text-muted-foreground" title={i.value}>
                              {i.value}
                            </span>
                          </span>
                          {why && <span className="mt-0.5 block text-xs text-warning">{why}</span>}
                        </span>
                      </label>
                    )
                  })}
                </div>
                <FieldDescription>{t("players.idents.help")}</FieldDescription>
              </Field>
            )}
            {kind === "ban" && (
              <Collapsible>
                <CollapsibleTrigger asChild>
                  <Button type="button" variant="ghost" size="sm" className="-ml-2 text-muted-foreground data-[state=open]:[&>svg]:rotate-180">
                    <ChevronDownIcon aria-hidden="true" className="transition-transform" />
                    {t("players.dlg.advanced")}
                  </Button>
                </CollapsibleTrigger>
                <CollapsibleContent className="mt-2 grid gap-3">
                  <p className="text-sm text-muted-foreground">{t("players.dlg.advancedHelp")}</p>
                  {EXTRA_IDS.map((x) => (
                    <Field key={x.key}>
                      <FieldLabel htmlFor={`pa-${x.key}`} className="font-normal text-muted-foreground">
                        {t(x.label)}
                      </FieldLabel>
                      <Input id={`pa-${x.key}`} value={form[x.key]} onChange={(e) => set(x.key, e.target.value)} className="font-mono" spellCheck={false} autoComplete="off" maxLength={128} />
                    </Field>
                  ))}
                </CollapsibleContent>
              </Collapsible>
            )}
            {kind === "ban" && clash && <FieldError>{t("players.idents.clash")}</FieldError>}
            <ErrorNote error={error} />
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={pending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant={kind === "warn" ? "default" : "destructive"} disabled={pending || !valid}>
              {pending && <Spinner />}
              {t(`players.dlg.${kind}Submit`)}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// The lists a player can be put on: where their texts are and how to add someone.
const LISTS = {
  whitelist: { ns: "players.wl", add: api.addWhitelist },
  priority: { ns: "players.prio", add: api.addPriority },
}

// ListDialog adds a player to the whitelist or the queue's priority list; with a player given, only the note is asked
// for.
export function ListDialog({ server, list, player, onClose, onDone }) {
  const { t } = useTranslation()
  const { ns, add } = LISTS[list]
  const [form, setForm] = useState({ accountId: player?.accountId ?? "", name: player?.name ?? "", note: "" })
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  const set = (k, v) => setForm((f) => ({ ...f, [k]: v }))
  const accountId = form.accountId.trim().toLowerCase()

  async function submit(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await add(server.id, { accountId, name: form.name.trim(), note: form.note.trim() })
      toast.success(t(`${ns}.added`, { name: form.name.trim() || shortId(accountId) }))
      onDone?.()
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
            <DialogTitle>{player ? t(`${ns}.addTitleFor`, { name: player.name || shortId(player.accountId) }) : t(`${ns}.addTitle`)}</DialogTitle>
            <DialogDescription>{t(`${ns}.addText`)}</DialogDescription>
          </DialogHeader>
          <FieldGroup>
            {!player && (
              <div className="grid gap-4 sm:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
                <Field>
                  <FieldLabel htmlFor="wl-acc">{t("players.accountId")}</FieldLabel>
                  <Input id="wl-acc" value={form.accountId} onChange={(e) => set("accountId", e.target.value)} className="font-mono" spellCheck={false} autoComplete="off" maxLength={32} required autoFocus aria-invalid={form.accountId !== "" && !ACCOUNT_RE.test(form.accountId.trim())} />
                </Field>
                <Field>
                  <FieldLabel htmlFor="wl-name">{t("players.name")}</FieldLabel>
                  <Input id="wl-name" value={form.name} onChange={(e) => set("name", e.target.value)} maxLength={MAX_NAME} autoComplete="off" />
                </Field>
                <FieldDescription className="sm:col-span-2">{t("players.accountIdHelp")}</FieldDescription>
              </div>
            )}
            <Field>
              <FieldLabel htmlFor="wl-note">
                {t("players.wl.note")}
                <span className="font-normal text-muted-foreground">{t("players.dlg.optional")}</span>
              </FieldLabel>
              <Input id="wl-note" value={form.note} onChange={(e) => set("note", e.target.value)} maxLength={MAX_NOTE} placeholder={t(`${ns}.notePlaceholder`)} autoFocus={Boolean(player)} />
            </Field>
            <ErrorNote error={error} />
          </FieldGroup>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose} disabled={pending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={pending || !ACCOUNT_RE.test(accountId)}>
              {pending && <Spinner />}
              {t("players.wl.add")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

// logDetail turns a log entry's detail (text or an object) into one line.
export function logDetail(d) {
  if (!d) return ""
  if (typeof d === "string") return d
  return Object.entries(d)
    .map(([k, v]) => `${k}=${v}`)
    .join("  ")
}

// matchedBy finds which identifier a ban.evade entry matched on.
export function matchedBy(entry) {
  const d = entry.detail
  if (d && typeof d === "object") return d.matchedBy ?? ""
  return /steamId|discordId|hardwareId/.exec(String(d ?? ""))?.[0] ?? ""
}

const ID_LABEL = { steamId: "players.ids.steam", discordId: "players.ids.discord", hardwareId: "players.ids.hardware" }

// The panel writes a ban's log detail as "<hours>h: <reason>", or "permanent: <reason>", with ", automatic" after the
// length when the server's warning rule made the ban. banDetail reads that; null for anything else (another action,
// or an entry in a shape this page doesn't know).
const BAN_DETAIL = /^(?:(\d+)h|permanent)(, automatic)?: ([\s\S]*)$/

export function banDetail(entry) {
  if (entry.action !== "ban" || typeof entry.detail !== "string") return null
  const m = BAN_DETAIL.exec(entry.detail)
  return m && { hours: Number(m[1] ?? 0), auto: Boolean(m[2]), reason: m[3] }
}

// LogAction renders what a log entry did; an attempt by a banned player to get in with another account stands out.
export function LogAction({ entry }) {
  const { t } = useTranslation()
  const key = entry.action.replaceAll(".", "_")
  if (entry.action === "ban.evade") {
    const by = matchedBy(entry)
    return (
      <span className="inline-flex flex-wrap items-center gap-1.5">
        <Badge variant="destructive" className="gap-1">
          <TriangleAlertIcon aria-hidden="true" />
          {t("players.log.actions.ban_evade")}
        </Badge>
        {by && <span className="text-xs text-muted-foreground">{t("players.log.matchedBy", { id: t(ID_LABEL[by] ?? by) })}</span>}
      </span>
    )
  }
  if (entry.action === "rejected" && REJECT_WHY.includes(entry.detail)) return <span>{t(`players.log.rejected.${entry.detail}`)}</span>
  if (banDetail(entry)?.auto)
    return (
      <span className="inline-flex flex-wrap items-center gap-1.5">
        {t("players.log.actions.ban")}
        <AutoBadge />
      </span>
    )
  return <span>{t(`players.log.actions.${key}`, { defaultValue: entry.action })}</span>
}

const REJECT_WHY = ["whitelist", "adminsOnly", "ban", "starting"]

// shownDetail is the detail worth a column of its own: not what LogAction already says, and not a report's bare id.
// A ban's length is written out ("7 days: Cheating"); a detail it can't read is shown as it is.
export function shownDetail(t, entry) {
  if (entry.action === "report" || entry.action.startsWith("report.")) return ""
  if (entry.action === "ban.evade" || (entry.action === "rejected" && REJECT_WHY.includes(entry.detail))) return ""
  const ban = banDetail(entry)
  if (ban) return t("players.log.banDetail", { length: lengthText(t, ban.hours), reason: ban.reason })
  return logDetail(entry.detail)
}

// Actor is who did it; an in-game action from someone the panel couldn't match to an admin is marked.
export function Actor({ entry }) {
  const { t } = useTranslation()
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <span className="font-medium">{entry.actor || "—"}</span>
      {entry.unverified && (
        <Badge variant="outline" className="font-normal text-warning" title={t("players.log.unverifiedHelp")}>
          {t("players.log.unverified")}
        </Badge>
      )}
    </span>
  )
}

function Stat({ label, children }) {
  return (
    <div className="min-w-0">
      <dt className="text-xs text-muted-foreground">{label}</dt>
      <dd className="truncate text-sm">{children}</dd>
    </div>
  )
}

// Notes are what staff wrote down about a player; players never see them. The note being written (draft: null while
// there is none) is kept by the sheet, which asks before closing would lose it.
function Notes({ server, accountId, notes, draft, setDraft, draftRef, onChanged }) {
  const { t } = useTranslation()
  const can = useCan()
  const { user } = useSession()
  const writing = draft !== null
  const [pending, setPending] = useState(false)
  const [error, setError] = useState(null)
  const [removing, setRemoving] = useState(null)
  const canWrite = can("players.kick")
  const canRemove = (n) => can("players.ban") || (canWrite && n.by === user.username)

  function stop() {
    setDraft(null)
    setError(null)
  }

  async function save(e) {
    e.preventDefault()
    setPending(true)
    setError(null)
    try {
      await api.addNote(server.id, accountId, draft.trim())
      toast.success(t("players.notes.saved"))
      stop()
      onChanged()
    } catch (err) {
      setError(err)
    } finally {
      setPending(false)
    }
  }

  return (
    <section className="space-y-2">
      <div className="flex min-h-7 items-center justify-between gap-3">
        <h3 className="text-sm font-medium">{t("players.notes.title", { n: notes.length })}</h3>
        {canWrite && !writing && (
          <Button size="xs" variant="outline" onClick={() => setDraft("")}>
            <PlusIcon aria-hidden="true" />
            {t("players.notes.add")}
          </Button>
        )}
      </div>
      {writing && (
        <form onSubmit={save} className="space-y-2">
          <Textarea ref={draftRef} value={draft} onChange={(e) => setDraft(e.target.value)} maxLength={MAX_PLAYER_NOTE} rows={3} autoFocus aria-label={t("players.notes.label")} aria-describedby="note-help" />
          <ErrorNote error={error} />
          <div className="flex items-center justify-end gap-2">
            <p id="note-help" className="mr-auto text-xs text-muted-foreground">
              {t("players.notes.help")}
            </p>
            <Button type="button" size="sm" variant="ghost" onClick={stop} disabled={pending}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" size="sm" disabled={pending || !draft.trim()}>
              {pending && <Spinner />}
              {t("common.save")}
            </Button>
          </div>
        </form>
      )}
      {notes.length ? (
        <ul className="divide-y rounded-lg border">
          {notes.map((n) => (
            <li key={n.id} className="flex items-start gap-2 px-3 py-2">
              <div className="min-w-0 flex-1 space-y-0.5">
                <p className="text-sm wrap-anywhere whitespace-pre-wrap">{n.text}</p>
                <p className="text-xs text-muted-foreground">{t("players.detail.byAt", { by: n.by, when: formatDateTime(n.at) })}</p>
              </div>
              {canRemove(n) && (
                <Button size="icon-xs" variant="ghost" onClick={() => setRemoving(n)} aria-label={t("players.notes.remove")}>
                  <Trash2Icon aria-hidden="true" />
                </Button>
              )}
            </li>
          ))}
        </ul>
      ) : (
        !writing && <p className="text-sm text-muted-foreground">{t("players.notes.empty")}</p>
      )}
      <ConfirmDialog
        open={Boolean(removing)}
        onOpenChange={(o) => !o && setRemoving(null)}
        title={t("players.notes.removeTitle")}
        description={t("players.notes.removeText")}
        confirmLabel={t("players.notes.remove")}
        destructive
        onConfirm={async () => {
          await api.removeNote(server.id, accountId, removing.id)
          toast.success(t("players.notes.removed"))
          onChanged()
        }}
      />
    </section>
  )
}

// PlayerSheet: everything the panel knows about one player, with the actions the user may take.
export function PlayerSheet({ server, player, caps, onClose, onAction, onChanged }) {
  const { t } = useTranslation()
  const can = useCan()
  // 404: the panel knows nothing about this account yet (e.g. only typed into a ban).
  const query = useApi(
    () => api.player(server.id, player.accountId).catch((err) => (err.status === 404 ? { accountId: player.accountId, seen: null, online: null, whitelisted: false, warnings: [], bans: [], notes: [], log: [] } : Promise.reject(err))),
    [server.id, player.accountId],
    { poll: 10000 },
  )
  const [unlisting, setUnlisting] = useState(false)
  const [lifting, setLifting] = useState(null)
  // The note being written, and what the user did that would lose it: "note" (Escape, which gives up the note only)
  // or "sheet" (the close button or a click outside, which close the sheet as well). Both ask first.
  const [draft, setDraft] = useState(null)
  const [leaving, setLeaving] = useState(null)
  const draftRef = useRef(null)
  const unsaved = Boolean(draft?.trim())
  const reload = () => (query.reload(), onChanged?.())

  return (
    <Sheet open onOpenChange={(o) => !o && (unsaved ? setLeaving("sheet") : onClose())}>
      {/* Full width on a phone; the sheet's own w-3/4 is written for its side, so plain w-full loses to it. */}
      <SheetContent
        className="gap-0 overflow-y-auto data-[side=right]:w-full"
        onEscapeKeyDown={(e) => {
          if (!unsaved) return
          e.preventDefault()
          setLeaving("note")
        }}>
        <SheetHeader className="border-b">
          <SheetTitle className="pr-8 break-words">{query.data?.seen?.name || player.name || shortId(player.accountId)}</SheetTitle>
          <SheetDescription asChild>
            <div className="flex flex-wrap items-center gap-2">
              <AccountId value={player.accountId} />
              {query.data?.online && (
                <Badge variant="outline" className="gap-1.5 font-normal">
                  <span className="size-1.5 rounded-full bg-success" aria-hidden="true" />
                  {t("players.online.badge")}
                </Badge>
              )}
              {query.data?.whitelisted && <Badge variant="secondary">{t("players.flags.whitelisted")}</Badge>}
              {query.data?.bans?.some((b) => b.active) && <Badge variant="destructive">{t("players.flags.banned")}</Badge>}
            </div>
          </SheetDescription>
        </SheetHeader>
        <div className="space-y-6 p-4">
          <Query query={query}>
            {(d) => {
              const seen = d.seen ?? {}
              const target = { accountId: player.accountId, name: seen.name || player.name, idents: d.idents ?? [] }
              const activeBan = d.bans?.find((b) => b.active)
              const actions = [
                d.online && can("players.kick") && capable(caps, "kick") && { kind: "kick", icon: LogOutIcon },
                can("players.kick") && capable(caps, "menu") && { kind: "warn", icon: HandIcon },
                !activeBan && can("players.ban") && { kind: "ban", icon: GavelIcon },
              ].filter(Boolean)
              return (
                <>
                  {(actions.length > 0 || can("players.whitelist")) && (
                    <div className="flex flex-wrap gap-2">
                      {actions.map((a) => (
                        <Button key={a.kind} size="sm" variant="outline" onClick={() => onAction(a.kind, target, reload)}>
                          <a.icon aria-hidden="true" />
                          {t(`players.act.${a.kind}`)}
                        </Button>
                      ))}
                      {can("players.whitelist") &&
                        (d.whitelisted ? (
                          <Button size="sm" variant="outline" onClick={() => setUnlisting(true)}>
                            <ShieldMinusIcon aria-hidden="true" />
                            {t("players.wl.remove")}
                          </Button>
                        ) : (
                          <Button size="sm" variant="outline" onClick={() => onAction("whitelist", target, reload)}>
                            <ShieldCheckIcon aria-hidden="true" />
                            {t("players.act.whitelist")}
                          </Button>
                        ))}
                    </div>
                  )}
                  {d.seen ? (
                    <dl className="grid grid-cols-2 gap-x-4 gap-y-3">
                      <Stat label={t("players.detail.firstSeen")}>{formatDateTime(seen.firstAt)}</Stat>
                      <Stat label={t("players.detail.lastSeen")}>{d.online ? t("players.detail.now") : formatDateTime(seen.lastAt)}</Stat>
                      <Stat label={t("players.history.sessions")}>{seen.sessions ?? 0}</Stat>
                      <Stat label={t("players.history.playtime")}>{formatSeconds(seen.playtimeSec)}</Stat>
                      {seen.names?.length > 1 && (
                        <div className="col-span-2">
                          <dt className="text-xs text-muted-foreground">{t("players.detail.names")}</dt>
                          <dd className="text-sm break-words">{seen.names.join(", ")}</dd>
                        </div>
                      )}
                    </dl>
                  ) : (
                    <p className="text-sm text-muted-foreground">{t("players.detail.neverSeen")}</p>
                  )}
                  <Notes server={server} accountId={player.accountId} notes={d.notes ?? []} draft={draft} setDraft={setDraft} draftRef={draftRef} onChanged={reload} />
                  <section className="space-y-2">
                    <h3 className="text-sm font-medium">{t("players.detail.ids")}</h3>
                    <dl className="divide-y rounded-lg border text-sm">
                      <div className="flex items-center justify-between gap-3 px-3 py-2">
                        <dt className="text-muted-foreground">{t("players.ids.discordName")}</dt>
                        <dd className="min-w-0 truncate text-xs">{seen.discordName || "—"}</dd>
                      </div>
                      {EXTRA_IDS.map((x) => {
                        const id = d.idents?.find((i) => i.kind === x.key)
                        const why = id ? identWhy(t, id) : ""
                        return (
                          <div key={x.key} className="flex items-start justify-between gap-3 px-3 py-2">
                            <dt className="text-muted-foreground">{t(x.label)}</dt>
                            <dd className="min-w-0 text-right">
                              <span className="block truncate font-mono text-xs" title={id?.value || undefined}>
                                {id?.value || "—"}
                              </span>
                              {id && (
                                <span className={cn("block text-xs", why ? "text-warning" : "text-muted-foreground")}>
                                  {why || t("players.idents.trusted", { count: id.sessions })}
                                </span>
                              )}
                            </dd>
                          </div>
                        )
                      })}
                    </dl>
                    <p className="text-xs text-muted-foreground">{t("players.detail.idsHelp")}</p>
                  </section>
                  <section className="space-y-2">
                    <h3 className="text-sm font-medium">{t("players.detail.warnings", { n: d.warnings?.length ?? 0 })}</h3>
                    {d.warnings?.length ? (
                      <ul className="divide-y rounded-lg border">
                        {d.warnings.map((w) => (
                          <li key={w.id} className="space-y-0.5 px-3 py-2">
                            <p className="text-sm break-words">{w.reason}</p>
                            <p className="text-xs text-muted-foreground">
                              {t("players.detail.byAt", { by: w.by, when: formatDateTime(w.at) })} ·{" "}
                              {isZeroTime(w.seenAt) ? <span className="text-warning">{t("players.detail.notSeen")}</span> : t("players.detail.seenAt", { when: formatDateTime(w.seenAt) })}
                            </p>
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <p className="text-sm text-muted-foreground">{t("players.detail.noWarnings")}</p>
                    )}
                  </section>
                  <section className="space-y-2">
                    <h3 className="text-sm font-medium">{t("players.detail.bans", { n: d.bans?.length ?? 0 })}</h3>
                    {d.bans?.length ? (
                      <ul className="divide-y rounded-lg border">
                        {d.bans.map((b) => (
                          <li key={b.id} className="space-y-1.5 px-3 py-2">
                            <div className="flex items-start justify-between gap-2">
                              <p className="text-sm break-words">{b.reason}</p>
                              {b.active ? (
                                <Badge variant="destructive">{t("players.bans.active")}</Badge>
                              ) : (
                                <Badge variant="outline" className="font-normal">
                                  {t("players.bans.ended")}
                                </Badge>
                              )}
                            </div>
                            <p className="flex flex-wrap items-center gap-x-1.5 gap-y-1 text-xs text-muted-foreground">
                              {b.auto && <AutoBadge />}
                              <span>
                                {bannedBy(t, b)} · {pastLine(t, b)}
                              </span>
                            </p>
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <Covers ban={b} />
                              {b.active && can("players.ban") && (
                                <Button size="xs" variant="outline" onClick={() => setLifting(b)}>
                                  {t("players.bans.lift")}
                                </Button>
                              )}
                            </div>
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <p className="text-sm text-muted-foreground">{t("players.detail.noBans")}</p>
                    )}
                  </section>
                  <section className="space-y-2">
                    <h3 className="text-sm font-medium">{t("players.detail.log")}</h3>
                    {d.log?.length ? (
                      <ul className="divide-y rounded-lg border">
                        {d.log.map((e, i) => (
                          <li key={i} className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5 px-3 py-2 text-sm">
                            <span className="text-xs whitespace-nowrap text-muted-foreground tabular-nums" title={formatDateTime(e.at)}>
                              {formatRelative(e.at)}
                            </span>
                            <Actor entry={e} />
                            <LogAction entry={e} />
                            {e.target && e.target !== e.actor && <span className="text-muted-foreground">· {e.target}</span>}
                            {shownDetail(t, e) && (
                              <span className="w-full truncate text-xs text-muted-foreground" title={shownDetail(t, e)}>
                                {shownDetail(t, e)}
                              </span>
                            )}
                          </li>
                        ))}
                      </ul>
                    ) : (
                      <p className="text-sm text-muted-foreground">{t("players.detail.noLog")}</p>
                    )}
                  </section>
                </>
              )
            }}
          </Query>
        </div>
        <ConfirmDialog
          open={unlisting}
          onOpenChange={setUnlisting}
          title={t("players.wl.removeTitle", { name: query.data?.seen?.name || player.name || shortId(player.accountId) })}
          description={t("players.wl.removeText")}
          confirmLabel={t("players.wl.remove")}
          destructive
          onConfirm={async () => {
            await api.removeWhitelist(server.id, player.accountId)
            reload()
          }}
        />
        <LiftDialog server={server} ban={lifting} onClose={() => setLifting(null)} onDone={reload} />
        <ConfirmDialog
          open={Boolean(leaving)}
          onOpenChange={(o) => !o && setLeaving(null)}
          title={t("players.notes.discardTitle")}
          description={t("players.notes.discardText")}
          confirmLabel={t("players.notes.discard")}
          cancelLabel={t("players.notes.keep")}
          destructive
          onConfirm={() => {
            setDraft(null)
            if (leaving === "sheet") onClose()
          }}
          // "Keep writing" goes back into the note, wherever the focus was when the question came up.
          onCloseAutoFocus={(e) => {
            if (!draftRef.current) return
            e.preventDefault()
            draftRef.current.focus()
          }}
        />
      </SheetContent>
    </Sheet>
  )
}

// pastLine says when a ban ends, or how it ended.
export function pastLine(t, b) {
  if (!isZeroTime(b.liftedAt)) return t("players.bans.liftedBy", { by: b.liftedBy || "?", when: formatDateTime(b.liftedAt) })
  if (!b.active && !isZeroTime(b.until)) return t("players.bans.expired", { when: formatDateTime(b.until) })
  return banEnd(t, b)
}

export function LiftDialog({ server, ban, onClose, onDone }) {
  const { t } = useTranslation()
  return (
    <ConfirmDialog
      open={Boolean(ban)}
      onOpenChange={(o) => !o && onClose()}
      title={t("players.bans.liftTitle", { name: ban?.name || shortId(ban?.accountId) })}
      description={t("players.bans.liftText")}
      confirmLabel={t("players.bans.lift")}
      onConfirm={async () => {
        await api.liftBan(server.id, ban.id)
        toast.success(t("players.bans.lifted", { name: ban.name || shortId(ban.accountId) }))
        onDone?.()
      }}
    />
  )
}
