import { useState } from 'react'
import { useApi, useInterval, useMedia } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { Activity, Anchor, ArchiveRestore, ArrowDown, ArrowUp, ListChecks, Ship, ShieldQuestion } from 'lucide-react'
import { cx } from '../ui/cx'
import { ago, bytes, rate } from '@/lib/format'
import { netRx, netTx, rootDisk, useHostLive } from '@/lib/useHostLive'
import { hostPath, useHost } from './host'
import { Link } from 'react-router-dom'
import { can, useAuth } from '@/lib/auth'
import type { UpdateStatus } from '@/pages/settings/Updates'

interface SB { online: boolean; queue: { running: number; waiting: number }; pending: number; wharf: { name: string; state: string; last_seen: number } | null; public_ip: null; last_backup: { at: number; status: string } | null; version: string }

export function StatusBar({ onTasks, onPending }: { onTasks: () => void; onPending: () => void }) {
  const t = useT()
  const { host } = useHost()
  const sb = useApi<SB>(`/api/v1/statusbar?host=${encodeURIComponent(host)}`, [host])
  useInterval(sb.reload, 15000)
  useEvents(['task.update', 'change.pending', 'change.done', 'backup.run'], () => void sb.reload())
  const { user } = useAuth()
  const upd = useApi<UpdateStatus>(can(user, 'settings.manage') ? '/api/v1/update/status' : null).data
  const phone = useMedia('(max-width: 640px)')
  const [open, setOpen] = useState(false)
  const d = sb.data
  const live = useHostLive(host, 1).last
  const psv = useApi<{ items: { key: string; group: string; state: string }[] }>(can(user, 'containers.view') ? `/api/v1/hosts/${host}/panel-services` : null, [host])
  useInterval(() => { if (document.visibilityState === 'visible') void psv.reload() }, 60000)
  const psvBad = (psv.data?.items ?? []).filter((s) => s.group === 'core' && !['active', 'standby', 'installing'].includes(s.state)).length
  const disk = live && rootDisk(live)
  // a small ring: how full, coloured by how worrying
  const ring = (frac: number, label: string, value: string, warn = 0.85, bad = 0.95) => {
    const f = Math.max(0, Math.min(1, frac)), c = 2 * Math.PI * 8
    const col = f >= bad ? 'var(--bad)' : f >= warn ? 'var(--warn)' : 'var(--acc)'
    return (
      <span className="inline-flex items-center gap-1.5" title={label}>
        <svg viewBox="0 0 20 20" className="size-[22px] -rotate-90"><circle cx="10" cy="10" r="8" fill="none" stroke="var(--line)" strokeWidth="3" />
          <circle cx="10" cy="10" r="8" fill="none" stroke={col} strokeWidth="3" strokeLinecap="round" strokeDasharray={`${f * c} ${c}`} style={{ transition: 'stroke-dasharray .6s' }} /></svg>
        <span className="flex flex-col leading-[1.1]"><span className="text-[10.5px] text-mute">{label}</span><b className="num text-[12px] font-semibold text-fg">{value}</b></span>
      </span>
    )
  }
  const chip = (icon: React.ReactNode, label: React.ReactNode, tone?: 'ok' | 'warn' | 'bad', to?: string, onClick?: () => void, testid?: string) => {
    const cls = cx('inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-[12px] hover:border-acc', tone === 'bad' ? 'border-bad/50 text-bad' : tone === 'warn' ? 'border-warn/50 text-warn' : 'border-line text-mute hover:text-fg')
    return to ? <Link to={to} className={cls} data-status={testid}>{icon}{label}</Link> : <button type="button" onClick={onClick} className={cls} data-status={testid}>{icon}{label}</button>
  }
  const items = d && (
    <>
      <span className={cx('inline-flex items-center gap-1.5 font-medium', d.online ? 'text-ok' : 'text-bad')}><span className={cx('size-2 rounded-full', d.online ? 'bg-ok shadow-[0_0_0_3px_color-mix(in_srgb,var(--ok)_25%,transparent)]' : 'bg-bad')} />{d.online ? t('status.online') : t('status.offline')}</span>
      {live && <Link to={hostPath(host, 'resources')} className="inline-flex items-center gap-3.5 rounded-full px-1 hover:bg-[color-mix(in_srgb,var(--line)_40%,transparent)]" title={t('status.usage')} data-status-usage>
        {ring(live.cpu / 100, 'CPU', Math.round(live.cpu) + '%')}
        {ring(live.mem_used / live.mem_total, t('status.mem'), bytes(live.mem_used))}
        {disk && ring(disk.used / disk.total, t('status.disk'), Math.round((disk.used / disk.total) * 100) + '%', 0.8, 0.9)}
        <span className="flex flex-col leading-[1.1]"><span className="num text-[11.5px] text-fg"><ArrowDown className="inline size-3 text-acc" />{rate(netRx(live))}</span><span className="num text-[11.5px] text-fg"><ArrowUp className="inline size-3 text-[var(--berth-vm,#3b6fd6)]" />{rate(netTx(live))}</span></span>
      </Link>}
      <span className="mx-1 h-6 w-px bg-line" />
      {chip(<ListChecks className="size-3.5" />, <>{t('status.running', { n: d.queue.running })} · {t('status.waiting', { n: d.queue.waiting })}</>, d.queue.running ? 'ok' : undefined, undefined, onTasks, 'queue')}
      {d.pending > 0 && chip(<ShieldQuestion className="size-3.5" />, t('status.pending', { n: d.pending }), 'warn', undefined, onPending)}
      {chip(<Ship className="size-3.5" />, d.wharf ? d.wharf.name + (d.wharf.state === 'broken' ? ' · ' + t('wharf.broken_short') : '') : 'Wharf · ' + t('common.not_configured'), d.wharf?.state === 'broken' ? 'warn' : undefined, hostPath(host, 'wharf'))}
      {chip(<ArchiveRestore className="size-3.5" />, d.last_backup ? ago(d.last_backup.at, t) + (d.last_backup.status === 'failed' ? ' · ' + t('backup.st_failed') : d.last_backup.status === 'running' ? ' · ' + t('backup.st_running') : '') : t('status.no_backup'), d.last_backup?.status === 'failed' ? 'bad' : !d.last_backup ? 'warn' : undefined, hostPath('local', 'backup'))}
      {psv.data && chip(<Anchor className="size-3.5" />, psvBad > 0 ? t('status.panel_bad', { n: psvBad }) : t('status.panel_ok'), psvBad > 0 ? 'bad' : undefined, hostPath(host, 'containers'), undefined, 'panel')}
      <span className="num ml-auto text-[11.5px]">v{d.version}</span>
      {upd?.last?.available && <Link to={hostPath('local', 'settings/updates')} className="rounded-full bg-acc px-2.5 py-1 text-[12px] font-medium text-acc-fg">{t('upd.badge', { v: upd.last.latest })}</Link>}
    </>
  )
  if (phone) {
    return (
      <footer className="fixed bottom-0 right-0 z-30 p-2">
        <button aria-label={t('status.title')} onClick={() => setOpen(!open)} className="flex size-9 items-center justify-center rounded-full border border-line bg-soft">
          <Activity className={cx('size-4', d?.online ? 'text-ok' : 'text-bad')} />
        </button>
        {open && <div className="absolute bottom-12 right-2 flex w-64 flex-col gap-2 rounded-[var(--radius-box)] border border-line bg-canvas p-3 text-[12px] text-mute shadow-lg">{items}</div>}
      </footer>
    )
  }
  return <footer className="fixed inset-x-0 bottom-0 z-30 flex h-[40px] items-center gap-2.5 overflow-x-auto border-t border-line bg-soft px-5 text-[12px] text-mute" data-status-bar>{items}</footer>
}
