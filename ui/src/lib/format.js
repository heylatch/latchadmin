import i18n from "@/lib/i18n"

const LOCALES = { en: "en-GB", tr: "tr-TR", de: "de-DE", es: "es-ES", fr: "fr-FR", it: "it-IT", pt: "pt-BR", ru: "ru-RU" }

// locale is the full locale for the language the panel is shown in.
export const locale = () => LOCALES[i18n.resolvedLanguage] ?? LOCALES[i18n.language?.slice(0, 2)] ?? "en-GB"

export function formatBytes(n) {
  if (!n) return "0 B"
  const units = ["B", "KB", "MB", "GB", "TB"]
  const i = Math.min(units.length - 1, Math.floor(Math.log(n) / Math.log(1024)))
  return `${(n / 1024 ** i).toLocaleString(locale(), { maximumFractionDigits: i > 1 ? 1 : 0 })} ${units[i]}`
}

export function formatDateTime(v) {
  if (!v || String(v).startsWith("0001")) return "—"
  return new Date(v).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" })
}

export function formatTime(v) {
  if (!v || String(v).startsWith("0001")) return "—"
  return new Date(v).toLocaleTimeString(locale(), { timeStyle: "short" })
}

export function formatRelative(v) {
  if (!v || String(v).startsWith("0001")) return "—"
  const diff = (new Date(v).getTime() - Date.now()) / 1000
  const rtf = new Intl.RelativeTimeFormat(locale(), { numeric: "auto" })
  const abs = Math.abs(diff)
  if (abs < 45) return rtf.format(Math.round(diff), "second")
  if (abs < 2700) return rtf.format(Math.round(diff / 60), "minute")
  if (abs < 79200) return rtf.format(Math.round(diff / 3600), "hour")
  return rtf.format(Math.round(diff / 86400), "day")
}

// The narrowest unit names are one letter in Turkish, and the letters mislead: minutes are "d" (read as days) and
// hours "s" (read as seconds). Those languages get the short names instead ("9 dk.", "2 sa. 0 dk.").
const NARROW_MISLEADS = ["tr"]

// unit formats a number with a short, localized unit ("3h", "3 Std.", "3 ч").
function unit(n, u) {
  const unitDisplay = NARROW_MISLEADS.includes(locale().slice(0, 2)) ? "short" : "narrow"
  return new Intl.NumberFormat(locale(), { style: "unit", unit: u, unitDisplay }).format(n)
}

// formatDuration is the time since `from`, in its two largest units ("2d 4h", "3h 12m", "5m").
export function formatDuration(from) {
  if (!from || String(from).startsWith("0001")) return "—"
  let s = Math.max(0, Math.floor((Date.now() - new Date(from).getTime()) / 1000))
  const d = Math.floor(s / 86400)
  s -= d * 86400
  const h = Math.floor(s / 3600)
  s -= h * 3600
  const m = Math.floor(s / 60)
  if (d) return `${unit(d, "day")} ${unit(h, "hour")}`
  if (h) return `${unit(h, "hour")} ${unit(m, "minute")}`
  return unit(m, "minute")
}

// formatSeconds is a length of time given in seconds, in its two largest units ("12h 5m", "3d 2h").
export function formatSeconds(sec) {
  let s = Math.max(0, Math.floor(Number(sec) || 0))
  const d = Math.floor(s / 86400)
  s -= d * 86400
  const h = Math.floor(s / 3600)
  s -= h * 3600
  const m = Math.floor(s / 60)
  if (d) return `${unit(d, "day")} ${unit(h, "hour")}`
  if (h) return `${unit(h, "hour")} ${unit(m, "minute")}`
  return unit(m, "minute")
}

// formatHours is a length given in hours, written out: whole days as days ("7 days", "36 hours").
export function formatHours(hours) {
  const [n, u] = hours % 24 === 0 ? [hours / 24, "day"] : [hours, "hour"]
  return new Intl.NumberFormat(locale(), { style: "unit", unit: u, unitDisplay: "long" }).format(n)
}

export const isZeroTime = (v) => !v || String(v).startsWith("0001")

// panelClock reads the wall-clock time a server-sent time carries in its own UTC offset, which is the panel
// machine's time zone. Restart times are set in that zone, so they're shown in it too, not in the browser's.
function panelClock(v) {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::\d{2}(?:\.\d+)?)?(Z|([+-])(\d{2}):(\d{2}))$/.exec(String(v))
  if (!m) return null
  const offset = m[6] === "Z" ? 0 : (m[7] === "-" ? -1 : 1) * (Number(m[8]) * 60 + Number(m[9]))
  return { wall: new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]))), offset }
}

// formatSoon is a time in the coming week, in the panel machine's time: just the time today, otherwise with the
// weekday ("Tue 04:00").
export function formatSoon(v) {
  if (isZeroTime(v)) return "—"
  const c = panelClock(v)
  if (!c) {
    const d = new Date(v)
    if (d.toDateString() === new Date().toDateString()) return formatTime(d)
    return d.toLocaleString(locale(), { weekday: "short", hour: "2-digit", minute: "2-digit" })
  }
  const opts = { hour: "2-digit", minute: "2-digit", timeZone: "UTC" }
  const today = new Date(Date.now() + c.offset * 60000).toISOString().slice(0, 10)
  if (c.wall.toISOString().slice(0, 10) === today) return c.wall.toLocaleTimeString(locale(), opts)
  return c.wall.toLocaleString(locale(), { weekday: "short", ...opts })
}

// weekdays are 0 (Sunday) to 6 in the panel's language, starting the week on Monday.
export function weekdays(style = "short") {
  const f = new Intl.DateTimeFormat(locale(), { weekday: style, timeZone: "UTC" })
  // 2024-01-07 was a Sunday.
  return [1, 2, 3, 4, 5, 6, 0].map((d) => ({ day: d, label: f.format(new Date(Date.UTC(2024, 0, 7 + d))) }))
}
