import { useApi } from '@/lib/hooks'
import type { FolderLabel } from './labels'
import type { StoreData } from '../store/native'

// useAppFolders: the store's apps and the folders granted to them, so the file manager says
// what /srv/apps/vaultwarden/data is and that /data/影片 is read by Jellyfin
export function useAppFolders(host: string, enabled: boolean) {
  const d = useApi<StoreData>(enabled ? `/api/v1/hosts/${host}/store-apps` : null, [host, enabled])
  return (path: string): FolderLabel | null => {
    const data = d.data
    if (!data) return null
    const p = path.replace(/\/+$/, '') || '/'
    const name = (id: string) => data.catalog.find((m) => m.id === id)?.name ?? id
    if (p === data.root) return { key: 'napp_root' }
    const m = p.match(new RegExp('^' + data.root.replace(/[/]/g, '\\/') + '\\/([^/]+)(?:\\/([^/]+))?$'))
    if (m && data.installed.some((x) => x.id === m[1])) {
      const sub = m[2]
      if (!sub) return { key: 'napp_dir', arg: name(m[1]) }
      if (sub === 'app') return { key: 'napp_app', arg: name(m[1]), danger: true }
      if (['data', 'config', 'cache', 'logs'].includes(sub)) return { key: 'napp_' + sub, arg: name(m[1]) }
    }
    for (const x of data.installed) {
      const g = x.grants.find((g) => g.path === p)
      if (g) return { key: g.write ? 'napp_grant_rw' : 'napp_grant_ro', arg: name(x.id) }
    }
    return null
  }
}
