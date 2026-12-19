import { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  BarChart3,
  CheckCircle2,
  Clock,
  ExternalLink,
  FileCheck2,
  FileCode2,
  Loader2,
  RefreshCw,
  RotateCw,
  Timer,
} from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import { formatDateTimeShort } from '../api/normalizers'

const STATUS_BADGE = {
  Success:
    'bg-emerald-50 text-emerald-700 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/30',
  Running:
    'bg-amber-50 text-amber-700 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/30',
  Cancel:
    'bg-sky-50 text-sky-700 ring-sky-600/20 dark:bg-sky-500/10 dark:text-sky-300 dark:ring-sky-500/30',
  Abort:
    'bg-rose-50 text-rose-700 ring-rose-600/20 dark:bg-rose-500/10 dark:text-rose-300 dark:ring-rose-500/30',
  Undefined:
    'bg-slate-100 text-slate-600 ring-slate-500/20 dark:bg-slate-800 dark:text-slate-400 dark:ring-slate-600/30',
}

export default function DeviceReportPanel({
  machine,
  onOpenFullReport,
  onReprintStarted,
}) {
  const {
    wsConnected,
    reportsByKey,
    reportsLoading,
    fetchDeviceReport,
    reprintStoredFile,
  } = useCnc()
  const { t, language } = useLocalization()
  const [busyJobId, setBusyJobId] = useState('')

  const uniqueKey = machine?.uniqueKey || ''
  const report = reportsByKey[uniqueKey] || null
  const hasActiveTask = Boolean(machine?.isExecuting || machine?.isPaused)
  const canReprint = Boolean(wsConnected && machine?.isConnected && !hasActiveTask)

  useEffect(() => {
    if (!uniqueKey) return
    fetchDeviceReport(uniqueKey)
  }, [uniqueKey, wsConnected, fetchDeviceReport])

  const stats = useMemo(() => {
    const history = report?.jobHistory || []
    const success = history.filter((j) => j.status === 'Success').length
    const finished = history.filter((j) =>
      ['Success', 'Cancel', 'Abort'].includes(j.status)
    ).length
    const successRate = finished > 0 ? Math.round((success / finished) * 100) : null
    return {
      totalFiles: report?.totalFilesExecuted ?? history.length,
      totalJobTime: report?.totalJobTime || '—',
      totalWorkTime: report?.totalWorkTime || '—',
      successRate,
      recentHistory: history.slice(0, 10),
    }
  }, [report])

  const handleQuickReprint = async (entry) => {
    if (!uniqueKey || !entry?.fileName || entry.fileName === '—') return
    setBusyJobId(entry.id)
    try {
      await reprintStoredFile(uniqueKey, entry.fileName)
      toast.success(t('fileStorage.reprintStarted', { file: entry.fileName }))
      onReprintStarted?.()
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyJobId('')
    }
  }

  return (
    <div className="space-y-4 p-5">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <BarChart3 className="h-4 w-4 text-primary-600 dark:text-primary-400" />
          <h4 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('reports.devicePanelTitle')}
          </h4>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => fetchDeviceReport(uniqueKey)}
            disabled={!wsConnected || reportsLoading}
            className="btn-secondary h-8 px-2.5 text-xs disabled:opacity-40"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${reportsLoading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">{t('common.refresh')}</span>
          </button>

          {onOpenFullReport && (
            <button
              type="button"
              onClick={() => onOpenFullReport(uniqueKey)}
              className="btn-primary h-8 px-3 text-xs"
            >
              <span>{t('reports.openFullReport')}</span>
              <ExternalLink className="h-3.5 w-3.5" />
            </button>
          )}
        </div>
      </div>

      {/* KPI Grid */}
      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <div className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-slate-800 dark:bg-slate-800/35">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
            <FileCheck2 className="h-3.5 w-3.5 text-primary-500" />
            <span className="truncate">{t('reports.kpi.totalFiles')}</span>
          </div>
          <div className="mt-1 font-mono text-lg font-bold text-slate-900 dark:text-slate-100">
            {stats.totalFiles}
          </div>
        </div>

        <div className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-slate-800 dark:bg-slate-800/35">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
            <Timer className="h-3.5 w-3.5 text-amber-500" />
            <span className="truncate">{t('reports.kpi.totalJobTime')}</span>
          </div>
          <div className="mt-1 font-mono text-lg font-bold text-slate-900 dark:text-slate-100">
            {stats.totalJobTime}
          </div>
        </div>

        <div className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-slate-800 dark:bg-slate-800/35">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
            <Activity className="h-3.5 w-3.5 text-sky-500" />
            <span className="truncate">{t('reports.kpi.totalWorkTime')}</span>
          </div>
          <div className="mt-1 font-mono text-lg font-bold text-slate-900 dark:text-slate-100">
            {stats.totalWorkTime}
          </div>
        </div>

        <div className="rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-slate-800 dark:bg-slate-800/35">
          <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
            <CheckCircle2 className="h-3.5 w-3.5 text-emerald-500" />
            <span className="truncate">{t('reports.kpi.successRate')}</span>
          </div>
          <div className="mt-1 font-mono text-lg font-bold text-slate-900 dark:text-slate-100">
            {stats.successRate !== null ? `${stats.successRate}%` : '—'}
          </div>
        </div>
      </div>

      {/* Recent Job History */}
      <div className="space-y-2">
        <h5 className="section-label">{t('reports.recentJobs')}</h5>
        {stats.recentHistory.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-300 bg-slate-50/60 px-4 py-8 text-center text-xs text-slate-500 dark:border-slate-700 dark:bg-slate-800/20 dark:text-slate-400">
            {t('reports.emptyHistory')}
          </div>
        ) : (
          <div className="divide-y divide-slate-200/80 overflow-hidden rounded-xl border border-slate-200/80 bg-white dark:divide-slate-800 dark:border-slate-800 dark:bg-slate-900/60">
            {stats.recentHistory.map((entry) => (
              <div
                key={entry.id}
                className="flex flex-wrap items-center justify-between gap-2 px-3.5 py-2.5 text-xs"
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <FileCode2 className="h-4 w-4 shrink-0 text-slate-400" />
                  <div className="min-w-0">
                    <div className="truncate font-medium text-slate-900 dark:text-slate-100">
                      {entry.fileName}
                    </div>
                    <div className="flex items-center gap-2 font-mono text-[11px] text-slate-400">
                      <span className="inline-flex items-center gap-1">
                        <Clock className="h-3 w-3" />
                        {formatDateTimeShort(entry.startTime, language)}
                      </span>
                      {entry.duration && <span>· {entry.duration}</span>}
                    </div>
                  </div>
                </div>

                <div className="flex items-center gap-2">
                  <span
                    className={`inline-flex items-center rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset ${
                      STATUS_BADGE[entry.status] || STATUS_BADGE.Undefined
                    }`}
                  >
                    {t(`reports.status.${entry.status}`)}
                  </span>

                  <button
                    type="button"
                    disabled={!canReprint || busyJobId === entry.id}
                    onClick={() => handleQuickReprint(entry)}
                    title={t('fileStorage.reprint')}
                    className="flex h-7 w-7 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:border-emerald-300 hover:bg-emerald-50 hover:text-emerald-700 disabled:opacity-40 dark:border-slate-700 dark:text-slate-400 dark:hover:border-emerald-800 dark:hover:bg-emerald-950/40 dark:hover:text-emerald-300 transition-colors"
                  >
                    {busyJobId === entry.id ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <RotateCw className="h-3.5 w-3.5" />
                    )}
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  )
}
