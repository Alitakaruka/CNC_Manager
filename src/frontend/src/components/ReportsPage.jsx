import { useEffect, useMemo, useState } from 'react'
import {
  Activity,
  BarChart3,
  Calendar,
  CheckCircle2,
  Clock,
  Download,
  FileBarChart2,
  FileCheck2,
  FileCode2,
  Loader2,
  RefreshCw,
  RotateCw,
  Search,
  Timer,
} from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import {
  REPORT_STATUSES,
  formatDateTimeShort,
  formatTotalSeconds,
  parseDurationToSeconds,
} from '../api/normalizers'
import { MachineIconBadge } from './MachineIcon'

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

const STATUS_BAR_COLORS = {
  Success: 'bg-emerald-500',
  Running: 'bg-amber-500',
  Cancel: 'bg-sky-500',
  Abort: 'bg-rose-500',
  Undefined: 'bg-slate-400',
}

const PERIOD_OPTIONS = ['all', 'today', '7d', '30d']

function matchesPeriod(isoOrStr, period) {
  if (period === 'all') return true
  if (!isoOrStr) return true
  const ts = Date.parse(isoOrStr)
  if (Number.isNaN(ts)) return true
  const now = Date.now()
  if (period === 'today') {
    const startOfDay = new Date()
    startOfDay.setHours(0, 0, 0, 0)
    return ts >= startOfDay.getTime()
  }
  const days = period === '7d' ? 7 : 30
  return ts >= now - days * 86400 * 1000
}

function downloadBlob(content, filename, mime) {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  document.body.removeChild(link)
  URL.revokeObjectURL(url)
}

export default function ReportsPage({
  initialMachineKey = 'all',
  onSelectMachineForControl,
}) {
  const {
    wsConnected,
    machines,
    reportsByKey,
    reportsLoading,
    fetchAllReports,
    fetchDeviceReport,
    reprintStoredFile,
  } = useCnc()
  const { t, language } = useLocalization()

  const [machineFilter, setMachineFilter] = useState(initialMachineKey || 'all')
  const [period, setPeriod] = useState('all')
  const [statusFilter, setStatusFilter] = useState('all')
  const [search, setSearch] = useState('')
  const [busyJobId, setBusyJobId] = useState('')

  useEffect(() => {
    setMachineFilter(initialMachineKey || 'all')
  }, [initialMachineKey])

  useEffect(() => {
    if (machineFilter && machineFilter !== 'all') {
      fetchDeviceReport(machineFilter)
    } else {
      fetchAllReports()
    }
  }, [machineFilter, wsConnected, fetchAllReports, fetchDeviceReport])

  const machineMap = useMemo(() => {
    const map = new Map()
    for (const m of machines) {
      map.set(m.uniqueKey, m)
    }
    return map
  }, [machines])

  const scopedReports = useMemo(() => {
    if (machineFilter !== 'all') {
      const single = reportsByKey[machineFilter]
      return single ? [single] : []
    }
    return Object.values(reportsByKey)
  }, [reportsByKey, machineFilter])

  const periodJobs = useMemo(() => {
    const list = []
    for (const rep of scopedReports) {
      for (const job of rep.jobHistory || []) {
        if (!matchesPeriod(job.startTime, period)) continue
        const m = machineMap.get(job.uniqueKey)
        list.push({
          ...job,
          machineName: m?.name || job.uniqueKey || t('common.unknown'),
        })
      }
    }
    list.sort((a, b) => {
      const tA = a.startTime ? Date.parse(a.startTime) || 0 : 0
      const tB = b.startTime ? Date.parse(b.startTime) || 0 : 0
      return tB - tA
    })
    return list
  }, [scopedReports, period, machineMap, t])

  const summary = useMemo(() => {
    const statusCounts = {
      Success: 0,
      Running: 0,
      Cancel: 0,
      Abort: 0,
      Undefined: 0,
    }

    for (const job of periodJobs) {
      if (job.status in statusCounts) {
        statusCounts[job.status] += 1
      } else {
        statusCounts.Undefined += 1
      }
    }

    const totalFilesExecuted =
      period === 'all'
        ? scopedReports.reduce(
            (acc, rep) => acc + (rep.totalFilesExecuted || rep.jobHistory?.length || 0),
            0
          )
        : periodJobs.length

    const durationLabels = {
      d: t('reports.units.d'),
      h: t('reports.units.h'),
      m: t('reports.units.m'),
    }

    let totalJobTimeText = '—'
    let totalWorkTimeText = '—'

    if (machineFilter !== 'all' && scopedReports.length === 1 && period === 'all') {
      totalJobTimeText = scopedReports[0].totalJobTime || '—'
      totalWorkTimeText = scopedReports[0].totalWorkTime || '—'
    } else {
      const jobSec =
        period === 'all'
          ? scopedReports.reduce(
              (acc, rep) => acc + parseDurationToSeconds(rep.totalJobTime),
              0
            )
          : periodJobs.reduce(
              (acc, job) => acc + parseDurationToSeconds(job.duration),
              0
            )
      const workSec = scopedReports.reduce(
        (acc, rep) => acc + parseDurationToSeconds(rep.totalWorkTime),
        0
      )
      if (jobSec > 0) totalJobTimeText = formatTotalSeconds(jobSec, durationLabels)
      if (workSec > 0) totalWorkTimeText = formatTotalSeconds(workSec, durationLabels)
    }

    const finished = statusCounts.Success + statusCounts.Cancel + statusCounts.Abort
    const successRate =
      finished > 0 ? Math.round((statusCounts.Success / finished) * 100) : null

    return {
      totalFilesExecuted,
      totalJobTimeText,
      totalWorkTimeText,
      successRate,
      statusCounts,
      totalInPeriod: periodJobs.length,
    }
  }, [scopedReports, periodJobs, period, machineFilter, t])

  const filteredJobs = useMemo(() => {
    const q = search.trim().toLowerCase()
    return periodJobs.filter((job) => {
      if (statusFilter !== 'all' && job.status !== statusFilter) return false
      if (!q) return true
      return (
        job.fileName.toLowerCase().includes(q) ||
        job.machineName.toLowerCase().includes(q) ||
        job.uniqueKey.toLowerCase().includes(q)
      )
    })
  }, [periodJobs, statusFilter, search])

  const handleRefresh = () => {
    if (machineFilter !== 'all') {
      fetchDeviceReport(machineFilter)
    } else {
      fetchAllReports()
    }
  }

  const handleExportJson = () => {
    const payload = {
      exportedAt: new Date().toISOString(),
      filter: { machine: machineFilter, period, status: statusFilter },
      summary: {
        totalFilesExecuted: summary.totalFilesExecuted,
        totalJobTime: summary.totalJobTimeText,
        totalWorkTime: summary.totalWorkTimeText,
        successRate: summary.successRate,
        statusCounts: summary.statusCounts,
      },
      jobHistory: filteredJobs,
    }
    downloadBlob(
      JSON.stringify(payload, null, 2),
      `cnc-report-${new Date().toISOString().slice(0, 10)}.json`,
      'application/json;charset=utf-8'
    )
    toast.success(t('reports.exportedJson'))
  }

  const handleExportCsv = () => {
    const header = ['Machine', 'UniqueKey', 'FileName', 'Status', 'StartTime', 'EndTime', 'Duration']
    const escape = (val) => `"${String(val ?? '').replace(/"/g, '""')}"`
    const rows = filteredJobs.map((j) =>
      [
        j.machineName,
        j.uniqueKey,
        j.fileName,
        j.status,
        j.startTime,
        j.endTime,
        j.duration,
      ]
        .map(escape)
        .join(',')
    )
    downloadBlob(
      [header.join(','), ...rows].join('\n'),
      `cnc-report-${new Date().toISOString().slice(0, 10)}.csv`,
      'text/csv;charset=utf-8'
    )
    toast.success(t('reports.exportedCsv'))
  }

  const handleReprintFromHistory = async (job) => {
    const targetMachine = machines.find((m) => m.uniqueKey === job.uniqueKey)
    if (!targetMachine?.isConnected) {
      toast.error(t('fileStorage.needOnline'))
      return
    }
    if (targetMachine.isExecuting || targetMachine.isPaused) {
      toast.error(t('fileStorage.machineBusy'))
      return
    }

    setBusyJobId(job.id)
    try {
      await reprintStoredFile(job.uniqueKey, job.fileName)
      toast.success(t('fileStorage.reprintStarted', { file: job.fileName }))
      onSelectMachineForControl?.(job.uniqueKey)
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyJobId('')
    }
  }

  return (
    <div className="space-y-5">
      {/* Header & Controls */}
      <section className="panel overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-4 px-5 py-4">
          <div className="flex items-center gap-3">
            <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/60 dark:text-primary-400">
              <FileBarChart2 className="h-4 w-4" />
            </div>
            <div>
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                {t('reports.title')}
              </h2>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                {t('reports.subtitle')}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <select
              value={machineFilter}
              onChange={(e) => setMachineFilter(e.target.value)}
              aria-label={t('reports.machineFilterLabel')}
              className="h-8 rounded-lg border border-slate-200 bg-slate-50 px-2.5 text-xs font-medium text-slate-700 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-200 dark:focus:bg-slate-900"
            >
              <option value="all">{t('reports.allMachines')}</option>
              {machines.map((m) => (
                <option key={m.uniqueKey} value={m.uniqueKey}>
                  {m.name || m.uniqueKey}
                </option>
              ))}
            </select>

            <div className="flex items-center rounded-lg bg-slate-100 p-0.5 text-[11px] dark:bg-slate-800">
              {PERIOD_OPTIONS.map((p) => (
                <button
                  key={p}
                  type="button"
                  onClick={() => setPeriod(p)}
                  className={`rounded-md px-2 py-1 font-medium transition-colors ${
                    period === p
                      ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-900 dark:text-slate-100'
                      : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                  }`}
                >
                  {t(`reports.periods.${p}`)}
                </button>
              ))}
            </div>

            <button
              type="button"
              onClick={handleRefresh}
              disabled={!wsConnected || reportsLoading}
              className="btn-secondary h-8 px-2.5 text-xs disabled:opacity-40"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${reportsLoading ? 'animate-spin' : ''}`} />
              <span className="hidden sm:inline">{t('common.refresh')}</span>
            </button>

            <button
              type="button"
              onClick={handleExportCsv}
              disabled={filteredJobs.length === 0}
              className="btn-secondary h-8 px-2.5 text-xs disabled:opacity-40"
              title="CSV"
            >
              <Download className="h-3.5 w-3.5" />
              <span>CSV</span>
            </button>

            <button
              type="button"
              onClick={handleExportJson}
              disabled={filteredJobs.length === 0 && summary.totalFilesExecuted === 0}
              className="btn-secondary h-8 px-2.5 text-xs disabled:opacity-40"
              title="JSON"
            >
              <Download className="h-3.5 w-3.5" />
              <span>JSON</span>
            </button>
          </div>
        </div>
      </section>

      {/* KPI Summary Cards */}
      <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <div className="panel p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
              {t('reports.kpi.totalFiles')}
            </span>
            <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/60 dark:text-primary-400">
              <FileCheck2 className="h-4 w-4" />
            </span>
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-slate-900 dark:text-slate-100">
            {summary.totalFilesExecuted}
          </div>
        </div>

        <div className="panel p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
              {t('reports.kpi.totalJobTime')}
            </span>
            <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-amber-50 text-amber-600 dark:bg-amber-950/60 dark:text-amber-400">
              <Timer className="h-4 w-4" />
            </span>
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-slate-900 dark:text-slate-100">
            {summary.totalJobTimeText}
          </div>
        </div>

        <div className="panel p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
              {t('reports.kpi.totalWorkTime')}
            </span>
            <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-sky-50 text-sky-600 dark:bg-sky-950/60 dark:text-sky-400">
              <Activity className="h-4 w-4" />
            </span>
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-slate-900 dark:text-slate-100">
            {summary.totalWorkTimeText}
          </div>
        </div>

        <div className="panel p-4">
          <div className="flex items-center justify-between">
            <span className="text-xs font-medium text-slate-500 dark:text-slate-400">
              {t('reports.kpi.successRate')}
            </span>
            <span className="flex h-8 w-8 items-center justify-center rounded-xl bg-emerald-50 text-emerald-600 dark:bg-emerald-950/60 dark:text-emerald-400">
              <CheckCircle2 className="h-4 w-4" />
            </span>
          </div>
          <div className="mt-2 font-mono text-2xl font-bold text-slate-900 dark:text-slate-100">
            {summary.successRate !== null ? `${summary.successRate}%` : '—'}
          </div>
          <p className="mt-1 text-[11px] text-slate-400">
            {t('reports.kpi.successRateSub', {
              ok: summary.statusCounts.Success,
              fail: summary.statusCounts.Abort + summary.statusCounts.Cancel,
            })}
          </p>
        </div>
      </div>

      {/* Status Distribution */}
      <section className="panel p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="section-label">{t('reports.statusBreakdown')}</h3>
          <span className="font-mono text-xs text-slate-400">
            {t('reports.jobsInPeriod', { count: summary.totalInPeriod })}
          </span>
        </div>

        <div className="flex h-2.5 w-full overflow-hidden rounded-full bg-slate-100 dark:bg-slate-800">
          {summary.totalInPeriod > 0 ? (
            REPORT_STATUSES.map((st) => {
              const count = summary.statusCounts[st] || 0
              if (count === 0) return null
              const pct = (count / summary.totalInPeriod) * 100
              return (
                <div
                  key={st}
                  style={{ width: `${pct}%` }}
                  title={`${t(`reports.status.${st}`)}: ${count}`}
                  className={`${STATUS_BAR_COLORS[st]} transition-all`}
                />
              )
            })
          ) : (
            <div className="h-full w-full bg-slate-200/70 dark:bg-slate-800" />
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {REPORT_STATUSES.map((st) => {
            const count = summary.statusCounts[st] || 0
            const active = statusFilter === st
            return (
              <button
                key={st}
                type="button"
                onClick={() => setStatusFilter((prev) => (prev === st ? 'all' : st))}
                className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-xs font-medium ring-1 ring-inset transition-all ${
                  active
                    ? 'ring-2 ring-primary-500 ' + STATUS_BADGE[st]
                    : STATUS_BADGE[st] + ' opacity-85 hover:opacity-100'
                }`}
              >
                <span className={`h-2 w-2 rounded-full ${STATUS_BAR_COLORS[st]}`} />
                <span>{t(`reports.status.${st}`)}</span>
                <span className="font-mono font-semibold">{count}</span>
              </button>
            )
          })}
        </div>
      </section>

      {/* Per-Machine Breakdown */}
      {machineFilter === 'all' && machines.length > 0 && (
        <section className="panel overflow-hidden">
          <div className="flex items-center justify-between border-b border-slate-200 px-5 py-3.5 dark:border-slate-800">
            <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {t('reports.byMachineTitle')}
            </h3>
            <span className="text-xs text-slate-400">
              {t('reports.byMachineHint')}
            </span>
          </div>
          <div className="grid grid-cols-1 gap-3 p-4 md:grid-cols-2 xl:grid-cols-3">
            {machines.map((m) => {
              const rep = reportsByKey[m.uniqueKey]
              const count = rep?.totalFilesExecuted ?? rep?.jobHistory?.length ?? 0
              return (
                <button
                  key={m.uniqueKey}
                  type="button"
                  onClick={() => setMachineFilter(m.uniqueKey)}
                  className="flex items-center justify-between gap-3 rounded-xl border border-slate-200/80 bg-slate-50/70 p-3.5 text-left transition-all hover:border-primary-400 hover:bg-primary-50/30 dark:border-slate-800 dark:bg-slate-800/35 dark:hover:border-primary-500"
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <MachineIconBadge machine={m} />
                    <div className="min-w-0">
                      <div className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                        {m.name || t('common.unnamed')}
                      </div>
                      <div className="truncate font-mono text-[11px] text-slate-400">
                        {m.uniqueKey}
                      </div>
                    </div>
                  </div>
                  <div className="shrink-0 text-right">
                    <div className="font-mono text-sm font-bold text-slate-900 dark:text-slate-100">
                      {count}
                    </div>
                    <div className="font-mono text-[11px] text-slate-400">
                      {rep?.totalJobTime || '—'}
                    </div>
                  </div>
                </button>
              )
            })}
          </div>
        </section>
      )}

      {/* Job History Table */}
      <section className="panel overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
          <div className="flex items-center gap-2">
            <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {t('reports.historyTitle')}
            </h3>
            <span className="inline-flex items-center rounded-full bg-slate-100 px-2 py-0.5 font-mono text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
              {filteredJobs.length}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('reports.searchPlaceholder')}
                className="h-8 w-44 sm:w-56 rounded-lg border border-slate-200 bg-slate-50 pl-8 pr-3 text-xs text-slate-800 placeholder-slate-400 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-100 dark:focus:bg-slate-900"
              />
            </div>

            {statusFilter !== 'all' && (
              <button
                type="button"
                onClick={() => setStatusFilter('all')}
                className="btn-ghost h-8 px-2.5 text-xs"
              >
                {t('reports.resetStatusFilter')}
              </button>
            )}
          </div>
        </div>

        {filteredJobs.length === 0 ? (
          <div className="flex flex-col items-center justify-center px-6 py-12 text-center">
            <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400 dark:bg-slate-800">
              <BarChart3 className="h-6 w-6" />
            </div>
            <h4 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {periodJobs.length === 0
                ? t('reports.emptyTitle')
                : t('reports.emptyFilteredTitle')}
            </h4>
            <p className="mt-1 max-w-md text-xs text-slate-500 dark:text-slate-400">
              {periodJobs.length === 0
                ? t('reports.emptySubtitle')
                : t('reports.emptyFilteredSubtitle')}
            </p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full border-collapse text-left">
              <thead>
                <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800 dark:bg-slate-800/40 dark:text-slate-400">
                  <th className="px-5 py-2.5">{t('reports.columns.file')}</th>
                  {machineFilter === 'all' && (
                    <th className="px-4 py-2.5">{t('reports.columns.machine')}</th>
                  )}
                  <th className="px-4 py-2.5">{t('reports.columns.status')}</th>
                  <th className="px-4 py-2.5">{t('reports.columns.start')}</th>
                  <th className="px-4 py-2.5">{t('reports.columns.end')}</th>
                  <th className="px-4 py-2.5">{t('reports.columns.duration')}</th>
                  <th className="px-5 py-2.5 text-right">{t('reports.columns.actions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
                {filteredJobs.map((job) => {
                  const targetMachine = machines.find((m) => m.uniqueKey === job.uniqueKey)
                  const reprintDisabled =
                    !wsConnected ||
                    !targetMachine?.isConnected ||
                    targetMachine.isExecuting ||
                    targetMachine.isPaused ||
                    busyJobId === job.id

                  return (
                    <tr
                      key={job.id}
                      className="hover:bg-slate-50 dark:hover:bg-slate-800/40 transition-colors"
                    >
                      <td className="px-5 py-3">
                        <div className="flex items-center gap-2.5">
                          <FileCode2 className="h-4 w-4 shrink-0 text-primary-500" />
                          <span className="max-w-[240px] truncate text-sm font-medium text-slate-900 dark:text-slate-100">
                            {job.fileName}
                          </span>
                        </div>
                      </td>

                      {machineFilter === 'all' && (
                        <td className="px-4 py-3 text-xs text-slate-600 dark:text-slate-300">
                          <button
                            type="button"
                            onClick={() => setMachineFilter(job.uniqueKey)}
                            className="font-medium hover:text-primary-600 dark:hover:text-primary-400 transition-colors"
                          >
                            {job.machineName}
                          </button>
                        </td>
                      )}

                      <td className="px-4 py-3">
                        <span
                          className={`inline-flex items-center rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset ${
                            STATUS_BADGE[job.status] || STATUS_BADGE.Undefined
                          }`}
                        >
                          {t(`reports.status.${job.status}`)}
                        </span>
                      </td>

                      <td className="px-4 py-3 font-mono text-xs text-slate-500 dark:text-slate-400 whitespace-nowrap">
                        <span className="inline-flex items-center gap-1">
                          <Calendar className="h-3 w-3 text-slate-400" />
                          {formatDateTimeShort(job.startTime, language)}
                        </span>
                      </td>

                      <td className="px-4 py-3 font-mono text-xs text-slate-500 dark:text-slate-400 whitespace-nowrap">
                        {job.endTime ? formatDateTimeShort(job.endTime, language) : '—'}
                      </td>

                      <td className="px-4 py-3 font-mono text-xs text-slate-700 dark:text-slate-200 whitespace-nowrap">
                        <span className="inline-flex items-center gap-1">
                          <Clock className="h-3 w-3 text-slate-400" />
                          {job.duration || '—'}
                        </span>
                      </td>

                      <td className="px-5 py-3 text-right">
                        <button
                          type="button"
                          disabled={reprintDisabled}
                          onClick={() => handleReprintFromHistory(job)}
                          className="btn-secondary h-7 px-2.5 text-xs disabled:opacity-40"
                          title={t('fileStorage.reprint')}
                        >
                          {busyJobId === job.id ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : (
                            <RotateCw className="h-3.5 w-3.5" />
                          )}
                          <span className="hidden sm:inline">{t('fileStorage.reprintShort')}</span>
                        </button>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  )
}
