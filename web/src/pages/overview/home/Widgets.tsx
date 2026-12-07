import { Activity, ArrowDown, ArrowUp, Check, CircleCheck, ExternalLink, Plus, ShieldAlert, Star, X } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { RingMeter } from '@/components/charts/Ring'
import { Spark } from '@/components/charts/Spark'
import { starLabel } from '@/components/shell/PageTitle'
import { ICONS, SIDE } from '@/components/shell/Sidebar'
import { navGroups } from '@/components/shell/nav'
import { hostPath, useHost } from '@/components/shell/host'
import { useChange } from '@/components/change/ChangeDialog'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { can, useAuth } from '@/lib/auth'
import { bytes, rate } from '@/lib/format'
import { setHomeLayout, toggleStar, type HomeLayout, type Size } from '@/lib/home'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import type { Host } from '@/lib/types'
import { netRx, netTx, rootDisk, type HostSample } from '@/lib/useHostLive'
import { siteName, type Site } from '../../sites/types'
import type { Stats } from '../../sites/StatsView'

export const card = 'rounded-2xl border border-line bg-card'

export function WCard({ title, to, right, children, className }: { title: ReactNode; to?: string; right?: ReactNode; children: ReactNode; className?: string }) {
  const t = useT()
  return (
    <div className={cx(card, 'flex h-full flex-col p-4 sm:px-5', className)}>
      <div className="mb-3 flex items-baseline gap-2.5">
        <h2 className="shrink-0 whitespace-nowrap text-[15px] font-semibold">{title}</h2>
        {right && <div className="min-w-0 truncate">{right}</div>}
        {to && <Link to={to} className="ml-auto shrink-0 whitespace-nowrap text-[13px] text-mute hover:text-fg">{t('home.details')} →</Link>}
      </div>
      <div className="min-h-0 flex-1">{children}</div>
    </div>
  )
}

// ---- 快捷入口：收藏的页面 + 自己加的链接，像浏览器的开始页 ----
export function Shortcuts({ layout, editing }: { layout: HomeLayout; editing: boolean }) {
  const t = useT()
  const { host } = useHost()
  const [add, setAdd] = useState(false)
  const tile = 'group relative flex w-[88px] flex-col items-center gap-1.5 rounded-xl px-1 py-2 text-center hover:bg-soft'
  const remove = (fn: (l: HomeLayout) => HomeLayout) => (e: React.MouseEvent) => { e.preventDefault(); e.stopPropagation(); setHomeLayout(fn) }
  const x = (onClick: (e: React.MouseEvent) => void) => editing && (
    <button type="button" onClick={onClick} aria-label={t('home.remove')} className="absolute right-1 top-0.5 grid size-5 place-items-center rounded-full bg-fg text-card"><X className="size-3" /></button>
  )
  const empty = layout.stars.length === 0 && layout.links.length === 0
  return (
    <WCard title={t('home.w.shortcuts')}>
      {empty && <p className="mb-2 flex items-center gap-1.5 text-[13px] text-mute" data-shortcuts-hint><Star className="size-3.5" />{t('home.shortcuts_hint')}</p>}
      <div className="flex flex-wrap gap-1.5" data-shortcuts>
        {layout.stars.map((s) => {
          const l = starLabel(s.path, t)
          const Icon = ICONS[l.key] ?? Activity
          return (
            <Link key={s.path} to={hostPath(host, s.path)} className={tile} title={l.detail ? `${l.name} · ${l.detail}` : l.name} data-shortcut={s.path}>
              <span className="grid size-11 place-items-center rounded-[14px] bg-tint text-acc"><Icon className="size-5" /></span>
              <span className="w-full truncate text-[12.5px] leading-tight">{l.detail || l.name}</span>
              {l.detail && <span className="-mt-1 w-full truncate text-[11px] leading-tight text-mute">{l.name}</span>}
              {x(remove((v) => ({ ...v, stars: v.stars.filter((y) => y.path !== s.path) })))}
            </Link>
          )
        })}
        {layout.links.map((k) => {
          const external = /^https?:\/\//.test(k.url)
          const body = <>
            <span className="relative grid size-11 place-items-center rounded-[14px] bg-soft text-[17px] font-semibold text-fg">{(k.title || k.url).replace(/^https?:\/\//, '').slice(0, 1).toUpperCase()}
              {external && <ExternalLink className="absolute -bottom-0.5 -right-0.5 size-3.5 rounded bg-card p-[1px] text-mute" />}</span>
            <span className="w-full truncate text-[12.5px] leading-tight">{k.title || k.url}</span>
            {x(remove((v) => ({ ...v, links: v.links.filter((y) => y.id !== k.id) })))}
          </>
          return external
            ? <a key={k.id} href={k.url} target="_blank" rel="noreferrer noopener" className={tile} title={k.url}>{body}</a>
            : <Link key={k.id} to={k.url} className={tile} title={k.url}>{body}</Link>
        })}
        <button type="button" onClick={() => setAdd(true)} className={cx(tile, 'text-mute')} data-add-link>
          <span className="grid size-11 place-items-center rounded-[14px] border-[1.5px] border-dashed border-line"><Plus className="size-5" /></span>
          <span className="text-[12.5px]">{t('home.add_link')}</span>
        </button>
      </div>
      {add && <AddLink onClose={() => setAdd(false)} stars={layout.stars.map((s) => s.path)} />}
    </WCard>
  )
}

// AddLink: pick panel pages from a list (grouped like the sidebar, one click adds or removes
// one), or, at the bottom, any web address or panel path.
function AddLink({ onClose, stars }: { onClose: () => void; stars: string[] }) {
  const t = useT()
  const { user } = useAuth()
  const [q, setQ] = useState('')
  const [title, setTitle] = useState('')
  const [url, setUrl] = useState('')
  const u = url.trim()
  const ok = /^https?:\/\/[^\s]+$/.test(u) || /^\/[^\s]*$/.test(u)
  const name = (key: string) => t((SIDE.has(key) ? 'side.' : 'nav.') + key)
  const qq = q.trim().toLowerCase()
  const groups = navGroups((perm) => !perm || can(user, perm))
    .map((g) => ({ ...g, items: g.items.filter((i) => i.key !== 'overview' && (!qq || name(i.key).toLowerCase().includes(qq) || i.path.includes(qq))) }))
    .filter((g) => g.items.length > 0)
  const save = () => {
    if (!ok) return
    setHomeLayout((l) => ({ ...l, links: [...l.links, { id: Math.random().toString(36).slice(2, 10), title: title.trim(), url: u }] }))
    onClose()
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('home.add_link')} footer={<Button className="ml-auto" variant="primary" onClick={onClose}>{t('common.done')}</Button>}>
      <div className="space-y-3 px-4 py-3">
        <Input autoFocus value={q} onChange={(e) => setQ(e.target.value)} placeholder={t('home.add_search')} data-add-search />
        <div className="max-h-[46vh] space-y-3 overflow-y-auto pr-1" data-add-pages>
          {groups.map((g) => (
            <div key={g.key}>
              {g.key !== 'home' && <div className="mb-1 text-[11.5px] tracking-wide text-mute">{t('navgrp.' + g.key)}</div>}
              <div className="grid grid-cols-2 gap-1 sm:grid-cols-3">
                {g.items.map((i) => {
                  const on = stars.includes(i.path)
                  const Icon = ICONS[i.key] ?? Activity
                  return (
                    <button key={i.path} type="button" onClick={() => toggleStar(i.path)} aria-pressed={on} data-add-page={i.path}
                      className={cx('flex items-center gap-2 rounded-[var(--radius-box)] border px-2.5 py-1.5 text-left text-[13px]', on ? 'border-acc bg-tint' : 'border-line hover:bg-soft')}>
                      <Icon className={cx('size-4 shrink-0', on ? 'text-acc' : 'text-mute')} />
                      <span className="min-w-0 flex-1 truncate">{name(i.key)}</span>
                      {on ? <Check className="size-3.5 shrink-0 text-acc" /> : <Plus className="size-3.5 shrink-0 text-mute" />}
                    </button>
                  )
                })}
              </div>
            </div>
          ))}
          {groups.length === 0 && <p className="text-[13px] text-mute">{t('home.add_none')}</p>}
        </div>
        <details className="rounded-[var(--radius-box)] border border-line" open={qq !== '' && groups.length === 0}>
          <summary className="cursor-pointer px-3 py-2 text-[13px] font-medium">{t('home.add_url')}</summary>
          <form className="space-y-3 border-t border-line px-3 py-3" onSubmit={(e) => { e.preventDefault(); save() }}>
            <Field label={t('home.link_url')} hint={u && !ok ? <span className="text-bad">{t('home.link_bad')}</span> : t('home.link_url_hint')}>
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://… / /local/files/srv" data-link-url />
            </Field>
            <Field label={t('home.link_title')}><Input value={title} onChange={(e) => setTitle(e.target.value)} data-link-title /></Field>
            <Button type="submit" size="sm" variant="primary" disabled={!ok} data-add-link-save>{t('home.add_link')}</Button>
          </form>
        </details>
      </div>
    </Dialog>
  )
}

// ---- 负载：圆环 ----
export function LoadWidget({ h, live, size }: { h?: Host; live: Host[]; size: Size }) {
  const t = useT()
  const { host } = useHost()
  const cur = h as unknown as HostSample | undefined
  const disk = cur && rootDisk(cur)
  const samples = live as unknown as HostSample[]
  const small = size === 's'
  return (
    <WCard title={t('home.w.load')} to={hostPath(host, 'resources')} right={h && !small && <span className="num text-[12.5px] text-mute">{h.load.map((x) => x.toFixed(2)).join(' / ')}</span>}>
      <div className={cx('grid gap-3', small ? 'grid-cols-2' : 'grid-cols-2 sm:grid-cols-4')}>
        <RingMeter size={small ? 72 : 84} value={h ? h.cpu / 100 : null} label="CPU" sub={h ? t('home.cores', { n: h.cores }) : undefined} />
        <RingMeter size={small ? 72 : 84} value={h ? h.mem_used / h.mem_total : null} label={t('home.memory')} sub={h ? bytes(h.mem_used) : undefined} />
        {!small && <RingMeter size={84} value={disk ? disk.used / disk.total : null} label={t('home.disk')} sub={disk ? `${bytes(disk.total - disk.used)} ${t('home.free')}` : undefined} badAt={0.95} />}
        {!small && <RingMeter size={84} value={h && h.swap_total ? h.swap_used / h.swap_total : null} label={t('dash.swap')} sub={h?.swap_total ? bytes(h.swap_used) : t('dash.none')} />}
      </div>
      {!small && (
        <div className="mt-3 grid grid-cols-2 gap-3 border-t border-line pt-3 text-[12.5px]">
          <div><div className="flex items-center gap-1 text-mute"><ArrowDown className="size-3.5" />{t('dash.down')}<b className="num ml-auto font-medium text-fg">{cur ? rate(netRx(cur)) : '—'}</b></div><Spark values={samples.map(netRx)} height={20} label={t('dash.down')} /></div>
          <div><div className="flex items-center gap-1 text-mute"><ArrowUp className="size-3.5" />{t('dash.up')}<b className="num ml-auto font-medium text-fg">{cur ? rate(netTx(cur)) : '—'}</b></div><Spark values={samples.map(netTx)} height={20} label={t('dash.up')} /></div>
        </div>
      )}
    </WCard>
  )
}

// ---- 今日流量 / 健康（小组件）----
interface Summary {
  traffic_today: { rx: number; tx: number; top: { name: string; rx: number; tx: number }[] }
  security: { bans: number; auth_failures: number; waf_blocked: number; surges?: number; attacks?: number }
  certs_expiring: number; backup_last?: { status: string; finished: number }; uptime: { up: number; down: number; unwatched?: number }
}
function useSummary() {
  const { host } = useHost()
  const s = useApi<Summary>(`/api/v1/hosts/${encodeURIComponent(host)}/summary`, [host])
  useInterval(() => void s.reload(), 60000)
  return s.data
}

export function TrafficWidget() {
  const t = useT()
  const { host } = useHost()
  const s = useSummary()
  return (
    <WCard title={t('dash.traffic_today')} to={hostPath(host, 'network?tab=traffic')}>
      <div className="num space-y-1">
        <div className="flex items-center gap-1.5 text-[19px] font-semibold"><ArrowDown className="size-4 text-acc" />{s ? bytes(s.traffic_today.rx) : '—'}</div>
        <div className="flex items-center gap-1.5 text-[15px] text-mute"><ArrowUp className="size-4" />{s ? bytes(s.traffic_today.tx) : '—'}</div>
      </div>
      {s && (s.traffic_today.top ?? []).length > 0 && <p className="mt-2 truncate text-[12px] text-mute">{s.traffic_today.top.slice(0, 2).map((x) => x.name).join(t('list.sep'))}</p>}
    </WCard>
  )
}

export function HealthWidget() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const s = useSummary()
  const issues: string[] = []
  if (s?.certs_expiring) issues.push(t('dash.certs', { n: s.certs_expiring }))
  if (s?.uptime.down) issues.push(t('dash.down_checks', { n: s.uptime.down }))
  if (s?.backup_last && s.backup_last.status !== 'ok' && s.backup_last.status !== 'done') issues.push(t('dash.backup_failed'))
  return (
    <WCard title={t('dash.health')} to={hostPath(host, 'monitor')}>
      {!s ? <div className="text-mute">—</div> : issues.length === 0
        ? <div className="flex items-center gap-2 text-ok"><CircleCheck className="size-7" /><div><div className="text-[15px] font-semibold">{t('home.healthy')}</div><div className="text-[12px] text-mute">{s.uptime.up > 0 ? t('home.monitors_up', { n: s.uptime.up }) : t('home.no_monitors')}</div></div></div>
        : <div className="flex items-start gap-2 text-bad"><ShieldAlert className="mt-0.5 size-6 shrink-0" /><div className="space-y-0.5 text-[12.5px]">{issues.map((x) => <div key={x}>{x}</div>)}</div></div>}
      {s && (s.uptime.unwatched ?? 0) > 0 && <div className="mt-2 flex flex-wrap items-center gap-2 text-[12.5px] text-warn" onClick={(e) => e.preventDefault()}>
        {t('dash.unwatched', { n: s.uptime.unwatched! })}
        <Button size="sm" onClick={(e) => { e.preventDefault(); e.stopPropagation(); run('uptime.bulk', {}, { host }) }}>{t('action.uptime.bulk')}</Button></div>}
      {s && <p className="mt-2 text-[12px] text-mute">{t('dash.security_detail', { fails: s.security.auth_failures, waf: s.security.waf_blocked })}</p>}
      {s && ((s.security.surges ?? 0) > 0 || (s.security.attacks ?? 0) > 0) && (
        <Link className="mt-1 block text-[12px] text-warn hover:underline" to={hostPath(host, 'security?tab=library')} onClick={(e) => e.stopPropagation()}>
          {t('dash.security_incidents', { surges: s.security.surges ?? 0, attacks: s.security.attacks ?? 0 })}
        </Link>
      )}
    </WCard>
  )
}

// ---- 网站报告：24 小时访客，按网站排 ----
function SiteRow({ s, host, onStats, max }: { s: Site; host: string; onStats: (id: number, n: number) => void; max: number }) {
  const st = useApi<Stats>(`/api/v1/hosts/${host}/sites/${s.id}/stats?range=24h`, [s.id])
  const n = st.data ? (st.data.total.humans ?? st.data.total.uniq) : null
  useEffect(() => { if (n != null) onStats(s.id, n) }, [n]) // eslint-disable-line react-hooks/exhaustive-deps
  return (
    <Link to={hostPath(host, 'sites/s/' + s.id)} className="grid grid-cols-[minmax(0,1fr)_88px_3.5rem] items-center gap-3 py-1.5 text-[13px] hover:text-acc">
      <span className="flex min-w-0 items-center gap-2"><span className={cx('size-[7px] shrink-0 rounded-full', s.enabled ? 'bg-ok' : 'bg-mute')} /><span className="truncate">{siteName(s)}</span></span>
      <Spark values={(st.data?.series ?? []).map((p) => p.humans ?? p.uniq ?? 0)} height={18} label={siteName(s)} muted={!s.enabled} />
      <span className="num text-right font-semibold" title={n != null ? String(n) : ''}>{n ?? '—'}</span>
      <span className="col-span-3 -mt-1 h-[3px] overflow-hidden rounded-full bg-soft"><span className="block h-full rounded-full bg-acc/70" style={{ width: n && max ? (n / max) * 100 + '%' : 0 }} /></span>
    </Link>
  )
}

export function SiteReport({ size }: { size: Size }) {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const sites = useApi<{ items: Site[] }>(can(user, 'sites.view') ? `/api/v1/hosts/${host}/sites` : null, [host])
  const [counts, setCounts] = useState<Record<number, number>>({})
  const onStats = (id: number, n: number) => setCounts((c) => (c[id] === n ? c : { ...c, [id]: n }))
  if (!can(user, 'sites.view')) return null
  const list = (sites.data?.items ?? []).slice().sort((a, b) => (counts[b.id] ?? -1) - (counts[a.id] ?? -1) || Number(b.enabled) - Number(a.enabled))
  const total = Object.values(counts).reduce((a, b) => a + b, 0)
  const max = Math.max(0, ...Object.values(counts))
  const shown = list.slice(0, size === 'l' ? 10 : 6)
  return (
    <WCard title={t('home.w.site_report')} to={hostPath(host, 'sites')}
      right={sites.data && list.length > 0 && <span className="text-[12.5px] text-mute">{t('home.visitors_24h', { n: total.toLocaleString() })}</span>}>
      {sites.data && list.length === 0 && <p className="text-[13px] text-mute">{t('home.no_sites')} <Link className="text-acc hover:underline" to={hostPath(host, 'sites?new=1')}>{t('home.new_site_card')} →</Link></p>}
      <div className={cx(size === 'l' && 'grid gap-x-8 md:grid-cols-2')} data-site-report>
        {shown.map((s) => <SiteRow key={s.id} s={s} host={host} onStats={onStats} max={max} />)}
      </div>
      {list.length > shown.length && <p className="mt-1 text-[12px] text-mute">{t('home.more_sites', { n: list.length - shown.length })}</p>}
    </WCard>
  )
}

// ---- 安全：今天挡了多少、谁在被盯着、有没有攻击 ----
export function SecurityWidget({ size }: { size: Size }) {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const d = useApi<{ refused: number; malicious: number; suspicious: number; newcomers: number; attack: { state: string; name?: string }[]; top: { ip: string; score: number; country: string }[] }>(can(user, 'network.view') ? `/api/v1/hosts/${host}/security/overview` : null, [host])
  useInterval(() => void d.reload(), 60000)
  if (!can(user, 'network.view')) return null
  const s = d.data
  const attack = (s?.attack ?? []).find((x) => x.state === 'attack')
  return (
    <WCard title={t('home.w.security')} to={hostPath(host, 'security')}>
      {attack && <p className="mb-2 rounded-lg bg-bad/10 px-2.5 py-1.5 text-[12.5px] font-semibold text-bad">{t('secu.under_attack', { name: attack.name ?? '' })}</p>}
      <div className="grid grid-cols-3 gap-2">
        <div><div className="text-[11.5px] text-mute">{t('secu.refused')}</div><div className="num text-[18px] font-semibold">{s ? s.refused.toLocaleString() : '—'}</div></div>
        <div><div className="text-[11.5px] text-mute">{t('secu.flagged')}</div><div className={cx('num text-[18px] font-semibold', s && s.malicious + s.suspicious > 0 && 'text-warn')}>{s ? s.malicious + s.suspicious : '—'}</div></div>
        <div><div className="text-[11.5px] text-mute">{t('secu.newcomers')}</div><div className="num text-[18px] font-semibold">{s ? s.newcomers : '—'}</div></div>
      </div>
      {size === 'm' && s && s.top.length > 0 && (
        <div className="mt-2 space-y-1 border-t border-line pt-2 text-[12.5px]">
          {s.top.slice(0, 3).map((x) => <div key={x.ip} className="num flex gap-2"><span className={cx('w-8 font-semibold', x.score >= 70 ? 'text-bad' : 'text-warn')}>{x.score}</span><span className="flex-1 truncate">{x.ip}</span><span className="text-mute">{x.country}</span></div>)}
        </div>
      )}
    </WCard>
  )
}
