import { Bot, Globe, KeyRound, Play, Plus, Search, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Segmented, Select, Switch, Textarea } from '@/components/ui/Field'
import { can, useAuth } from '@/lib/auth'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { useSites } from './SitesPage'
import { siteName, type Site } from './types'

interface Account { id: string; kind: 'google' | 'baidu'; name: string; email?: string; properties?: string[]; hint?: string; created_at: number }
interface Channels { indexnow?: boolean; google?: string; google_indexing?: boolean; baidu?: string; sitemap?: boolean; llms?: boolean }
interface Match { all?: boolean; sites?: number[]; domains?: string[]; groups?: string[] }
interface Rule { id: number; name: string; enabled: boolean; match: Match; channels: Channels; every_hours: number; last_run: number; site_ids: number[] }
interface SiteState { host: string; site_id: number; domain: string; source: 'site' | 'generated' | 'none'; sitemap_url: string; urls: number; llms: boolean; checked_at: number; error?: string }
interface LogRow { ts: number; domain: string; channel: string; count: number; ok: boolean; detail?: string }
interface Seo { accounts: Account[]; rules: Rule[]; sites: SiteState[]; log: LogRow[]; indexnow_key?: string }

const when = (ts: number) => ts ? new Date(ts * 1000).toLocaleString() : '—'
const CH: Record<string, string> = { indexnow: 'IndexNow', google: 'Google', google_indexing: 'Google Indexing', baidu: '百度' }

// SeoTab: tell search engines and AI search about sites' pages — which sites (by rule),
// where to, and what happened.
export function SeoTab() {
  const t = useT()
  const run = useChange()
  const { user } = useAuth()
  const { host } = useHost()
  const manage = can(user, 'sites.manage')
  const d = useApi<Seo>('/api/v1/seo', [])
  const sites = useSites(host)
  useEvents(['change.done'], () => void d.reload())
  const [acct, setAcct] = useState<'google' | 'baidu' | null>(null)
  const [rule, setRule] = useState<Rule | 'new' | null>(null)
  if (d.error) return <Notice tone="bad">{d.error.message}</Notice>
  if (!d.data) return null
  const { accounts, rules, log } = d.data
  const list = sites.data?.items ?? []
  const byId = new Map(list.map((s) => [s.id, s]))
  const opts = { host: 'local', onDone: () => void d.reload() }
  return (
    <div className="space-y-3">
      <Notice>{t('seo.intro')}</Notice>

      <Box title={<span className="inline-flex items-center gap-1.5"><Search className="size-4 text-acc" />{t('seo.rules')}</span>} count={rules.length}
        right={manage && <Button size="sm" variant="primary" onClick={() => setRule('new')}><Plus className="size-3.5" />{t('seo.rule_new')}</Button>}>
        {rules.length === 0 ? <Empty title={t('seo.rules_none')} action={manage ? <Button variant="primary" onClick={() => setRule('new')}>{t('seo.rule_new')}</Button> : undefined}>{t('seo.rules_none_hint')}</Empty> : rules.map((r) => (
          <div key={r.id} className="flex flex-wrap items-center gap-x-4 gap-y-1.5 border-b border-line px-4 py-2.5 text-[13px] last:border-b-0">
            <div className="min-w-[180px] flex-1">
              <div className="flex items-center gap-2 font-medium">{r.name}{!r.enabled && <Pill>{t('seo.paused')}</Pill>}</div>
              <div className="mt-0.5 text-[12px] text-mute">{matchText(t, r.match, byId)} · {t('seo.covers', { n: r.site_ids.length })} · {t('seo.every', { n: r.every_hours })}</div>
            </div>
            <div className="flex flex-wrap gap-1">{channelPills(t, r.channels, accounts)}</div>
            <div className="text-[12px] text-mute">{t('seo.last_run')} {when(r.last_run)}</div>
            {manage && <div className="flex gap-1.5">
              <Button size="sm" onClick={() => run('seo.push', { id: r.id }, opts)}><Play className="size-3.5" />{t('action.seo.push')}</Button>
              <Button size="sm" onClick={() => setRule(r)}>{t('common.edit')}</Button>
              <Button size="sm" variant="ghost" aria-label={t('action.seo.rule.delete')} onClick={() => run('seo.rule.delete', { id: r.id }, opts)}><Trash2 className="size-3.5" /></Button>
            </div>}
          </div>
        ))}
      </Box>

      <SiteStates d={d.data} />

      <Box title={<span className="inline-flex items-center gap-1.5"><KeyRound className="size-4 text-acc" />{t('seo.accounts')}</span>}
        right={manage && <div className="flex gap-1.5">
          <Button size="sm" onClick={() => setAcct('google')}><Plus className="size-3.5" />Google</Button>
          <Button size="sm" onClick={() => setAcct('baidu')}><Plus className="size-3.5" />{t('seo.baidu')}</Button>
        </div>}>
        <div className="border-b border-line px-4 py-2.5 text-[13px]">
          <div className="flex items-center gap-2 font-medium">IndexNow <Pill tone="ok">{t('seo.builtin')}</Pill></div>
          <div className="mt-0.5 text-[12px] text-mute">{t('seo.indexnow_hint')}</div>
        </div>
        {accounts.map((a) => (
          <div key={a.id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2.5 text-[13px] last:border-b-0">
            <div className="min-w-[200px] flex-1">
              <div className="font-medium">{a.kind === 'google' ? 'Google' : t('seo.baidu')} · {a.name}</div>
              <div className="mt-0.5 break-all text-[12px] text-mute">{a.kind === 'google' ? <>{a.email} · {t('seo.props', { n: a.properties?.length ?? 0 })}{a.properties?.length ? ': ' + a.properties.join(', ') : ''}</> : <>token {a.hint}</>}</div>
            </div>
            {manage && <Button size="sm" variant="ghost" aria-label={t('action.seo.account.delete')} onClick={() => run('seo.account.delete', { id: a.id }, opts)}><Trash2 className="size-3.5" /></Button>}
          </div>
        ))}
      </Box>

      <Box title={t('seo.log')} count={log.length}>
        {log.length === 0 ? <p className="px-4 py-3 text-[13px] text-mute">{t('seo.log_none')}</p> : (
          <div className="max-h-[320px] overflow-auto">
            {log.map((l, i) => (
              <div key={i} className="grid grid-cols-[150px_1fr_110px_60px] items-center gap-2 border-b border-line px-4 py-1.5 text-[12.5px] last:border-b-0">
                <span className="num text-mute">{when(l.ts)}</span>
                <span className="min-w-0 truncate">{l.domain}{!l.ok && l.detail && <span className="text-bad"> · {l.detail}</span>}</span>
                <span>{CH[l.channel] ?? l.channel}</span>
                <span className={'num text-right ' + (l.ok ? 'text-ok' : 'text-bad')}>{l.ok ? l.count : '✕'}</span>
              </div>
            ))}
          </div>
        )}
      </Box>

      {acct && <AccountDialog kind={acct} onClose={() => setAcct(null)} />}
      {rule && <RuleDialog rule={rule === 'new' ? null : rule} accounts={accounts} sites={list} onClose={() => setRule(null)} />}
    </div>
  )
}

function matchText(t: ReturnType<typeof useT>, m: Match, byId: Map<number, Site>) {
  if (m.all) return t('seo.match_all')
  const parts = [...(m.sites ?? []).map((id) => byId.get(id) ? siteName(byId.get(id)!) : '#' + id), ...(m.domains ?? []), ...(m.groups ?? []).map((g) => t('seo.group', { g }))]
  return parts.slice(0, 4).join(', ') + (parts.length > 4 ? ` +${parts.length - 4}` : '')
}

function channelPills(t: ReturnType<typeof useT>, c: Channels, accounts: Account[]) {
  const name = (id?: string) => accounts.find((a) => a.id === id)?.name ?? id
  const out: React.ReactNode[] = []
  if (c.indexnow) out.push(<Pill key="in" tone="acc">IndexNow</Pill>)
  if (c.google) out.push(<Pill key="g" tone="acc">Google · {name(c.google)}{c.google_indexing ? ' +Indexing' : ''}</Pill>)
  if (c.baidu) out.push(<Pill key="b" tone="acc">{t('seo.baidu')} · {name(c.baidu)}</Pill>)
  if (c.sitemap) out.push(<Pill key="s">{t('seo.ch_sitemap_short')}</Pill>)
  if (c.llms) out.push(<Pill key="l">llms.txt</Pill>)
  return out
}

function SiteStates({ d }: { d: Seo }) {
  const t = useT()
  if (d.sites.length === 0) return null
  return (
    <Box title={<span className="inline-flex items-center gap-1.5"><Globe className="size-4 text-acc" />{t('seo.sites')}</span>} count={d.sites.length}>
      {d.sites.map((s) => (
        <div key={s.host + s.site_id} className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-line px-4 py-2 text-[13px] last:border-b-0">
          <span className="min-w-[180px] flex-1 font-medium">{s.domain}</span>
          <span className="text-[12px]">{s.source === 'site' ? <Pill tone="ok">{t('seo.src_site')}</Pill> : s.source === 'generated' ? <Pill tone="acc">{t('seo.src_generated')}</Pill> : <Pill tone="warn">{t('seo.src_none')}</Pill>}</span>
          {s.llms && <Pill><Bot className="mr-1 inline size-3" />llms.txt</Pill>}
          <span className="num text-[12px] text-mute">{t('seo.pages', { n: s.urls })}</span>
          {s.sitemap_url && <a className="max-w-[260px] truncate text-[12px] text-acc hover:underline" href={s.sitemap_url} target="_blank" rel="noreferrer">{s.sitemap_url}</a>}
          {s.error && <span className="text-[12px] text-bad">{s.error}</span>}
          <span className="text-[12px] text-mute">{when(s.checked_at)}</span>
        </div>
      ))}
    </Box>
  )
}

function AccountDialog({ kind, onClose }: { kind: 'google' | 'baidu'; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const [name, setName] = useState('')
  const [key, setKey] = useState('')
  const email = (() => { try { return (JSON.parse(key) as { client_email?: string }).client_email ?? '' } catch { return '' } })()
  const id = (name.trim() || kind).toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 40) || kind
  const ready = kind === 'google' ? !!email : key.trim().length >= 8
  const save = () => run('seo.account.set', { id, kind, name: name.trim() || id, ...(kind === 'google' ? { key } : { token: key.trim() }) }, { host: 'local', onDone: onClose })
  const pick = (f?: File) => { if (f) void f.text().then(setKey) }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={kind === 'google' ? t('seo.google_title') : t('seo.baidu_title')}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!ready} onClick={save}>{t('action.seo.account.set')}</Button></>}>
      <div className="space-y-3 text-[13px]">
        {kind === 'google' ? (
          <ol className="list-decimal space-y-1 pl-5 text-[12.5px] text-mute">
            {[1, 2, 3, 4, 5].map((i) => <li key={i}>{t('seo.google_step' + i)}</li>)}
          </ol>
        ) : <p className="text-[12.5px] text-mute">{t('seo.baidu_steps')}</p>}
        <Field label={t('seo.acct_name')}><Input value={name} onChange={(e) => setName(e.target.value)} placeholder={kind === 'google' ? 'google' : 'baidu'} /></Field>
        {kind === 'google' ? <>
          <Field label={t('seo.google_key')} hint={t('seo.google_key_hint')}>
            <Textarea rows={6} className="font-mono text-[12px]" value={key} onChange={(e) => setKey(e.target.value)} placeholder='{ "type": "service_account", … }' spellCheck={false} />
          </Field>
          <label className="inline-flex cursor-pointer items-center gap-2 text-[12.5px] text-acc"><input type="file" accept=".json,application/json" className="hidden" onChange={(e) => pick(e.target.files?.[0])} />{t('seo.google_pick')}</label>
          {email && <Notice>{t('seo.google_owner', { email })}</Notice>}
        </> : (
          <Field label="token"><Input value={key} onChange={(e) => setKey(e.target.value)} spellCheck={false} /></Field>
        )}
      </div>
    </Dialog>
  )
}

function RuleDialog({ rule, accounts, sites, onClose }: { rule: Rule | null; accounts: Account[]; sites: Site[]; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const m0 = rule?.match ?? { all: true }
  const [name, setName] = useState(rule?.name ?? '')
  const [mode, setMode] = useState<'all' | 'pick'>(m0.all ? 'all' : 'pick')
  const [picked, setPicked] = useState<number[]>(m0.sites ?? [])
  const [patterns, setPatterns] = useState((m0.domains ?? []).join(', '))
  const [groups, setGroups] = useState<string[]>(m0.groups ?? [])
  const [ch, setCh] = useState<Channels>(rule?.channels ?? { indexnow: true, sitemap: true, llms: true })
  const [hours, setHours] = useState(rule?.every_hours ?? 24)
  const [enabled, setEnabled] = useState(rule?.enabled ?? true)
  const google = accounts.filter((a) => a.kind === 'google')
  const baidu = accounts.filter((a) => a.kind === 'baidu')
  const allGroups = [...new Set(sites.map((s) => s.options.group).filter(Boolean) as string[])]
  const pub = sites.filter((s) => s.target.type !== 'redirect' && s.domains.some((d) => d.includes('.') && !d.startsWith('*') && !/\.(local|lan|home|internal|localhost|test)$/.test(d)))
  const set = (p: Partial<Channels>) => setCh({ ...ch, ...p })
  const domains = patterns.split(/[\s,，]+/).map((x) => x.trim()).filter(Boolean)
  const match: Match = mode === 'all' ? { all: true } : { sites: picked, domains, groups }
  const first = picked.map((id) => sites.find((s) => s.id === id)).filter(Boolean).map((s) => siteName(s!))
  const autoName = mode === 'all' ? t('seo.rule_default') : ([...first, ...domains, ...groups][0] ?? t('seo.rule_default')) + ([...first, ...domains, ...groups].length > 1 ? ' …' : '')
  const save = () => run('seo.rule.set', { id: rule?.id ?? 0, name: name.trim() || autoName, enabled, match, channels: ch, every_hours: hours }, { host: 'local', onDone: onClose })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={rule ? t('seo.rule_edit') : t('seo.rule_new')}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" onClick={save}>{t('action.seo.rule.set')}</Button></>}>
      <div className="space-y-4 text-[13px]">
        <Field label={t('seo.rule_name')}><Input value={name} onChange={(e) => setName(e.target.value)} placeholder={autoName} /></Field>
        <Field label={t('seo.which_sites')}>
          <Segmented value={mode} onChange={setMode} options={[{ value: 'all', label: t('seo.match_all') }, { value: 'pick', label: t('seo.match_pick') }]} />
        </Field>
        {mode === 'pick' && <div className="space-y-3 rounded-md border border-line p-3">
          <div className="max-h-[180px] space-y-1 overflow-auto">
            {pub.length === 0 && <p className="text-mute">{t('seo.no_public')}</p>}
            {pub.map((s) => (
              <label key={s.id} className="flex items-center gap-2"><input type="checkbox" checked={picked.includes(s.id)} onChange={(e) => setPicked(e.target.checked ? [...picked, s.id] : picked.filter((x) => x !== s.id))} />
                <span>{siteName(s)}</span><span className="text-[12px] text-mute">{s.domains.join(', ')}</span></label>
            ))}
          </div>
          <Field label={t('seo.patterns')} hint={t('seo.patterns_hint')}><Input value={patterns} onChange={(e) => setPatterns(e.target.value)} placeholder="*.example.com" /></Field>
          {allGroups.length > 0 && <Field label={t('seo.groups')}>
            <div className="flex flex-wrap gap-3">{allGroups.map((g) => <label key={g} className="flex items-center gap-1.5"><input type="checkbox" checked={groups.includes(g)} onChange={(e) => setGroups(e.target.checked ? [...groups, g] : groups.filter((x) => x !== g))} />{g}</label>)}</div>
          </Field>}
        </div>}
        <Field label={t('seo.where')}>
          <div className="space-y-2.5">
            <Switch checked={!!ch.indexnow} onChange={(v) => set({ indexnow: v })} label={<span>IndexNow <span className="text-[12px] text-mute">— {t('seo.ch_indexnow')}</span></span>} />
            <div className="flex flex-wrap items-center gap-2">
              <span className="w-[86px]">Google</span>
              {google.length === 0 ? <span className="text-[12px] text-mute">{t('seo.no_google')}</span> : <>
                <Select className="w-auto" value={ch.google ?? ''} onChange={(e) => set({ google: e.target.value || undefined, google_indexing: e.target.value ? ch.google_indexing : false })} aria-label="Google">
                  <option value="">{t('seo.off')}</option>{google.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>
                {ch.google && <Switch checked={!!ch.google_indexing} onChange={(v) => set({ google_indexing: v })} label={<span className="text-[12.5px]">{t('seo.ch_google_indexing')}</span>} />}
              </>}
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <span className="w-[86px]">{t('seo.baidu')}</span>
              {baidu.length === 0 ? <span className="text-[12px] text-mute">{t('seo.no_baidu')}</span> :
                <Select className="w-auto" value={ch.baidu ?? ''} onChange={(e) => set({ baidu: e.target.value || undefined })} aria-label={t('seo.baidu')}>
                  <option value="">{t('seo.off')}</option>{baidu.map((a) => <option key={a.id} value={a.id}>{a.name}</option>)}</Select>}
            </div>
            <Switch checked={!!ch.sitemap} onChange={(v) => set({ sitemap: v })} label={<span>{t('seo.ch_sitemap')} <span className="text-[12px] text-mute">— {t('seo.ch_sitemap_hint')}</span></span>} />
            <Switch checked={!!ch.llms} onChange={(v) => set({ llms: v })} label={<span>llms.txt <span className="text-[12px] text-mute">— {t('seo.ch_llms_hint')}</span></span>} />
          </div>
        </Field>
        <div className="flex flex-wrap items-end gap-6">
          <Field label={t('seo.how_often')}>
            <Select className="w-auto" value={String(hours)} onChange={(e) => setHours(Number(e.target.value))}>
              {[1, 6, 12, 24, 72, 168].map((h) => <option key={h} value={h}>{t('seo.every', { n: h })}</option>)}</Select>
          </Field>
          <Switch checked={enabled} onChange={setEnabled} label={t('seo.enabled')} />
        </div>
      </div>
    </Dialog>
  )
}
