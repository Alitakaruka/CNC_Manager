import { Cpu } from 'lucide-react'

function resolveFirmwareKind({ machine = null, firmware = '', flags = null } = {}) {
  const f = flags || machine?.flags || {}
  const fw = String(firmware || machine?.firmware || '').toLowerCase()

  if (f.isAliPri || fw.includes('alipri') || fw.includes('medusa')) {
    return 'alipri'
  }
  if (f.isKlipper || fw.includes('klipper') || fw.includes('moonraker')) {
    return 'klipper'
  }
  if (f.isMarlin || fw.includes('marlin') || fw.includes('robin')) {
    return 'marlin'
  }
  return 'unknown'
}

function getFirmwareBadgeClasses(kind, selected) {
  if (selected) {
    return 'border-primary-300 bg-primary-100 text-primary-700 dark:border-primary-700 dark:bg-primary-900/50 dark:text-primary-300'
  }

  switch (kind) {
    case 'alipri':
      return 'border-cyan-200 bg-cyan-50 text-cyan-700 dark:border-cyan-800/70 dark:bg-cyan-950/50 dark:text-cyan-300'
    case 'marlin':
      return 'border-sky-200 bg-sky-50 text-sky-700 dark:border-sky-800/70 dark:bg-sky-950/50 dark:text-sky-300'
    case 'klipper':
      return 'border-rose-200 bg-rose-50 text-rose-600 dark:border-rose-800/70 dark:bg-rose-950/50 dark:text-rose-400'
    default:
      return 'border-slate-200 bg-slate-50 text-slate-500 dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400'
  }
}

function AliPriIcon({ className }) {
  return (
    <svg
      className={className}
      viewBox="0 0 24 24"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-label="AliPri"
    >
      <path
        d="M3.2 10.2C3.8 5.6 20.2 5.6 20.8 10.2C18.4 11.7 5.6 11.7 3.2 10.2Z"
        fill="currentColor"
        fillOpacity="0.16"
      />
      <path
        d="M9.4 4.8C5.6 5.2 2.9 7.4 2.7 10.0C2.6 11.2 4.4 11.7 7.4 11.5"
        stroke="currentColor"
        strokeWidth="1.65"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M14.6 4.8C18.4 5.2 21.1 7.4 21.3 10.0C21.4 11.2 19.6 11.7 16.6 11.5"
        stroke="currentColor"
        strokeWidth="1.65"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
      <path
        d="M6.0 11.6C5.1 13.7 3.3 14.6 2.8 17.4"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
      <path
        d="M9.0 11.7C7.6 13.8 9.8 15.5 8.1 17.8C7.1 19.1 7.9 20.2 7.2 21.2"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
      <path
        d="M12.0 11.8C10.9 14.0 13.1 16.1 12.0 18.5C11.3 19.8 12.2 20.7 12.0 21.6"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
      <path
        d="M15.0 11.7C16.4 13.8 14.2 15.5 15.9 17.8C16.9 19.1 16.1 20.2 16.8 21.2"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
      <path
        d="M18.0 11.6C18.9 13.7 20.7 14.6 21.2 17.4"
        stroke="currentColor"
        strokeWidth="1.5"
        strokeLinecap="round"
      />
    </svg>
  )
}

function MarlinIcon({ className }) {
  return (
    <svg
      className={className}
      viewBox="0 0 24 24"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-label="Marlin"
    >
      <path
        d="M22.6 5.9L17.3 7.7C16.0 5.3 13.5 3.4 10.9 3.5C11.5 5.1 10.9 6.8 9.4 8.2C7.4 10.0 6.1 12.3 5.3 14.9C3.8 13.9 2.5 13.6 1.7 14.2C2.9 15.4 3.8 16.5 4.4 17.4C3.4 18.6 2.8 19.9 3.2 21.3C5.0 20.3 6.2 18.7 6.8 16.8C8.4 14.9 10.6 13.5 12.9 12.6L12.3 15.5C13.9 14.7 15.1 13.3 15.6 11.7C16.8 11.0 17.7 10.1 18.3 9.1L22.6 5.9Z"
        fill="currentColor"
      />
    </svg>
  )
}

function KlipperIcon({ className }) {
  return (
    <svg
      className={className}
      viewBox="0 0 24 24"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      aria-label="Klipper"
    >
      <path d="M5.2 3.5H9.2V20.5H5.2V3.5Z" fill="currentColor" />
      <path d="M15.0 3.5H19.6L12.9 11.9H9.2L15.0 3.5Z" fill="currentColor" />
      <path
        d="M9.2 11.9H13.2L19.8 20.5H15.0L9.2 11.9Z"
        fill="currentColor"
        fillOpacity="0.72"
      />
    </svg>
  )
}

export default function MachineIcon({
  machine = null,
  firmware = '',
  flags = null,
  className = 'h-5 w-5',
}) {
  const kind = resolveFirmwareKind({ machine, firmware, flags })

  if (kind === 'alipri') {
    return <AliPriIcon className={className} />
  }
  if (kind === 'marlin') {
    return <MarlinIcon className={className} />
  }
  if (kind === 'klipper') {
    return <KlipperIcon className={className} />
  }
  return <Cpu className={className} />
}

export function MachineIconBadge({
  machine = null,
  selected = false,
  size = 'md',
}) {
  const kind = resolveFirmwareKind({ machine })
  const boxClass = size === 'lg' ? 'h-10 w-10' : 'h-9 w-9'
  const iconClass = size === 'lg' ? 'h-6 w-6' : 'h-5 w-5'

  return (
    <div
      className={`flex ${boxClass} shrink-0 items-center justify-center rounded-xl border ${getFirmwareBadgeClasses(
        kind,
        selected
      )}`}
      title={machine?.firmware || undefined}
    >
      <MachineIcon machine={machine} className={iconClass} />
    </div>
  )
}
