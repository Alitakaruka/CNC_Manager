import { Box, Droplet, Flame, Layers, Printer, Settings } from 'lucide-react'

export default function MachineIcon({ type = '', className = 'h-5 w-5' }) {
  const normalized = String(type || '').toUpperCase()

  if (normalized.includes('FDM') || normalized === '3D PRINTER') {
    return <Box className={className} />
  }
  if (normalized.includes('LASER')) {
    return <Flame className={className} />
  }
  if (normalized.includes('SLA')) {
    return <Droplet className={className} />
  }
  if (normalized.includes('SLS')) {
    return <Layers className={className} />
  }
  if (normalized.includes('MILL')) {
    return <Settings className={className} />
  }
  return <Printer className={className} />
}
