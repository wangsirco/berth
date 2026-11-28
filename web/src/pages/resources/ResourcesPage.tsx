import { Anchor, Box as BoxIcon, ChevronDown, ChevronRight, Cpu, Globe, LayoutGrid, Monitor, Pause, Puzzle, RotateCw, Search, Server, Square, Users } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { Input } from '@/components/ui/Field'
import { bytes } from '@/lib/format'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'

// 资源监视器: memory and CPU by who uses them (like macOS's Activity Monitor). Each line says
// what it is for; what can stop has a button and says what stopping means; panel services
// only restart; system services keep their buttons out of the way.

export interface ResItem { id: string; name: string; desc?: string; kind: 'unit' | 'container' | 'guest' | 'user'; mem: number; cpu: number; tasks: number; paused?: boolean; stop: 'can' | 'no' | 'never'; restart?: boolean; page?: string }
export interface ResGroup { key: string; mem: number; cpu: number; items: ResItem[] }
export interface Res { cores: number; mem_total: number; mem_used: number; mem_cache: number; mem_other: number; groups: ResGroup[] }

export const GROUP_COLOR: Record<string, string> = {
  core: 'var(--acc)', extension: 'color-mix(in srgb, var(--acc) 55%, var(--canvas))', plugins: '#7a5cc7', apps: 'var(--berth-vm, #3b6fd6)',
  sites: '#c78a2c', vms: '#3a9fb0', system: 'var(--mute)', other: 'color-mix(in srgb, var(--mute) 40%, var(--canvas))',
}
const ICON = { core: Anchor, extension: LayoutGrid, plugins: Puzzle, apps: BoxIcon, sites: Globe, vms: Monitor, system: Server } as Record<string, typeof Anchor>

export const useResources = (host: string, every = 5000) => {
  const d = useApi<Res>(host ? `/api/v1/hosts/${host}/resources` : null, [host])
  useInterval(() => { if (document.visibilityState === 'visible') void d.reload() }, every)
  return d
}

// ResourceBar: memory as one bar split by who uses it (home page, top of this page)
export function ResourceBar({ r, linked }: { r: Res; linked?: boolean }) {
  const t = useT()
  const { host } = useHost()
  const parts = [...r.groups.map((g) => ({ key: g.key, mem: g.mem })), { key: 'other', mem: r.mem_other }].filter((p) => p.mem > 0)
  const pct = (n: number) => (n / r.mem_total) * 100
  return (
    <div className="space-y-1.5" data-resource-bar>
      <div className="flex items-baseline gap-2 text-[13px]"><b>{t('res.memory')}</b><span className="num">{bytes(r.mem_used)} / {bytes(r.mem_total)}</span>
        <span className="text-[12px] text-mute">{t('res.cache', { size: bytes(r.mem_cache) })}</span></div>
      <div className="flex h-2.5 w-full gap-[2px] overflow-hidden rounded-sm bg-soft">
        {parts.map((p) => <span key={p.key} title={`${t('res.g_' + p.key)} ${bytes(p.mem)}`} style={{ width: pct(p.mem) + '%', background: GROUP_COLOR[p.key] }} />)}
      </div>
      <div className="flex flex-wrap gap-x-3 gap-y-1 text-[12px] text-mute">
        {parts.map((p) => {
          const label = <span className="inline-flex items-center gap-1"><span className="inline-block size-2 rounded-sm" style={{ background: GROUP_COLOR[p.key] }} />{t('res.g_' + p.key)} <span className="num text-fg">{bytes(p.mem)}</span></span>
          return linked ? <Link key={p.key} to={hostPath(host, 'resources') + '#' + p.key} className="hover:underline">{label}</Link> : <span key={p.key}>{label}</span>
        })}
      </div>
    </div>
  )
}

export default function ResourcesPage() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const d = useResources(host)
  const [q, setQ] = useState('')
  const [sort, setSort] = useState<'mem' | 'cpu' | 'name'>('mem')
  const [closed, setClosed] = useState<Record<string, boolean>>({ system: true })
  const groups = useMemo(() => (d.data?.groups ?? []).map((g) => ({
    ...g,
    items: g.items.filter((i) => !q || (t(i.name) + ' ' + i.id).toLowerCase().includes(q.toLowerCase()))
      .sort((a, b) => sort === 'mem' ? b.mem - a.mem : sort === 'cpu' ? b.cpu - a.cpu : t(a.name).localeCompare(t(b.name))),
  })), [d.data, q, sort, t])
  if (!d.data) return d.error ? <Notice tone="bad">{d.error.message}</Notice> : null
  const r = d.data
  const reload = () => void d.reload()
  const stop = (g: string, i: ResItem) => {
    if (i.kind === 'container') return run('compose.down', { name: i.id }, { host, onDone: reload, typeToConfirm: g === 'extension' ? t(i.name) : undefined })
    if (i.kind === 'guest') return run('vm.stop', { name: i.id }, { host, onDone: reload })
    if (g === 'apps') return run('napp.power', { id: i.id, action: 'stop' }, { host, onDone: reload })
    return run('system.service', { name: i.id, action: 'stop' }, { host, onDone: reload })
  }
  const restart = (i: ResItem) => i.kind === 'container'
    ? run('compose.restart', { name: i.id }, { host, onDone: reload, confirmName: t(i.name) })
    : run('system.service', { name: i.id, action: 'restart' }, { host, onDone: reload, confirmName: t(i.name) })
  return (
    <div className="space-y-3" data-resources>
      <Box><div className="px-4 py-3"><ResourceBar r={r} /></div>
        <div className="flex items-center gap-3 border-t border-line px-4 py-2 text-[12px] text-mute"><Cpu className="size-3.5" />{t('res.cores', { n: r.cores })}<span>{t('res.cpu_note')}</span></div>
      </Box>
      <div className="flex flex-wrap items-center gap-2">
        <div className="relative"><Search className="absolute left-2.5 top-2.5 size-3.5 text-mute" /><Input className="w-56 pl-8" placeholder={t('res.search')} value={q} onChange={(e) => setQ(e.target.value)} /></div>
        <div className="ml-auto flex gap-1 text-[12.5px]">{(['mem', 'cpu', 'name'] as const).map((s) => <Button key={s} size="sm" variant={sort === s ? 'primary' : 'ghost'} onClick={() => setSort(s)}>{t('res.sort_' + s)}</Button>)}</div>
      </div>
      {groups.map((g) => {
        const Icon = ICON[g.key] ?? Users
        const open = !closed[g.key] || !!q
        return (
          <Box key={g.key} title={<button type="button" id={g.key} className="flex items-center gap-2" onClick={() => setClosed({ ...closed, [g.key]: open })}>
            {open ? <ChevronDown className="size-4" /> : <ChevronRight className="size-4" />}<span className="inline-block size-2.5 rounded-sm" style={{ background: GROUP_COLOR[g.key] }} /><Icon className="size-4 text-mute" />{t('res.g_' + g.key)}
            <span className="num text-[12px] font-normal text-mute">{bytes(g.mem)} · {g.cpu.toFixed(1)}%</span></button>}>
            {open && <div className="divide-y divide-line text-[13px]">
              {g.key === 'system' && <p className="px-4 py-2 text-[12px] text-mute">{t('res.system_note')}</p>}
              {g.items.map((i) => (
                <div key={i.kind + i.id} className="grid grid-cols-[1fr_auto] items-center gap-x-3 px-4 py-2 sm:grid-cols-[1fr_5.5rem_4.5rem_auto]" data-res-item={i.id}>
                  <div className="min-w-0">
                    <div className="flex items-center gap-1.5"><span className="truncate font-medium">{t(i.name)}</span>{i.paused && <Pill><Pause className="mr-0.5 inline size-3" />{t('res.paused')}</Pill>}</div>
                    <div className="truncate text-[12px] text-mute">{i.desc ? t(i.desc) : i.kind === 'unit' ? i.id : ''}</div>
                  </div>
                  <span className="num text-right max-sm:hidden">{bytes(i.mem)}</span>
                  <span className={cx('num text-right max-sm:hidden', i.cpu > 50 && 'text-warn')}>{i.cpu.toFixed(1)}%</span>
                  <div className="flex justify-end gap-1">
                    {i.page && <Link to={hostPath(host, i.page)}><Button size="sm" variant="ghost">{t('res.open')}</Button></Link>}
                    {i.restart && <Button size="sm" variant="ghost" onClick={() => restart(i)} title={t('panelsvc.restart_hint')}><RotateCw className="size-3.5" />{t('panelsvc.restart')}</Button>}
                    {i.stop === 'can' && <Button size="sm" variant="ghost" onClick={() => stop(g.key, i)} title={t('res.stop_' + g.key)}><Square className="size-3.5" />{t('res.stop')}</Button>}
                    {i.stop === 'never' && !i.restart && <span className="text-[11.5px] text-mute">{t('res.cannot_stop')}</span>}
                  </div>
                </div>
              ))}
            </div>}
          </Box>
        )
      })}
      {r.mem_other > 0 && <p className="text-[12px] text-mute">{t('res.other_note', { size: bytes(r.mem_other) })}</p>}
    </div>
  )
}
