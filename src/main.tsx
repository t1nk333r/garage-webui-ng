import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import App from './app/app.tsx'
import appStore from './stores/app-store'

// Apply the stored theme and design before the first render, so a reload never
// paints a frame in the other design before ThemeProvider's effect runs.
const { theme, design } = appStore.getState()
document.documentElement.setAttribute('data-theme', theme)
document.documentElement.setAttribute('data-design', design)

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <App />
  </StrictMode>,
)
