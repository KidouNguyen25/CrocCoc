import { createRoot } from 'react-dom/client'
import { App } from './App'
import { loadLanguage, setLanguage } from './i18n.ts'
import { applyTheme, loadTheme } from './utils/theme.ts'
import './style.css'

const lang = loadLanguage(window.localStorage)
setLanguage(lang)
document.documentElement.lang = lang
applyTheme(loadTheme(window.localStorage))

createRoot(document.getElementById('root')!).render(<App />)
