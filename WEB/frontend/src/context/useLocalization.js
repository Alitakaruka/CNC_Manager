import { createContext, useContext } from 'react'
import ru from '../locales/ru'
import en from '../locales/en'

export const LANGUAGES = {
  ru: { code: 'ru', label: 'RU', name: 'Русский', translations: ru },
  en: { code: 'en', label: 'EN', name: 'English', translations: en },
}

export const LocalizationContext = createContext(null)

export function useLocalization() {
  const ctx = useContext(LocalizationContext)
  if (!ctx) {
    throw new Error('useLocalization must be used within LocalizationProvider')
  }
  return ctx
}

export default useLocalization
