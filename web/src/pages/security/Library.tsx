import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useHost } from '@/components/shell/host'
import { useChange } from '@/components/change/ChangeDialog'
import { Box, Empty, Pill, Row } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Select, Switch } from '@/components/ui/Field'
import { get } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { ago } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { presetRange, rangeQS, RangePicker, type Range } from './Range'
import { ruleText } from './Rules'
import type { SecRule, Source } from './types'

interface Feed { id: string; name: string; home: string; enabled: boolean; updated_at: number; count: number; error?: string }
interface Report { id: number; name: string; every: string; at: string; weekday: number; hours: number; enabled: boolean; last_sent: number }
interface Body { from: number; to: number; requests: number; refused: number; sources: number; newcomers: Source[]; flagged: Source[]; malicious: number; suspicious: number; bans: number; countries: Record<string, number>; attacks: number; suggestions: number }
interface Suggestion { object: string; rule: SecRule; share: number; keys: string[]; sources: number }

// 规则库、学到的习惯、报告和设置
export default function Library() {
  return (
    <div className="grid gap-4 xl:grid-cols-2">
      <div className="space-y-4"><Feeds /><Learned /></div>
      <div className="space-y-4"><Reports /><Settings /></div>
    </div>
  )
}

function Feeds() {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const run = useChange()
  const d = useApi<{ items: Feed[]; dropping: number }>('/api/v1/security/feeds')
  useEvents(['change.done'], () => void d.reload())
  return (
    <Box title={t('secu.feeds')} right={d.data && <span className="text-[12px] text-mute">{t('secu.dropping', { n: d.data.dropping.toLocaleString() })}</span>}>
      <p className="px-4 pt-2 text-[12.5px] text-mute">{t('secu.feeds_hint')}</p>
      {d.data?.items.map((f) => (
        <Row key={f.id}>
          <div className="min-w-0 flex-1">
            <a href={f.home} target="_blank" rel="noreferrer noopener" className="font-semibold hover:underline">{f.name}</a>
            <div className="text-[12px] text-mute">{t('secu.feedd_' + f.id)}</div>
            <div className="text-[12px] text-mute">{f.updated_at ? t('secu.feed_state', { n: f.count.toLocaleString(), ago: ago(f.updated_at, t) }) : t('secu.feed_never')}{f.error && <span className="text-bad"> · {f.error}</span>}</div>
          </div>
          <Switch checked={f.enabled} disabled={!can(user, 'network.manage')} onChange={(v) => run('sec.feed.set', { id: f.id, enabled: v }, { host })} label={<span className="sr-only">{f.name}</span>} />
        </Row>
      ))}
      <p className="px-4 pb-3 text-[12px] text-mute">{t('secu.crowdsec_note')}</p>
    </Box>
  )
}

function Learned() {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const d = useApi<{ baselines: Record<string, { ready: boolean; until: number; sources: number; countries: Record<string, number> }>; suggestions: Suggestion[]; days: number }>(`/api/v1/hosts/${host}/security/learned`, [host])
  const objs = useApi<{ objects: { id: string; name: string }[] }>(`/api/v1/hosts/${host}/security/policy`, [host])
  const name = (id: string) => objs.data?.objects.find((o) => o.id === id)?.name ?? id
  return (
    <Box title={t('secu.learned')}>
      <p className="px-4 pt-2 text-[12.5px] text-mute">{t('secu.learned_hint', { days: d.data?.days ?? 7 })}</p>
      {d.data && d.data.suggestions.length === 0 && <Empty title={t('secu.no_suggestions')} />}
      {d.data?.suggestions.map((s, i) => (
        <Row key={i}>
          <div className="min-w-0 flex-1 text-[13px]">
            <b>{name(s.object)}</b>：{ruleText(s.rule, t)}
            <div className="text-[12px] text-mute">{t('secu.suggest_why', { share: Math.round(s.share * 100), n: s.sources })}</div>
          </div>
          <Button size="sm" variant="primary" onClick={() => run('sec.rule.set', s.rule, { host, onDone: () => void d.reload() })} data-adopt>{t('secu.adopt')}</Button>
        </Row>
      ))}
      <div className="px-4 py-2">
        {Object.entries(d.data?.baselines ?? {}).map(([id, b]) => (
          <div key={id} className="flex items-center gap-2 border-t border-line py-1.5 text-[12.5px]">
            <span className="min-w-0 flex-1 truncate">{name(id)}</span>
            <span className="text-mute">{b.ready ? t('secu.learned_ready', { n: b.sources }) : t('secu.learning_until', { at: new Date(b.until * 1000).toLocaleDateString() })}</span>
            <Button size="sm" variant="ghost" onClick={() => run('sec.object.relearn', { object: id }, { host })}>{t('action.sec.object.relearn')}</Button>
          </div>
        ))}
      </div>
    </Box>
  )
}

function Reports() {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const d = useApi<{ items: Report[]; sent: { id: number; report_id: number; ts: number; from: number; to: number }[] }>('/api/v1/security/reports')
  useEvents(['change.done'], () => void d.reload())
  const [edit, setEdit] = useState<Partial<Report> | null>(null)
  const [view, setView] = useState<Body | null>(null)
  const [r, setR] = useState<Range>(presetRange('7d'))
  const make = async () => setView(await get<Body>(`/api/v1/hosts/${host}/security/report?${rangeQS(r)}`))
  return (
    <Box title={t('secu.reports')} right={<Button size="sm" onClick={() => setEdit({ name: '', every: 'daily', at: '08:00', weekday: 1, hours: 24, enabled: true })}><Plus className="size-3.5" />{t('secu.add_report')}</Button>}>
      {d.data?.items.map((x) => (
        <Row key={x.id}>
          <span className="min-w-0 flex-1 text-[13px]"><b>{x.name === 'daily' ? t('secu.report_daily') : x.name}</b> <span className="text-mute">{t('secu.every_' + x.every, { at: x.at, w: t('secu.wd_' + x.weekday), h: x.hours })}</span></span>
          {!x.enabled && <Pill>{t('secu.off')}</Pill>}
          <Button size="sm" variant="ghost" onClick={() => setEdit(x)}>{t('common.edit')}</Button>
          <Button size="sm" variant="ghost" onClick={() => run('sec.report.delete', { id: x.id }, { host })} aria-label={t('common.delete')}><Trash2 className="size-3.5" /></Button>
        </Row>
      ))}
      <div className="space-y-2 border-t border-line px-4 py-3">
        <div className="text-[13px] font-semibold">{t('secu.report_any')}</div>
        <div className="flex flex-wrap items-center gap-2"><RangePicker value={r} onChange={setR} /><Button size="sm" variant="primary" onClick={() => void make()} data-make-report>{t('secu.make_report')}</Button></div>
        {(d.data?.sent ?? []).slice(0, 8).map((s) => (
          <button key={s.id} type="button" className="block text-left text-[12.5px] text-acc hover:underline" onClick={() => void get<Body>(`/api/v1/security/reports/sent/${s.id}`).then(setView)}>
            {t('secu.sent_at', { at: new Date(s.ts * 1000).toLocaleString() })}
          </button>
        ))}
      </div>
      {edit && <ReportDialog r={edit} onClose={() => setEdit(null)} />}
      {view && <ReportView b={view} onClose={() => setView(null)} />}
    </Box>
  )
}

function ReportDialog({ r, onClose }: { r: Partial<Report>; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const [v, setV] = useState(r)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={r.id ? t('common.edit') : t('secu.add_report')}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!v.name} onClick={() => run('sec.report.set', v, { host, onDone: onClose })}>{t('common.save')}</Button></>}>
      <div className="grid gap-3 px-4 py-3 sm:grid-cols-2">
        <Field label={t('secu.report_name')}><Input value={v.name ?? ''} onChange={(e) => setV({ ...v, name: e.target.value })} /></Field>
        <Field label={t('secu.report_every')}><Select value={v.every} onChange={(e) => setV({ ...v, every: e.target.value })}>{['daily', 'weekly', 'hours'].map((x) => <option key={x} value={x}>{t('secu.ev_' + x)}</option>)}</Select></Field>
        {v.every !== 'hours' && <Field label={t('secu.report_at')}><Input type="time" value={v.at ?? '08:00'} onChange={(e) => setV({ ...v, at: e.target.value })} /></Field>}
        {v.every === 'weekly' && <Field label={t('secu.report_weekday')}><Select value={v.weekday ?? 1} onChange={(e) => setV({ ...v, weekday: +e.target.value })}>{[1, 2, 3, 4, 5, 6, 0].map((d) => <option key={d} value={d}>{t('secu.wd_' + d)}</option>)}</Select></Field>}
        <Field label={t('secu.report_hours')} hint={t('secu.report_hours_hint')}><Input type="number" min={1} max={168} value={v.hours ?? 24} onChange={(e) => setV({ ...v, hours: +e.target.value })} /></Field>
        <div className="pt-6"><Switch checked={v.enabled ?? true} onChange={(x) => setV({ ...v, enabled: x })} label={t('secu.enabled')} /></div>
      </div>
    </Dialog>
  )
}

function ReportView({ b, onClose }: { b: Body; onClose: () => void }) {
  const t = useT()
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('secu.report_title', { from: new Date(b.from * 1000).toLocaleString(), to: new Date(b.to * 1000).toLocaleString() })}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-report-view>
        <div className="grid grid-cols-3 gap-2 sm:grid-cols-6">
          {[['requests', b.requests], ['refused', b.refused], ['sources_n', b.sources], ['malicious', b.malicious], ['suspicious', b.suspicious], ['bans_made', b.bans]].map(([k, v]) => (
            <div key={k as string} className="rounded-lg bg-soft px-2.5 py-1.5"><div className="text-[12px] text-mute">{t('secu.' + k)}</div><b className="num">{(v as number).toLocaleString()}</b></div>
          ))}
        </div>
        <div><b>{t('secu.newcomers')}</b> ({b.newcomers.length})
          {b.newcomers.map((s) => <div key={s.ip} className="num flex gap-3 border-t border-line py-1 text-[12.5px]"><span className="w-40">{s.ip}</span><span className="w-10">{s.country}</span><span className="text-mute">{s.req}</span></div>)}
        </div>
        {b.flagged.length > 0 && <div><b>{t('secu.watching')}</b>{b.flagged.map((s) => <div key={s.ip} className="num flex gap-3 border-t border-line py-1 text-[12.5px]"><span className="w-40">{s.ip}</span><span>{s.score}</span></div>)}</div>}
        <div className="text-mute">{Object.entries(b.countries).map(([c, n]) => `${c} ${n}`).join(' · ')}</div>
        {b.suggestions > 0 && <div className="text-acc">{t('secu.report_suggest', { n: b.suggestions })}</div>}
      </div>
    </Dialog>
  )
}

function Settings() {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const d = useApi<Record<string, string>>('/api/v1/security/settings')
  const [v, setV] = useState<Record<string, string> | null>(null)
  const cur = v ?? d.data ?? {}
  const set = (k: string, x: string) => setV({ ...cur, [k]: x })
  const [from, to] = (cur['security.quiet'] || '-').split('-')
  return (
    <Box title={t('secu.settings')}>
      <div className="grid gap-3 px-4 py-3 sm:grid-cols-2">
        <Field label={t('secu.quiet')} hint={t('secu.quiet_hint')}>
          <div className="flex items-center gap-1.5"><Input type="time" value={from} onChange={(e) => set('security.quiet', e.target.value + '-' + (to || '07:00'))} /> – <Input type="time" value={to} onChange={(e) => set('security.quiet', (from || '23:00') + '-' + e.target.value)} />
            <Button size="sm" variant="ghost" onClick={() => set('security.quiet', '')}>{t('secu.off')}</Button></div>
        </Field>
        <Field label={t('secu.home_country')} hint={t('secu.home_country_hint')}><Input value={cur['security.home_country'] ?? ''} maxLength={2} onChange={(e) => set('security.home_country', e.target.value.toUpperCase())} /></Field>
        <Field label={t('secu.learn_days')}><Input type="number" min={1} max={7} value={cur['security.learn_days'] ?? '7'} onChange={(e) => set('security.learn_days', e.target.value)} /></Field>
        <Field label={t('secu.ban_line')} hint={t('secu.ban_line_hint')}><Input type="number" min={50} max={100} value={cur['security.ban_score'] || '85'} onChange={(e) => set('security.ban_score', e.target.value)} /></Field>
        <Field label={t('secu.attack_factor')} hint={t('secu.attack_factor_hint')}><Input type="number" min={2} max={20} value={cur['security.attack_factor'] ?? '5'} onChange={(e) => set('security.attack_factor', e.target.value)} /></Field>
        <Switch checked={cur['security.autoban'] !== '0'} onChange={(x) => set('security.autoban', x ? '1' : '0')} label={t('secu.autoban')} />
        <Switch checked={cur['security.sources'] !== '0'} onChange={(x) => set('security.sources', x ? '1' : '0')} label={t('secu.judge_sources')} />
      </div>
      {v && <div className="px-4 pb-3"><Button variant="primary" onClick={() => run('sec.settings.set', { values: v }, { host, onDone: () => { setV(null); void d.reload() } })}>{t('common.save')}</Button></div>}
    </Box>
  )
}
