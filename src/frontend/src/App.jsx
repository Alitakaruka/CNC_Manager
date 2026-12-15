import { useState } from 'react'
import { Toaster } from 'react-hot-toast'
import { LocalizationProvider } from './context/LocalizationContext'
import { CncProvider } from './context/CncContext'
import useCnc from './context/useCnc'
import Header from './components/Header'
import MachinesTable from './components/MachinesTable'
import DevicePanel from './components/DevicePanel'
import LogsPanel from './components/LogsPanel'
import MachinesRegistry from './components/MachinesRegistry'
import ConnectionModal from './components/ConnectionModal'

function AppShell() {
  const [activeTab, setActiveTab] = useState('dashboard')
  const [connectOpen, setConnectOpen] = useState(false)
  const { selectedMachine, setSelectedKey } = useCnc()

  return (
    <div className="min-h-screen bg-slate-50 text-slate-900 dark:bg-slate-950 dark:text-slate-100">
      <Header
        activeTab={activeTab}
        onTabChange={setActiveTab}
        onOpenConnect={() => setConnectOpen(true)}
      />

      <main className="mx-auto max-w-[1600px] px-4 py-5 sm:px-6">
        {activeTab === 'dashboard' ? (
          <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
            <div className="space-y-5 lg:col-span-8">
              <MachinesTable onOpenConnect={() => setConnectOpen(true)} />
              {selectedMachine && (
                <DevicePanel
                  key={selectedMachine.uniqueKey}
                  machine={selectedMachine}
                  onClose={() => setSelectedKey(null)}
                />
              )}
            </div>
            <div className="lg:col-span-4">
              <LogsPanel />
            </div>
          </div>
        ) : (
          <MachinesRegistry />
        )}
      </main>

      <ConnectionModal open={connectOpen} onClose={() => setConnectOpen(false)} />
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
