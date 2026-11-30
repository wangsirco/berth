import { Anchor, ChevronDown, ChevronRight, ExternalLink, RotateCw, Square, Play } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'

// PanelServices: what Berth itself runs, as one card above the person's own apps. Panel
// services cannot stop (the panel needs them) but can restart — a stuck page; extensions
// (Xray, the tunnel, the remote desktop gateway) can stop, from here or their own page.

export interface PanelService { key: string; group: 'core' | 'extension'; unit?: string; project?: string; page?: string; state: string; mem_bytes: number }

export const PANEL_PROJECTS = new Set(['berth-edge', 'berth-registry', 'berth-proxy', 'berth-tunnel', 'berth-guacd'])
// isPanelProject: Berth's own compose projects — its services, PHP runtimes (berth-php84)
// and dev workspaces — which are managed from their own pages, never "adopted"
export const isPanelProject = (name?: string) => !!name && (PANEL_PROJECTS.has(name) || name.startsWith('berth-php') || name.startsWith('berth-dev-'))

export function PanelServices() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [open, setOpen] = useState(false)
  const d = useApi<{ items: PanelService[] }>(`/api/v1/hosts/${host}/panel-services`, [host])
  useEvents(['change.done'], () => void d.reload())
  const items = d.data?.items ?? []
  // standby (made when first needed) and installing are fine, not problems
  const fine = (st: string) => st === 'active' || st === 'standby' || st === 'installing'
  const bad = items.filter((s) => !fine(s.state))
  const name = (s: PanelService) => t('panelsvc.' + s.key)
  const restart = (s: PanelService) => s.unit
    ? run('system.service', { name: s.unit, action: 'restart' }, { host, onDone: () => void d.reload(), confirmName: name(s) })
    : run('compose.restart', { name: s.project }, { host, onDone: () => void d.reload(), confirmName: name(s) })
  const power = (s: PanelService, on: boolean) => run(on ? 'compose.up' : 'compose.down', { name: s.project }, { host, onDone: () => void d.reload(), typeToConfirm: on ? undefined : name(s) })
  return (
    <Box title={<button type="button" className="flex items-center gap-2" onClick={() => setOpen(!open)} data-panel-services>
      {open ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}<Anchor className="size-4 text-acc" />{t('panelsvc.title')}
      <span className="text-[12px] font-normal text-mute">{t('panelsvc.count', { n: items.length })}</span>
      {bad.length > 0 ? <Pill tone="bad">{t('panelsvc.problem', { n: bad.length })}</Pill> : items.length > 0 && <Pill tone="ok">{t('panelsvc.ok')}</Pill>}
    </button>}>
      {open && <div className="divide-y divide-line text-[13px]">
        <p className="px-4 py-2.5 text-[12.5px] text-mute">{t('panelsvc.intro')}</p>
        {items.map((s) => (
          <div key={s.key} className="flex flex-wrap items-center gap-2.5 px-4 py-2.5" data-panel-service={s.key}>
            <span className={'size-2 shrink-0 rounded-full ' + (s.state === 'active' ? 'bg-ok' : fine(s.state) ? 'bg-mute' : 'bg-bad')} />
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-1.5"><b>{name(s)}</b><Pill tone={s.group === 'core' ? 'acc' : undefined}>{t('panelsvc.g_' + s.group)}</Pill>
                {s.state !== 'active' && (fine(s.state) ? <Pill>{t('panelsvc.st_' + s.state)}</Pill> : <Pill tone="bad">{t('panelsvc.st_' + (s.state === 'missing' ? 'missing' : 'stopped'))}</Pill>)}</div>
              {s.state === 'standby' && <div className="text-[12px] text-mute">{t('panelsvc.standby_' + s.key)}</div>}
              <div className="text-[12px] text-mute">{t('panelsvc.' + s.key + '_d')}</div>
              <div className="num text-[11.5px] text-mute">{s.unit ?? t('panelsvc.containers_of', { project: s.project ?? '' })}</div>
            </div>
            {s.page && <Link to={hostPath(host, s.page)}><Button size="sm" variant="ghost"><ExternalLink className="size-3.5" />{t('panelsvc.open_page')}</Button></Link>}
            {s.state === 'standby' || s.state === 'installing' ? null : s.group === 'core'
              ? <Button size="sm" onClick={() => restart(s)} title={t('panelsvc.restart_hint')}><RotateCw className="size-3.5" />{t('panelsvc.restart')}</Button>
              : s.state === 'active'
                ? <Button size="sm" variant="danger" onClick={() => power(s, false)}><Square className="size-3.5" />{t('panelsvc.stop')}</Button>
                : <Button size="sm" onClick={() => power(s, true)}><Play className="size-3.5" />{t('panelsvc.start')}</Button>}
          </div>
        ))}
      </div>}
    </Box>
  )
}
