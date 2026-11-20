import { useCallback, useMemo, useState } from 'react'
import { LANGUAGES, LocalizationContext } from './useLocalization'

function getInitialLanguage() {
  try {
    const saved = localStorage.getItem('language')
    if (saved && LANGUAGES[saved]) return saved
  } catch {
    // ignore storage access issues
  }
  return 'ru'
}

export function LocalizationProvider({ children }) {
  const [language, setLanguage] = useState(getInitialLanguage)

  const changeLanguage = useCallback((lang) => {
    if (!LANGUAGES[lang]) return
    setLanguage(lang)
    try {
      localStorage.setItem('language', lang)
    } catch {
      // ignore
    }
  }, [])

  const t = useCallback(
    (key, params = {}) => {
      const parts = key.split('.')
      let value = LANGUAGES[language].translations
      for (const part of parts) {
        if (value && typeof value === 'object' && part in value) {
          value = value[part]
        } else {
          return key
        }
      }
      if (typeof value !== 'string') return key
      return value.replace(/\{(\w+)\}/g, (match, name) =>
        params[name] !== undefined ? String(params[name]) : match
      )
    },
    [language]
  )

  const value = useMemo(
    () => ({
      language,
      changeLanguage,
      t,
      languages: LANGUAGES,
    }),
    [language, changeLanguage, t]
  )

  return (
    <LocalizationContext.Provider value={value}>
      {children}
    </LocalizationContext.Provider>
  )
}
