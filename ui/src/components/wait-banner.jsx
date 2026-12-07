import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { HourglassIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { ConfirmButton } from "@/components/common"
import { api } from "@/lib/api"
import { formatSoon, isZeroTime } from "@/lib/format"
import { useCan } from "@/lib/session"

// waitTitle: "Waiting for the server to empty (3 players online, deadline 02:40)".
export function waitTitle(t, server) {
  const time = formatSoon(server.waiting.deadline)
  const players = server.status.players
  return players != null ? t("wait.title", { count: players, time }) : t("wait.titleUnknown", { time })
}

// WaitBanner: what waits for the server to empty and until when, with Apply now and Stop waiting.
export function WaitBanner({ server, reload }) {
  const { t } = useTranslation()
  const can = useCan()
  const w = server.waiting
  if (!w) return null
  const restart = !isZeroTime(w.restart)
  const parts = []
  if (restart) parts.push(t("wait.restart", { time: formatSoon(w.restart) }))
  if (w.game) parts.push(t("wait.game", { version: w.game }))
  if (w.scripts?.length) parts.push(t("wait.scripts", { names: w.scripts.join(", ") }))
  // Only script reloads wait: Apply now reloads them instead of restarting the server.
  const restarts = restart || Boolean(w.game)
  const running = server.status.state === "running"
  // Why Apply now can't be used right now; the button is disabled and this says why.
  let blocked = null
  if (w.game && !can("updates.game")) blocked = t("wait.applyNoGame")
  else if (server.job) blocked = t("wait.applyBusy")
  else if (!running) blocked = t("wait.applyNotRunning")
  return (
    <Alert>
      <HourglassIcon aria-hidden="true" />
      <AlertTitle>{waitTitle(t, server)}</AlertTitle>
      <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
        <span>
          {t("wait.what", { list: parts.join(", ") })} {t("wait.deadline", { time: formatSoon(w.deadline) })}
        </span>
        {can("server.control") && (
          <span className="flex flex-wrap items-center gap-2">
            {blocked && <span className="text-xs text-muted-foreground">{blocked}</span>}
            <ConfirmButton
              size="sm"
              variant="outline"
              disabled={Boolean(blocked)}
              title={t("wait.applyTitle")}
              description={t(restarts ? "wait.applyRestart" : "wait.applyScripts")}
              confirmLabel={t("wait.apply")}
              destructive={restarts}
              onConfirm={async () => {
                await api.applyWait(server.id)
                toast.success(t("wait.applied"))
                reload()
              }}>
              {t("wait.apply")}
            </ConfirmButton>
            <ConfirmButton
              size="sm"
              variant="ghost"
              title={t("wait.cancelTitle")}
              description={t("wait.cancelText")}
              confirmLabel={t("wait.cancel")}
              onConfirm={async () => {
                await api.cancelWait(server.id)
                toast.success(t("wait.cancelled"))
                reload()
              }}>
              {t("wait.cancel")}
            </ConfirmButton>
          </span>
        )}
      </AlertDescription>
    </Alert>
  )
}
