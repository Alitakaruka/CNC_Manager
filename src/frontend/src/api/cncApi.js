import wsClient from './wsClient.js'

export const CONNECTION_TYPES = ['COM', 'IP', 'WIFI']

const IPV4_REGEX =
  /^(?:(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)\.){3}(?:25[0-5]|2[0-4]\d|1\d\d|[1-9]?\d)$/
const HOSTNAME_LABEL_REGEX = /^[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$/
const HOSTNAME_TLD_REGEX = /^(?:[a-zA-Z]{2,63}|xn--[a-zA-Z0-9-]{1,59})$/
const PORT_REGEX = /^[1-9]\d{0,4}$/
const SCHEME_REGEX = /^([a-zA-Z][a-zA-Z0-9+.-]*):\/\//
const WS_PATH_REGEX =
  /^\/(?:[A-Za-z0-9\-._~!$&'()+,;=:@]|%[0-9A-Fa-f]{2})*(?:\/(?:[A-Za-z0-9\-._~!$&'()+,;=:@]|%[0-9A-Fa-f]{2})*)*$/
const WS_QUERY_REGEX = /^\?(?:[A-Za-z0-9\-._~!$&'()+,;=:@/?]|%[0-9A-Fa-f]{2})*$/

function isValidIpv4(host) {
  return IPV4_REGEX.test(host)
}

function isValidHostname(host) {
  if (!host || host.length > 253) return false
  const lower = host.toLowerCase()
  if (lower === 'localhost') return true
  if (!lower.includes('.')) return false

  const labels = lower.split('.')
  const tld = labels[labels.length - 1]
  if (!HOSTNAME_TLD_REGEX.test(tld)) return false

  return labels.every((label) => HOSTNAME_LABEL_REGEX.test(label))
}

function isValidHost(host) {
  return isValidIpv4(host) || isValidHostname(host)
}

function isValidPort(portStr) {
  if (!PORT_REGEX.test(portStr)) return false
  const port = Number(portStr)
  return port >= 1 && port <= 65535
}

function validateHostAndPort(authority, invalidHostError) {
  if (!authority || authority.includes('@')) {
    return invalidHostError
  }

  const colonIdx = authority.indexOf(':')
  if (colonIdx === -1) {
    return isValidHost(authority) ? null : invalidHostError
  }

  if (authority.indexOf(':', colonIdx + 1) !== -1) {
    return invalidHostError
  }

  const host = authority.slice(0, colonIdx)
  const portStr = authority.slice(colonIdx + 1)

  if (!isValidHost(host)) {
    return invalidHostError
  }
  if (!isValidPort(portStr)) {
    return 'invalidPort'
  }
  return null
}

function validateWebSocketUrl(data) {
  if (/\s/.test(data) || data.includes('#') || data.includes('\\')) {
    return 'invalidWS'
  }

  const schemeMatch = SCHEME_REGEX.exec(data)
  if (!schemeMatch) {
    return 'invalidProtocol'
  }

  const scheme = schemeMatch[1].toLowerCase()
  if (scheme !== 'ws' && scheme !== 'wss') {
    return 'invalidProtocol'
  }

  const rest = data.slice(schemeMatch[0].length)
  if (!rest) {
    return 'invalidWS'
  }

  const slashIdx = rest.indexOf('/')
  const queryIdx = rest.indexOf('?')
  let splitIdx = -1
  if (slashIdx !== -1 && queryIdx !== -1) {
    splitIdx = Math.min(slashIdx, queryIdx)
  } else {
    splitIdx = Math.max(slashIdx, queryIdx)
  }

  const authority = splitIdx === -1 ? rest : rest.slice(0, splitIdx)
  const suffix = splitIdx === -1 ? '' : rest.slice(splitIdx)

  const authorityError = validateHostAndPort(authority, 'invalidWS')
  if (authorityError) {
    return authorityError
  }

  let pathPart = ''
  let queryPart = ''
  if (suffix) {
    const suffixQueryIdx = suffix.indexOf('?')
    if (suffixQueryIdx === -1) {
      pathPart = suffix
    } else {
      pathPart = suffix.slice(0, suffixQueryIdx)
      queryPart = suffix.slice(suffixQueryIdx)
    }
  }

  if (pathPart && (pathPart.includes('//') || !WS_PATH_REGEX.test(pathPart))) {
    return 'invalidWS'
  }

  if (queryPart && !WS_QUERY_REGEX.test(queryPart)) {
    return 'invalidWS'
  }

  try {
    const parsed = new URL(data)
    if (parsed.protocol !== 'ws:' && parsed.protocol !== 'wss:') {
      return 'invalidProtocol'
    }
  } catch {
    return 'invalidWS'
  }

  return null
}

function validateNetworkAddress(data) {
  if (data.includes('://')) {
    return validateWebSocketUrl(data)
  }

  if (/^wss?:/i.test(data)) {
    return 'invalidWS'
  }

  if (/\s/.test(data) || /[/?#\\]/.test(data)) {
    return 'invalidIP'
  }

  return validateHostAndPort(data, 'invalidIP')
}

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
    return validateNetworkAddress(data)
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

/**
 * WS: "pauseTask" -> { uniqueKey }
 */
export async function pauseTask(uniqueKey) {
  if (!uniqueKey) throw new Error('UniqueKey is required')
  return wsClient.request('pauseTask', { uniqueKey })
}

/**
 * WS: "resumeTask" -> { uniqueKey }
 */
export async function resumeTask(uniqueKey) {
  if (!uniqueKey) throw new Error('UniqueKey is required')
  return wsClient.request('resumeTask', { uniqueKey })
}

/**
 * WS: "stopTask" -> { uniqueKey }
 */
export async function stopTask(uniqueKey) {
  if (!uniqueKey) throw new Error('UniqueKey is required')
  return wsClient.request('stopTask', { uniqueKey })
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
