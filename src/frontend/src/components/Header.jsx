import { useEffect, useState } from 'react'
import {
  Activity,
  Clock,
  FileBarChart2,
  LayoutDashboard,
  Loader2,
  Moon,
  Plus,
  SlidersHorizontal,
  Sun,
  Wifi,
  WifiOff,
} from 'lucide-react'
import CncLogo from './CncLogo'
import useCnc from '../context/useCnc'
import useLocalization from '../context/useLocalization'

function getInitialDark() {
  try {
    return localStorage.getItem('theme') === 'dark'
  } catch {
    return false
  }
}

export default function Header({ activeTab, onTabChange, onOpenAddDevice }) {
  const { wsConnected, wsConnecting, wsUrl, reconnectWs, systemStatus, systemInfo, machines } =
    useCnc()
  const { language, changeLanguage, t } = useLocalization()
  const [isDark, setIsDark] = useState(getInitialDark)

  useEffect(() => {
    document.documentElement.classList.toggle('dark', isDark)
    try {
      localStorage.setItem('theme', isDark ? 'dark' : 'light')
    } catch {
      // ignore
    }
  }, [isDark])

  const onlineCount =
    machines.length > 0
      ? machines.filter((m) => m.isConnected).length
      : systemStatus.online
  const workingCount =
    machines.length > 0
      ? machines.filter((m) => m.isConnected && m.isExecuting).length
      : systemStatus.printing

  const navItems = [
    { id: 'dashboard', label: t('nav.dashboard'), icon: LayoutDashboard },
    { id: 'reports', label: t('nav.reports'), icon: FileBarChart2 },
    { id: 'settings', label: t('nav.settings'), icon: SlidersHorizontal },
  ]

  return (
    <header className="sticky top-0 z-40 border-b border-slate-200/80 bg-white/85 backdrop-blur-md dark:border-slate-800/80 dark:bg-slate-900/85">
      <div className="mx-auto flex h-16 max-w-[1600px] items-center justify-between gap-4 px-4 sm:px-6">
        {/* Brand & WS status */}
        <div className="flex items-center gap-3 min-w-0">
          <div className="relative flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-primary-600 text-white shadow-sm">
            <CncLogo className="h-5 w-5" />
            <span
              className={`absolute -right-0.5 -top-0.5 h-2.5 w-2.5 rounded-full ring-2 ring-white dark:ring-slate-900 ${
                wsConnected
                  ? 'bg-emerald-500'
                  : wsConnecting
                    ? 'bg-amber-500 animate-pulse'
                    : 'bg-rose-500'
              }`}
              title={wsUrl || undefined}
            />
          </div>
          <div className="min-w-0">
            <h1 className="truncate text-sm font-bold tracking-tight text-slate-900 dark:text-slate-100">
              {t('header.title')}
            </h1>
            {wsConnected ? (
              <div
                className="flex items-center gap-1.5 text-[11px] text-slate-500 dark:text-slate-400"
                title={wsUrl || undefined}
              >
                <Wifi className="h-3 w-3 text-emerald-500" />
                <span>{t('header.wsOnline')}</span>
              </div>
            ) : (
              <button
                type="button"
                onClick={reconnectWs}
                className="flex items-center gap-1.5 text-[11px] text-slate-500 hover:text-primary-600 dark:text-slate-400 dark:hover:text-primary-400 transition-colors"
                title={
                  wsUrl
                    ? `${wsUrl} — ${t('header.wsReconnectHint')}`
                    : t('header.wsReconnectHint')
                }
              >
                {wsConnecting ? (
                  <>
                    <Loader2 className="h-3 w-3 animate-spin text-amber-500" />
                    <span>{t('header.wsConnecting')}</span>
                  </>
                ) : (
                  <>
                    <WifiOff className="h-3 w-3 text-rose-500" />
                    <span>{t('header.wsOffline')}</span>
                  </>
                )}
              </button>
            )}
          </div>
        </div>

        {/* Navigation */}
        <nav className="flex items-center rounded-xl bg-slate-100 p-1 dark:bg-slate-800/80">
          {navItems.map((item) => {
            const NavIcon = item.icon
            const active = activeTab === item.id
            return (
              <button
                key={item.id}
                type="button"
                onClick={() => onTabChange(item.id)}
                className={`flex items-center gap-1.5 rounded-lg px-3 py-1.5 text-xs sm:text-sm font-medium transition-all ${
                  active
                    ? 'bg-white text-slate-900 shadow-sm dark:bg-slate-900 dark:text-slate-100'
                    : 'text-slate-600 hover:text-slate-900 dark:text-slate-400 dark:hover:text-slate-100'
                }`}
              >
                <NavIcon className="h-4 w-4" />
                <span>{item.label}</span>
              </button>
            )
          })}
        </nav>

        {/* Telemetry & Actions */}
        <div className="flex items-center gap-2 sm:gap-3">
          <div className="hidden lg:flex items-center gap-3 rounded-xl border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs text-slate-600 dark:border-slate-800 dark:bg-slate-800/50 dark:text-slate-300">
            <span className="flex items-center gap-1.5">
              <span className="h-2 w-2 rounded-full bg-emerald-500" />
              {t('header.online')}: <strong className="font-mono">{onlineCount}</strong>
            </span>
            <span className="h-3 w-px bg-slate-200 dark:bg-slate-700" />
            <span className="flex items-center gap-1.5">
              <Activity className="h-3.5 w-3.5 text-amber-500" />
              {t('header.working')}: <strong className="font-mono">{workingCount}</strong>
            </span>
            <span className="h-3 w-px bg-slate-200 dark:bg-slate-700" />
            <span className="flex items-center gap-1.5" title={t('header.uptime')}>
              <Clock className="h-3.5 w-3.5 text-slate-400" />
              <span className="font-mono">{systemInfo.uptime || '0d 0h 0m'}</span>
            </span>
          </div>

          {/* Language toggle */}
          <button
            type="button"
            onClick={() => changeLanguage(language === 'ru' ? 'en' : 'ru')}
            className="h-9 rounded-lg border border-slate-200 px-2.5 text-xs font-semibold text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 transition-colors"
            title="RU / EN"
          >
            {language.toUpperCase()}
          </button>

          {/* Theme toggle */}
          <button
            type="button"
            onClick={() => setIsDark((v) => !v)}
            aria-label={t('header.toggleTheme')}
            title={t('header.toggleTheme')}
            className="flex h-9 w-9 items-center justify-center rounded-lg border border-slate-200 text-slate-600 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800 transition-colors"
          >
            {isDark ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
          </button>

          {/* Add device button */}
          <button
            type="button"
            onClick={onOpenAddDevice}
            className="btn-primary h-9 px-3 text-xs sm:text-sm"
          >
            <Plus className="h-4 w-4" />
            <span className="hidden sm:inline">{t('header.addDevice')}</span>
          </button>
        </div>
      </div>
    </header>
  )
}
