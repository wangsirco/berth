import { useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { useHost } from '@/components/shell/host'
import { useChange } from '@/components/change/ChangeDialog'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Box, Dot, Empty, Notice, Pill, Row } from '@/components/ui/Box'
import { Field, Input, Segmented, Select, Switch, Textarea } from '@/components/ui/Field'
import { can, useAuth } from '@/lib/auth'
import { ago, datetime } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { TabBar } from '@/components/ui/Tabs'
import { Channels } from './Channels'

interface Rule { key: string; category: string; severity: string; enabled: boolean; value?: number; minutes?: number; quiet?: string }
interface AlertEv { id: number; rule: string; category: string; severity: string; host: string; state: string; started: number; resolved_at?: number; count?: number; last_at?: number; title: string; message: string }
interface DayUp { day: string; ratio: number; avg_ms: number }
interface Check { id: number; name: string; kind: 'http' | 'tcp'; target: string; interval: number; expect?: number; keyword?: string; insecure?: boolean; up?: boolean; last_ms?: number; last_error?: string; last_at?: number; uptime_30d: number; days?: DayUp[] }
interface Page { slug: string; title: string; checks: number[]; note?: string }

type Tab = 'alerts' | 'uptime' | 'channels' | 'rules'

export default function MonitorPage() {
  const t = useT()
  // the tab lives in the address: a reload stays on it, and other pages can link to one
  const [sp, setSp] = useSearchParams()
  const tab = (sp.get('tab') as Tab) || 'alerts'
  const setTab = (v: Tab) => setSp((p) => { p.set('tab', v); return p }, { replace: true })
  const { user } = useAuth()
  const tabs: { value: Tab; label: string }[] = [
    { value: 'alerts', label: t('monitor.alerts') },
    { value: 'uptime', label: t('monitor.uptime') },
    { value: 'channels', label: t('monitor.channels') },
  ]
  if (can(user, 'monitor.manage')) tabs.push({ value: 'rules', label: t('monitor.rules') })
  return (
    <div className="space-y-4">
      <TabBar label={t('nav.monitor')} value={tab} items={tabs} onChange={setTab} />
      {tab === 'alerts' && <Alerts />}
      {tab === 'uptime' && <Uptime />}
      {tab === 'channels' && <Channels />}
      {tab === 'rules' && <Rules />}
    </div>
  )
}

const sevTone = (s: string) => (s === 'critical' ? 'bad' : s === 'warn' ? 'warn' : 'acc') as 'bad' | 'warn' | 'acc'

function Alerts() {
  const t = useT()
  const data = useApi<{ items: AlertEv[] }>('/api/v1/alerts')
  useEvents(['alert'], () => void data.reload())
  const items = data.data?.items ?? []
  const firing = items.filter((e) => e.state === 'firing')
  const past = items.filter((e) => e.state !== 'firing')
  const row = (e: AlertEv) => (
    <Row key={e.id}>
      <Dot state={e.state === 'firing' ? (e.severity === 'critical' ? 'bad' : 'warn') : 'off'} />
      <div className="min-w-0 flex-1">
        <div className="text-[13.5px] font-semibold">{e.title} {e.host && e.host !== 'local' && <span className="font-normal text-mute">· {e.host}</span>}</div>
        <div className="truncate text-[12px] text-mute">{e.message}</div>
        {(e.count ?? 1) > 1 && <div className="text-[12px] text-mute">{t('monitor.repeated', { n: e.count!, last: datetime(e.last_at || e.started) })}</div>}
      </div>
      <Pill tone={sevTone(e.severity)}>{t('monitor.sev_' + e.severity)}</Pill>
      <span className="num w-36 shrink-0 text-right text-[12px] text-mute">{e.state === 'firing' ? ago(e.started, t) : datetime(e.started) + (e.resolved_at ? ' → ' + datetime(e.resolved_at).slice(-5) : '')}</span>
    </Row>
  )
  return (
    <>
      <Box title={t('monitor.firing')} count={firing.length}>
        {firing.length === 0 ? <Empty title={t('monitor.all_good')}>{t('monitor.all_good_hint')}</Empty> : firing.map(row)}
      </Box>
      <Box title={t('monitor.history')} count={past.length}>
        {past.length === 0 ? <Empty title={t('monitor.no_history')} /> : past.map(row)}
      </Box>
    </>
  )
}

function Bars({ days }: { days?: DayUp[] }) {
  const t = useT()
  return (
    <div className="flex h-5 w-full max-w-[360px] gap-[2px]">
      {(days ?? []).map((d) => (
        <i key={d.day} title={`${d.day} · ${d.ratio < 0 ? t('monitor.no_data') : (d.ratio * 100).toFixed(2) + '% · ' + d.avg_ms + ' ms'}`}
          className={'flex-1 rounded-[2px] ' + (d.ratio < 0 ? 'bg-line' : d.ratio >= 0.999 ? 'bg-ok' : d.ratio >= 0.95 ? 'bg-warn' : 'bg-bad')} />
      ))}
    </div>
  )
}

function Uptime() {
  const t = useT()
  const run = useChange()
  const { user } = useAuth()
  const manage = can(user, 'monitor.manage')
  const data = useApi<{ items: Check[]; pages: Page[] }>('/api/v1/uptime')
  useEvents(['uptime', 'change.done'], () => void data.reload())
  const [edit, setEdit] = useState<Check | 'new' | null>(null)
  const [page, setPage] = useState<Page | 'new' | null>(null)
  const checks = data.data?.items ?? []
  return (
    <>
      <Box title={t('monitor.checks')} count={checks.length} right={manage && <Button size="sm" variant="primary" onClick={() => setEdit('new')}>{t('monitor.new_check')}</Button>}>
        {checks.length === 0 && <Empty action={manage ? <Button variant="primary" onClick={() => setEdit('new')}>{t('monitor.new_check')}</Button> : undefined} title={t('monitor.no_checks')}>{t('monitor.no_checks_hint')}</Empty>}
        {checks.map((c) => (
          <Row key={c.id}>
            <Dot state={c.up === undefined ? 'off' : c.up ? 'ok' : 'bad'} />
            <div className="min-w-0 flex-1 space-y-1">
              <div className="text-[13.5px] font-semibold">{c.name} <span className="num font-normal text-mute">· {c.target}</span></div>
              <Bars days={c.days} />
              <div className="truncate text-[12px] text-mute">
                {c.uptime_30d < 0 ? t('monitor.no_data') : t('monitor.uptime_30d', { pct: c.uptime_30d.toFixed(2) })}
                {c.last_ms !== undefined && c.last_at ? ' · ' + c.last_ms + ' ms · ' + ago(c.last_at, t) : ''}
                {c.up === false && c.last_error ? ' · ' + c.last_error : ''}
              </div>
            </div>
            {manage && <>
              <Button size="sm" variant="ghost" onClick={() => setEdit(c)}>{t('sites.edit')}</Button>
              <Button size="sm" variant="ghost" onClick={() => run('uptime.delete', { id: c.id })}>{t('common.delete')}</Button>
            </>}
          </Row>
        ))}
      </Box>
      <Box title={t('monitor.status_pages')} count={data.data?.pages.length} right={manage && checks.length > 0 && <Button size="sm" onClick={() => setPage('new')}>{t('monitor.new_page')}</Button>}>
        {data.data?.pages.length === 0 && <Empty action={manage && checks.length > 0 ? <Button variant="primary" onClick={() => setPage('new')}>{t('monitor.new_page')}</Button> : undefined} title={t('monitor.no_pages')}>{t('monitor.no_pages_hint')}</Empty>}
        {data.data?.pages.map((p) => (
          <Row key={p.slug}>
            <div className="min-w-0 flex-1">
              <div className="text-[13.5px] font-semibold">{p.title}</div>
              <a className="num text-[12px] text-acc hover:underline" href={'/status/' + p.slug} target="_blank" rel="noreferrer">{location.origin}/status/{p.slug}</a>
            </div>
            <span className="text-[12px] text-mute">{t('monitor.page_checks', { n: p.checks.length })}</span>
            {manage && <>
              <Button size="sm" variant="ghost" onClick={() => setPage(p)}>{t('sites.edit')}</Button>
              <Button size="sm" variant="ghost" onClick={() => run('statuspage.delete', { slug: p.slug })}>{t('common.delete')}</Button>
            </>}
          </Row>
        ))}
      </Box>
      {edit && <CheckDialog check={edit === 'new' ? undefined : edit} onClose={() => setEdit(null)} />}
      {page && <PageDialog page={page === 'new' ? undefined : page} checks={checks} onClose={() => setPage(null)} />}
    </>
  )
}

function CheckDialog({ check, onClose }: { check?: Check; onClose: () => void }) {
  const { hosts } = useHost()
  const t = useT()
  const run = useChange()
  const [v, setV] = useState({ id: check?.id, name: check?.name ?? '', kind: check?.kind ?? 'http', target: check?.target ?? 'https://', interval: check?.interval ?? 60, expect: check?.expect ?? 0, keyword: check?.keyword ?? '', insecure: check?.insecure ?? false, from: (check as { from?: string } | undefined)?.from ?? '' })
  const set = <K extends keyof typeof v>(k: K) => (x: (typeof v)[K]) => setV({ ...v, [k]: x })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={check ? t('monitor.edit_check') : t('monitor.new_check')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!v.name || !v.target} onClick={() => run('uptime.set', v, { onDone: onClose })}>{t('action.uptime.set')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <Field label={t('monitor.check_name')}><Input value={v.name} onChange={(e) => set('name')(e.target.value)} placeholder={t('monitor.check_name_ph')} /></Field>
        <Field label={t('monitor.check_kind')}><Segmented value={v.kind} options={[{ value: 'http', label: 'HTTP(S)' }, { value: 'tcp', label: 'TCP' }]} onChange={(k) => setV({ ...v, kind: k, target: k === 'tcp' ? '' : 'https://' })} /></Field>
        <Field label={t('monitor.check_target')} hint={v.kind === 'tcp' ? t('monitor.target_tcp') : t('monitor.target_http')}><Input className="num" value={v.target} onChange={(e) => set('target')(e.target.value)} /></Field>
        {hosts.length > 1 && <Field label={t('monitor.from')} hint={t('monitor.from_hint')}>
          <Select value={v.from} onChange={(e) => set('from')(e.target.value)}><option value="">{t('monitor.from_panel')}</option>{hosts.filter((h) => h.name !== 'local').map((h) => <option key={h.name} value={h.name}>{h.name}</option>)}</Select>
        </Field>}
        <Field label={t('monitor.interval')}>
          <Select value={String(v.interval)} onChange={(e) => set('interval')(Number(e.target.value))}>
            {[30, 60, 120, 300, 600].map((s) => <option key={s} value={s}>{s < 60 ? s + ' s' : s / 60 + ' min'}</option>)}
          </Select>
        </Field>
        {v.kind === 'http' && <>
          <Field label={t('monitor.expect')} hint={t('monitor.expect_hint')}><Input type="number" className="w-28" value={v.expect || ''} onChange={(e) => set('expect')(Number(e.target.value) || 0)} /></Field>
          <Field label={t('monitor.keyword')} hint={t('monitor.keyword_hint')}><Input value={v.keyword} onChange={(e) => set('keyword')(e.target.value)} /></Field>
          <Switch checked={v.insecure} onChange={set('insecure')} label={t('monitor.insecure')} />
        </>}
      </div>
    </Dialog>
  )
}

function PageDialog({ page, checks, onClose }: { page?: Page; checks: Check[]; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const [v, setV] = useState<Page>(page ?? { slug: '', title: '', checks: checks.map((c) => c.id), note: '' })
  const toggle = (id: number) => setV({ ...v, checks: v.checks.includes(id) ? v.checks.filter((x) => x !== id) : [...v.checks, id] })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={page ? t('monitor.edit_page') : t('monitor.new_page')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!v.slug || !v.title} onClick={() => run('statuspage.set', v, { onDone: onClose })}>{t('action.statuspage.set')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <Notice tone="warn">{t('monitor.page_public')}</Notice>
        <Field label={t('monitor.page_slug')} hint={location.origin + '/status/' + (v.slug || '…')}><Input className="num" disabled={!!page} value={v.slug} onChange={(e) => setV({ ...v, slug: e.target.value.toLowerCase() })} /></Field>
        <Field label={t('monitor.page_title')}><Input value={v.title} onChange={(e) => setV({ ...v, title: e.target.value })} /></Field>
        <Field label={t('monitor.page_note')}><Textarea rows={2} value={v.note ?? ''} onChange={(e) => setV({ ...v, note: e.target.value })} /></Field>
        <Field label={t('monitor.page_pick')}>
          <div className="space-y-1">{checks.map((c) => <Switch key={c.id} checked={v.checks.includes(c.id)} onChange={() => toggle(c.id)} label={c.name} />)}</div>
        </Field>
      </div>
    </Dialog>
  )
}

function Rules() {
  const t = useT()
  const run = useChange()
  const data = useApi<{ rules: Rule[] }>('/api/v1/alerts')
  const [edit, setEdit] = useState<Rule | null>(null)
  return (
    <>
      <Box title={t('monitor.rules')} count={data.data?.rules.length}>
        {data.data?.rules.map((r) => (
          <Row key={r.key} onClick={() => setEdit(r)}>
            <Dot state={r.enabled ? 'ok' : 'off'} />
            <div className="min-w-0 flex-1">
              <div className="text-[13.5px] font-semibold">{t('monitor.rule_' + r.key)}</div>
              <div className="truncate text-[12px] text-mute">{t('monitor.rule_' + r.key + '_d', { value: r.value ?? '', minutes: r.minutes ?? '' })}{r.quiet ? ' · ' + t('monitor.quiet_at', { range: r.quiet }) : ''}</div>
            </div>
            <Pill tone={sevTone(r.severity)}>{t('monitor.sev_' + r.severity)}</Pill>
          </Row>
        ))}
      </Box>
      {edit && <RuleDialog rule={edit} onClose={() => setEdit(null)} onDone={() => { setEdit(null); void data.reload() }} run={run} />}
    </>
  )
}

function RuleDialog({ rule, onClose, onDone, run }: { rule: Rule; onClose: () => void; onDone: () => void; run: ReturnType<typeof useChange> }) {
  const t = useT()
  const [v, setV] = useState(rule)
  const hasValue = ['mem_high', 'disk_high', 'container_restarting', 'cert_expiring'].includes(rule.key)
  const hasMinutes = ['mem_high', 'container_restarting', 'host_offline'].includes(rule.key)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('monitor.rule_' + rule.key)}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" onClick={() => run('alert.rule.set', v, { onDone })}>{t('action.alert.rule.set')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <Switch checked={v.enabled} onChange={(x) => setV({ ...v, enabled: x })} label={t('monitor.rule_enabled')} />
        {hasValue && <Field label={t('monitor.rule_value_' + rule.key)}><Input type="number" className="w-28" value={v.value ?? ''} onChange={(e) => setV({ ...v, value: Number(e.target.value) })} /></Field>}
        {hasMinutes && <Field label={t('monitor.rule_minutes')}><Input type="number" className="w-28" value={v.minutes ?? ''} onChange={(e) => setV({ ...v, minutes: Number(e.target.value) })} /></Field>}
        <Field label={t('monitor.quiet')} hint={rule.severity === 'critical' ? t('monitor.quiet_critical') : t('monitor.quiet_hint')}>
          <Input className="num w-40" placeholder="22:00-07:00" value={v.quiet ?? ''} onChange={(e) => setV({ ...v, quiet: e.target.value })} />
        </Field>
      </div>
    </Dialog>
  )
}
