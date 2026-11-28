import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'

export type Theme = 'system' | 'light' | 'dark'

// Accent colours: each a light-mode and a dark-mode set (button, hover, text on it, tint)
export const ACCENTS = {
  teal: { light: ['#1f6f5c', '#2a8a72', '#ffffff', '#e2efe8'], dark: ['#5cc1a3', '#71cdb1', '#0e2a22', '#1d3a31'] },
  blue: { light: ['#2c5fa8', '#3a72c2', '#ffffff', '#e3ebf6'], dark: ['#7aa7e8', '#92b8ee', '#0f2240', '#1c2c45'] },
  violet: { light: ['#5b4bb0', '#6e5dc7', '#ffffff', '#ebe7f7'], dark: ['#a99aef', '#bbaef3', '#1f1745', '#2a2448'] },
  amber: { light: ['#9a5b12', '#b36c1a', '#ffffff', '#f6ecdd'], dark: ['#e8ac5c', '#efbd78', '#33200a', '#3a2a17'] },
  rose: { light: ['#a83a5c', '#c0496e', '#ffffff', '#f7e4ea'], dark: ['#ec8fae', '#f1a5bf', '#3d1222', '#3d2129'] },
  graphite: { light: ['#3d3c37', '#55534c', '#ffffff', '#ebe9e3'], dark: ['#c9c6bb', '#d8d5cb', '#1e1d1a', '#2d2c28'] },
} as const
export type Accent = keyof typeof ACCENTS

const Ctx = createContext<{ theme: Theme; setTheme: (t: Theme) => void; dark: boolean; accent: Accent; setAccent: (a: Accent) => void }>({ theme: 'system', setTheme: () => {}, dark: false, accent: 'teal', setAccent: () => {} })

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<Theme>(() => (localStorage.getItem('berth.theme') as Theme) || 'system')
  const [accent, setAccent] = useState<Accent>(() => {
    const a = localStorage.getItem('berth.accent') as Accent
    return a && a in ACCENTS ? a : 'teal'
  })
  const [sysDark, setSysDark] = useState(() => matchMedia('(prefers-color-scheme: dark)').matches)
  useEffect(() => {
    const mq = matchMedia('(prefers-color-scheme: dark)')
    const on = () => setSysDark(mq.matches)
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])
  const dark = theme === 'dark' || (theme === 'system' && sysDark)
  useEffect(() => {
    document.documentElement.classList.toggle('dark', dark)
    localStorage.setItem('berth.theme', theme)
  }, [dark, theme])
  useEffect(() => {
    const st = document.documentElement.style
    if (accent === 'teal') {
      for (const k of ['--acc', '--acc-2', '--acc-fg', '--tint']) st.removeProperty(k) // the stylesheet's own
    } else {
      const [a, a2, fg, tint] = ACCENTS[accent][dark ? 'dark' : 'light']
      st.setProperty('--acc', a); st.setProperty('--acc-2', a2); st.setProperty('--acc-fg', fg); st.setProperty('--tint', tint)
    }
    localStorage.setItem('berth.accent', accent)
  }, [accent, dark])
  return <Ctx.Provider value={{ theme, setTheme, dark, accent, setAccent }}>{children}</Ctx.Provider>
}

export const useTheme = () => useContext(Ctx)
