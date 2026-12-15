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

  const rawProgress =
    dto.progress ?? dto.Progress ?? dto.taskProgres ?? dto.TaskProgres ?? 0
  const progress = Math.min(100, Math.max(0, toNumber(rawProgress, 0)))

  const isConnected = Boolean(flags.Connected ?? flags.connected ?? dto.isWorking)
  const isStopped = Boolean(
    flags.IsStopedTask ?? flags.IsStoppedTask ?? flags.isStoppedTask ?? flags.isStopedTask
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

  return {
    uniqueKey,
    name: String(dto.CNCName || dto.customName || dto.TARGET_MACHINE_NAME || '').trim(),
    type: String(dto.CncType || dto.printerType || dto.MACHINE_TYPE || '').trim(),
    chip: String(dto.Device_Chip_Name || '').trim(),
    connection: String(dto.typeOfConnection || dto.connectionData || dto.ConnectionData || '').trim(),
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
 * Normalize GetRegistry payload (raw array of CNC_DTO or wrapped { data / machines }).
 */
export function normalizeRegistryPayload(raw) {
  let list = []
  if (Array.isArray(raw)) {
    list = raw
  } else if (raw && typeof raw === 'object') {
    if (Array.isArray(raw.data)) list = raw.data
    else if (Array.isArray(raw.machines)) list = raw.machines
  }

  return list
    .map((item) => {
      const obj = safeParseObject(item)
      if (!obj) return null
      const r = obj.DTO && typeof obj.DTO === 'object' ? { ...obj.DTO, ...obj } : obj
      return {
        uniqueKey: String(r.uniqueKey || r.UniqueKey || '').trim(),
        name: String(r.CNCName || r.customName || r.TARGET_MACHINE_NAME || '').trim(),
        type: String(r.CncType || r.MACHINE_TYPE || '').trim(),
        chip: String(r.Device_Chip_Name || '').trim(),
        connectionMethod: String(
          r.connectionType || r.ConnectionType || r.typeOfConnection || r.TypeOfConnection || ''
        ).trim(),
        connectionData: String(
          r.connectionData || r.ConnectionData || r.connectionString || r.ConnectionString || ''
        ).trim(),
      }
    })
    .filter(Boolean)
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
  const t = machine.type.toUpperCase()
  if (t.includes('SLS') || t.includes('SLA')) return '.sl1s,.zip'
  if (machine.storageFilesFMT) return machine.storageFilesFMT
  return '.gcode,.gco,.nc'
}
