import { Activity, ArchiveRestore, Globe, Shield } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath } from '@/components/shell/host'
import { Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { ago } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { JobDialog, TargetDialog } from '@/pages/backup/BackupPage'

interface Protect {
  backup?: { job_id: number; job: string; last?: number; status?: string }
  source?: { type: string; ref: string }
  uptime: { id: number; name: string; up?: boolean }[]
  sites: { id: number; domain: string; preset?: string }[]
  hint?: string
  lan?: string[]
}

// ObjectProtect: the same four things on every object's page — is it backed up, is it
// watched, who may reach it, and how it is reached — each with the action that fixes it.
export function ObjectProtect({ host, type, id, name }: { host: string; type: 'site' | 'compose' | 'project' | 'napp' | 'db' | 'vm'; id: string; name: string }) {
  const t = useT()
  const run = useChange()
  const d = useApi<Protect>(`/api/v1/hosts/${host}/objects/${type}/${encodeURIComponent(id)}/protect`, [host, type, id])
  const targets = useApi<{ targets: { id: number; name: string; kind: string; where: string }[] }>('/api/v1/backups')
  useEvents(['change.done'], () => void d.reload())
  const [job, setJob] = useState(false)
  const [target, setTarget] = useState(false)
  // a job needs a destination: with none yet, make it first
  const addBackup = () => ((targets.data?.targets.length ?? 0) > 0 ? setJob(true) : setTarget(true))
  if (!d.data) return null
  const p = d.data
  const card = (Icon: typeof Shield, title: string, state: ReactNode, action: ReactNode, tone?: 'ok' | 'warn') => (
    <div className="flex flex-col gap-1.5 rounded-[var(--radius-box)] border border-line bg-card p-3 text-[12.5px]">
      <div className="flex items-center gap-1.5 text-[13px] font-semibold"><Icon className="size-4 text-acc" />{title}</div>
      <div className={tone === 'warn' ? 'text-warn' : 'text-mute'}>{state}</div>
      <div className="mt-auto">{action}</div>
    </div>
  )
  const lastOK = p.backup?.status === 'done' || p.backup?.status === 'ok'
  return (
    <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4" data-object-protect={type + ':' + id}>
      {card(ArchiveRestore, t('prot.backup'),
        p.hint === 'vm_snapshots' ? t('prot.vm_snapshots')
          : p.backup ? <>{t('prot.backed_by', { job: p.backup.job })}{p.backup.last ? ' · ' + ago(p.backup.last, t) + ' · ' + t(lastOK ? 'prot.last_ok' : 'prot.last_bad') : ''}</>
            : p.source ? t('prot.no_backup') : t('prot.backup_na'),
        p.backup ? <Button size="sm" onClick={() => run('backup.run', { id: p.backup!.job_id }, { host: 'local' })}>{t('prot.backup_now')}</Button>
          : p.source && <Button size="sm" variant="primary" onClick={addBackup}>{t('prot.add_backup')}</Button>,
        p.backup && !lastOK && p.backup.last ? 'warn' : !p.backup && p.source ? 'warn' : undefined)}
      {card(Activity, t('prot.uptime'),
        p.uptime.length ? p.uptime.map((u) => <span key={u.id} className="mr-1.5 inline-flex items-center gap-1">{u.name} <Pill tone={u.up === false ? 'warn' : 'ok'}>{u.up === false ? t('prot.down') : t('prot.up')}</Pill></span>)
          : p.sites.length ? t('prot.no_uptime') : t('prot.uptime_na'),
        p.uptime.length === 0 && p.sites.length > 0 && <Button size="sm" onClick={() => {
          const s = p.sites[0]
          run('uptime.set', { name: s.domain, kind: 'http', target: 'https://' + s.domain, interval: 60 }, { host: 'local' })
        }}>{t('prot.add_uptime')}</Button>,
        p.uptime.length === 0 && p.sites.length > 0 ? 'warn' : undefined)}
      {card(Shield, t('prot.security'),
        p.sites.length ? p.sites.map((s) => <span key={s.id} className="mr-1.5">{s.domain}{s.preset ? ' · ' + t('secu.preset_' + s.preset) : ' · ' + t('prot.no_preset')}</span>) : t('prot.security_na'),
        p.sites[0] && <Link to={hostPath(host, 'sites/s/' + p.sites[0].id + '?sec=protect')}><Button size="sm">{t('prot.security_set')}</Button></Link>)}
      {card(Globe, t('prot.reach'),
        p.sites.length || p.lan?.length ? <>
          {p.sites.map((s) => <Link key={s.id} className="mr-1.5 text-acc hover:underline" to={hostPath(host, 'sites/s/' + s.id + '?sec=access')}>{s.domain}</Link>)}
          {p.lan?.map((u) => <a key={u} className="num mr-1.5 text-acc hover:underline" href={u} target="_blank" rel="noreferrer">{u.replace(/^http:\/\//, '')}</a>)}
        </> : t('prot.no_site'),
        null)}
      {target && <TargetDialog onClose={() => setTarget(false)} onDone={() => { setTarget(false); void targets.reload().then(() => setJob(true)) }} />}
      {job && <JobDialog targets={(targets.data?.targets ?? []) as never} prefill={{ name, sources: [p.source!] as never }} onClose={() => setJob(false)} onDone={() => { setJob(false); void d.reload() }} />}
    </div>
  )
}
