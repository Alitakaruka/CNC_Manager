import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { CncContext } from './useCnc'
import wsClient from '../api/wsClient'
import {
  deleteDeviceFile as apiDeleteDeviceFile,
  executeStoredFile as apiExecuteStoredFile,
  getAllReports as apiGetAllReports,
  getDeviceFiles as apiGetDeviceFiles,
  getDeviceReport as apiGetDeviceReport,
  isBackendCommandUnsupported,
  requestMachines,
} from '../api/cncApi'
import {
  applyPrintersPayload,
  normalizeDeviceFilesPayload,
  normalizeDeviceReport,
  normalizeLogEntry,
  normalizeMachine,
  safeParseObject,
} from '../api/normalizers'

const MAX_LOGS = 500
const STALE_ONLINE_SUPPRESS_MS = 600
const DISCONNECT_SYNC_DELAY_MS = 150
const EMPTY_RECONNECT_WAIT_MS = 300

export function CncProvider({ children }) {
  const [wsConnected, setWsConnected] = useState(wsClient.isConnected)
  const [wsConnecting, setWsConnecting] = useState(wsClient.isConnecting)
  const [wsUrl, setWsUrl] = useState(wsClient.url)

  const [machines, setMachines] = useState([])
  const [machinesLoading, setMachinesLoading] = useState(true)
  const [selectedKey, setSelectedKey] = useState(null)

  const [systemStatus, setSystemStatus] = useState({
    online: 0,
    printing: 0,
    offline: 0,
    total: 0,
  })
  const [systemInfo, setSystemInfo] = useState({
    uptime: '0d 0h 0m',
    activeConnections: 0,
  })
  const [logs, setLogs] = useState([])

  const [deviceFilesByKey, setDeviceFilesByKey] = useState({})
  const [filesLoadingByKey, setFilesLoadingByKey] = useState({})

  const [reportsByKey, setReportsByKey] = useState({})
  const [reportsLoading, setReportsLoading] = useState(false)

  const machinesRef = useRef(machines)
  const recentOfflineRef = useRef(new Map())
  const syncTimerRef = useRef(null)
  const emptyCheckTimerRef = useRef(null)
  const printersSeqRef = useRef(0)
  const wasClosedRef = useRef(false)

  useEffect(() => {
    machinesRef.current = machines
  }, [machines])

  const syncMachines = useCallback(async () => {
    if (!wsClient.isConnected) return false
    try {
      await requestMachines()
      return true
    } catch {
      return false
    }
  }, [])

  const refreshMachines = useCallback(async () => {
    if (!wsClient.isConnected) {
      setMachinesLoading(false)
      return false
    }
    setMachinesLoading(true)
    try {
      await requestMachines()
      return true
    } catch {
      return false
    } finally {
      setMachinesLoading(false)
    }
  }, [])

  const scheduleSyncMachines = useCallback(
    (delayMs = DISCONNECT_SYNC_DELAY_MS) => {
      clearTimeout(syncTimerRef.current)
      syncTimerRef.current = setTimeout(() => {
        syncTimerRef.current = null
        syncMachines()
      }, delayMs)
    },
    [syncMachines]
  )

  const clearOfflineSuppression = useCallback((uniqueKey = '', name = '') => {
    if (uniqueKey) {
      recentOfflineRef.current.delete(`key:${uniqueKey}`)
    }
    const normName = String(name || '').trim().toLowerCase()
    if (normName) {
      recentOfflineRef.current.delete(`name:${normName}`)
    }
  }, [])

  const isRecentlyClosed = useCallback((uniqueKey = '', name = '') => {
    const now = Date.now()
    const check = (mapKey) => {
      const expiresAt = recentOfflineRef.current.get(mapKey)
      if (!expiresAt) return false
      if (expiresAt <= now) {
        recentOfflineRef.current.delete(mapKey)
        return false
      }
      return true
    }

    if (uniqueKey && check(`key:${uniqueKey}`)) return true
    const normName = String(name || '').trim().toLowerCase()
    if (normName && check(`name:${normName}`)) return true
    return false
  }, [])

  const markMachineOffline = useCallback(
    (uniqueKey = '', name = '') => {
      const expiresAt = Date.now() + STALE_ONLINE_SUPPRESS_MS
      const normName = String(name || '').trim().toLowerCase()

      if (uniqueKey) {
        recentOfflineRef.current.set(`key:${uniqueKey}`, expiresAt)
      }
      if (normName) {
        recentOfflineRef.current.set(`name:${normName}`, expiresAt)
      }

      setMachines((prev) => {
        let changed = false
        const next = prev.map((machine) => {
          const matchesKey = uniqueKey && machine.uniqueKey === uniqueKey
          const matchesName =
            normName && machine.name.trim().toLowerCase() === normName
          if (!matchesKey && !matchesName) return machine

          // Also suppress stale updates by the other identifier
          if (machine.uniqueKey) {
            recentOfflineRef.current.set(`key:${machine.uniqueKey}`, expiresAt)
          }
          if (machine.name) {
            recentOfflineRef.current.set(
              `name:${machine.name.trim().toLowerCase()}`,
              expiresAt
            )
          }

          if (
            !machine.isConnected &&
            !machine.isExecuting &&
            !machine.isPaused &&
            machine.progress === 0
          ) {
            return machine
          }

          changed = true
          return {
            ...machine,
            isConnected: false,
            isExecuting: false,
            isPaused: false,
            progress: 0,
          }
        })
        return changed ? next : prev
      })

      scheduleSyncMachines(DISCONNECT_SYNC_DELAY_MS)
    },
    [scheduleSyncMachines]
  )

  const upsertMachineLocally = useCallback((rawDto) => {
    const normalized = normalizeMachine(rawDto)
    if (!normalized) return
    setMachines((prev) => {
      const idx = prev.findIndex((m) => m.uniqueKey === normalized.uniqueKey)
      if (idx === -1) return [...prev, normalized]
      const next = [...prev]
      next[idx] = { ...prev[idx], ...normalized }
      return next
    })
  }, [])

  const removeMachineLocally = useCallback((uniqueKey) => {
    if (!uniqueKey) return
    setMachines((prev) => prev.filter((m) => m.uniqueKey !== uniqueKey))
    setSelectedKey((prev) => (prev === uniqueKey ? null : prev))
  }, [])

  const clearLogs = useCallback(() => {
    setLogs([])
  }, [])

  const reconnectWs = useCallback(() => {
    wsClient.reconnectNow({ force: true })
  }, [])

  const applyDeviceFiles = useCallback((uniqueKey, payload) => {
    if (!uniqueKey) return []
    const files = normalizeDeviceFilesPayload(payload)
    setDeviceFilesByKey((prev) => ({ ...prev, [uniqueKey]: files }))
    return files
  }, [])

  const fetchDeviceFiles = useCallback(
    async (uniqueKey) => {
      if (!uniqueKey || !wsClient.isConnected) return []

      setFilesLoadingByKey((prev) => ({ ...prev, [uniqueKey]: true }))
      try {
        const res = await apiGetDeviceFiles(uniqueKey)
        return applyDeviceFiles(uniqueKey, res)
      } catch {
        return []
      } finally {
        setFilesLoadingByKey((prev) => ({ ...prev, [uniqueKey]: false }))
      }
    },
    [applyDeviceFiles]
  )

  const reprintStoredFile = useCallback(
    async (uniqueKey, fileName) => {
      await apiExecuteStoredFile(uniqueKey, fileName)
      syncMachines()
    },
    [syncMachines]
  )

  const removeStoredFile = useCallback(async (uniqueKey, fileName) => {
    await apiDeleteDeviceFile(uniqueKey, fileName)
    setDeviceFilesByKey((prev) => ({
      ...prev,
      [uniqueKey]: (prev[uniqueKey] || []).filter((f) => f.fileName !== fileName),
    }))
  }, [])

  const applyReport = useCallback((uniqueKey, rawReport) => {
    const normalized = normalizeDeviceReport(rawReport, uniqueKey)
    if (!normalized || !normalized.uniqueKey) return null
    setReportsByKey((prev) => ({
      ...prev,
      [normalized.uniqueKey]: normalized,
    }))
    return normalized
  }, [])

  const fetchDeviceReport = useCallback(
    async (uniqueKey) => {
      if (!uniqueKey || !wsClient.isConnected) return null

      setReportsLoading(true)
      try {
        const res = await apiGetDeviceReport(uniqueKey)
        return applyReport(uniqueKey, res)
      } catch {
        return null
      } finally {
        setReportsLoading(false)
      }
    },
    [applyReport]
  )

  const fetchAllReports = useCallback(async () => {
    if (!wsClient.isConnected) return
    const currentMachines = machinesRef.current

    setReportsLoading(true)
    try {
      const bulk = await apiGetAllReports()
      const parsed = typeof bulk === 'string' ? safeParseObject(bulk) : bulk
      if (Array.isArray(parsed)) {
        for (const item of parsed) {
          const norm = normalizeDeviceReport(item)
          if (norm?.uniqueKey) applyReport(norm.uniqueKey, norm)
        }
      } else if (parsed && typeof parsed === 'object') {
        const entries =
          parsed.reports && typeof parsed.reports === 'object'
            ? parsed.reports
            : parsed
        for (const [key, val] of Object.entries(entries)) {
          applyReport(key, val)
        }
      }
      return
    } catch (err) {
      if (!isBackendCommandUnsupported(err)) {
        setReportsLoading(false)
        return
      }
    }

    // Fallback to per-machine getReport if bulk getReports isn't implemented
    try {
      for (const m of currentMachines) {
        try {
          const res = await apiGetDeviceReport(m.uniqueKey)
          applyReport(m.uniqueKey, res)
        } catch (err) {
          if (isBackendCommandUnsupported(err)) break
        }
      }
    } finally {
      setReportsLoading(false)
    }
  }, [applyReport])

  useEffect(() => {
    const handlePrintersPayload = (payload) => {
      printersSeqRef.current += 1
      clearTimeout(emptyCheckTimerRef.current)
      setMachinesLoading(false)

      const resolved = typeof payload === 'string' ? safeParseObject(payload) : payload

      // Array snapshots (GetMachines / UpdateTable) are authoritative
      if (Array.isArray(resolved)) {
        setMachines((prev) => {
          const next = applyPrintersPayload(prev, resolved)
          for (const m of next) {
            if (m.isConnected) {
              clearOfflineSuppression(m.uniqueKey, m.name)
            }
          }
          return next
        })
        return
      }

      // Single-machine push (UpdateCNCData): guard against the stale Connected:true
      // frame emitted by CloseConnection's WriteLog right before Connected=false
      const single = normalizeMachine(resolved)
      if (!single) return
      if (single.isConnected && isRecentlyClosed(single.uniqueKey, single.name)) {
        return
      }

      setMachines((prev) => {
        const idx = prev.findIndex((m) => m.uniqueKey === single.uniqueKey)
        if (idx === -1) return [...prev, single]
        const next = [...prev]
        next[idx] = single
        return next
      })
    }

    const offConnecting = wsClient.on('connecting', ({ url }) => {
      setWsConnecting(true)
      if (url) setWsUrl(url)
    })

    const offOpen = wsClient.on('open', ({ url }) => {
      setWsConnected(true)
      setWsConnecting(false)
      setWsUrl(url || wsClient.url)

      const shouldClearIfEmpty = wasClosedRef.current
      wasClosedRef.current = false
      const seqBefore = printersSeqRef.current

      refreshMachines().then((ok) => {
        if (!ok || !shouldClearIfEmpty) return
        clearTimeout(emptyCheckTimerRef.current)
        emptyCheckTimerRef.current = setTimeout(() => {
          if (printersSeqRef.current === seqBefore) {
            setMachines([])
          }
        }, EMPTY_RECONNECT_WAIT_MS)
      })
    })

    const offClose = wsClient.on('close', () => {
      wasClosedRef.current = true
      setWsConnected(false)
      setWsConnecting(false)
    })

    const offDisconnect = wsClient.on('disconnect', () => {
      setWsConnected(false)
      setWsConnecting(false)
      setMachinesLoading(false)
    })

    const offPrinters = wsClient.on('printers', handlePrintersPayload)
    const offPrinterUpdate = wsClient.on('printerUpdate', handlePrintersPayload)
    const offDevices = wsClient.on('devices', handlePrintersPayload)

    const offDeviceFiles = wsClient.on('deviceFiles', (raw) => {
      const data = safeParseObject(raw)
      if (!data || Array.isArray(data)) return
      const key = String(data.uniqueKey ?? data.UniqueKey ?? '').trim()
      if (!key) return
      applyDeviceFiles(key, data.files ?? data.Files ?? [])
    })

    const offReport = wsClient.on('report', (raw) => {
      const data = safeParseObject(raw)
      if (!data || Array.isArray(data)) return
      const key = String(data.uniqueKey ?? data.UniqueKey ?? '').trim()
      if (!key) return
      applyReport(key, data.report ?? data.Report ?? data)
    })

    const offReports = wsClient.on('reports', (raw) => {
      const data = safeParseObject(raw)
      if (!data) return
      if (Array.isArray(data)) {
        for (const item of data) {
          const norm = normalizeDeviceReport(item)
          if (norm?.uniqueKey) applyReport(norm.uniqueKey, norm)
        }
      } else {
        for (const [key, val] of Object.entries(data)) {
          applyReport(key, val)
        }
      }
    })

    const offStatus = wsClient.on('status', (raw) => {
      const data = safeParseObject(raw)
      if (data && !Array.isArray(data)) {
        setSystemStatus((prev) => ({ ...prev, ...data }))
      }
    })

    const offInfo = wsClient.on('systemInfo', (raw) => {
      const data = safeParseObject(raw)
      if (data && !Array.isArray(data)) {
        setSystemInfo((prev) => ({ ...prev, ...data }))
      }
    })

    const offLog = wsClient.on('log', (raw) => {
      const entry = normalizeLogEntry(safeParseObject(raw))
      if (!entry) return

      if (entry.source && entry.source !== 'System') {
        const msgLower = entry.message.toLowerCase()
        if (msgLower.includes('the device was close')) {
          markMachineOffline('', entry.source)
        } else if (msgLower.includes('successfully connected')) {
          clearOfflineSuppression('', entry.source)
        }
      }

      setLogs((prev) => {
        const isDuplicate = prev.some(
          (item) =>
            item.id === entry.id &&
            item.timestamp.getTime() === entry.timestamp.getTime() &&
            item.source === entry.source &&
            item.message === entry.message
        )
        if (isDuplicate) return prev

        const next = [...prev, entry]
        return next.length > MAX_LOGS ? next.slice(-MAX_LOGS) : next
      })
    })

    wsClient.connect({ resetBackoff: true })

    let initTimeout = null
    if (wsClient.isConnected) {
      setWsConnected(true)
      setWsConnecting(false)
      setWsUrl(wsClient.url)
      refreshMachines()
    } else {
      setWsConnecting(wsClient.isConnecting)
      initTimeout = setTimeout(() => setMachinesLoading(false), 3000)
    }

    return () => {
      clearTimeout(initTimeout)
      clearTimeout(syncTimerRef.current)
      clearTimeout(emptyCheckTimerRef.current)
      offConnecting()
      offOpen()
      offClose()
      offDisconnect()
      offPrinters()
      offPrinterUpdate()
      offDevices()
      offDeviceFiles()
      offReport()
      offReports()
      offStatus()
      offInfo()
      offLog()
    }
  }, [
    refreshMachines,
    markMachineOffline,
    clearOfflineSuppression,
    isRecentlyClosed,
    applyDeviceFiles,
    applyReport,
  ])

  const selectedMachine = useMemo(
    () => machines.find((m) => m.uniqueKey === selectedKey) || null,
    [machines, selectedKey]
  )

  const value = useMemo(
    () => ({
      wsConnected,
      wsConnecting,
      wsUrl,
      reconnectWs,
      machines,
      machinesLoading,
      selectedKey,
      selectedMachine,
      setSelectedKey,
      systemStatus,
      systemInfo,
      logs,
      refreshMachines,
      syncMachines,
      clearLogs,
      markMachineOffline,
      upsertMachineLocally,
      removeMachineLocally,
      deviceFilesByKey,
      filesLoadingByKey,
      fetchDeviceFiles,
      reprintStoredFile,
      removeStoredFile,
      reportsByKey,
      reportsLoading,
      fetchDeviceReport,
      fetchAllReports,
    }),
    [
      wsConnected,
      wsConnecting,
      wsUrl,
      reconnectWs,
      machines,
      machinesLoading,
      selectedKey,
      selectedMachine,
      systemStatus,
      systemInfo,
      logs,
      refreshMachines,
      syncMachines,
      clearLogs,
      markMachineOffline,
      upsertMachineLocally,
      removeMachineLocally,
      deviceFilesByKey,
      filesLoadingByKey,
      fetchDeviceFiles,
      reprintStoredFile,
      removeStoredFile,
      reportsByKey,
      reportsLoading,
      fetchDeviceReport,
      fetchAllReports,
    ]
  )

  return <CncContext.Provider value={value}>{children}</CncContext.Provider>
}
