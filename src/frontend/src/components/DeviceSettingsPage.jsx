import { useMemo, useState } from 'react'
import {
  Check,
  Copy,
  Lightbulb,
  Loader2,
  Pencil,
  Plug,
  Plus,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Trash2,
  Unplug,
  X,
} from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import {
  connectMachine,
  deleteDevice,
  disconnectMachine,
} from '../api/cncApi'
import { getMachineStatus } from '../api/normalizers'
import MachineIcon from './MachineIcon'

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

export default function DeviceSettingsPage({ onAddDevice, onEditDevice }) {
  const {
    machines,
    machinesLoading,
    refreshMachines,
    syncMachines,
    markMachineOffline,
    removeMachineLocally,
    wsConnected,
  } = useCnc()
  const { t } = useLocalization()

  const [query, setQuery] = useState('')
  const [busyAction, setBusyAction] = useState({ key: '', type: '' })
  const [confirmDeleteKey, setConfirmDeleteKey] = useState('')

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return machines
    return machines.filter(
      (m) =>
        m.name.toLowerCase().includes(q) ||
        m.type.toLowerCase().includes(q) ||
        m.firmware.toLowerCase().includes(q) ||
        m.uniqueKey.toLowerCase().includes(q) ||
        m.connection.toLowerCase().includes(q)
    )
  }, [machines, query])

  const onlineCount = useMemo(
    () => machines.filter((m) => m.isConnected).length,
    [machines]
  )

  const handleCopyKey = async (key) => {
    try {
      await navigator.clipboard.writeText(key)
      toast.success(t('common.copied'))
    } catch {
      // clipboard API may be unavailable on non-HTTPS LAN
    }
  }

  const handleConnect = async (machine) => {
    setBusyAction({ key: machine.uniqueKey, type: 'connect' })
    try {
      await connectMachine(machine.uniqueKey)
      syncMachines()
      toast.success(t('settingsPage.connectSuccess'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyAction({ key: '', type: '' })
    }
  }

  const handleDisconnect = async (machine) => {
    setBusyAction({ key: machine.uniqueKey, type: 'disconnect' })
    try {
      await disconnectMachine(machine.uniqueKey)
      markMachineOffline(machine.uniqueKey, machine.name)
      toast.success(t('device.disconnected'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyAction({ key: '', type: '' })
    }
  }

  const handleDelete = async (machine) => {
    setBusyAction({ key: machine.uniqueKey, type: 'delete' })
    try {
      await deleteDevice(machine.uniqueKey)
      removeMachineLocally(machine.uniqueKey)
      syncMachines()
      toast.success(t('settingsPage.deleteSuccess'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setConfirmDeleteKey('')
      setBusyAction({ key: '', type: '' })
    }
  }

  return (
    <section className="panel overflow-hidden">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/60 dark:text-primary-400">
            <SlidersHorizontal className="h-4 w-4" />
          </div>
          <div>
            <div className="flex items-center gap-2">
              <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                {t('settingsPage.title')}
              </h2>
              <span className="inline-flex items-center rounded-full bg-slate-100 px-2 py-0.5 font-mono text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                {onlineCount}/{machines.length}
              </span>
            </div>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {t('settingsPage.subtitle')}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {machines.length > 0 && (
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('settingsPage.searchPlaceholder')}
                className="h-8 w-44 sm:w-56 rounded-lg border border-slate-200 bg-slate-50 pl-8 pr-3 text-xs text-slate-800 placeholder-slate-400 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-100 dark:focus:bg-slate-900"
              />
            </div>
          )}

          <button
            type="button"
            onClick={refreshMachines}
            disabled={!wsConnected || machinesLoading}
            className="btn-secondary h-8 px-3 text-xs disabled:opacity-40"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${machinesLoading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">{t('common.refresh')}</span>
          </button>

          <button
            type="button"
            onClick={onAddDevice}
            className="btn-primary h-8 px-3 text-xs"
          >
            <Plus className="h-3.5 w-3.5" />
            <span>{t('settingsPage.addDevice')}</span>
          </button>
        </div>
      </div>

      {/* Content */}
      {machinesLoading && machines.length === 0 ? (
        <div className="flex items-center justify-center gap-2.5 py-14 text-sm text-slate-500 dark:text-slate-400">
          <Loader2 className="h-4 w-4 animate-spin text-primary-500" />
          <span>{t('common.loading')}</span>
        </div>
      ) : machines.length === 0 ? (
        <div className="flex flex-col items-center justify-center px-6 py-14 text-center">
          <div className="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-slate-100 text-slate-400 dark:bg-slate-800">
            <SlidersHorizontal className="h-6 w-6" />
          </div>
          <h3 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('settingsPage.emptyTitle')}
          </h3>
          <p className="mt-1 max-w-sm text-xs text-slate-500 dark:text-slate-400">
            {t('settingsPage.emptySubtitle')}
          </p>
          <button
            type="button"
            onClick={onAddDevice}
            className="btn-primary mt-4 h-9 px-4 text-xs"
          >
            <Plus className="h-4 w-4" />
            <span>{t('settingsPage.addDevice')}</span>
          </button>
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800 dark:bg-slate-800/40 dark:text-slate-400">
                <th className="px-5 py-2.5">{t('settingsPage.columns.name')}</th>
                <th className="px-5 py-2.5">{t('settingsPage.columns.status')}</th>
                <th className="px-5 py-2.5">{t('settingsPage.columns.connection')}</th>
                <th className="px-5 py-2.5">{t('settingsPage.columns.specs')}</th>
                <th className="px-5 py-2.5">{t('settingsPage.columns.uniqueKey')}</th>
                <th className="px-5 py-2.5 text-right">{t('settingsPage.columns.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
              {filtered.map((machine) => {
                const status = getMachineStatus(machine)
                const isRowBusy = busyAction.key === machine.uniqueKey
                const isConfirmingDelete = confirmDeleteKey === machine.uniqueKey
                const hasDims =
                  machine.dimensions.width > 0 ||
                  machine.dimensions.length > 0 ||
                  machine.dimensions.height > 0

                return (
                  <tr
                    key={machine.uniqueKey}
                    className="hover:bg-slate-50 dark:hover:bg-slate-800/40 transition-colors"
                  >
                    {/* Name & Type */}
                    <td className="px-5 py-3">
                      <div className="flex items-center gap-3">
                        <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl border border-slate-200 bg-slate-50 text-slate-600 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-300">
                          <MachineIcon type={machine.type} className="h-4 w-4" />
                        </div>
                        <div className="min-w-0">
                          <div className="truncate text-sm font-semibold text-slate-900 dark:text-slate-100">
                            {machine.name || t('common.unnamed')}
                          </div>
                          <div className="truncate text-[11px] text-slate-500 dark:text-slate-400">
                            {machine.type || t('common.unknown')}
                            {machine.firmware ? ` · ${machine.firmware}` : ''}
                          </div>
                        </div>
                      </div>
                    </td>

                    {/* Status */}
                    <td className="px-5 py-3">
                      <span
                        className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset ${STATUS_STYLES[status]}`}
                      >
                        <span className={`h-1.5 w-1.5 rounded-full ${DOT_STYLES[status]}`} />
                        {t(`machines.status.${status}`)}
                      </span>
                    </td>

                    {/* Connection */}
                    <td className="px-5 py-3">
                      <div className="flex items-center gap-1.5">
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-semibold uppercase text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                          {machine.connectionMethod}
                        </span>
                        <span className="inline-flex max-w-[200px] truncate rounded-md bg-blue-50 px-2 py-0.5 font-mono text-xs text-blue-700 dark:bg-blue-950/60 dark:text-blue-300">
                          {machine.connection || t('common.unknown')}
                        </span>
                      </div>
                    </td>

                    {/* Specs (Build volume, Light, Storage) */}
                    <td className="px-5 py-3 text-xs text-slate-600 dark:text-slate-300">
                      <div className="flex flex-wrap items-center gap-1.5">
                        {hasDims ? (
                          <span className="font-mono text-[11px]">
                            {machine.dimensions.width}×{machine.dimensions.length}×
                            {machine.dimensions.height} mm
                          </span>
                        ) : (
                          <span className="text-slate-400">—</span>
                        )}
                        {machine.light.hasLight && (
                          <span
                            title={
                              machine.light.rgbLight
                                ? t('deviceSettings.rgbLight')
                                : t('deviceSettings.hasLight')
                            }
                            className="inline-flex items-center gap-0.5 rounded bg-amber-50 px-1.5 py-0.5 text-[10px] font-medium text-amber-700 dark:bg-amber-950/50 dark:text-amber-300"
                          >
                            <Lightbulb className="h-3 w-3" />
                            {machine.light.rgbLight ? 'RGB' : 'LED'}
                          </span>
                        )}
                      </div>
                    </td>

                    {/* Unique Key */}
                    <td className="px-5 py-3">
                      <button
                        type="button"
                        onClick={() => handleCopyKey(machine.uniqueKey)}
                        title={t('device.copyKey')}
                        className="inline-flex items-center gap-1 font-mono text-xs text-slate-500 hover:text-primary-600 dark:text-slate-400 dark:hover:text-primary-400 transition-colors"
                      >
                        <span>{machine.uniqueKey}</span>
                        <Copy className="h-3 w-3" />
                      </button>
                    </td>

                    {/* Actions */}
                    <td className="px-5 py-3">
                      <div className="flex items-center justify-end gap-1.5">
                        {machine.isConnected ? (
                          <button
                            type="button"
                            disabled={!wsConnected || isRowBusy}
                            onClick={() => handleDisconnect(machine)}
                            className="btn-secondary h-8 px-2.5 text-xs text-rose-600 hover:bg-rose-50 hover:border-rose-200 dark:text-rose-400 dark:hover:bg-rose-950/40 disabled:opacity-40"
                          >
                            {isRowBusy && busyAction.type === 'disconnect' ? (
                              <Loader2 className="h-3.5 w-3.5 animate-spin" />
                            ) : (
                              <Unplug className="h-3.5 w-3.5" />
                            )}
                            <span>{t('device.disconnect')}</span>
                          </button>
                        ) : (
                          <button
                            type="button"
                            disabled={!wsConnected || isRowBusy}
                            onClick={() => handleConnect(machine)}
                            className="btn-primary h-8 px-2.5 text-xs disabled:opacity-40"
                          >
                            {isRowBusy && busyAction.type === 'connect' ? (
                              <Loader2 className="h-3.5 w-3.5 animate-spin" />
                            ) : (
                              <Plug className="h-3.5 w-3.5" />
                            )}
                            <span>
                              {isRowBusy && busyAction.type === 'connect'
                                ? t('settingsPage.connecting')
                                : t('settingsPage.connect')}
                            </span>
                          </button>
                        )}

                        <button
                          type="button"
                          disabled={isRowBusy}
                          onClick={() => onEditDevice(machine)}
                          title={t('settingsPage.edit')}
                          className="flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 text-slate-500 hover:bg-slate-100 hover:text-slate-800 dark:border-slate-700 dark:text-slate-400 dark:hover:bg-slate-800 dark:hover:text-slate-100 transition-colors disabled:opacity-40"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>

                        {isConfirmingDelete ? (
                          <div className="flex items-center gap-1 rounded-lg border border-rose-200 bg-rose-50 px-1.5 py-0.5 dark:border-rose-900/60 dark:bg-rose-950/40">
                            <button
                              type="button"
                              disabled={!wsConnected || isRowBusy}
                              onClick={() => handleDelete(machine)}
                              title={t('settingsPage.confirmDelete')}
                              className="p-1 text-rose-600 hover:text-rose-800 dark:text-rose-400 dark:hover:text-rose-200"
                            >
                              {isRowBusy && busyAction.type === 'delete' ? (
                                <Loader2 className="h-3.5 w-3.5 animate-spin" />
                              ) : (
                                <Check className="h-3.5 w-3.5" />
                              )}
                            </button>
                            <button
                              type="button"
                              disabled={isRowBusy}
                              onClick={() => setConfirmDeleteKey('')}
                              title={t('common.cancel')}
                              className="p-1 text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200"
                            >
                              <X className="h-3.5 w-3.5" />
                            </button>
                          </div>
                        ) : (
                          <button
                            type="button"
                            disabled={!wsConnected || isRowBusy}
                            onClick={() => setConfirmDeleteKey(machine.uniqueKey)}
                            title={t('settingsPage.delete')}
                            className="flex h-8 w-8 items-center justify-center rounded-lg border border-slate-200 text-slate-400 hover:border-rose-200 hover:bg-rose-50 hover:text-rose-600 dark:border-slate-700 dark:hover:border-rose-900/60 dark:hover:bg-rose-950/40 dark:hover:text-rose-400 transition-colors disabled:opacity-40"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        )}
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
