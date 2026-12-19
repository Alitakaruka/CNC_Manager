import { useEffect, useMemo, useState } from 'react'
import {
  Check,
  Clock,
  FileCode2,
  FolderOpen,
  HardDrive,
  Loader2,
  RefreshCw,
  RotateCw,
  Search,
  Trash2,
  Upload,
  X,
} from 'lucide-react'
import toast from 'react-hot-toast'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import { formatDateTimeShort, formatFileSize } from '../api/normalizers'

const JOB_STATUS_BADGE = {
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

function getFileExtension(fileName) {
  const idx = String(fileName || '').lastIndexOf('.')
  if (idx <= 0 || idx === fileName.length - 1) return ''
  return fileName.slice(idx).toLowerCase()
}

export default function DeviceFilesPanel({
  machine,
  onGoToControls,
  onReprintStarted,
}) {
  const {
    wsConnected,
    deviceFilesByKey,
    filesLoadingByKey,
    fetchDeviceFiles,
    reprintStoredFile,
    removeStoredFile,
  } = useCnc()
  const { t, language } = useLocalization()

  const [query, setQuery] = useState('')
  const [confirmReprintName, setConfirmReprintName] = useState('')
  const [confirmDeleteName, setConfirmDeleteName] = useState('')
  const [busyAction, setBusyAction] = useState({ fileName: '', type: '' })

  const uniqueKey = machine?.uniqueKey || ''
  const files = useMemo(
    () => deviceFilesByKey[uniqueKey] || [],
    [deviceFilesByKey, uniqueKey]
  )
  const isLoading = Boolean(filesLoadingByKey[uniqueKey])
  const hasActiveTask = Boolean(machine?.isExecuting || machine?.isPaused)
  const reprintBlocked = !wsConnected || !machine?.isConnected || hasActiveTask

  useEffect(() => {
    if (!uniqueKey) return
    fetchDeviceFiles(uniqueKey)
  }, [uniqueKey, wsConnected, fetchDeviceFiles])

  const filteredFiles = useMemo(() => {
    const q = query.trim().toLowerCase()
    if (!q) return files
    return files.filter((f) => f.fileName.toLowerCase().includes(q))
  }, [files, query])

  const handleConfirmReprint = async (file) => {
    if (!uniqueKey || !file?.fileName) return
    setBusyAction({ fileName: file.fileName, type: 'reprint' })
    try {
      await reprintStoredFile(uniqueKey, file.fileName)
      toast.success(t('fileStorage.reprintStarted', { file: file.fileName }))
      setConfirmReprintName('')
      onReprintStarted?.()
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyAction({ fileName: '', type: '' })
    }
  }

  const handleConfirmDelete = async (file) => {
    if (!uniqueKey || !file?.fileName) return
    setBusyAction({ fileName: file.fileName, type: 'delete' })
    try {
      await removeStoredFile(uniqueKey, file.fileName)
      toast.success(t('fileStorage.deleted', { file: file.fileName }))
      setConfirmDeleteName('')
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setBusyAction({ fileName: '', type: '' })
    }
  }

  const getReprintDisabledTitle = () => {
    if (!wsConnected) return t('header.wsOffline')
    if (!machine?.isConnected) return t('fileStorage.needOnline')
    if (hasActiveTask) return t('fileStorage.machineBusy')
    return t('fileStorage.reprint')
  }

  return (
    <div className="space-y-4 p-5">
      {/* Header & Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <HardDrive className="h-4 w-4 text-primary-600 dark:text-primary-400" />
          <h4 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('fileStorage.title')}
          </h4>
          <span className="inline-flex items-center rounded-full bg-slate-100 px-2 py-0.5 font-mono text-xs font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
            {files.length}
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {files.length > 0 && (
            <div className="relative">
              <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-400" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t('fileStorage.searchPlaceholder')}
                className="h-8 w-44 sm:w-56 rounded-lg border border-slate-200 bg-slate-50 pl-8 pr-3 text-xs text-slate-800 placeholder-slate-400 focus:border-primary-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-800/60 dark:text-slate-100 dark:focus:bg-slate-900"
              />
            </div>
          )}

          <button
            type="button"
            onClick={() => fetchDeviceFiles(uniqueKey)}
            disabled={isLoading || !wsConnected}
            title={t('common.refresh')}
            className="btn-secondary h-8 px-2.5 text-xs disabled:opacity-40"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${isLoading ? 'animate-spin' : ''}`} />
            <span className="hidden sm:inline">{t('common.refresh')}</span>
          </button>

          {onGoToControls && (
            <button
              type="button"
              onClick={onGoToControls}
              className="btn-primary h-8 px-3 text-xs"
            >
              <Upload className="h-3.5 w-3.5" />
              <span>{t('fileStorage.uploadNew')}</span>
            </button>
          )}
        </div>
      </div>

      {/* File List */}
      {isLoading && files.length === 0 ? (
        <div className="flex items-center justify-center gap-2.5 rounded-xl border border-slate-200/80 bg-slate-50/50 py-12 text-xs text-slate-500 dark:border-slate-800 dark:bg-slate-800/20 dark:text-slate-400">
          <Loader2 className="h-4 w-4 animate-spin text-primary-500" />
          <span>{t('common.loading')}</span>
        </div>
      ) : files.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-300 bg-slate-50/60 px-6 py-10 text-center dark:border-slate-700 dark:bg-slate-800/25">
          <div className="mb-3 flex h-11 w-11 items-center justify-center rounded-2xl bg-slate-100 text-slate-400 dark:bg-slate-800">
            <FolderOpen className="h-5 w-5" />
          </div>
          <h5 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
            {t('fileStorage.emptyTitle')}
          </h5>
          <p className="mt-1 max-w-md text-xs text-slate-500 dark:text-slate-400">
            {t('fileStorage.emptySubtitle')}
          </p>
        </div>
      ) : filteredFiles.length === 0 ? (
        <div className="rounded-xl border border-slate-200/80 bg-slate-50/50 px-6 py-8 text-center text-xs text-slate-500 dark:border-slate-800 dark:bg-slate-800/20 dark:text-slate-400">
          {t('fileStorage.noSearchMatches')}
        </div>
      ) : (
        <div className="divide-y divide-slate-200/80 overflow-hidden rounded-xl border border-slate-200/80 bg-white dark:divide-slate-800 dark:border-slate-800 dark:bg-slate-900/60">
          {filteredFiles.map((file) => {
            const ext = getFileExtension(file.fileName)
            const isBusy = busyAction.fileName === file.fileName
            const isConfirmingReprint = confirmReprintName === file.fileName
            const isConfirmingDelete = confirmDeleteName === file.fileName
            const hasMeta =
              file.printCount > 0 || Boolean(file.lastPrintedAt) || file.size > 0

            return (
              <div
                key={file.fileName}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3 hover:bg-slate-50/80 dark:hover:bg-slate-800/40 transition-colors"
              >
                <div className="flex min-w-0 flex-1 items-center gap-3">
                  <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-primary-50 text-primary-600 dark:bg-primary-950/60 dark:text-primary-400">
                    <FileCode2 className="h-4 w-4" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span
                        className="truncate text-sm font-medium text-slate-900 dark:text-slate-100"
                        title={file.fileName}
                      >
                        {file.fileName}
                      </span>
                      {ext && (
                        <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[10px] font-semibold uppercase text-slate-500 dark:bg-slate-800 dark:text-slate-400">
                          {ext}
                        </span>
                      )}
                      {file.lastStatus && JOB_STATUS_BADGE[file.lastStatus] && (
                        <span
                          className={`inline-flex items-center rounded-full px-2 py-0.5 text-[10px] font-medium ring-1 ring-inset ${JOB_STATUS_BADGE[file.lastStatus]}`}
                        >
                          {t(`reports.status.${file.lastStatus}`)}
                        </span>
                      )}
                    </div>

                    {hasMeta && (
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-slate-500 dark:text-slate-400">
                        {file.printCount > 0 && (
                          <span className="inline-flex items-center gap-1 font-medium text-slate-600 dark:text-slate-300">
                            <RotateCw className="h-3 w-3 text-slate-400" />
                            {t('fileStorage.printedCount', { count: file.printCount })}
                          </span>
                        )}
                        {file.lastPrintedAt && (
                          <span className="inline-flex items-center gap-1 font-mono">
                            <Clock className="h-3 w-3 text-slate-400" />
                            {formatDateTimeShort(file.lastPrintedAt, language)}
                          </span>
                        )}
                        {file.size > 0 && (
                          <span className="font-mono">{formatFileSize(file.size)}</span>
                        )}
                      </div>
                    )}
                  </div>
                </div>

                {/* Actions */}
                <div className="flex shrink-0 items-center gap-1.5">
                  {isConfirmingReprint ? (
                    <div className="flex items-center gap-1 rounded-xl border border-emerald-200 bg-emerald-50 px-2 py-1 text-xs dark:border-emerald-900/60 dark:bg-emerald-950/40">
                      <span className="pr-1 font-medium text-emerald-700 dark:text-emerald-300">
                        {t('fileStorage.confirmReprint')}
                      </span>
                      <button
                        type="button"
                        disabled={reprintBlocked || isBusy}
                        onClick={() => handleConfirmReprint(file)}
                        title={t('fileStorage.reprint')}
                        className="rounded-lg bg-emerald-600 p-1 text-white hover:bg-emerald-700 disabled:opacity-40"
                      >
                        {isBusy && busyAction.type === 'reprint' ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <Check className="h-3.5 w-3.5" />
                        )}
                      </button>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => setConfirmReprintName('')}
                        title={t('common.cancel')}
                        className="rounded-lg p-1 text-slate-500 hover:bg-white/70 hover:text-slate-800 dark:text-slate-400 dark:hover:bg-slate-800"
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      disabled={reprintBlocked || isBusy}
                      onClick={() => {
                        setConfirmDeleteName('')
                        setConfirmReprintName(file.fileName)
                      }}
                      title={getReprintDisabledTitle()}
                      className="btn-success h-8 px-3 text-xs disabled:opacity-40 disabled:pointer-events-none"
                    >
                      <RotateCw className="h-3.5 w-3.5" />
                      <span>{t('fileStorage.reprint')}</span>
                    </button>
                  )}

                  {isConfirmingDelete ? (
                    <div className="flex items-center gap-1 rounded-xl border border-rose-200 bg-rose-50 px-1.5 py-1 dark:border-rose-900/60 dark:bg-rose-950/40">
                      <button
                        type="button"
                        disabled={!wsConnected || isBusy}
                        onClick={() => handleConfirmDelete(file)}
                        title={t('fileStorage.confirmDelete')}
                        className="p-1 text-rose-600 hover:text-rose-800 dark:text-rose-400 dark:hover:text-rose-200 disabled:opacity-40"
                      >
                        {isBusy && busyAction.type === 'delete' ? (
                          <Loader2 className="h-3.5 w-3.5 animate-spin" />
                        ) : (
                          <Check className="h-3.5 w-3.5" />
                        )}
                      </button>
                      <button
                        type="button"
                        disabled={isBusy}
                        onClick={() => setConfirmDeleteName('')}
                        title={t('common.cancel')}
                        className="p-1 text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200"
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      disabled={!wsConnected || isBusy}
                      onClick={() => {
                        setConfirmReprintName('')
                        setConfirmDeleteName(file.fileName)
                      }}
                      title={t('fileStorage.delete')}
                      className="flex h-8 w-8 items-center justify-center rounded-xl border border-slate-200 text-slate-400 hover:border-rose-200 hover:bg-rose-50 hover:text-rose-600 dark:border-slate-700 dark:hover:border-rose-900/60 dark:hover:bg-rose-950/40 dark:hover:text-rose-400 transition-colors disabled:opacity-40"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </div>
  )
}
