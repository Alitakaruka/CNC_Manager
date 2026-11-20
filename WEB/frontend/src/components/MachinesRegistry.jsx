import { useEffect, useState } from 'react'
import { Database, Loader2, Plug, RefreshCw } from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import { reconnectMachine } from '../api/cncApi'
import MachineIcon from './MachineIcon'

export default function MachinesRegistry() {
  const {
    registry,
    registryLoading,
    refreshRegistry,
    wsConnected,
    markMachineOnline,
  } = useCnc()
  const { t } = useLocalization()
  const [busyKey, setBusyKey] = useState('')

  useEffect(() => {
    if (wsConnected) {
      refreshRegistry()
    }
  }, [wsConnected, refreshRegistry])

  const handleReconnect = async (row) => {
    if (!row.uniqueKey) {
      toast.error(t('registry.missingKey'))
      return
    }
    setBusyKey(row.uniqueKey)
    try {
      await reconnectMachine(row.uniqueKey)
      markMachineOnline(row.uniqueKey, row.name)
      toast.success(t('registry.connectSuccess'))
      await refreshRegistry()
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyKey('')
    }
  }

  return (
    <section className="panel overflow-hidden">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div className="flex items-center gap-3">
          <div className="flex h-9 w-9 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/60 dark:text-primary-400">
            <Database className="h-4 w-4" />
          </div>
          <div>
            <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
              {t('registry.title')}
            </h2>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              {t('registry.subtitle')}
            </p>
          </div>
        </div>

        <button
          type="button"
          onClick={refreshRegistry}
          disabled={!wsConnected || registryLoading}
          className="btn-secondary h-8 px-3 text-xs disabled:opacity-40"
        >
          <RefreshCw className={`h-3.5 w-3.5 ${registryLoading ? 'animate-spin' : ''}`} />
          <span>{t('common.refresh')}</span>
        </button>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-left">
          <thead>
            <tr className="border-b border-slate-200 bg-slate-50/70 text-[11px] font-semibold uppercase tracking-wider text-slate-500 dark:border-slate-800 dark:bg-slate-800/40 dark:text-slate-400">
              <th className="px-5 py-2.5">{t('registry.columns.name')}</th>
              <th className="px-5 py-2.5">{t('registry.columns.type')}</th>
              <th className="px-5 py-2.5">{t('registry.columns.chip')}</th>
              <th className="px-5 py-2.5">{t('registry.columns.uniqueKey')}</th>
              <th className="px-5 py-2.5">{t('registry.columns.connection')}</th>
              <th className="px-5 py-2.5 text-right">{t('registry.columns.actions')}</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-100 dark:divide-slate-800/80">
            {registryLoading && registry.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-5 py-12 text-center text-sm text-slate-500">
                  <span className="inline-flex items-center gap-2">
                    <Loader2 className="h-4 w-4 animate-spin text-primary-500" />
                    {t('common.loading')}
                  </span>
                </td>
              </tr>
            ) : registry.length === 0 ? (
              <tr>
                <td colSpan={6} className="px-5 py-12 text-center text-sm text-slate-500 dark:text-slate-400">
                  {t('registry.empty')}
                </td>
              </tr>
            ) : (
              registry.map((row, idx) => {
                const isBusy = busyKey === row.uniqueKey
                const connectionText = [row.connectionMethod, row.connectionData]
                  .filter(Boolean)
                  .join(' · ')

                return (
                  <tr
                    key={row.uniqueKey || `reg-${idx}`}
                    className="hover:bg-slate-50 dark:hover:bg-slate-800/40 transition-colors"
                  >
                    <td className="px-5 py-3">
                      <div className="flex items-center gap-2.5">
                        <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                          <MachineIcon type={row.type} className="h-4 w-4" />
                        </div>
                        <span className="text-sm font-medium text-slate-900 dark:text-slate-100">
                          {row.name || t('common.unnamed')}
                        </span>
                      </div>
                    </td>
                    <td className="px-5 py-3 text-xs text-slate-600 dark:text-slate-300">
                      {row.type || t('common.unknown')}
                    </td>
                    <td className="px-5 py-3 font-mono text-xs text-slate-600 dark:text-slate-300">
                      {row.chip || t('common.unknown')}
                    </td>
                    <td className="px-5 py-3 font-mono text-xs text-slate-600 dark:text-slate-300">
                      {row.uniqueKey || t('common.unknown')}
                    </td>
                    <td className="px-5 py-3 font-mono text-xs text-slate-500 dark:text-slate-400">
                      {connectionText || t('common.unknown')}
                    </td>
                    <td className="px-5 py-3 text-right">
                      <button
                        type="button"
                        disabled={!wsConnected || !row.uniqueKey || isBusy}
                        onClick={() => handleReconnect(row)}
                        className="btn-primary h-8 px-3 text-xs disabled:opacity-40 disabled:pointer-events-none"
                      >
                        {isBusy ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <Plug className="h-3.5 w-3.5" />
                        )}
                        <span>{isBusy ? t('registry.connecting') : t('registry.connect')}</span>
                      </button>
                    </td>
                  </tr>
                )
              })
            )}
          </tbody>
        </table>
      </div>
    </section>
  )
}
