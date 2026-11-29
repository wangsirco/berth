// The home page each person arranges: widgets (order and size), starred pages, own shortcuts.
// Kept on the server (GET/PUT /api/v1/me/home) so it follows them to every browser; one copy
// in memory shared by the home page and the star buttons, saved a moment after each change.
import { useEffect, useState } from 'react'
import { get, put } from './api'

export type WidgetType = 'todo' | 'shortcuts' | 'load' | 'traffic' | 'health' | 'security' | 'site_report' | 'summary' | 'apps' | 'server' | 'memory' | 'sites' | 'ai'
export type Size = 's' | 'm' | 'l'
export interface Widget { id: string; type: WidgetType; size: Size }
export interface Star { path: string } // the page after /<host>/, with its query (files?path=/srv)
export interface Shortcut { id: string; title: string; url: string }
export interface HomeLayout { v: 1; widgets: Widget[]; stars: Star[]; links: Shortcut[] }

// which sizes each widget can take (s = a quarter of the row, m = half, l = the whole row)
export const WIDGETS: Record<WidgetType, Size[]> = {
  todo: ['m', 'l'],
  shortcuts: ['m', 'l'],
  load: ['s', 'm'],
  traffic: ['s'],
  health: ['s'],
  security: ['s', 'm'],
  site_report: ['m', 'l'],
  summary: ['m', 'l'],
  apps: ['m', 'l'],
  server: ['m', 'l'],
  memory: ['m', 'l'],
  sites: ['l'],
  ai: ['l'],
}
export const WIDGET_ORDER = Object.keys(WIDGETS) as WidgetType[]

const w = (type: WidgetType, size: Size): Widget => ({ id: type, type, size })
// a calm start: what needs doing (and what an AI assistant is doing — empty when none is), the shortcuts, the load and the sites at a glance — no wall of cards
export const defaultLayout = (): HomeLayout => ({
  v: 1,
  widgets: [w('todo', 'l'), w('ai', 'l'), w('shortcuts', 'l'), w('load', 'm'), w('site_report', 'm'), w('security', 'm'), w('traffic', 's'), w('health', 's'), w('apps', 'm'), w('server', 'm')],
  stars: [],
  links: [],
})

function clean(x: unknown): HomeLayout {
  const d = defaultLayout()
  if (!x || typeof x !== 'object') return d
  const o = x as Partial<HomeLayout>
  const widgets = Array.isArray(o.widgets) ? o.widgets.filter((v) => v && WIDGETS[v.type]).map((v) => ({ ...v, size: WIDGETS[v.type].includes(v.size) ? v.size : WIDGETS[v.type][0] })) : d.widgets
  return {
    v: 1,
    widgets,
    stars: Array.isArray(o.stars) ? o.stars.filter((s) => s && typeof s.path === 'string') : [],
    links: Array.isArray(o.links) ? o.links.filter((l) => l && typeof l.url === 'string') : [],
  }
}

let cur: HomeLayout | null = null
let loading: Promise<void> | null = null
let timer: ReturnType<typeof setTimeout> | undefined
const subs = new Set<(l: HomeLayout) => void>()

function load() {
  loading ??= get<{ layout: unknown }>('/api/v1/me/home')
    .then((r) => { cur = clean(r.layout) })
    .catch(() => { cur = defaultLayout() })
    .then(() => subs.forEach((f) => f(cur!)))
  return loading
}

export function setHomeLayout(fn: (l: HomeLayout) => HomeLayout) {
  cur = clean(fn(cur ?? defaultLayout()))
  subs.forEach((f) => f(cur!))
  clearTimeout(timer)
  const save = cur
  timer = setTimeout(() => void put('/api/v1/me/home', { layout: save }).catch(() => {}), 500)
}

export function resetHomeLayout() {
  setHomeLayout((l) => ({ ...defaultLayout(), stars: l.stars, links: l.links }))
}

export function useHomeLayout(): HomeLayout | null {
  const [l, setL] = useState(cur)
  useEffect(() => {
    subs.add(setL)
    if (!cur) void load()
    else setL(cur)
    return () => { subs.delete(setL) }
  }, [])
  return l
}

export const toggleStar = (path: string) =>
  setHomeLayout((l) => ({ ...l, stars: l.stars.some((s) => s.path === path) ? l.stars.filter((s) => s.path !== path) : [...l.stars, { path }] }))

// for tests: forget the copy in memory
export const _resetHomeCache = () => { cur = null; loading = null }
