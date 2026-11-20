import { useEffect, useMemo, useRef, useState } from 'react'
import {
  AlertCircle,
  AlertTriangle,
  CheckCircle2,
  Download,
  Info,
  Search,
  Terminal,
  Trash2,
} from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'

const LEVELS = ['all', 'info', 'success', 'warning', 'error']

const LEVEL_STYLES = {
  error: {
    border: 'border-l-rose-500 bg-rose-50/60 dark:bg-rose-950/25',
    icon: AlertCircle,
    iconColor: 'text-rose-500',
  },
  warning: {
    border: 'border-l-amber-500 bg-amber-50/60 dark:bg-amber-950/25',
    icon: AlertTriangle,
    iconColor: 'text-amber-500',
  },
  success: {
    border: 'border-l-emerald-500 bg-emerald-50/60 dark:bg-emerald-950/25',
    icon: CheckCircle2,
    iconColor: 'text-emerald-500',
  },
  info: {
    border: 'border-l-primary-500 bg-slate-50/80 dark:bg-slate-800/40',
    icon: Info,
    iconColor: 'text-primary-500',
  },
}

function formatLogTime(date) {
  if (!(date instanceof Date) || Number.isNaN(date.getTime())) return '--:--:--'
  return date.toLocaleTimeString([], {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  })
}

export default function LogsPanel() {
  const { logs, clearLogs, selectedMachine } = useCnc()
  const { t } = useLocalization()

  const [levelFilter, setLevelFilter] = useState('all')
  const [search, setSearch] = useState('')
  const [onlySelected, setOnlySelected] = useState(false)
  const [autoScroll, setAutoScroll] = useState(true)
  const endRef = useRef(null)

  const counts = useMemo(() => {
    const map = { all: logs.length, info: 0, success: 0, warning: 0, error: 0 }
    for (const item of logs) {
      if (item.level in map) map[item.level] += 1
    }
    return map
  }, [logs])

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase()
    const selectedName = selectedMachine?.name?.toLowerCase() || ''

    return logs.filter((entry) => {
      if (levelFilter !== 'all' && entry.level !== levelFilter) return false
      if (onlySelected && selectedName && entry.source.toLowerCase() !== selectedName) {
        return false
      }
      if (
        q &&
        !entry.message.toLowerCase().includes(q) &&
        !entry.source.toLowerCase().includes(q)
      ) {
        return false
      }
      return true
    })
  }, [logs, levelFilter, search, onlySelected, selectedMachine])

  useEffect(() => {
    if (autoScroll && endRef.current) {
      endRef.current.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
    }
  }, [filtered.length, autoScroll])

  const handleExport = () => {
    const lines = logs
      .map(
        (l) =>
          `${l.timestamp.toISOString()} [${l.level.toUpperCase()}] ${l.source}: ${l.message}`
      )
      .join('\n')
    const blob = new Blob([lines], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = `cnc-logs-${new Date().toISOString().slice(0, 10)}.txt`
    document.body.appendChild(link)
    link.click()
    document.body.removeChild(link)
    URL.revokeObjectURL(url)
    toast.success(t('logs.exported'))
  }

  const handleClear = () => {
    clearLogs()
    toast.success(t('logs.cleared'))
  }

  return (
    <aside className="panel flex h-[540px] lg:h-[calc(100vh-7rem)] lg:sticky lg:top-20 flex-col overflow-hidden">
      {/* Header */}
      <div className="flex items-center justify-between gap-2 border-b border-slate-200 px-4 py-3.5 dark:border-slate-800">
        <div className="flex items-center gap-2">
          <Terminal className="h-4 w-4 text-primary-600 dark:text-primary-400" />
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('logs.title')}
          </h2>
          <span className="rounded-full bg-slate-100 px-2 py-0.5 font-mono text-[11px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
            {logs.length}
          </span>
        </div>

        <div className="flex items-center gap-1">
          <button
            type="button"
            onClick={handleExport}
            disabled={logs.length === 0}
            title={t('common.export')}
            className="p-1.5 rounded-lg text-slate-400 hover:bg-slate-100 hover:text-slate-700 disabled:opacity-40 dark:hover:bg-slate-800 dark:hover:text-slate-200"
          >
            <Download className="h-4 w-4" />
          </button>
          <button
            type="button"
            onClick={handleClear}
            disabled={logs.length === 0}
            title={t('common.clear')}
            className="p-1.5 rounded-lg text-slate-400 hover:bg-rose-50 hover:text-rose-600 disabled:opacity-40 dark:hover:bg-rose-950/40 dark:hover:text-rose-400"
          >
            <Trash2 className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Filters */}
      <div className="space-y-2.5 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder={t('logs.searchPlaceholder')}
            className="h-8 w-full rounded-lg border border-slate-200 bg-slate-50 pl-8 pr-3 text-xs text-slate-800 placeholder-slate-400 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-100 dark:focus:bg-slate-900"
          />
        </div>

        <div className="flex flex-wrap gap-1">
          {LEVELS.map((lvl) => {
            const active = levelFilter === lvl
            return (
              <button
                key={lvl}
                type="button"
                onClick={() => setLevelFilter(lvl)}
                className={`rounded-md px-2 py-0.5 text-[11px] font-medium transition-colors ${
                  active
                    ? 'bg-slate-900 text-white dark:bg-slate-100 dark:text-slate-900'
                    : 'bg-slate-100 text-slate-600 hover:bg-slate-200 dark:bg-slate-800 dark:text-slate-400 dark:hover:bg-slate-700'
                }`}
              >
                {t(`logs.filters.${lvl}`)}
                <span className="ml-1 opacity-70">{counts[lvl]}</span>
              </button>
            )
          })}
        </div>

        <div className="flex items-center justify-between gap-2 text-[11px] text-slate-500 dark:text-slate-400">
          <label className="flex cursor-pointer items-center gap-1.5 select-none">
            <input
              type="checkbox"
              checked={autoScroll}
              onChange={(e) => setAutoScroll(e.target.checked)}
              className="rounded border-slate-300 text-primary-600 focus:ring-primary-500 dark:border-slate-600 dark:bg-slate-800"
            />
            <span>{t('logs.autoScroll')}</span>
          </label>

          {selectedMachine?.name && (
            <label className="flex cursor-pointer items-center gap-1.5 select-none">
              <input
                type="checkbox"
                checked={onlySelected}
                onChange={(e) => setOnlySelected(e.target.checked)}
                className="rounded border-slate-300 text-primary-600 focus:ring-primary-500 dark:border-slate-600 dark:bg-slate-800"
              />
              <span className="truncate max-w-[140px]">{t('logs.onlySelected')}</span>
            </label>
          )}
        </div>
      </div>

      {/* Stream */}
      <div className="flex-1 space-y-1.5 overflow-y-auto p-3">
        {filtered.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center text-center text-xs text-slate-400">
            <Terminal className="mb-2 h-8 w-8 opacity-40" />
            <p>{logs.length === 0 ? t('logs.empty') : t('logs.emptyFiltered')}</p>
          </div>
        ) : (
          filtered.map((entry) => {
            const cfg = LEVEL_STYLES[entry.level] || LEVEL_STYLES.info
            const Icon = cfg.icon
            return (
              <div
                key={entry.uid}
                className={`rounded-r-lg border-l-2 px-2.5 py-2 text-xs ${cfg.border}`}
              >
                <div className="flex items-start gap-2">
                  <Icon className={`mt-0.5 h-3.5 w-3.5 shrink-0 ${cfg.iconColor}`} />
                  <div className="min-w-0 flex-1">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-mono text-[11px] font-semibold text-slate-700 dark:text-slate-200">
                        {entry.source}
                      </span>
                      <span className="shrink-0 font-mono text-[10px] text-slate-400">
                        {formatLogTime(entry.timestamp)}
                      </span>
                    </div>
                    <p className="mt-0.5 break-words text-slate-700 dark:text-slate-300">
                      {entry.message}
                    </p>
                  </div>
                </div>
              </div>
            )
          })
        )}
        <div ref={endRef} />
      </div>

      {/* Footer */}
      <div className="flex items-center justify-between border-t border-slate-200 px-4 py-2 text-[11px] text-slate-400 dark:border-slate-800">
        <span>
          {t('logs.shown')}: {filtered.length}
        </span>
        <span>
          {t('logs.total')}: {logs.length}
        </span>
      </div>
    </aside>
  )
}
