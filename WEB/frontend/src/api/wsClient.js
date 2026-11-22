const DEFAULT_CONNECT_TIMEOUT_MS = 7000
const DEFAULT_REQUEST_TIMEOUT_MS = 10000
const INITIAL_BACKOFF_MS = 800
const MAX_BACKOFF_MS = 15000
const JITTER_MS = 400

function resolveDefaultWsUrl() {
  const fromEnv = import.meta.env?.VITE_WS_URL
  if (fromEnv) return fromEnv

  if (typeof window === 'undefined') return 'ws://localhost:8080/ws'

  const { protocol, hostname, port } = window.location
  const wsProto = protocol === 'https:' ? 'wss' : 'ws'

  // When running Vite dev server (5173), default backend runs on port 8080
  if (port === '5173' || protocol === 'file:') {
    return `${wsProto}://${hostname || 'localhost'}:8080/ws`
  }

  const hostPort = port ? `${hostname}:${port}` : hostname
  return `${wsProto}://${hostPort}/ws`
}

class WebSocketClient {
  constructor(urlProvider = resolveDefaultWsUrl) {
    this.urlProvider = urlProvider
    this.ws = null
    this.connected = false
    this.listeners = new Map()
    this.pending = new Map()
    this.reqSeq = 0
    this.backoffMs = INITIAL_BACKOFF_MS
    this.reconnectTimer = null
    this.connectTimer = null
    this.networkHooksBound = false
    this.lastUrl = ''
  }

  get isConnected() {
    return this.connected && this.ws?.readyState === WebSocket.OPEN
  }

  get isConnecting() {
    return this.ws?.readyState === WebSocket.CONNECTING
  }

  get url() {
    return this.lastUrl
  }

  on(event, handler) {
    if (!this.listeners.has(event)) {
      this.listeners.set(event, new Set())
    }
    this.listeners.get(event).add(handler)
    return () => {
      this.listeners.get(event)?.delete(handler)
    }
  }

  emit(event, payload) {
    const handlers = this.listeners.get(event)
    if (!handlers) return
    for (const fn of handlers) {
      try {
        fn(payload)
      } catch (err) {
        console.error(`[WS] listener error (${event}):`, err)
      }
    }
  }

  bindNetworkHooks() {
    if (this.networkHooksBound || typeof window === 'undefined') return
    this.networkHooksBound = true
    window.addEventListener('online', () => this.connect())
    window.addEventListener('offline', () => {
      try {
        this.ws?.close()
      } catch {
        // ignore close error while offline
      }
    })
  }

  connect() {
    if (
      this.ws &&
      (this.ws.readyState === WebSocket.OPEN || this.ws.readyState === WebSocket.CONNECTING)
    ) {
      return
    }

    this.bindNetworkHooks()
    clearTimeout(this.reconnectTimer)
    this.reconnectTimer = null

    const url = this.urlProvider()
    this.lastUrl = url

    let socket
    try {
      socket = new WebSocket(url)
      this.ws = socket
    } catch {
      this.scheduleReconnect()
      return
    }

    clearTimeout(this.connectTimer)
    this.connectTimer = setTimeout(() => {
      if (this.ws === socket && socket.readyState === WebSocket.CONNECTING) {
        try {
          socket.close()
        } catch {
          // ignore
        }
      }
    }, DEFAULT_CONNECT_TIMEOUT_MS)

    socket.onopen = () => {
      if (this.ws !== socket) return
      clearTimeout(this.connectTimer)
      this.connected = true
      this.backoffMs = INITIAL_BACKOFF_MS
      this.emit('open', { url })
    }

    socket.onmessage = (evt) => {
      if (this.ws !== socket) return
      this.handleRawFrame(evt.data)
    }

    socket.onclose = () => {
      if (this.ws !== socket) return
      clearTimeout(this.connectTimer)
      const wasConnected = this.connected
      this.connected = false
      this.ws = null

      for (const entry of this.pending.values()) {
        clearTimeout(entry.timeout)
        entry.reject(new Error('WebSocket connection closed'))
      }
      this.pending.clear()

      if (wasConnected) {
        this.emit('close')
      } else {
        this.emit('disconnect')
      }

      this.scheduleReconnect()
    }

    socket.onerror = () => {
      if (this.ws !== socket) return
      try {
        socket.close()
      } catch {
        // ignore
      }
    }
  }

  handleRawFrame(rawData) {
    if (typeof rawData !== 'string') return
    const trimmed = rawData.trim()
    if (!trimmed) return

    try {
      const parsed = JSON.parse(trimmed)
      this.dispatchMessage(parsed)
      return
    } catch {
      // Fallback: handle newline-delimited JSON frames if concatenated
    }

    const lines = trimmed.split('\n')
    if (lines.length <= 1) return

    for (const line of lines) {
      const clean = line.trim()
      if (!clean) continue
      try {
        const parsed = JSON.parse(clean)
        this.dispatchMessage(parsed)
      } catch {
        // skip malformed line
      }
    }
  }

  dispatchMessage(msg) {
    // Go backend GetRegistry broadcasts a raw JSON array of CNC_DTO items
    if (Array.isArray(msg)) {
      this.emit('registry', msg)
      this.emit('message', msg)
      return
    }

    if (!msg || typeof msg !== 'object') return

    const type = msg.type || msg.Type || ''
    const reqId = msg.reqId || msg.ReqId || ''

    if (type === 'ack' && reqId) {
      const entry = this.pending.get(reqId)
      if (entry) {
        clearTimeout(entry.timeout)
        this.pending.delete(reqId)
        entry.resolve(msg.data ?? msg.Data ?? { ok: true })
      }
      return
    }

    if (type === 'error' && reqId) {
      const entry = this.pending.get(reqId)
      if (entry) {
        clearTimeout(entry.timeout)
        this.pending.delete(reqId)
        entry.reject(new Error(msg.message || msg.Message || 'WebSocket request error'))
      }
      return
    }

    this.emit('message', msg)

    if (type) {
      const payload =
        msg.data !== undefined
          ? msg.data
          : msg.Data !== undefined
            ? msg.Data
            : (msg.message ?? msg.Message ?? null)
      this.emit(type, payload)
      return
    }

    // Direct CNC_DTO object without envelope
    if (msg.uniqueKey || msg.UniqueKey) {
      this.emit('printers', msg)
    }
  }

  scheduleReconnect() {
    if (this.reconnectTimer) return
    const jitter = Math.floor(Math.random() * JITTER_MS)
    const delay = this.backoffMs + jitter
    this.reconnectTimer = setTimeout(() => {
      this.reconnectTimer = null
      this.connect()
    }, delay)
    this.backoffMs = Math.min(this.backoffMs * 2, MAX_BACKOFF_MS)
  }

  ensureConnected(timeoutMs = 5000) {
    if (this.isConnected) return Promise.resolve()

    this.connect()
    if (this.isConnected) return Promise.resolve()

    return new Promise((resolve, reject) => {
      let settled = false
      const cleanup = () => {
        settled = true
        clearTimeout(timer)
        offOpen()
      }

      const offOpen = this.on('open', () => {
        if (settled) return
        cleanup()
        resolve()
      })

      const timer = setTimeout(() => {
        if (settled) return
        cleanup()
        reject(new Error('WebSocket connection timeout'))
      }, timeoutMs)
    })
  }

  async request(type, data = {}, { timeoutMs = DEFAULT_REQUEST_TIMEOUT_MS } = {}) {
    await this.ensureConnected()

    const reqId = `${Date.now()}-${++this.reqSeq}`
    const payload = { type, reqId, data }

    return new Promise((resolve, reject) => {
      if (!this.isConnected) {
        reject(new Error('WebSocket not connected'))
        return
      }

      const timeout = setTimeout(() => {
        this.pending.delete(reqId)
        reject(new Error('WebSocket request timeout'))
      }, timeoutMs)

      this.pending.set(reqId, { resolve, reject, timeout })

      try {
        this.ws.send(JSON.stringify(payload))
      } catch (err) {
        clearTimeout(timeout)
        this.pending.delete(reqId)
        reject(err)
      }
    })
  }
}

export const wsClient = new WebSocketClient()
export default wsClient
