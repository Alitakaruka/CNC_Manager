import { createContext, useContext } from 'react'

export const CncContext = createContext(null)

export function useCnc() {
  const ctx = useContext(CncContext)
  if (!ctx) {
    throw new Error('useCnc must be used within CncProvider')
  }
  return ctx
}

export default useCnc
