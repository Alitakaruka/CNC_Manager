import { useMemo, useState } from 'react'
import {
  Clock,
  Cpu,
  Loader2,
  Pencil,
  Plug,
  Plus,
  RefreshCw,
  Search,
  Thermometer,
  Unplug,
} from 'lucide-react'
import toast from 'react-hot-toast'
import MachineIcon from './MachineIcon'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import { connectMachine, disconnectMachine } from '../api/cncApi'
import { formatDuration, formatProgress, getMachineStatus } from '../api/normalizers'

const STATUS_STYLES = {
  online:
    'bg-emerald-50 text-emerald-700 ring-emerald-600/20 dark:bg-emerald-500/10 dark:text-emerald-300 dark:ring-emerald-500/30',
  printing:
    'bg-amber-50 text-amber-700 ring-amber-600/20 dark:bg-amber-500/10 dark:text-amber-300 dark:ring-amber-500/30',
  paused:
    'bg-sky-50 text-sky-700 ring-sky-600/20 dark:bg-sky-500/10 dark:text-sky-300 dark:ring-sky-500/30',
  offline:
    'bg-slate-100 text-slate-600 ring-slate-500/20 dark:bg-slate-800 dark:text-slate-400 dark:ring-slate-600/30',
}

const DOT_STYLES = {
  online: 'bg-emerald-500',
  printing: 'bg-amber-500 animate-pulse',
  paused: 'bg-sky-500',
  offline: 'bg-slate-400',
}

export default function MachinesTable({ onOpenAddDevice, onEditDevice }) {
  const {
    machines,
    machinesLoading,
    selectedKey,
    setSelectedKey,
    refreshMachines,
    syncMachines,
    markMachineOffline,
    wsConnected,
  } = useCnc()
  const { t } = useLocalization()
  const [query, setQuery] = useState('')
  const [statusFilter, setStatusFilter] = useState('all')
  const [busyKey, setBusyKey] = useState('')

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return machines.filter((m) => {
      if (statusFilter === 'online' && !m.isConnected) return false
      if (statusFilter === 'offline' && m.isConnected) return false
      if (!q) return true
      return (
        m.name.toLowerCase().includes(q) ||
        m.type.toLowerCase().includes(q) ||
        m.firmware.toLowerCase().includes(q) ||
        m.uniqueKey.toLowerCase().includes(q) ||
        m.connection.toLowerCase().includes(q)
      )
    })
  }, [machines, query, statusFilter])

  const handleSelect = (key) => {
    setSelectedKey((prev) => (prev === key ? null : key))
  }

  const handleToggleConnection = async (e, machine) => {
    e.stopPropagation()
    setBusyKey(machine.uniqueKey)
    try {
      if (machine.isConnected) {
        await disconnectMachine(machine.uniqueKey)
        markMachineOffline(machine.uniqueKey, machine.name)
        toast.success(t('device.disconnected'))
      } else {
        await connectMachine(machine.uniqueKey)
        syncMachines()
        toast.success(t('device.connected'))
      }
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyKey('')
    }
  }

  const handleEditClick = (e, machine) => {
    e.stopPropagation()
    onEditDevice?.(machine)
  }

  return (
    <section className="panel overflow-hidden">
      {/* Panel Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div className="flex items-center gap-2.5">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('machines.title')}
          </h2>
          <span className="inline-flex items-center rounded-full bg-slate-100 px-2 py-0.5 font-mono text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
            {machines.length}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {machines.length > 0 && (
            <>
              <div className="flex items-center rounded-lg bg-slate-100 p-0.5 text-[11px] dark:bg-slate-800">
                {['all', 'online', 'offline'].map((tab) => (
                  <button
                    key={tab}
                    type="button"
                    onClick={() => setStatusFilter(tab)}
                    className={`rounded-md px-2 py-1 font-medium transition-colors ${
                      statusFilter === tab
                        ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-900 dark:text-slate-100'
                        : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                    }`}
                  >
                    {t(`machines.filters.${tab}`)}
                  </button>
                ))}
              </div>

              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
                <input
                  type="text"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={t('machines.searchPlaceholder')}
                  className="h-8 w-40 sm:w-52 rounded-lg border border-slate-200 bg-slate-50 pl-8 pr-3 text-xs text-slate-800 placeholder-slate-400 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-100 dark:focus:bg-slate-900"
                />
              </div>
            </>
          )}

          <button
            type="button"
            onClick={refreshMachines}
            disabled={!wsConnected || machinesLoading}
            title={t('common.refresh')}
            className="btn-ghost h-8 px-2.5 text-xs disabled:opacity-40"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${machinesLoading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">{t('common.refresh')}</span>
          </button>
        </div>
      </div>

      {/* Table Body */}
      {machinesLoading && machines.length === 0 ? (
        <div className="flex items-center justify-center gap-2.5 py-14 text-sm text-slate-500 dark:text-slate-400">
          <RefreshCw className="h-4 w-4 animate-spin text-primary-500" />
          <span>{t('common.loading')}</span>
        </div>
      ) : machines.length === 0 ? (
        <div className="flex flex-col items-center justify-center px-6 py-14 text-center">
          <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400 dark:bg-slate-800">
            <Cpu className="h-6 w-6" />
          </div>
          <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('machines.emptyTitle')}
          </h3>
          <p className="mt-1 max-w-xs text-xs text-slate-500 dark:text-slate-400">
            {t('machines.emptySubtitle')}
          </p>
          <button
            type="button"
            onClick={onOpenAddDevice}
            className="btn-primary mt-4 h-9 px-4 text-xs"
          >
            <Plus className="h-4 w-4" />
            <span>{t('machines.addDeviceAction')}</span>
          </button>
        </div>
      ) : filtered.length === 0 ? (
        <div className="px-6 py-10 text-center text-xs text-slate-500 dark:text-slate-400">
          {t('machines.noFilterMatches')}
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800 dark:bg-slate-800/40 dark:text-slate-400">
                <th className="px-4 py-2.5">{t('machines.columns.machine')}</th>
                <th className="px-4 py-2.5">{t('machines.columns.status')}</th>
                <th className="px-4 py-2.5">{t('machines.columns.position')}</th>
                <th className="px-4 py-2.5">{t('machines.columns.telemetry')}</th>
                <th className="px-4 py-2.5">{t('machines.columns.connection')}</th>
                <th className="px-4 py-2.5 text-right">{t('machines.columns.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
              {filtered.map((machine) => {
                const status = getMachineStatus(machine)
                const isSelected = machine.uniqueKey === selectedKey
                const isBusy = busyKey === machine.uniqueKey

                return (
                  <tr
                    key={machine.uniqueKey}
                    onClick={() => handleSelect(machine.uniqueKey)}
                    className={`cursor-pointer transition-colors ${
                      isSelected
                        ? 'bg-primary-50/80 dark:bg-primary-950/40'
                        : 'hover:bg-slate-50 dark:hover:bg-slate-800/50'
                    }`}
                  >
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-3">
                        <div
                          className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border ${
                            isSelected
                              ? 'border-primary-300 bg-primary-100 text-primary-700 dark:border-primary-700 dark:bg-primary-900/50 dark:text-primary-300'
                              : 'border-slate-200 bg-slate-50 text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300'
                          }`}
                        >
                          <MachineIcon type={machine.type} className="h-4 w-4" />
                        </div>
                        <div className="min-w-0">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                              {machine.name || t('common.unnamed')}
                            </span>
                            {machine.type && (
                              <span className="hidden sm:inline-flex shrink-0 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                                {machine.type}
                              </span>
                            )}
                          </div>
                          <div className="truncate font-mono text-[11px] text-slate-400">
                            {machine.firmware ? `${machine.firmware} · ` : ''}
                            {machine.uniqueKey}
                          </div>
                        </div>
                      </div>
                    </td>

                    <td className="px-4 py-3">
                      <span
                        className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset ${STATUS_STYLES[status]}`}
                      >
                        <span className={`h-1.5 w-1.5 rounded-full ${DOT_STYLES[status]}`} />
                        {t(`machines.status.${status}`)}
                      </span>
                    </td>

                    <td className="px-4 py-3 font-mono text-xs text-slate-600 dark:text-slate-300 whitespace-nowrap">
                      {machine.isConnected
                        ? `${machine.position.x.toFixed(1)} / ${machine.position.y.toFixed(1)} / ${machine.position.z.toFixed(1)}`
                        : '—'}
                    </td>

                    <td className="px-4 py-3">
                      {machine.isExecuting ||
                      machine.isPaused ||
                      (machine.isConnected && !machine.isStopped && machine.progress > 0) ? (
                        <div className="min-w-[120px] space-y-1">
                          <div className="flex items-center justify-between text-xs">
                            <span className="font-mono font-semibold text-slate-700 dark:text-slate-200">
                              {formatProgress(machine.progress)}
                            </span>
                            {machine.timeRemaining > 0 && (
                              <span className="flex items-center gap-1 text-[11px] text-slate-400">
                                <Clock className="h-3 w-3" />
                                {formatDuration(machine.timeRemaining)}
                              </span>
                            )}
                          </div>
                          <div className="h-1.5 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-700">
                            <div
                              className={`h-full rounded-full transition-[width] duration-150 ${
                                machine.isPaused ? 'bg-sky-500' : 'bg-amber-500'
                              }`}
                              style={{ width: `${machine.progress}%` }}
                            />
                          </div>
                          {(machine.extras?.nozzleTemp || machine.extras?.bedTemp) && (
                            <div className="flex items-center gap-1.5 font-mono text-[11px] text-slate-500 dark:text-slate-400 whitespace-nowrap">
                              <Thermometer className="h-3 w-3 text-orange-500 shrink-0" />
                              <span>
                                {machine.extras.nozzleTemp?.text ?? '—'}° /{' '}
                                {machine.extras.bedTemp?.text ?? '—'}°
                              </span>
                            </div>
                          )}
                        </div>
                      ) : machine.extras?.nozzleTemp || machine.extras?.bedTemp ? (
                        <div className="flex items-center gap-2 font-mono text-xs text-slate-600 dark:text-slate-300 whitespace-nowrap">
                          <Thermometer className="h-3.5 w-3.5 text-orange-500 shrink-0" />
                          <span>
                            {machine.extras.nozzleTemp?.text ?? '—'}° /{' '}
                            {machine.extras.bedTemp?.text ?? '—'}°
                          </span>
                        </div>
                      ) : (
                        <span className="text-xs text-slate-400">—</span>
                      )}
                    </td>

                    <td className="px-4 py-3">
                      <span className="inline-flex max-w-[160px] truncate rounded-md bg-blue-50 px-2 py-0.5 font-mono text-xs text-blue-700 dark:bg-blue-950/60 dark:text-blue-300">
                        {machine.connection || t('common.unknown')}
                      </span>
                    </td>

                    <td className="px-4 py-3">
                      <div className="flex items-center justify-end gap-1.5">
                        <button
                          type="button"
                          disabled={!wsConnected || isBusy}
                          onClick={(e) => handleToggleConnection(e, machine)}
                          title={
                            machine.isConnected
                              ? t('device.disconnect')
                              : t('device.connect')
                          }
                          className={`h-7 px-2.5 text-xs disabled:opacity-40 ${
                            machine.isConnected
                              ? 'btn-secondary text-rose-600 hover:bg-rose-50 hover:border-rose-200 dark:text-rose-400 dark:hover:bg-rose-950/40'
                              : 'btn-primary'
                          }`}
                        >
                          {isBusy ? (
                            <Loader2 className="h-3.5 w-3.5 animate-spin" />
                          ) : machine.isConnected ? (
                            <Unplug className="h-3.5 w-3.5" />
                          ) : (
                            <Plug className="h-3.5 w-3.5" />
                          )}
                          <span className="hidden xl:inline">
                            {machine.isConnected
                              ? t('device.disconnect')
                              : t('device.connect')}
                          </span>
                        </button>

                        <button
                          type="button"
                          disabled={isBusy}
                          onClick={(e) => handleEditClick(e, machine)}
                          title={t('settingsPage.edit')}
                          className="flex h-7 w-7 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100 transition-colors disabled:opacity-40"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </section>
  )
}
