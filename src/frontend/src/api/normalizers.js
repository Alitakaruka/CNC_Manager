let logSeq = 0

export function safeParseObject(value) {
  if (!value) return null
  if (typeof value === 'string') {
    try {
      const parsed = JSON.parse(value)
      return parsed && typeof parsed === 'object' ? parsed : null
    } catch {
      return null
    }
  }
  return typeof value === 'object' ? value : null
}

function toNumber(value, fallback = 0) {
  const num = typeof value === 'number' ? value : Number(value)
  return Number.isFinite(num) ? num : fallback
}

/**
 * Parse FDM temperature string formatted by Go backend as "cur / target"
 * (e.g. "205 / 210") or a raw number.
 */
export function parseTempPair(raw) {
  if (raw == null || raw === '') return null
  if (typeof raw === 'number') {
    return { current: raw, target: 0, text: `${raw}` }
  }
  const str = String(raw).trim()
  if (!str) return null
  const parts = str.split('/').map((p) => p.trim())
  if (parts.length === 2) {
    const current = toNumber(parts[0], 0)
    const target = toNumber(parts[1], 0)
    return { current, target, text: `${current} / ${target}` }
  }
  const val = toNumber(str, 0)
  return { current: val, target: 0, text: str }
}

function normalizeFans(rawFans) {
  if (!rawFans) return []

  const toPercent = (val) => {
    const num = toNumber(val, 0)
    if (num <= 0) return 0
    if (num <= 100) return Math.round(num)
    return Math.min(100, Math.round((num / 255) * 100))
  }

  if (Array.isArray(rawFans)) {
    return rawFans.map((val, idx) => ({
      id: String(idx),
      label: `Fan ${idx + 1}`,
      speed: toPercent(typeof val === 'object' ? (val?.speed ?? val?.Speed) : val),
    }))
  }

  if (typeof rawFans === 'object') {
    return Object.entries(rawFans)
      .sort(([a], [b]) => Number(a) - Number(b))
      .map(([key, val]) => ({
        id: key,
        label: `Fan ${key}`,
        speed: toPercent(typeof val === 'object' ? (val?.speed ?? val?.Speed) : val),
      }))
  }

  return []
}

function normalizeExtras(rawExtras) {
  const obj = safeParseObject(rawExtras)
  if (!obj) return null

  const nozzleTemp = parseTempPair(obj.nozzleTemp ?? obj.NozzleTemp)
  const bedTemp = parseTempPair(obj.bedTemp ?? obj.BedTemp)
  const fans = normalizeFans(obj.fans ?? obj.Fans)

  if (!nozzleTemp && !bedTemp && fans.length === 0) return null

  return {
    nozzleTemp,
    bedTemp,
    fans,
  }
}

function inferFirmwareFromFlags(flags) {
  if (flags.IsMarlin ?? flags.isMarlin) return 'Marlin'
  if (flags.IsKlipper ?? flags.isKlipper) return 'Klipper'
  if (flags.IsAliPri ?? flags.IsAlipri ?? flags.isAliPri) return 'AliPri'
  return ''
}

export function inferConnectionMethod(connectionStr) {
  const upper = String(connectionStr || '').trim().toUpperCase()
  if (
    upper.startsWith('COM') ||
    upper.startsWith('/DEV/TTY') ||
    upper.startsWith('/DEV/SERIAL/')
  ) {
    return 'COM'
  }
  return 'IP'
}

/**
 * Normalize a single CNC_DTO received from Go backend.
 * Handles both raw objects and JSON-encoded strings (from CNCManager.GetJson).
 */
export function normalizeMachine(rawInput) {
  const raw = safeParseObject(rawInput)
  if (!raw || Array.isArray(raw)) return null

  const dto = raw.DTO && typeof raw.DTO === 'object' ? { ...raw.DTO, ...raw } : raw
  const uniqueKey = String(dto.uniqueKey || dto.UniqueKey || '').trim()
  if (!uniqueKey) return null

  const flags = dto.Flags || dto.flags || {}
  const pos = dto.position || dto.Position || {}
  const imm = dto.immutable || dto.Immutable || {}
  const lightObj = dto.light || dto.Light || {}

  const rawProgress = dto.progress ?? dto.Progress ?? 0
  const progress = Math.min(100, Math.max(0, toNumber(rawProgress, 0)))

  const isConnected = Boolean(flags.Connected ?? flags.connected ?? dto.isWorking)
  const isStopped = Boolean(
    flags.IsStoppedTask ?? flags.isStoppedTask ?? flags.IsStopedTask
  )
  const explicitExecuting = Boolean(
    flags.IsExecutingTask ||
      flags.ExecutingTask ||
      flags.isExecutingTask ||
      dto.executingTask
  )
  const isPaused = Boolean(isConnected && (flags.Pause ?? flags.pause))
  const isExecuting = Boolean(
    isConnected &&
      !isPaused &&
      (explicitExecuting || (!isStopped && progress > 0 && progress < 100))
  )

  const connection = String(
    dto.connectionString ||
      dto.ConnectionString ||
      dto.typeOfConnection ||
      dto.TypeOfConnection ||
      dto.connectionData ||
      dto.ConnectionData ||
      ''
  ).trim()

  const connectionMethod =
    String(dto.connectionMethod || dto.ConnectionMethod || '').trim() ||
    inferConnectionMethod(connection)

  const firmware =
    String(dto.firmware || dto.Firmware || dto.Device_Chip_Name || '').trim() ||
    inferFirmwareFromFlags(flags)

  return {
    uniqueKey,
    name: String(dto.CNCName || dto.customName || dto.TARGET_MACHINE_NAME || '').trim(),
    type: String(dto.CncType || dto.printerType || dto.MACHINE_TYPE || '').trim(),
    firmware,
    connection,
    connectionMethod,
    isConnected,
    isExecuting,
    isPaused,
    isStopped,
    progress,
    timeRemaining: Math.max(0, toNumber(dto.timeRemaining ?? dto.TimeRemaining, 0)),
    fileStorage: Boolean(dto.fileStorage ?? dto.FileStorage),
    storageFilesFMT: String(dto.storageFilesFMT ?? dto.StorageFilesFMT ?? '').trim(),
    position: {
      x: toNumber(pos.X ?? pos.x, 0),
      y: toNumber(pos.Y ?? pos.y, 0),
      z: toNumber(pos.Z ?? pos.z, 0),
    },
    dimensions: {
      width: toNumber(imm.width ?? imm.Width, 0),
      length: toNumber(imm.length ?? imm.Length, 0),
      height: toNumber(imm.height ?? imm.Height, 0),
    },
    light: {
      hasLight: Boolean(lightObj.hasLight ?? lightObj.HasLight),
      rgbLight: Boolean(lightObj.rgbLight ?? lightObj.RgbLight),
    },
    flags: {
      isAliPri: Boolean(flags.IsAliPri ?? flags.IsAlipri ?? flags.isAliPri),
      isKlipper: Boolean(flags.IsKlipper ?? flags.isKlipper),
      isMarlin: Boolean(flags.IsMarlin ?? flags.isMarlin),
    },
    extras: normalizeExtras(dto.Extras ?? dto.extras),
  }
}

/**
 * Apply incoming WebSocket "printers" payload:
 * - Array (from GetMachines / UpdateTable, elements may be JSON strings): replaces list
 * - Single object (from UpdateCNCData): upserts into list by uniqueKey
 */
export function applyPrintersPayload(prev, payload) {
  let resolved = payload
  if (typeof resolved === 'string') {
    resolved = safeParseObject(resolved)
    if (!resolved) return prev
  }

  if (Array.isArray(resolved)) {
    return resolved.map(normalizeMachine).filter(Boolean)
  }

  const single = normalizeMachine(resolved)
  if (!single) return prev

  const idx = prev.findIndex((m) => m.uniqueKey === single.uniqueKey)
  if (idx === -1) return [...prev, single]

  const next = [...prev]
  next[idx] = single
  return next
}

/**
 * Normalize Go WEB_Socket_LOG payload:
 * { id: uint32, timestamp: uint32 (Unix seconds), level: string, message: "MachineName:text" }
 */
export function normalizeLogEntry(raw) {
  if (!raw || typeof raw !== 'object') return null

  const rawTs = toNumber(raw.timestamp, 0)
  const timestamp =
    rawTs > 0 ? new Date(rawTs < 1e12 ? rawTs * 1000 : rawTs) : new Date()

  const fullMessage = String(raw.message || '').trim()
  let source = String(raw.printer || raw.source || '').trim()
  let message = fullMessage

  // Go CNCCore.WriteLog prefixes logs as "<CNCName>:<Message>"
  if (!source) {
    const colonIdx = fullMessage.indexOf(':')
    if (colonIdx > 0 && colonIdx < 40) {
      source = fullMessage.slice(0, colonIdx).trim()
      message = fullMessage.slice(colonIdx + 1).trim() || fullMessage
    } else {
      source = 'System'
    }
  }

  const levelRaw = String(raw.level || 'info').toLowerCase()
  const level = ['error', 'warning', 'success', 'info'].includes(levelRaw)
    ? levelRaw
    : 'info'

  return {
    uid: `${raw.id ?? 'log'}-${timestamp.getTime()}-${++logSeq}`,
    id: raw.id ?? logSeq,
    timestamp,
    level,
    source,
    message,
  }
}

export function getMachineStatus(machine) {
  if (!machine || !machine.isConnected) return 'offline'
  if (machine.isPaused) return 'paused'
  if (machine.isExecuting) return 'printing'
  return 'online'
}

export function formatProgress(value) {
  const num = Math.min(100, Math.max(0, toNumber(value, 0)))
  if (num === 0 || num === 100 || Number.isInteger(num)) {
    return `${Math.round(num)}%`
  }
  return `${num.toFixed(1)}%`
}

export function formatDuration(seconds, labels = { h: 'h', m: 'm' }) {
  const sec = toNumber(seconds, 0)
  if (sec <= 0) return '—'
  const hours = Math.floor(sec / 3600)
  const minutes = Math.floor((sec % 3600) / 60)
  if (hours > 0) return `${hours}${labels.h} ${minutes}${labels.m}`
  return `${Math.max(1, minutes)}${labels.m}`
}

export function isFdmMachine(machine) {
  if (!machine) return false
  if (machine.extras) return true
  const t = machine.type.toUpperCase()
  return t.includes('FDM') || t.includes('3D PRINTER')
}

export function getAcceptedTaskExtensions(machine) {
  if (!machine) return '.gcode,.gco,.nc'
  if (machine.storageFilesFMT) return machine.storageFilesFMT
  const t = machine.type.toUpperCase()
  if (t.includes('SLS') || t.includes('SLA')) return '.sl1s,.zip'
  return '.gcode,.gco,.nc'
}

export function formatFileSize(bytes) {
  const num = toNumber(bytes, 0)
  if (num <= 0) return '—'
  if (num < 1024) return `${Math.round(num)} B`
  if (num < 1024 * 1024) return `${(num / 1024).toFixed(1)} KB`
  return `${(num / (1024 * 1024)).toFixed(2)} MB`
}

export const REPORT_STATUSES = [
  'Success',
  'Running',
  'Cancel',
  'Abort',
  'Undefined',
]

export function normalizeTaskStatus(rawStatus) {
  const s = String(rawStatus || '').trim().toLowerCase()
  if (s === 'success' || s === 'done' || s === 'completed' || s === 'ok') {
    return 'Success'
  }
  if (s === 'running' || s === 'printing' || s === 'in_progress' || s === 'active') {
    return 'Running'
  }
  if (s === 'cancel' || s === 'cancelled' || s === 'canceled' || s === 'stopped') {
    return 'Cancel'
  }
  if (s === 'abort' || s === 'aborted' || s === 'error' || s === 'failed') {
    return 'Abort'
  }
  return 'Undefined'
}

/**
 * Normalize stored file item received from Go backend.
 * Accepts either plain filename string (Repository.GetDeviceFileList -> []string)
 * or object { fileName/name, size?, updatedAt?, lastPrintedAt?, printCount?, status? }.
 */
export function normalizeStoredFile(raw) {
  if (!raw) return null
  if (typeof raw === 'string') {
    const fileName = raw.trim()
    if (!fileName) return null
    return {
      fileName,
      size: 0,
      printCount: 0,
      lastPrintedAt: '',
      lastStatus: '',
    }
  }
  if (typeof raw !== 'object') return null
  const fileName = String(
    raw.fileName ?? raw.FileName ?? raw.name ?? raw.Name ?? ''
  ).trim()
  if (!fileName) return null

  const rawStatus =
    raw.lastStatus ?? raw.LastStatus ?? raw.status ?? raw.Status ?? ''

  return {
    fileName,
    size: Math.max(0, toNumber(raw.size ?? raw.Size, 0)),
    printCount: Math.max(0, toNumber(raw.printCount ?? raw.PrintCount, 0)),
    lastPrintedAt: String(
      raw.lastPrintedAt ??
        raw.LastPrintedAt ??
        raw.updatedAt ??
        raw.UpdatedAt ??
        raw.modTime ??
        raw.ModTime ??
        ''
    ).trim(),
    lastStatus: rawStatus ? normalizeTaskStatus(rawStatus) : '',
  }
}

export function normalizeDeviceFilesPayload(payload) {
  let resolved = payload
  if (typeof resolved === 'string') {
    resolved = safeParseObject(resolved)
  }
  if (!resolved) return []

  const list = Array.isArray(resolved)
    ? resolved
    : Array.isArray(resolved.files)
      ? resolved.files
      : Array.isArray(resolved.Files)
        ? resolved.Files
        : []

  return list.map(normalizeStoredFile).filter(Boolean)
}

/**
 * Normalize Go Repository.jobHistoryEntry:
 * { StartTime, EndTime, FileName, Time, Status } (supports both PascalCase & camelCase)
 */
export function normalizeJobHistoryEntry(raw, fallbackUniqueKey = '', idx = 0) {
  if (!raw || typeof raw !== 'object') return null

  const fileName = String(
    raw.FileName ?? raw.fileName ?? raw.name ?? ''
  ).trim()
  const startTime = String(raw.StartTime ?? raw.startTime ?? '').trim()
  const endTime = String(raw.EndTime ?? raw.endTime ?? '').trim()
  const duration = String(raw.Time ?? raw.time ?? raw.duration ?? '').trim()
  const status = normalizeTaskStatus(raw.Status ?? raw.status)
  const uniqueKey = String(
    raw.uniqueKey ?? raw.UniqueKey ?? fallbackUniqueKey
  ).trim()

  return {
    id:
      raw.id ||
      `${uniqueKey || 'job'}-${fileName || 'file'}-${startTime || idx}-${idx}`,
    uniqueKey,
    fileName: fileName || '—',
    startTime,
    endTime,
    duration,
    status,
  }
}

/**
 * Normalize Go Repository.cncReport:
 * { TotalJobTime, TotalWorkTime, JobHistory, TotalFilesExecuted }
 */
export function normalizeDeviceReport(rawInput, fallbackUniqueKey = '') {
  const raw = safeParseObject(rawInput)
  if (!raw || Array.isArray(raw)) return null

  const uniqueKey = String(
    raw.uniqueKey ?? raw.UniqueKey ?? fallbackUniqueKey
  ).trim()
  const rawHistory = raw.JobHistory ?? raw.jobHistory
  const jobHistory = Array.isArray(rawHistory)
    ? rawHistory
        .map((entry, idx) => normalizeJobHistoryEntry(entry, uniqueKey, idx))
        .filter(Boolean)
    : []

  const totalFilesExecuted = Math.max(
    0,
    toNumber(
      raw.TotalFilesExecuted ?? raw.totalFilesExecuted,
      jobHistory.length
    )
  )

  return {
    uniqueKey,
    totalJobTime: String(
      raw.TotalJobTime ?? raw.totalJobTime ?? ''
    ).trim(),
    totalWorkTime: String(
      raw.TotalWorkTime ?? raw.totalWorkTime ?? ''
    ).trim(),
    totalFilesExecuted,
    jobHistory,
  }
}

/**
 * Parse human/Go duration strings such as "1h 25m", "2d 4h 10m", "01:15:00",
 * "45m 12s", "1h20m30s", or numeric seconds into total seconds for aggregation.
 */
export function parseDurationToSeconds(raw) {
  if (raw == null || raw === '') return 0
  if (typeof raw === 'number') return Number.isFinite(raw) ? Math.max(0, raw) : 0

  const str = String(raw).trim()
  if (!str) return 0
  if (/^\d+(?:\.\d+)?$/.test(str)) return Math.max(0, Number(str))

  // HH:MM:SS or MM:SS
  const colonParts = str.split(':')
  if (
    (colonParts.length === 2 || colonParts.length === 3) &&
    colonParts.every((p) => /^\d+$/.test(p.trim()))
  ) {
    const nums = colonParts.map((p) => Number(p.trim()))
    if (nums.length === 3) return nums[0] * 3600 + nums[1] * 60 + nums[2]
    return nums[0] * 60 + nums[1]
  }

  let total = 0
  const regex = /(\d+(?:\.\d+)?)\s*(d|day|days|д|дн|h|hr|hrs|ч|m|min|mins|м|мин|s|sec|secs|с|сек)/gi
  let match
  while ((match = regex.exec(str)) !== null) {
    const val = Number(match[1])
    const unit = match[2].toLowerCase()
    if (unit.startsWith('d') || unit.startsWith('д')) total += val * 86400
    else if (unit.startsWith('h') || unit.startsWith('ч')) total += val * 3600
    else if (unit.startsWith('m') || unit.startsWith('м')) total += val * 60
    else if (unit.startsWith('s') || unit.startsWith('с')) total += val
  }
  return Math.round(total)
}

export function formatTotalSeconds(seconds, labels = { d: 'd', h: 'h', m: 'm' }) {
  const sec = Math.max(0, Math.round(toNumber(seconds, 0)))
  if (sec <= 0) return '0' + labels.m
  const days = Math.floor(sec / 86400)
  const hours = Math.floor((sec % 86400) / 3600)
  const minutes = Math.floor((sec % 3600) / 60)
  const parts = []
  if (days > 0) parts.push(`${days}${labels.d}`)
  if (hours > 0 || days > 0) parts.push(`${hours}${labels.h}`)
  parts.push(`${minutes}${labels.m}`)
  return parts.join(' ')
}

export function formatDateTimeShort(raw, locale = 'ru') {
  if (!raw) return '—'
  const parsed = Date.parse(raw)
  if (Number.isNaN(parsed)) return String(raw)
  return new Date(parsed).toLocaleString(locale === 'ru' ? 'ru-RU' : 'en-US', {
    day: '2-digit',
    month: '2-digit',
    year: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}
