import { useState } from 'react'
import { Toaster } from 'react-hot-toast'
import { LocalizationProvider } from './context/LocalizationContext'
import { CncProvider } from './context/CncContext'
import useCnc from './context/useCnc'
import Header from './components/Header'
import MachinesTable from './components/MachinesTable'
import DevicePanel from './components/DevicePanel'
import LogsPanel from './components/LogsPanel'
import ReportsPage from './components/ReportsPage'
import DeviceSettingsPage from './components/DeviceSettingsPage'
import DeviceSettingsModal from './components/DeviceSettingsModal'

function AppShell() {
  const [activeTab, setActiveTab] = useState('dashboard')
  const [reportMachineKey, setReportMachineKey] = useState('all')
  const [settingsModalOpen, setSettingsModalOpen] = useState(false)
  const [editingMachine, setEditingMachine] = useState(null)
  const { selectedMachine, setSelectedKey } = useCnc()

  const handleTabChange = (nextTab) => {
    if (nextTab === 'reports' && activeTab !== 'reports') {
      setReportMachineKey('all')
    }
    setActiveTab(nextTab)
  }

  const handleOpenMachineReport = (uniqueKey) => {
    setReportMachineKey(uniqueKey || 'all')
    setActiveTab('reports')
  }

  const handleSelectMachineFromReport = (uniqueKey) => {
    if (uniqueKey) setSelectedKey(uniqueKey)
    setActiveTab('dashboard')
  }

  const handleOpenAddDevice = () => {
    setEditingMachine(null)
    setSettingsModalOpen(true)
  }

  const handleOpenEditDevice = (machine) => {
    setEditingMachine(machine)
    setSettingsModalOpen(true)
  }

  const handleCloseModal = () => {
    setSettingsModalOpen(false)
    setEditingMachine(null)
  }

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <Header
        activeTab={activeTab}
        onTabChange={handleTabChange}
        onOpenAddDevice={handleOpenAddDevice}
      />

      <main className="mx-auto max-w-[1600px] px-4 py-5 sm:px-6">
        {activeTab === 'dashboard' ? (
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
            <div className="space-y-5 lg:col-span-8">
              <MachinesTable
                onOpenAddDevice={handleOpenAddDevice}
                onEditDevice={handleOpenEditDevice}
              />
              {selectedMachine && (
                <DevicePanel
                  key={selectedMachine.uniqueKey}
                  machine={selectedMachine}
                  onClose={() => setSelectedKey(null)}
                  onEditDevice={handleOpenEditDevice}
                  onOpenReport={handleOpenMachineReport}
                />
              )}
            </div>
            <div className="lg:col-span-4">
              <LogsPanel />
            </div>
          </div>
        ) : activeTab === 'reports' ? (
          <ReportsPage
            initialMachineKey={reportMachineKey}
            onSelectMachineForControl={handleSelectMachineFromReport}
          />
        ) : (
          <DeviceSettingsPage
            onAddDevice={handleOpenAddDevice}
            onEditDevice={handleOpenEditDevice}
          />
        )}
      </main>

      <DeviceSettingsModal
        open={settingsModalOpen}
        machine={editingMachine}
        onClose={handleCloseModal}
      />
    </div>
  )
}

export default function App() {
  return (
    <LocalizationProvider>
      <CncProvider>
        <AppShell />
        <Toaster
          position="top-right"
          toastOptions={{
            duration: 3500,
            className:
              '!bg-slate-900 !text-slate-100 !text-xs !font-medium !rounded-xl !border !border-slate-700 !shadow-lg',
          }}
        />
      </CncProvider>
    </LocalizationProvider>
  )
}
