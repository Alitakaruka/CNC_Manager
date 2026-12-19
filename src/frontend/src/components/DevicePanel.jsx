import { useEffect, useRef, useState } from 'react'
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  BarChart3,
  Copy,
  Fan,
  Flame,
  FolderOpen,
  Gamepad2,
  Home,
  Loader2,
  Pause,
  Pencil,
  Play,
  Plug,
  PowerOff,
  RotateCcw,
  Send,
  Square,
  Thermometer,
  Unplug,
  Upload,
  WifiOff,
  X,
} from 'lucide-react'
import toast from 'react-hot-toast'
import { MachineIconBadge } from './MachineIcon'
import DeviceFilesPanel from './DeviceFilesPanel'
import DeviceReportPanel from './DeviceReportPanel'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'
import {
  buildHomeGcode,
  buildMoveGcode,
  connectMachine,
  disconnectMachine,
  executeTask,
  pauseTask,
  reconnectMachine,
  resumeTask,
  sendGcode,
  stopTask,
} from '../api/cncApi'
import {
  formatDuration,
  formatFileSize,
  formatProgress,
  getAcceptedTaskExtensions,
  getMachineStatus,
  isFdmMachine,
} from '../api/normalizers'

const JOG_STEPS = [0.1, 1, 10, 50]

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

export default function DevicePanel({
  machine,
  onClose,
  onEditDevice,
  onOpenReport,
}) {
  const {
    wsConnected,
    syncMachines,
    markMachineOffline,
    deviceFilesByKey,
    fetchDeviceFiles,
  } = useCnc()
  const { t } = useLocalization()

  const [panelTab, setPanelTab] = useState('controls')
  const fileInputRef = useRef(null)
  const [selectedFile, setSelectedFile] = useState(null)
  const [isUploading, setIsUploading] = useState(false)
  const [taskAction, setTaskAction] = useState(null)
  const [connAction, setConnAction] = useState(null)

  const [stepMm, setStepMm] = useState(10)
  const [gcodeInput, setGcodeInput] = useState('')
  const [history, setHistory] = useState([])
  const [historyIdx, setHistoryIdx] = useState(-1)
  const [isSending, setIsSending] = useState(false)

  const uniqueKey = machine?.uniqueKey || ''
  const storedFilesCount = (deviceFilesByKey[uniqueKey] || []).length

  useEffect(() => {
    if (!uniqueKey) return
    fetchDeviceFiles(uniqueKey)
  }, [uniqueKey, fetchDeviceFiles])

  if (!machine) return null

  const status = getMachineStatus(machine)
  const showThermal = isFdmMachine(machine)
  const acceptedExts = getAcceptedTaskExtensions(machine)
  const wsDisabled = !wsConnected
  const controlsDisabled = wsDisabled || !machine.isConnected
  const hasActiveTask = machine.isExecuting || machine.isPaused
  const showJobProgress =
    hasActiveTask || (machine.isConnected && !machine.isStopped && machine.progress > 0)

  const handleCopyKey = async () => {
    try {
      await navigator.clipboard.writeText(machine.uniqueKey)
      toast.success(t('common.copied'))
    } catch {
      // clipboard API may be unavailable on non-HTTPS LAN
    }
  }

  const handleConnect = async () => {
    setConnAction('connect')
    try {
      await connectMachine(machine.uniqueKey)
      syncMachines()
      toast.success(t('device.connected'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setConnAction(null)
    }
  }

  const handleReconnect = async () => {
    setConnAction('reconnect')
    try {
      await reconnectMachine(machine.uniqueKey)
      syncMachines()
      toast.success(t('device.reconnected'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setConnAction(null)
    }
  }

  const handleDisconnect = async () => {
    setConnAction('disconnect')
    try {
      await disconnectMachine(machine.uniqueKey)
      markMachineOffline(machine.uniqueKey, machine.name)
      toast.success(t('device.disconnected'))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setConnAction(null)
    }
  }

  const handleFileChange = (e) => {
    const file = e.target.files?.[0] || null
    setSelectedFile(file)
  }

  const clearSelectedFile = () => {
    setSelectedFile(null)
    if (fileInputRef.current) fileInputRef.current.value = ''
  }

  const handleStartTask = async () => {
    if (!selectedFile) {
      toast.error(t('device.job.fileRequired'))
      return
    }
    setIsUploading(true)
    try {
      await executeTask(machine.uniqueKey, selectedFile)
      syncMachines()
      fetchDeviceFiles(machine.uniqueKey)
      toast.success(t('device.job.started'))
      clearSelectedFile()
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setIsUploading(false)
    }
  }

  const handleTaskAction = async (action, apiFn, successKey) => {
    setTaskAction(action)
    try {
      await apiFn(machine.uniqueKey)
      syncMachines()
      toast.success(t(successKey))
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
    } finally {
      setTaskAction(null)
    }
  }

  const handlePauseTask = () =>
    handleTaskAction('pause', pauseTask, 'device.job.paused')

  const handleResumeTask = () =>
    handleTaskAction('resume', resumeTask, 'device.job.resumed')

  const handleStopTask = () =>
    handleTaskAction('stop', stopTask, 'device.job.stopped')

  const runCommand = async (cmd, successKey = 'device.controls.commandSent') => {
    setIsSending(true)
    try {
      await sendGcode(machine.uniqueKey, cmd)
      toast.success(t(successKey))
      return true
    } catch (err) {
      toast.error(`${t('common.error')}: ${err.message}`)
      return false
    } finally {
      setIsSending(false)
    }
  }

  const handleJog = (axis, direction) => {
    const gcode = buildMoveGcode(axis, stepMm, direction)
    runCommand(gcode, 'device.controls.moved')
  }

  const handleSendCustomGcode = async (e) => {
    e.preventDefault()
    const cmd = gcodeInput.trim()
    if (!cmd) return
    const ok = await runCommand(cmd)
    if (ok) {
      setHistory((prev) => [cmd, ...prev.slice(0, 29)])
      setHistoryIdx(-1)
      setGcodeInput('')
    }
  }

  const handleGcodeKeyDown = (e) => {
    if (e.key === 'ArrowUp' && history.length > 0) {
      e.preventDefault()
      const next = Math.min(historyIdx + 1, history.length - 1)
      setHistoryIdx(next)
      setGcodeInput(history[next])
    } else if (e.key === 'ArrowDown') {
      e.preventDefault()
      const next = historyIdx - 1
      if (next < 0) {
        setHistoryIdx(-1)
        setGcodeInput('')
      } else {
        setHistoryIdx(next)
        setGcodeInput(history[next])
      }
    }
  }

  return (
    <section className="panel overflow-hidden animate-slide-up">
      {/* Device Header */}
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-200 px-5 py-4 dark:border-slate-800">
        <div className="flex items-center gap-3 min-w-0">
          <MachineIconBadge machine={machine} size="lg" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <h3 className="truncate text-base font-semibold text-slate-900 dark:text-slate-100">
                {machine.name || t('common.unnamed')}
              </h3>
              <span className="rounded-md bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-600 dark:bg-slate-800 dark:text-slate-300">
                {machine.type || t('common.unknown')}
              </span>
              <span
                className={`inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium ring-1 ring-inset ${STATUS_STYLES[status]}`}
              >
                <span className={`h-1.5 w-1.5 rounded-full ${DOT_STYLES[status]}`} />
                {t(`machines.status.${status}`)}
              </span>
            </div>
            <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-slate-500 dark:text-slate-400">
              <button
                type="button"
                onClick={handleCopyKey}
                title={t('device.copyKey')}
                className="inline-flex items-center gap-1 font-mono hover:text-primary-600 dark:hover:text-primary-400 transition-colors"
              >
                <span>{machine.uniqueKey}</span>
                <Copy className="h-3 w-3" />
              </button>
              {machine.firmware && (
                <>
                  <span>·</span>
                  <span className="font-mono">{machine.firmware}</span>
                </>
              )}
              {machine.connection && (
                <>
                  <span>·</span>
                  <span className="font-mono">{machine.connection}</span>
                </>
              )}
            </div>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!machine.isConnected ? (
            <button
              type="button"
              onClick={handleConnect}
              disabled={wsDisabled || Boolean(connAction)}
              className="btn-primary h-8 px-3 text-xs disabled:opacity-40"
            >
              {connAction === 'connect' ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Plug className="h-3.5 w-3.5" />
              )}
              <span>
                {connAction === 'connect'
                  ? t('device.connecting')
                  : t('device.connect')}
              </span>
            </button>
          ) : (
            <>
              <button
                type="button"
                onClick={handleReconnect}
                disabled={wsDisabled || Boolean(connAction)}
                className="btn-secondary h-8 px-3 text-xs disabled:opacity-40"
              >
                {connAction === 'reconnect' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <RotateCcw className="h-3.5 w-3.5" />
                )}
                <span>
                  {connAction === 'reconnect'
                    ? t('device.reconnecting')
                    : t('device.reconnect')}
                </span>
              </button>

              <button
                type="button"
                onClick={handleDisconnect}
                disabled={wsDisabled || Boolean(connAction)}
                className="btn-danger h-8 px-3 text-xs disabled:opacity-40"
              >
                {connAction === 'disconnect' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Unplug className="h-3.5 w-3.5" />
                )}
                <span>
                  {connAction === 'disconnect'
                    ? t('device.disconnecting')
                    : t('device.disconnect')}
                </span>
              </button>
            </>
          )}

          {onEditDevice && (
            <button
              type="button"
              onClick={() => onEditDevice(machine)}
              title={t('settingsPage.edit')}
              className="btn-secondary h-8 px-2.5 text-xs"
            >
              <Pencil className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">{t('device.settings')}</span>
            </button>
          )}

          <button
            type="button"
            onClick={onClose}
            aria-label={t('common.close')}
            className="p-1.5 rounded-lg text-slate-400 hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-slate-800 dark:hover:text-slate-200 transition-colors"
          >
            <X className="h-4 w-4" />
          </button>
        </div>
      </div>

      {/* Offline Banner */}
      {!machine.isConnected && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 bg-slate-50/90 px-5 py-2.5 text-xs text-slate-600 dark:border-slate-800 dark:bg-slate-800/40 dark:text-slate-300">
          <div className="flex items-center gap-2">
            <WifiOff className="h-3.5 w-3.5 text-slate-400" />
            <span>{t('device.offlineHint')}</span>
          </div>
          <button
            type="button"
            onClick={handleConnect}
            disabled={wsDisabled || Boolean(connAction)}
            className="font-medium text-primary-600 hover:text-primary-700 dark:text-primary-400 dark:hover:text-primary-300 disabled:opacity-40"
          >
            {connAction === 'connect' ? t('device.connecting') : t('device.connectNow')}
          </button>
        </div>
      )}

      {/* Inner Device Tabs */}
      <div className="flex items-center gap-1 border-b border-slate-200 bg-slate-50/60 px-5 pt-2 dark:border-slate-800 dark:bg-slate-900/50">
        {[
          { id: 'controls', label: t('device.tabs.controls'), icon: Gamepad2 },
          {
            id: 'files',
            label: t('device.tabs.files'),
            icon: FolderOpen,
            badge: storedFilesCount,
          },
          { id: 'report', label: t('device.tabs.report'), icon: BarChart3 },
        ].map((tab) => {
          const TabIcon = tab.icon
          const active = panelTab === tab.id
          return (
            <button
              key={tab.id}
              type="button"
              onClick={() => setPanelTab(tab.id)}
              className={`inline-flex items-center gap-1.5 border-b-2 px-3 py-2 text-xs font-medium transition-colors ${
                active
                  ? 'border-primary-600 text-primary-700 dark:border-primary-400 dark:text-primary-300'
                  : 'border-transparent text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
              }`}
            >
              <TabIcon className="h-3.5 w-3.5" />
              <span>{tab.label}</span>
              {tab.badge !== undefined && tab.badge > 0 && (
                <span className="rounded-full bg-slate-200/80 px-1.5 py-0.2 font-mono text-[10px] font-semibold text-slate-700 dark:bg-slate-800 dark:text-slate-300">
                  {tab.badge}
                </span>
              )}
            </button>
          )
        })}
      </div>

      {/* Tab Body */}
      {panelTab === 'files' ? (
        <DeviceFilesPanel
          machine={machine}
          onGoToControls={() => setPanelTab('controls')}
          onReprintStarted={() => setPanelTab('controls')}
        />
      ) : panelTab === 'report' ? (
        <DeviceReportPanel
          machine={machine}
          onOpenFullReport={onOpenReport}
          onReprintStarted={() => setPanelTab('controls')}
        />
      ) : (
        <div className="grid grid-cols-1 gap-5 p-5 xl:grid-cols-2">
        {/* Left: Telemetry + Job */}
        <div className="space-y-5">
          {/* Coordinates & Dimensions */}
          <div className="subpanel space-y-3">
            <div className="flex items-center justify-between">
              <h4 className="section-label">{t('device.coordinates')}</h4>
              <span className="font-mono text-xs text-slate-500 dark:text-slate-400">
                {t('device.dimensions')}: {machine.dimensions.width} ×{' '}
                {machine.dimensions.length} × {machine.dimensions.height} mm
              </span>
            </div>
            <div className="grid grid-cols-3 gap-2.5">
              {(['x', 'y', 'z']).map((axis) => (
                <div
                  key={axis}
                  className="rounded-lg border border-slate-200 bg-white px-3 py-2 dark:border-slate-700/80 dark:bg-slate-900"
                >
                  <div className="text-[11px] font-semibold uppercase text-slate-400">
                    {axis}
                  </div>
                  <div className="font-mono text-base font-semibold text-slate-900 dark:text-slate-100">
                    {machine.position[axis].toFixed(2)}
                  </div>
                </div>
              ))}
            </div>
          </div>

          {/* Thermal & Fans (FDM / 3D Printers) */}
          {showThermal && (
            <div className="subpanel space-y-3">
              <h4 className="section-label">{t('device.thermal')}</h4>
              <div className="grid grid-cols-2 gap-2.5">
                <div className="rounded-lg border border-orange-200/80 bg-orange-50/70 px-3.5 py-2.5 dark:border-orange-900/50 dark:bg-orange-950/30">
                  <div className="flex items-center gap-1.5 text-xs font-medium text-orange-700 dark:text-orange-300">
                    <Thermometer className="h-3.5 w-3.5" />
                    <span>{t('device.nozzle')}</span>
                  </div>
                  <div className="mt-1 font-mono text-lg font-bold text-orange-950 dark:text-orange-100">
                    {machine.extras?.nozzleTemp?.text ?? '0 / 0'}°C
                  </div>
                </div>

                <div className="rounded-lg border border-sky-200/80 bg-sky-50/70 px-3.5 py-2.5 dark:border-sky-900/50 dark:bg-sky-950/30">
                  <div className="flex items-center gap-1.5 text-xs font-medium text-sky-700 dark:text-sky-300">
                    <Flame className="h-3.5 w-3.5" />
                    <span>{t('device.bed')}</span>
                  </div>
                  <div className="mt-1 font-mono text-lg font-bold text-sky-950 dark:text-sky-100">
                    {machine.extras?.bedTemp?.text ?? '0 / 0'}°C
                  </div>
                </div>
              </div>

              {machine.extras?.fans?.length > 0 && (
                <div className="grid grid-cols-2 sm:grid-cols-3 gap-2 pt-1">
                  {machine.extras.fans.map((fan) => (
                    <div
                      key={fan.id}
                      className="rounded-lg border border-slate-200 bg-white px-3 py-2 dark:border-slate-700/80 dark:bg-slate-900"
                    >
                      <div className="flex items-center justify-between text-xs text-slate-600 dark:text-slate-300">
                        <span className="flex items-center gap-1.5 truncate">
                          <Fan
                            className={`h-3.5 w-3.5 text-emerald-500 ${
                              fan.speed > 0 ? 'animate-spin' : ''
                            }`}
                            style={
                              fan.speed > 0
                                ? { animationDuration: `${Math.max(0.6, 2.5 - fan.speed * 0.02)}s` }
                                : undefined
                            }
                          />
                          {fan.label}
                        </span>
                        <span className="font-mono font-semibold">{fan.speed}%</span>
                      </div>
                      <div className="mt-1.5 h-1 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-700">
                        <div
                          className="h-full rounded-full bg-emerald-500 transition-all"
                          style={{ width: `${fan.speed}%` }}
                        />
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Job Execution */}
          <div className="subpanel space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h4 className="section-label">{t('device.job.title')}</h4>
              <div className="flex items-center gap-2">
                {showJobProgress && (
                  <span
                    className={`font-mono text-xs font-semibold ${
                      machine.isPaused
                        ? 'text-sky-600 dark:text-sky-400'
                        : 'text-amber-600 dark:text-amber-400'
                    }`}
                  >
                    {formatProgress(machine.progress)}
                    {machine.timeRemaining > 0
                      ? ` · ${t('device.job.remaining')} ${formatDuration(machine.timeRemaining)}`
                      : ''}
                  </span>
                )}
                <button
                  type="button"
                  onClick={() => setPanelTab('files')}
                  className="inline-flex items-center gap-1 rounded-lg bg-white px-2 py-1 text-[11px] font-medium text-primary-600 ring-1 ring-inset ring-slate-200 hover:bg-primary-50 hover:ring-primary-300 dark:bg-slate-900 dark:text-primary-400 dark:ring-slate-700 dark:hover:bg-primary-950/40 transition-colors"
                >
                  <FolderOpen className="h-3 w-3" />
                  <span>
                    {storedFilesCount > 0
                      ? t('device.job.printedFilesCount', { count: storedFilesCount })
                      : t('device.job.openFiles')}
                  </span>
                </button>
              </div>
            </div>

            {showJobProgress && (
              <div className="h-2 w-full overflow-hidden rounded-full bg-slate-200 dark:bg-slate-700">
                <div
                  className={`h-full rounded-full transition-[width] duration-150 ${
                    machine.isPaused ? 'bg-sky-500' : 'bg-amber-500'
                  }`}
                  style={{ width: `${machine.progress}%` }}
                />
              </div>
            )}

            <input
              ref={fileInputRef}
              id={`task-file-${machine.uniqueKey}`}
              type="file"
              accept={acceptedExts}
              onChange={handleFileChange}
              disabled={
                controlsDisabled || hasActiveTask || isUploading || Boolean(taskAction)
              }
              className="hidden"
            />

            <div className="flex items-center gap-2">
              <label
                htmlFor={`task-file-${machine.uniqueKey}`}
                className={`flex flex-1 cursor-pointer items-center gap-2.5 rounded-xl border border-dashed border-slate-300 bg-white px-3.5 py-2.5 text-xs transition-colors hover:border-primary-400 hover:bg-primary-50/40 dark:border-slate-700 dark:bg-slate-900 dark:hover:border-primary-500 ${
                  controlsDisabled || hasActiveTask || isUploading || Boolean(taskAction)
                    ? 'pointer-events-none opacity-50'
                    : ''
                }`}
              >
                <Upload className="h-4 w-4 shrink-0 text-slate-400" />
                <div className="min-w-0 flex-1">
                  <div className="truncate font-medium text-slate-700 dark:text-slate-200">
                    {selectedFile ? selectedFile.name : t('device.job.selectFile')}
                  </div>
                  <div className="text-[11px] text-slate-400">
                    {selectedFile
                      ? formatFileSize(selectedFile.size)
                      : t('device.job.dropHint', { formats: acceptedExts })}
                  </div>
                </div>
              </label>

              {selectedFile && (
                <button
                  type="button"
                  onClick={clearSelectedFile}
                  aria-label={t('common.clear')}
                  className="p-2 rounded-lg text-slate-400 hover:bg-slate-200/70 hover:text-slate-700 dark:hover:bg-slate-800"
                >
                  <X className="h-4 w-4" />
                </button>
              )}
            </div>

            <button
              type="button"
              onClick={handleStartTask}
              disabled={
                controlsDisabled ||
                hasActiveTask ||
                !selectedFile ||
                isUploading ||
                Boolean(taskAction)
              }
              className="btn-success w-full justify-center py-2 text-xs font-semibold disabled:opacity-40 disabled:pointer-events-none"
            >
              {isUploading ? (
                <>
                  <Loader2 className="h-4 w-4 animate-spin" />
                  <span>{t('device.job.uploading')}</span>
                </>
              ) : (
                <>
                  <Play className="h-4 w-4" />
                  <span>{t('device.job.start')}</span>
                </>
              )}
            </button>

            <div className="grid grid-cols-3 gap-2">
              <button
                type="button"
                onClick={handlePauseTask}
                disabled={
                  controlsDisabled ||
                  !machine.isExecuting ||
                  isUploading ||
                  Boolean(taskAction)
                }
                className="btn-warning justify-center py-2 text-xs font-semibold disabled:opacity-40 disabled:pointer-events-none"
              >
                {taskAction === 'pause' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Pause className="h-3.5 w-3.5" />
                )}
                <span>{t('device.job.pause')}</span>
              </button>

              <button
                type="button"
                onClick={handleResumeTask}
                disabled={
                  controlsDisabled ||
                  !machine.isPaused ||
                  isUploading ||
                  Boolean(taskAction)
                }
                className="btn-primary justify-center py-2 text-xs font-semibold disabled:opacity-40 disabled:pointer-events-none"
              >
                {taskAction === 'resume' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Play className="h-3.5 w-3.5" />
                )}
                <span>{t('device.job.resume')}</span>
              </button>

              <button
                type="button"
                onClick={handleStopTask}
                disabled={
                  controlsDisabled ||
                  !hasActiveTask ||
                  isUploading ||
                  Boolean(taskAction)
                }
                className="btn-danger justify-center py-2 text-xs font-semibold disabled:opacity-40 disabled:pointer-events-none"
              >
                {taskAction === 'stop' ? (
                  <Loader2 className="h-3.5 w-3.5 animate-spin" />
                ) : (
                  <Square className="h-3.5 w-3.5" />
                )}
                <span>{t('device.job.stop')}</span>
              </button>
            </div>
          </div>
        </div>

        {/* Right: Jog Pad + Quick Commands + G-code */}
        <div className="subpanel flex flex-col justify-between gap-4">
          <div className="space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <h4 className="section-label">{t('device.controls.title')}</h4>
              {/* Step selector */}
              <div className="flex items-center gap-1 rounded-lg bg-slate-200/70 p-0.5 dark:bg-slate-800">
                {JOG_STEPS.map((val) => (
                  <button
                    key={val}
                    type="button"
                    onClick={() => setStepMm(val)}
                    className={`rounded-md px-2 py-0.5 font-mono text-[11px] font-medium transition-all ${
                      stepMm === val
                        ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-900 dark:text-slate-100'
                        : 'text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200'
                    }`}
                  >
                    {val}
                  </button>
                ))}
              </div>
            </div>

            {/* XY + Z Jog Pad */}
            <div className="flex items-center justify-center gap-5 py-1">
              {/* XY Cross */}
              <div className="grid grid-cols-3 gap-1.5">
                <div />
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('Y', 1)}
                  className="jog-btn"
                  title={`Y+${stepMm}`}
                >
                  <ArrowUp className="h-4 w-4" />
                  <span className="text-[10px]">Y+</span>
                </button>
                <div />

                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('X', -1)}
                  className="jog-btn"
                  title={`X-${stepMm}`}
                >
                  <ArrowLeft className="h-4 w-4" />
                  <span className="text-[10px]">X-</span>
                </button>
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => runCommand(buildHomeGcode('X Y'))}
                  className="jog-btn text-primary-600 dark:text-primary-400"
                  title="Home XY"
                >
                  <Home className="h-4 w-4" />
                  <span className="text-[10px]">{t('device.controls.homeXY')}</span>
                </button>
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('X', 1)}
                  className="jog-btn"
                  title={`X+${stepMm}`}
                >
                  <ArrowRight className="h-4 w-4" />
                  <span className="text-[10px]">X+</span>
                </button>

                <div />
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('Y', -1)}
                  className="jog-btn"
                  title={`Y-${stepMm}`}
                >
                  <ArrowDown className="h-4 w-4" />
                  <span className="text-[10px]">Y-</span>
                </button>
                <div />
              </div>

              {/* Z Column */}
              <div className="flex flex-col gap-1.5">
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('Z', 1)}
                  className="jog-btn"
                  title={`Z+${stepMm}`}
                >
                  <ArrowUp className="h-4 w-4" />
                  <span className="text-[10px]">Z+</span>
                </button>
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => runCommand(buildHomeGcode('Z'))}
                  className="jog-btn text-primary-600 dark:text-primary-400"
                  title="Home Z"
                >
                  <Home className="h-4 w-4" />
                  <span className="text-[10px]">{t('device.controls.homeZ')}</span>
                </button>
                <button
                  type="button"
                  disabled={controlsDisabled || isSending}
                  onClick={() => handleJog('Z', -1)}
                  className="jog-btn"
                  title={`Z-${stepMm}`}
                >
                  <ArrowDown className="h-4 w-4" />
                  <span className="text-[10px]">Z-</span>
                </button>
              </div>
            </div>

            {/* Quick Actions */}
            <div className="grid grid-cols-2 gap-2">
              <button
                type="button"
                disabled={controlsDisabled || isSending}
                onClick={() => runCommand(buildHomeGcode())}
                className="btn-secondary justify-center py-2 text-xs disabled:opacity-40"
              >
                <Home className="h-3.5 w-3.5" />
                <span>{t('device.controls.homeAll')}</span>
              </button>
              <button
                type="button"
                disabled={controlsDisabled || isSending}
                onClick={() => runCommand('M18')}
                className="btn-secondary justify-center py-2 text-xs text-rose-600 hover:bg-rose-50 hover:border-rose-200 dark:text-rose-400 dark:hover:bg-rose-950/40 disabled:opacity-40"
              >
                <PowerOff className="h-3.5 w-3.5" />
                <span>{t('device.controls.disableMotors')}</span>
              </button>
            </div>
          </div>

          {/* Custom G-code Form */}
          <form onSubmit={handleSendCustomGcode} className="flex items-center gap-2 pt-2 border-t border-slate-200 dark:border-slate-700/80">
            <input
              type="text"
              value={gcodeInput}
              onChange={(e) => setGcodeInput(e.target.value)}
              onKeyDown={handleGcodeKeyDown}
              placeholder={t('device.controls.gcodePlaceholder')}
              disabled={controlsDisabled || isSending}
              className="input-field h-9 font-mono text-xs"
            />
            <button
              type="submit"
              disabled={controlsDisabled || !gcodeInput.trim() || isSending}
              className="btn-primary h-9 shrink-0 px-3 text-xs disabled:opacity-40 disabled:pointer-events-none"
            >
              {isSending ? (
                <Loader2 className="h-3.5 w-3.5 animate-spin" />
              ) : (
                <Send className="h-3.5 w-3.5" />
              )}
              <span className="hidden sm:inline">{t('device.controls.send')}</span>
            </button>
          </form>
        </div>
      </div>
      )}
    </section>
  )
}
