// Types of the store's native apps (GET /api/v1/hosts/{host}/store-apps)

export type Text = Record<string, string>
export const tx = (t: Text | undefined, locale: string) => (t ? t[locale] || t['zh-CN'] || t.en || '' : '')

export interface Folder { label: 'user_data' | 'config' | 'cache' | 'logs' | 'media'; backup: 'required' | 'recommended' | 'never'; note?: Text }
export interface GrantDecl { key: string; name: Text; note?: Text; write: boolean; multiple: boolean; required: boolean }
export interface Action { id: string; kind: 'link'; path: string; secret?: string }

export interface Manifest {
  id: string; name: string; category: string; importance: 'critical' | 'recommended' | 'none'
  summary: Text; homepage: string; license: string; version: string; origin: string; docker?: string
  size_mb: number; memory_mb: number; secrets?: string[]
  port: { default: number; health: string }; lan?: boolean; needs_https?: boolean
  folders: Record<string, Folder>; grants?: GrantDecl[]; actions?: Action[]
  import?: { where: 'browser' | 'server'; formats: string[] }
  third_party?: boolean
  trust?: import('@/components/TrustBadge').Trust
  builtin_version?: string // the version built into Berth, when the official catalog offers a newer one
  packages?: { dnf?: string[]; apt?: string[] }
  security?: { preset?: string; clients?: string[]; private_paths?: string[]; login_path?: string }
}

export interface Grant { key: string; path: string; write: boolean }

export interface Installed {
  id: string; version: string; port: number; grants: Grant[]; url?: string
  active: string; mem_bytes: number; previous?: string; data_size: number; dir: string
}

export interface Pointer { id: string; name: string; category: string; template: string; summary: Text; why: Text }
export interface StoreData { catalog: Manifest[]; pointers?: Pointer[]; installed: Installed[]; root: string }

export const FOLDER_ORDER = ['data', 'config', 'cache', 'logs'] as const
