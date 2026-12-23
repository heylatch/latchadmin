import { useState } from "react"
import { useTranslation } from "react-i18next"
import { toast } from "sonner"
import { DownloadIcon, ExternalLinkIcon, TriangleAlertIcon } from "lucide-react"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { Spinner } from "@/components/ui/spinner"
import { ErrorNote, JobLost } from "@/components/common"
import { useApi } from "@/hooks/use-api"
import { useJob } from "@/hooks/use-job"
import { api } from "@/lib/api"
import { formatBytes } from "@/lib/format"
import { useCan } from "@/lib/session"

// useVisualCpp: the Visual C++ runtime game servers need on Windows. It's checked again every few seconds, so an
// install done by hand is noticed too. `needed` stays false while the state isn't known: the panel checks again anyway
// before it installs a server.
export function useVisualCpp() {
  const { t } = useTranslation()
  const query = useApi(api.visualCpp, [], { poll: 5000 })
  const [error, setError] = useState(null)
  const [asking, setAsking] = useState(false)
  const { job, busy, lost, start } = useJob(query.data?.job, (done) => {
    query.reload()
    if (done.error) return setError(done.error)
    if (done.result?.reboot) toast.warning(t("vcpp.reboot"))
    else toast.success(t("vcpp.installed"))
  })
  async function install() {
    setError(null)
    setAsking(true)
    try {
      start(await api.installVisualCpp())
    } catch (err) {
      setError(err)
      query.reload()
    } finally {
      setAsking(false)
    }
  }
  const state = query.data?.state
  return { info: query.data, known: Boolean(state), needed: Boolean(state) && state !== "ok", job, busy: busy || asking, lost, error, install }
}

// VisualCppNotice says that the runtime is missing or too old and installs it with one button.
export function VisualCppNotice({ vc, variant }) {
  const { t } = useTranslation()
  const can = useCan()
  if (!vc.needed) return null
  const { state, version, min, url } = vc.info
  const downloading = vc.job?.stage === "download" && vc.job.total > 0
  const allowed = can("server.add")
  return (
    <Alert variant={variant}>
      <TriangleAlertIcon aria-hidden="true" />
      <AlertTitle>{state === "old" ? t("vcpp.oldTitle", { version }) : t("vcpp.missingTitle")}</AlertTitle>
      <AlertDescription className="space-y-3">
        <p>
          {t("vcpp.text", { min })} {t(allowed ? "vcpp.how" : "vcpp.ask")}
        </p>
        {vc.busy ? (
          <div className="w-full space-y-2" aria-live="polite">
            {downloading && <Progress value={Math.round((vc.job.done / vc.job.total) * 100)} />}
            <p className="flex items-center gap-2">
              {!downloading && <Spinner />}
              {downloading ? t("add.progress", { done: formatBytes(vc.job.done), total: formatBytes(vc.job.total) }) : t(vc.job?.stage === "install" ? "vcpp.installing" : "add.starting")}
            </p>
          </div>
        ) : (
          allowed && (
            <div className="flex flex-wrap gap-2">
              <Button type="button" size="sm" onClick={vc.install}>
                <DownloadIcon aria-hidden="true" />
                {t("vcpp.install")}
              </Button>
              <Button type="button" size="sm" variant="outline" asChild>
                <a href={url} target="_blank" rel="noreferrer">
                  <ExternalLinkIcon aria-hidden="true" />
                  {t("vcpp.byHand")}
                </a>
              </Button>
            </div>
          )
        )}
        {vc.lost && <JobLost />}
        {!vc.busy && <ErrorNote error={vc.error} />}
      </AlertDescription>
    </Alert>
  )
}
