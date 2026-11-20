import { useCallback, useEffect, useMemo, useState } from 'react'
import { CncContext } from './useCnc'
import wsClient from '../api/wsClient'
import { requestMachines, requestRegistry } from '../api/cncApi'
import {
  applyPrintersPayload,
  normalizeLogEntry,
  normalizeMachine,
  normalizeRegistryPayload,
} from '../api/normalizers'

const MAX_LOGS = 500

export function CncProvider({ children }) {
  const [wsConnected, setWsConnected] = useState(wsClient.isConnected)
  const [wsUrl, setWsUrl] = useState(wsClient.url)

  const [rawMachines, setRawMachines] = useState([])
  const [machinesLoading, setMachinesLoading] = useState(true)
  const [selectedKey, setSelectedKey] = useState(null)

  const [offlineKeys, setOfflineKeys] = useState(() => new Set())
  const [offlineNames, setOfflineNames] = useState(() => new Set())

  const [registry, setRegistry] = useState([])
  const [registryLoading, setRegistryLoading] = useState(false)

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

  const markMachineOffline = useCallback((uniqueKey, name = '') => {
    if (uniqueKey) {
      setOfflineKeys((prev) => {
        if (prev.has(uniqueKey)) return prev
        const next = new Set(prev)
        next.add(uniqueKey)
        return next
      })
    }
    const normName = String(name || '').trim().toLowerCase()
    if (normName) {
      setOfflineNames((prev) => {
        if (prev.has(normName)) return prev
        const next = new Set(prev)
        next.add(normName)
        return next
      })
    }
  }, [])

  const markMachineOnline = useCallback((uniqueKey, name = '') => {
    if (uniqueKey) {
      setOfflineKeys((prev) => {
        if (!prev.has(uniqueKey)) return prev
        const next = new Set(prev)
        next.delete(uniqueKey)
        return next
      })
    }
    const normName = String(name || '').trim().toLowerCase()
    if (normName) {
      setOfflineNames((prev) => {
        if (!prev.has(normName)) return prev
        const next = new Set(prev)
        next.delete(normName)
        return next
      })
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

  const refreshRegistry = useCallback(async () => {
    if (!wsClient.isConnected) {
      setRegistryLoading(false)
      return false
    }
    setRegistryLoading(true)
    try {
      await requestRegistry()
      return true
    } catch {
      return false
    } finally {
      setRegistryLoading(false)
    }
  }, [])

  const clearLogs = useCallback(() => {
    setLogs([])
  }, [])

  useEffect(() => {
    wsClient.connect()

    const offOpen = wsClient.on('open', ({ url }) => {
      setWsConnected(true)
      setWsUrl(url || wsClient.url)
      refreshMachines()
    })

    const offClose = wsClient.on('close', () => {
      setWsConnected(false)
    })

    const offDisconnect = wsClient.on('disconnect', () => {
      setWsConnected(false)
      setMachinesLoading(false)
    })

    const offPrinters = wsClient.on('printers', (payload) => {
      setMachinesLoading(false)
      setRawMachines((prev) => applyPrintersPayload(prev, payload))

      // Single-machine UpdateCNCData push only fires while the machine connection is alive
      if (!Array.isArray(payload)) {
        const single = normalizeMachine(payload)
        if (single) {
          markMachineOnline(single.uniqueKey, single.name)
        }
      }
    })

    const offRegistry = wsClient.on('registry', (payload) => {
      setRegistryLoading(false)
      setRegistry(normalizeRegistryPayload(payload))
    })

    const offStatus = wsClient.on('status', (data) => {
      if (data && typeof data === 'object') {
        setSystemStatus((prev) => ({ ...prev, ...data }))
      }
    })

    const offInfo = wsClient.on('systemInfo', (data) => {
      if (data && typeof data === 'object') {
        setSystemInfo((prev) => ({ ...prev, ...data }))
      }
    })

    const offLog = wsClient.on('log', (raw) => {
      const entry = normalizeLogEntry(raw)
      if (!entry) return

      // Track backend machine connection lifecycle from CNCCore logs
      if (entry.source && entry.source !== 'System') {
        const msgLower = entry.message.toLowerCase()
        if (msgLower.includes('the device was close')) {
          markMachineOffline('', entry.source)
        } else if (
          msgLower.includes('successfully connected') ||
          msgLower === 'init!'
        ) {
          markMachineOnline('', entry.source)
        }
      }

      setLogs((prev) => {
        const next = [...prev, entry]
        return next.length > MAX_LOGS ? next.slice(-MAX_LOGS) : next
      })
    })

    if (wsClient.isConnected) {
      setWsConnected(true)
      setWsUrl(wsClient.url)
      refreshMachines()
    } else {
      const initTimeout = setTimeout(() => setMachinesLoading(false), 3000)
      return () => {
        clearTimeout(initTimeout)
        offOpen()
        offClose()
        offDisconnect()
        offPrinters()
        offRegistry()
        offStatus()
        offInfo()
        offLog()
      }
    }

    return () => {
      offOpen()
      offClose()
      offDisconnect()
      offPrinters()
      offRegistry()
      offStatus()
      offInfo()
      offLog()
    }
  }, [refreshMachines, markMachineOffline, markMachineOnline])

  const machines = useMemo(
    () =>
      rawMachines.map((m) => {
        if (m.hasExplicitOnlineFlag || m.isExecuting) {
          return { ...m, isConnected: true }
        }
        const isMarkedOffline =
          offlineKeys.has(m.uniqueKey) ||
          (m.name && offlineNames.has(m.name.toLowerCase()))
        return { ...m, isConnected: !isMarkedOffline }
      }),
    [rawMachines, offlineKeys, offlineNames]
  )

  const selectedMachine = useMemo(
    () => machines.find((m) => m.uniqueKey === selectedKey) || null,
    [machines, selectedKey]
  )

  const value = useMemo(
    () => ({
      wsConnected,
      wsUrl,
      machines,
      machinesLoading,
      selectedKey,
      selectedMachine,
      setSelectedKey,
      registry,
      registryLoading,
      systemStatus,
      systemInfo,
      logs,
      refreshMachines,
      refreshRegistry,
      clearLogs,
      markMachineOffline,
      markMachineOnline,
    }),
    [
      wsConnected,
      wsUrl,
      machines,
      machinesLoading,
      selectedKey,
      selectedMachine,
      registry,
      registryLoading,
      systemStatus,
      systemInfo,
      logs,
      refreshMachines,
      refreshRegistry,
      clearLogs,
      markMachineOffline,
      markMachineOnline,
    ]
  )

  return <CncContext.Provider value={value}>{children}</CncContext.Provider>
}
