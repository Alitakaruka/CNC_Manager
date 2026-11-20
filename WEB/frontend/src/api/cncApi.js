import wsClient from './wsClient'

export const CONNECTION_TYPES = ['COM', 'IP', 'WIFI']

const IP_HOST_PORT_REGEX =
  /^(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)(?::\d{1,5})?$/

function fileToBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => {
      const result = String(reader.result || '')
      const commaIdx = result.indexOf(',')
      resolve(commaIdx >= 0 ? result.slice(commaIdx + 1) : result)
    }
    reader.onerror = () => reject(new Error('Failed to read file'))
    reader.readAsDataURL(file)
  })
}

export function validateConnectionInput(type, rawData) {
  const data = String(rawData || '').trim()
  if (!CONNECTION_TYPES.includes(type)) {
    return 'unsupportedType'
  }
  if (!data) {
    return 'emptyData'
  }
  if (type === 'IP' || type === 'WIFI') {
    if (!IP_HOST_PORT_REGEX.test(data)) {
      return 'invalidIP'
    }
  }
  return null
}

/**
 * WS: "connect" -> Service.ConnectionData { TypeOfConnection, ConnectionData, UniqueKey }
 */
export async function connectMachine({ typeOfConnection, connectionData, uniqueKey = '' }) {
  const payload = {
    TypeOfConnection: typeOfConnection,
    ConnectionData: String(connectionData || '').trim(),
  }
  if (uniqueKey) {
    payload.UniqueKey = uniqueKey
  }
  return wsClient.request('connect', payload, { timeoutMs: 15000 })
}

/**
 * WS: "disconnect" -> Service.UniqueKey { UniqueKey }
 */
export async function disconnectMachine(uniqueKey) {
  if (!uniqueKey) throw new Error('UniqueKey is required')
  return wsClient.request('disconnect', { UniqueKey: uniqueKey })
}

/**
 * WS: "reconnect" -> { uniqueKey }
 */
export async function reconnectMachine(uniqueKey) {
  if (!uniqueKey) throw new Error('UniqueKey is required')
  return wsClient.request('reconnect', { uniqueKey }, { timeoutMs: 15000 })
}

/**
 * WS: "GetMachines" -> triggers broadcast { type: "printers", data: [...] }
 */
export async function requestMachines() {
  return wsClient.request('GetMachines', {})
}

/**
 * WS: "GetRegistry" -> triggers broadcast of raw CNC_DTO[] array
 */
export async function requestRegistry() {
  return wsClient.request('GetRegistry', {})
}

/**
 * WS: "command" -> { gcode, uniqueKey }
 */
export async function sendGcode(uniqueKey, gcode) {
  const trimmed = String(gcode || '').trim()
  if (!uniqueKey || !trimmed) {
    throw new Error('G-code and machine key are required')
  }
  return wsClient.request('command', { gcode: trimmed, uniqueKey })
}

/**
 * WS: "executeTask" -> { uniqueKey, fileName, fileData (base64 for Go []byte) }
 */
export async function executeTask(uniqueKey, file) {
  if (!uniqueKey || !file) {
    throw new Error('Machine key and file are required')
  }
  const fileData = await fileToBase64(file)
  return wsClient.request(
    'executeTask',
    {
      uniqueKey,
      fileName: file.name,
      fileData,
    },
    { timeoutMs: 30000 }
  )
}

export function buildMoveGcode(axis, stepMm, direction = 1) {
  const delta = Number(stepMm) * direction
  if (!Number.isFinite(delta) || delta === 0) {
    throw new Error('Invalid step value')
  }
  return `G91\nG1 ${axis.toUpperCase()}${delta.toFixed(2)} F3000\nG90`
}

export function buildHomeGcode(axes = '') {
  const clean = String(axes || '').trim().toUpperCase()
  return clean ? `G28 ${clean}` : 'G28'
}
