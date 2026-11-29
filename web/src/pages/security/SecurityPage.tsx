import { AlertTriangle, Ban, ShieldCheck, UserCheck } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'
import { Link } from 'react-router-dom'
import { hostPath, useHost } from '@/components/shell/host'
import { useChange } from '@/components/change/ChangeDialog'
import { Box, Empty, Notice, Pill, Row } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Drawer } from '@/components/ui/Dialog'
import { Input, Segmented } from '@/components/ui/Field'
import { TabBar } from '@/components/ui/Tabs'
import { cx } from '@/components/ui/cx'
import { can, useAuth } from '@/lib/auth'
import { ago } from '@/lib/format'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { presetRange, rangeQS, RangePicker, type Range } from './Range'
import { banWhy } from '../network/NetworkPage'
import { levelTone, type Alert, type Overview, type Reason, type Source } from './types'

const Rules = lazy(() => import('./Rules'))
const Library = lazy(() => import('./Library'))
const NetBans = lazy(() => import('../network/NetworkPage').then((m) => ({ default: m.Bans })))
const NetWaf = lazy(() => import('../network/NetworkPage').then((m) => ({ default: m.Waf })))
const NetAccess = lazy(() => import('../network/NetworkPage').then((m) => ({ default: m.Access })))

type Tab = 'overview' | 'sources' | 'alerts' | 'bans' | 'waf' | 'logins' | 'rules' | 'library'

// 安全：谁来了、谁被挡了、规则、规则库和报告
export default function SecurityPage() {
  const t = useT()
  const [tab, setTab] = useState<Tab>(() => (new URLSearchParams(location.search).get('tab') as Tab) || 'overview')
  const go = (x: Tab) => { setTab(x); history.replaceState(null, '', '?tab=' + x) }
  return (
    <div className="space-y-4">
      <TabBar label={t('nav.security')} value={tab} onChange={go} items={(['overview', 'sources', 'alerts', 'bans', 'waf', 'logins', 'rules', 'library'] as Tab[]).map((x) => ({ value: x, label: t('secu.tab_' + x) }))} />
      {tab === 'overview' && <OverviewTab onTab={go} />}
      {tab === 'sources' && <SourcesTab />}
      {tab === 'alerts' && <AlertsTab />}
      <Suspense fallback={null}>
        {tab === 'bans' && <><NetBans /><BansTab /></>}
        {tab === 'waf' && <NetWaf />}
        {tab === 'logins' && <NetAccess />}
        {tab === 'rules' && <Rules />}
        {tab === 'library' && <Library />}
      </Suspense>
    </div>
  )
}

export function reasonLabel(r: Reason, t: ReturnType<typeof useT>) {
  return t('secu.why_' + r.code, { n: r.n ?? 0 }) + ` +${r.points}`
}

export function ScoreBadge({ s }: { s: number }) {
  const tone = levelTone(s)
  return <span className={cx('num inline-grid min-w-[2.2rem] place-items-center rounded-md px-1.5 text-[12px] font-semibold leading-6',
    tone === 'bad' ? 'bg-bad/15 text-bad' : tone === 'warn' ? 'bg-warn/15 text-warn' : 'bg-soft text-mute')}>{s}</span>
}

function clientText(s: Pick<Source, 'client' | 'kind'>, t: ReturnType<typeof useT>) {
  if (s.client) return t('secu.client_' + s.client)
  if (s.kind) return t('secu.kind_' + s.kind)
  return t('secu.kind_person')
}

// ---- overview ----
function OverviewTab({ onTab }: { onTab: (t: Tab) => void }) {
  const t = useT()
  const { host } = useHost()
  const [r, setR] = useState<Range>(presetRange('24h'))
  const ov = useApi<Overview>(`/api/v1/hosts/${host}/security/overview?${rangeQS(r)}`, [host, r.from, r.to])
  useInterval(() => void ov.reload(), 30000)
  useEvents(['security', 'ban'], () => void ov.reload())
  const d = ov.data
  const max = Math.max(1, ...(d?.series ?? []).map((p) => p.req))
  const tile = (label: string, v: number | string, tone?: 'bad' | 'warn', onClick?: () => void) => (
    <button type="button" onClick={onClick} className="rounded-[var(--radius-box)] border border-line px-3.5 py-3 text-left hover:border-acc">
      <div className="text-[12px] text-mute">{label}</div>
      <div className={cx('num text-[21px] font-semibold', tone === 'bad' && 'text-bad', tone === 'warn' && 'text-warn')}>{v}</div>
    </button>
  )
  return (
    <div className="space-y-4" data-security-overview>
      <div className="flex flex-wrap items-center gap-3"><RangePicker value={r} onChange={setR} /></div>
      {(d?.attack ?? []).filter((x) => x.state === 'attack' || x.state === 'recovering').map((x) => (
        <Notice key={x.object} tone="bad"><b>{t('secu.under_attack', { name: x.name ?? x.object })}</b> {t('secu.attack_detail', { req: x.detail.req ?? 0, ips: x.detail.ips ?? 0 })} · {t('secu.attack_' + x.state)}</Notice>
      ))}
      {ov.error && <Notice tone="bad">{ov.error.message}</Notice>}
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {tile(t('secu.requests'), d ? d.requests.toLocaleString() : '—')}
        {tile(t('secu.refused'), d ? d.refused.toLocaleString() : '—', undefined, () => onTab('alerts'))}
        {tile(t('secu.sources_n'), d ? d.sources.toLocaleString() : '—', undefined, () => onTab('sources'))}
        {tile(t('secu.newcomers'), d ? d.newcomers : '—', undefined, () => onTab('sources'))}
        {tile(t('secu.malicious'), d ? d.malicious : '—', d?.malicious ? 'bad' : undefined, () => onTab('alerts'))}
        {tile(t('secu.suspicious'), d ? d.suspicious : '—', d?.suspicious ? 'warn' : undefined, () => onTab('alerts'))}
        {tile(t('secu.bans_now'), d ? d.bans : '—', undefined, () => onTab('bans'))}
        {tile(t('secu.rep_networks'), d ? d.rep_networks.toLocaleString() : '—', undefined, () => onTab('library'))}
      </div>
      <Box title={t('secu.traffic_chart')}>
        <div className="flex h-28 items-end gap-[2px] px-4 py-3" role="img" aria-label={t('secu.traffic_chart')}>
          {(d?.series ?? []).map((p) => (
            <div key={p.ts} className="flex flex-1 flex-col justify-end" title={`${new Date(p.ts * 1000).toLocaleString()} · ${p.req} / ${p.denied}`}>
              <div className="rounded-t-[2px] bg-acc/70" style={{ height: Math.max(1, ((p.req - p.denied) / max) * 88) }} />
              {p.denied > 0 && <div className="bg-bad/80" style={{ height: Math.max(1, (p.denied / max) * 88) }} />}
            </div>
          ))}
          {d && d.series.length === 0 && <span className="m-auto text-[13px] text-mute">{t('secu.no_traffic')}</span>}
        </div>
        <div className="flex gap-4 px-4 pb-3 text-[12px] text-mute"><span><i className="mr-1 inline-block size-2 rounded-sm bg-acc/70" />{t('secu.legend_ok')}</span><span><i className="mr-1 inline-block size-2 rounded-sm bg-bad/80" />{t('secu.legend_refused')}</span></div>
      </Box>
      <div className="grid gap-4 lg:grid-cols-[1.4fr_1fr]">
        <Box title={t('secu.watching')} count={d?.top.length}>
          {d && d.top.length === 0 && <Empty title={t('secu.none_flagged')} />}
          {d?.top.map((s) => <SourceRow key={s.ip} s={s} />)}
        </Box>
        <Box title={t('secu.countries')}>
          {d && Object.entries(d.countries).sort((a, b) => b[1] - a[1]).slice(0, 12).map(([c, n]) => (
            <Row key={c}><span className="num w-10 font-semibold">{c}</span><div className="h-2 flex-1 overflow-hidden rounded-full bg-soft"><div className="h-full bg-acc/70" style={{ width: (n / Math.max(...Object.values(d.countries))) * 100 + '%' }} /></div><span className="num w-12 text-right text-[12.5px]">{n}</span></Row>
          ))}
        </Box>
      </div>
    </div>
  )
}

function SourceRow({ s, onOpen }: { s: Source; onOpen?: (ip: string) => void }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Row onClick={() => (onOpen ? onOpen(s.ip) : setOpen(true))} className="cursor-pointer">
        <ScoreBadge s={s.score} />
        <span className="num w-[9.5rem] truncate font-semibold" data-source={s.ip}>{s.ip}</span>
        <span className="num w-9 text-[12.5px]">{s.country || '—'}</span>
        <span className="hidden w-28 truncate text-[12.5px] text-mute sm:inline">{clientText(s, t)}</span>
        <span className="min-w-0 flex-1 truncate text-[12px] text-mute">{s.reasons.map((r) => t('secu.why_' + r.code, { n: r.n ?? 0 })).join(' · ')}</span>
        {s.banned && <Pill tone="bad">{t('secu.banned')}</Pill>}
        {s.trusted && <Pill tone="ok">{t('secu.known')}</Pill>}
        <span className="hidden w-20 text-right text-[12px] text-mute md:inline">{ago(s.last_seen, t)}</span>
      </Row>
      {open && <SourceDrawer ip={s.ip} onClose={() => setOpen(false)} />}
    </>
  )
}

// ---- sources ----
function SourcesTab() {
  const t = useT()
  const { host } = useHost()
  const [r, setR] = useState<Range>(presetRange('24h'))
  const [level, setLevel] = useState('all')
  const [q, setQ] = useState('')
  const list = useApi<{ items: Source[] }>(`/api/v1/hosts/${host}/security/sources?${rangeQS(r)}&level=${level === 'all' ? '' : level}&q=${encodeURIComponent(q)}`, [host, r.from, r.to, level, q])
  useEvents(['security', 'ban'], () => void list.reload())
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <RangePicker value={r} onChange={setR} />
        <Segmented value={level} onChange={setLevel} options={['all', 'flagged', 'malicious', 'new'].map((v) => ({ value: v, label: t('secu.lv_' + v) }))} />
        <Input className="h-8 w-48" placeholder={t('secu.search_src')} value={q} onChange={(e) => setQ(e.target.value.trim())} />
      </div>
      <Box title={t('secu.tab_sources')} count={list.data?.items.length}>
        {list.data && list.data.items.length === 0 && <Empty title={t('secu.no_sources')} />}
        {list.data?.items.map((s) => <SourceRow key={s.ip} s={s} />)}
      </Box>
    </div>
  )
}

export function SourceDrawer({ ip, onClose }: { ip: string; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const run = useChange()
  const d = useApi<{ source: Source; hits: { object: string; minute: number; req: number; denied: number; client: string }[]; bans: { id: number; reason: string; created_at: number; expires_at?: number }[]; rep: string[] | null }>(`/api/v1/hosts/${host}/security/sources/${encodeURIComponent(ip)}`, [ip])
  const trusted = useApi<{ trusted: string[] | null; objects: { id: string; name: string }[] }>(`/api/v1/hosts/${host}/security/policy`, [host])
  const objName = (id: string) => trusted.data?.objects.find((o) => o.id === id)?.name ?? id
  const manage = can(user, 'network.manage')
  const s = d.data?.source
  return (
    <Drawer open onOpenChange={(o) => !o && onClose()} title={<span className="num">{ip}</span>}>
      {!s && <div className="p-4 text-mute">{t('common.loading')}</div>}
      {s && (
        <div className="space-y-4 p-4 text-[13px]" data-source-drawer>
          <div className="flex items-center gap-3"><ScoreBadge s={s.score} /><b>{s.level ? t('secu.level_' + s.level) : s.score >= 40 ? t('secu.level_protected') : t('secu.level_ok')}</b><span className="text-mute">{s.country} · {clientText(s, t)}{s.cloud ? ' · ' + t('secu.cloud') : ''}</span></div>
          <div>
            <div className="mb-1 font-semibold">{t('secu.why_title')}</div>
            {s.reasons.length === 0 && <p className="text-mute">{t('secu.why_none')}</p>}
            <ul className="space-y-1">{s.reasons.map((r) => <li key={r.code} className="flex justify-between gap-3"><span>{t('secu.why_' + r.code, { n: r.n ?? 0 })}</span><b className="num text-warn">+{r.points}</b></li>)}</ul>
          </div>
          <div className="grid grid-cols-3 gap-2 text-[12.5px]">
            {[['req', s.req], ['denied', s.denied], ['scans', s.scans], ['auth_fail', s.auth_fail], ['waf', s.waf], ['portscan', s.portscan]].map(([k, v]) => (
              <div key={k as string} className="rounded-lg bg-soft px-2.5 py-1.5"><div className="text-mute">{t('secu.c_' + k)}</div><b className="num">{v as number}</b></div>
            ))}
          </div>
          <div className="text-[12.5px] text-mute">{t('secu.first_last', { first: new Date(s.first_seen * 1000).toLocaleString(), last: new Date(s.last_seen * 1000).toLocaleString() })}</div>
          {manage && (
            <div className="flex flex-wrap gap-2">
              {!s.banned && <Button variant="primary" onClick={() => run('ban.add', { addr: ip, minutes: 0, reason: 'security' }, { host, onDone: () => void d.reload() })} data-ban-source><Ban className="size-4" />{t('secu.ban_forever')}</Button>}
              <Button onClick={() => run('sec.source.mark', { ip, trusted: !s.trusted }, { host, onDone: () => void d.reload() })}><UserCheck className="size-4" />{s.trusted ? t('secu.unmark_known') : t('secu.mark_known')}</Button>
              <Button onClick={() => run('sec.trusted.set', { list: [...(trusted.data?.trusted ?? []), ip] }, { host })}><ShieldCheck className="size-4" />{t('secu.add_trusted')}</Button>
            </div>
          )}
          <div>
            <div className="mb-1 font-semibold">{t('secu.visits')}</div>
            {(d.data?.hits ?? []).slice(0, 40).map((h, i) => (
              <div key={i} className="flex gap-3 border-t border-line py-1 text-[12.5px]"><span className="num w-36 text-mute">{new Date(h.minute * 1000).toLocaleString()}</span><span className="flex-1 truncate">{objName(h.object)}</span><span className="num">{h.req}</span>{h.denied > 0 && <span className="num text-bad">−{h.denied}</span>}</div>
            ))}
          </div>
        </div>
      )}
    </Drawer>
  )
}

// ---- alert records ----
function AlertsTab() {
  const t = useT()
  const { host } = useHost()
  const [r, setR] = useState<Range>(presetRange('7d'))
  const [level, setLevel] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const list = useApi<{ items: Alert[] }>(`/api/v1/hosts/${host}/security/alerts?${rangeQS(r)}&level=${level}`, [host, r.from, r.to, level])
  useEvents(['security'], () => void list.reload())
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <RangePicker value={r} onChange={setR} />
        <Segmented value={level} onChange={setLevel} options={['', 'malicious', 'suspicious', 'attack'].map((v) => ({ value: v, label: t('secu.al_' + (v || 'all')) }))} />
      </div>
      <Box title={t('secu.tab_alerts')} count={list.data?.items.length}>
        {list.data && list.data.items.length === 0 && <Empty title={t('secu.no_alerts')} />}
        {list.data?.items.map((a) => (
          <Row key={a.id} onClick={a.ip ? () => setOpen(a.ip) : undefined} className={a.ip ? 'cursor-pointer' : ''}>
            <AlertTriangle className={cx('size-4 shrink-0', a.level === 'malicious' || a.level === 'attack' ? 'text-bad' : 'text-warn')} />
            <span className="num w-36 text-[12.5px] text-mute">{new Date(a.ts * 1000).toLocaleString()}</span>
            <b className="w-20 text-[12.5px]">{t('secu.level_' + a.level)}</b>
            <span className="num w-36 truncate">{a.ip || a.object}</span>
            <span className="min-w-0 flex-1 truncate text-[12px] text-mute">{(a.reasons ?? []).map((x) => t('secu.why_' + x.code, { n: x.n ?? 0 })).join(' · ') || a.country}</span>
            <span className="text-[12px] text-mute">{a.action.startsWith('banned') ? t('secu.act_banned', { m: a.action.split(':')[1] }) : t('secu.act_' + a.action)}</span>
          </Row>
        ))}
      </Box>
      {open && <SourceDrawer ip={open} onClose={() => setOpen(null)} />}
    </div>
  )
}

// ---- ban records ----
function BansTab() {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const run = useChange()
  const [r, setR] = useState<Range>(presetRange('7d'))
  const list = useApi<{ items: { id: number; addr: string; reason: string; source: string; created_at: number; expires_at?: number; revoked_at?: number }[] }>(`/api/v1/hosts/${host}/security/bans?${rangeQS(r)}`, [host, r.from, r.to])
  useEvents(['ban'], () => void list.reload())
  const now = Date.now() / 1000
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3"><RangePicker value={r} onChange={setR} /><Link to={hostPath(host, 'network?tab=bans')} className="text-[13px] text-acc hover:underline">{t('secu.ban_settings')} →</Link></div>
      <Box title={t('secu.tab_bans')} count={list.data?.items.length}>
        {list.data && list.data.items.length === 0 && <Empty title={t('secu.no_bans')} />}
        {list.data?.items.map((b) => {
          const active = !b.revoked_at && (!b.expires_at || b.expires_at > now)
          return (
            <Row key={b.id}>
              <span className="num w-36 text-[12.5px] text-mute">{new Date(b.created_at * 1000).toLocaleString()}</span>
              <span className="num w-40 truncate font-semibold">{b.addr}</span>
              <Pill tone={b.source === 'threat' ? 'bad' : undefined}>{t('secu.src_' + b.source)}</Pill>
              <span className="min-w-0 flex-1 truncate text-[12px] text-mute">{banWhy(b, t)}</span>
              <span className="text-[12px]">{active ? (b.expires_at ? t('secu.until', { at: new Date(b.expires_at * 1000).toLocaleString() }) : t('secu.forever')) : <span className="text-mute">{t('secu.ended')}</span>}</span>
              {active && can(user, 'network.manage') && <Button size="sm" variant="ghost" onClick={() => run('ban.remove', { id: b.id }, { host })}>{t('action.ban.remove')}</Button>}
            </Row>
          )
        })}
      </Box>
    </div>
  )
}
