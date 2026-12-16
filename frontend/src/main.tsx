import { createRoot } from 'react-dom/client'
import { App } from './App'
import { loadLanguage, setLanguage } from './i18n.ts'
import './style.css'

setLanguage(loadLanguage(window.localStorage))
document.documentElement.lang = loadLanguage(window.localStorage)

createRoot(document.getElementById('root')!).render(<App />)
