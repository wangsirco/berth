import { Check, Copy, Database, Eye, EyeOff } from 'lucide-react'
import { useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { Box, Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Select } from '@/components/ui/Field'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { NativeInstallDialog } from '../db/DbNative'
import type { Site } from './types'

interface SiteDB { instance: number; instance_name?: string; engine?: string; name: string; user: string; password?: string; addr: string; created_at: number; gone?: boolean }
export interface DbServer { id: number; name: string; engine: string }

export const mysqlOf = (l?: DbServer[]) => (l ?? []).filter((d) => d.engine === 'mysql' || d.engine === 'mariadb')

// CopyText: a value in monospace with a copy button (and, for secrets, a show button)
function CopyText({ value, secret }: { value: string; secret?: boolean }) {
  const t = useT()
  const [shown, setShown] = useState(!secret)
  const [copied, setCopied] = useState(false)
  return (
    <span className="inline-flex min-w-0 items-center gap-1.5">
      <code className="num min-w-0 truncate text-[12.5px]">{shown ? value : '•'.repeat(12)}</code>
      {secret && <button type="button" className="text-mute hover:text-fg" aria-label={t(shown ? 'sitedb.hide' : 'sitedb.show')} onClick={() => setShown(!shown)}>{shown ? <EyeOff className="size-3.5" /> : <Eye className="size-3.5" />}</button>}
      <button type="button" className="text-mute hover:text-fg" aria-label={t('common.copy')}
        onClick={() => { void navigator.clipboard?.writeText(value); setCopied(true); setTimeout(() => setCopied(false), 1500) }}>
        {copied ? <Check className="size-3.5 text-ok" /> : <Copy className="size-3.5" />}
      </button>
    </span>
  )
}

const Row = ({ k, children }: { k: string; children: React.ReactNode }) => (
  <div className="grid grid-cols-[130px_1fr] items-center gap-2 border-b border-line px-4 py-2 text-[13px] last:border-b-0"><span className="text-mute">{k}</span><span className="min-w-0">{children}</span></div>
)

// SiteDb: the database a PHP site uses, with what an installer (WordPress and the like)
// asks for; or a way to make one when the site has none yet.
export function SiteDb({ s, host, manage }: { s: Site; host: string; manage: boolean }) {
  const t = useT()
  const run = useChange()
  const d = useApi<{ items: SiteDB[] }>(`/api/v1/hosts/${host}/sites/${s.id}/db`, [host, s.id])
  const servers = useApi<{ items: DbServer[] }>(manage ? `/api/v1/hosts/${host}/databases` : null, [host, manage])
  useEvents(['change.done'], () => void d.reload())
  const [pick, setPick] = useState(0)
  const [install, setInstall] = useState(false)
  const items = d.data?.items ?? []
  const mysql = mysqlOf(servers.data?.items)
  const chosen = pick || mysql[0]?.id || 0
  if (!d.data) return null
  return (
    <Box title={<span className="inline-flex items-center gap-1.5"><Database className="size-4 text-acc" />{t('sitedb.title')}</span>}>
      {items.map((x) => (
        <div key={x.name} className="border-b border-line last:border-b-0">
          {x.gone && <div className="px-4 pt-2"><Notice tone="warn">{t('sitedb.gone')}</Notice></div>}
          <Row k={t('sitedb.host')}><CopyText value={x.addr} /></Row>
          <Row k={t('sitedb.name')}><CopyText value={x.name} /></Row>
          <Row k={t('sitedb.user')}><CopyText value={x.user} /></Row>
          <Row k={t('sitedb.password')}>{x.password ? <CopyText value={x.password} secret /> : <span className="text-mute">{t('sitedb.password_hidden')}</span>}</Row>
          <Row k={t('sitedb.server')}><span className="text-[12.5px]">{x.instance_name || '—'}{x.engine ? ` · ${x.engine === 'mariadb' ? 'MariaDB' : 'MySQL'}` : ''} · {t('sitedb.charset')}</span></Row>
        </div>
      ))}
      {items.length > 0 && <p className="px-4 py-2.5 text-[12px] text-mute">{t('sitedb.hint')}</p>}
      {items.length === 0 && (
        <div className="space-y-2 px-4 py-3 text-[13px]">
          <p className="text-mute">{t('sitedb.none')}</p>
          {manage && (servers.data && mysql.length === 0 ? (
            <div className="flex flex-wrap items-center gap-2 text-[12.5px]"><span className="text-warn">{t('php.need_db')}</span>
              <Button size="sm" onClick={() => setInstall(true)}>{t('php.install_db')}</Button></div>
          ) : mysql.length > 0 && (
            <div className="flex flex-wrap items-center gap-2">
              {mysql.length > 1 && <Select className="w-auto" value={String(chosen)} onChange={(e) => setPick(Number(e.target.value))} aria-label={t('sitedb.server')}>
                {mysql.map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}</Select>}
              <Button size="sm" variant="primary" onClick={() => run('site.db_create', { id: s.id, instance: chosen }, { host, onDone: () => void d.reload() })}>
                <Database className="size-3.5" />{t('sitedb.create', { server: mysql.find((m) => m.id === chosen)?.name ?? '' })}</Button>
            </div>
          ))}
        </div>
      )}
      {install && <NativeInstallDialog onClose={() => { setInstall(false); void servers.reload() }} />}
    </Box>
  )
}
