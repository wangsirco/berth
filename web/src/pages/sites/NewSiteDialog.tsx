import { useEffect, useMemo, useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Segmented, Select, Switch } from '@/components/ui/Field'
import { Pill } from '@/components/ui/Box'
import { splitTags, TagInput } from '@/components/ui/TagInput'
import { cx } from '@/components/ui/cx'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { targetText, type Candidate, type CertRow, type Integration, type Site, type TargetType, type TLSMode } from './types'
import { AccessPicker } from '@/components/access/AccessPicker'
import { isLocalName, type AccessChoice } from '@/components/access/access'
import { PickList, type PickItem } from '@/components/pick/PickList'
import { StepsSummary, type Step } from '@/components/change/StepsSummary'
import { InlineCreate } from '@/components/inline/InlineCreate'
import { NativeWizard } from './native/Native'
import { NativeInstallDialog } from '../db/DbNative'
import { DnsAccountForm } from './DnsTab'
import { langOf } from './native/lang'
import { NeedsExtension, useBuiltin } from '../extensions/Builtin'

const blank: Site = { id: 0, domains: [], enabled: true, target: { type: 'container' }, tls: { mode: 'auto' }, options: { hsts: true, compress: true } }

const lines = (s: string) => s.split(/[\s,]+/).map((x) => x.trim()).filter(Boolean)

// NewSiteDialog creates a site, or edits one (site given), top to bottom the way people
// think about it: the name; what it shows (a container, a project, files…); how the world
// reaches it (tunnel, DDNS, an A record, or only inside); the certificate, which follows
// from that; and a list of everything that will happen. The change itself is previewed by
// the change dialog (config diff, Caddy validation, equivalent command).
export function NewSiteDialog({ site, preset, domains: presetDomains, onClose, onDone }: { site?: Site; preset?: Partial<Site['target']>; domains?: string[]; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [s, setS] = useState<Site>(() => {
    const init = structuredClone(site ?? blank)
    if (preset) init.target = { ...init.target, ...preset } as Site['target']
    return init
  })
  const [doms, setDoms] = useState<string[]>(site?.domains ?? presetDomains ?? [])
  const [domDraft, setDomDraft] = useState('')
  const domains = useMemo(() => [...doms, ...splitTags(domDraft).filter((x) => !doms.includes(x))], [doms, domDraft])
  const [ups, setUps] = useState<string[]>(site?.target.upstreams ?? [])
  const [upDraft, setUpDraft] = useState('')
  const upstreams = useMemo(() => [...ups, ...splitTags(upDraft).filter((x) => !ups.includes(x))], [ups, upDraft])
  const [advanced, setAdvanced] = useState(false)
  const [tlsOpen, setTlsOpen] = useState(!!site)
  const [tlsTouched, setTlsTouched] = useState(!!site)
  const [access, setAccess] = useState<AccessChoice | null>(null)
  const [monitor, setMonitor] = useState(true)
  const [newProject, setNewProject] = useState(false)
  const cands = useApi<{ items: Candidate[] }>(`/api/v1/hosts/${host}/sites/targets`, [host])
  const natives = useApi<{ items: { name: string; kind?: string; version: string; port?: number }[] }>(`/api/v1/hosts/${host}/native`, [host])
  const integ = useApi<{ items: Integration[] }>('/api/v1/integrations')
  const certs = useApi<{ items: CertRow[] }>('/api/v1/certs')
  const cf = (integ.data?.items ?? []).filter((i) => i.kind === 'cloudflare')
  const primary = domains[0] ?? ''
  const isLocal = isLocalName(primary)

  // the certificate follows the way in, until the person picks one themselves
  useEffect(() => {
    if (tlsTouched || site) return
    const want: TLSMode = isLocal || access?.mode === 'tunnel' || access?.mode === 'lan' ? 'internal' : 'auto'
    if (s.tls.mode !== want) setS((cur) => ({ ...cur, tls: { mode: want } }))
  }, [access?.mode, isLocal, tlsTouched, site]) // eslint-disable-line react-hooks/exhaustive-deps

  const watch = !site && monitor && !isLocal && access?.mode !== 'lan'
  const set = (f: (x: Site) => void) => setS((cur) => { const n = structuredClone(cur); f(n); return n })
  const tgt = s.target
  const params = useMemo(() => {
    const p: Record<string, unknown> = { ...s, domains }
    if (tgt.type === 'address') p.target = { ...tgt, upstreams }
    if (!site) delete p.id
    if (!site && access && primary) p.access = access
    if (!site && watch) p.watch = true // the uptime check is part of the same change
    return p
  }, [s, domains, upstreams, tgt, site, access, primary, watch])

  const [cms, setCms] = useState<'blank' | 'wordpress' | 'typecho' | 'discuz'>('blank')
  const [cmsDb, setCmsDb] = useState(0)
  const [withDb, setWithDb] = useState(false) // an empty PHP site: make a database for it too
  const wantDb = tgt.type === 'php' && (cms !== 'blank' || withDb) && cmsDb > 0
  const submit = () => run(site ? 'site.update' : 'site.create', params, {
    host, onDone: (c) => {
      onDone(); onClose()
      const id = (c.result as { id?: number } | undefined)?.id
      // a new PHP site: put the chosen app (or a test page) into it right away
      if (!site && tgt.type === 'php' && id) run('site.cms', { id, app: cms, ...(wantDb ? { db: cmsDb } : {}) }, { host })
    },
  })

  const tlsOptions: { value: TLSMode; title: string; sub: string }[] = [
    { value: 'auto', title: t('sites.tls_auto'), sub: t('sites.tls_auto_sub') },
    { value: 'dns', title: t('sites.tls_dns'), sub: t('sites.tls_dns_sub') },
    { value: 'internal', title: t('sites.tls_internal'), sub: t('sites.tls_internal_sub') },
    { value: 'custom', title: t('sites.tls_custom'), sub: t('sites.tls_custom_sub') },
    { value: 'off', title: t('sites.tls_off'), sub: t('sites.tls_off_sub') },
  ]

  // containers as a list of one line each; ports open when the container is chosen
  const containerItems: PickItem[] = (cands.data?.items ?? []).map((c) => {
    const used = (c.used_by ?? []).filter((d) => !site?.domains.includes(d))
    return {
      id: c.container, title: c.container, sub: c.image, search: c.project,
      other: c.role !== undefined && c.role !== 'web',
      badge: c.role && c.role !== 'web' ? <Pill>{t('sites.role_' + c.role)}</Pill> : undefined,
      warn: used.length ? t('sites.used_by', { site: used.join(', ') }) : c.ports.length === 0 ? t('sites.no_ports') : undefined,
      options: c.ports.map((p) => ({ id: String(p), label: String(p), recommended: p === c.recommended })),
    }
  })
  const steps: Step[] = site ? [] : [
    { key: 'site', text: t('sites.step_site', { name: primary || '…', target: targetText({ ...s, target: tgt.type === 'address' ? { ...tgt, upstreams } : tgt, domains } as Site, t) || t('sites.target_pending') }) },
    ...(access && primary ? [{ key: 'access', text: t('sites.step_access_' + access.mode, { target: access.ddns ?? access.ip ?? '' }) }] : []),
    ...(access?.open_ports && access.mode !== 'tunnel' && access.mode !== 'lan' ? [{ key: 'ports', text: t('sites.step_ports') }] : []),
    { key: 'tls', text: t('sites.step_tls_' + s.tls.mode) },
    ...((access?.mode === 'tunnel' || access?.proxied) ? [{ key: 'realip', text: t('sites.step_realip') }] : []),
    ...(wantDb ? [{ key: 'db', text: t('sites.step_db') }] : []),
    ...(!isLocal && access?.mode !== 'lan' ? [{ key: 'monitor', text: t('sites.step_monitor'), optional: true, on: monitor }] : []),
  ]

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={site ? t('sites.edit_title', { domain: site.domains[0] }) : t('sites.new_title')}
      description={site ? undefined : t('sites.new_hint')}
      footer={<>
        <Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" onClick={submit} disabled={!primary || (!site && !targetText({ ...s, target: tgt.type === 'address' ? { ...tgt, upstreams } : tgt } as Site))}>{site ? t('sites.save') : t('sites.create')}</Button>
      </>}>
      <div className="space-y-4 px-4 py-3 text-[13.5px]">
        <Field label={<><Num n={1} />{t('sites.domains')}</>} hint={t('sites.domains_hint')}>
          <TagInput value={doms} onChange={setDoms} draft={domDraft} onDraft={setDomDraft} primary primaryLabel={t('sites.primary')} makePrimaryLabel={t('sites.make_primary')}
            invalid={(d) => !/^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/i.test(d)}
            placeholder="shop.example.com" ariaLabel={t('sites.domains')} autoFocus={!site} />
        </Field>

        <div>
          <div className="mb-1.5 text-[12.5px] font-semibold"><Num n={2} />{t('sites.target')}</div>
          <Segmented<TargetType> value={tgt.type} onChange={(v) => set((x) => { x.target = { type: v } })} options={[
            { value: 'container', label: t('sites.target_container') }, { value: 'project', label: t('sites.target_project') }, { value: 'address', label: t('sites.target_address') },
            { value: 'static', label: t('sites.target_static') }, { value: 'php', label: 'PHP' }, { value: 'redirect', label: t('sites.target_redirect') }]} />
          <div className="mt-2">
            {tgt.type === 'project' && <>
              <PickList searchPlaceholder={t('sites.search_targets')} otherLabel={(n) => t('sites.other_targets', { n })}
                empty={<span>{t('sites.no_projects_here')} <Button size="sm" onClick={() => setNewProject(true)}>{t('sites.new_project')}</Button></span>}
                items={(natives.data?.items ?? []).map((n) => ({ id: n.name, title: n.name, sub: `${langOf(n.kind)} ${n.version}`, warn: n.port ? undefined : t('native.not_deployed') }))}
                value={tgt.project ? { id: tgt.project } : undefined} onChange={(v) => set((x) => { x.target = { type: 'project', project: v.id } })} />
              {newProject && <NativeWizard onClose={() => setNewProject(false)} onOpen={(name) => { setNewProject(false); void natives.reload(); set((x) => { x.target = { type: 'project', project: name } }) }} />}
            </>}
            {tgt.type === 'container' && (
              <PickList items={containerItems} searchPlaceholder={t('sites.search_targets')} otherLabel={(n) => t('sites.other_targets', { n })} empty={t('sites.no_containers')}
                value={tgt.container ? { id: tgt.container, option: tgt.port ? String(tgt.port) : undefined } : undefined}
                onChange={(v) => set((x) => { x.target = { type: 'container', container: v.id, port: v.option ? Number(v.option) : undefined, scheme: x.target.scheme } })} />
            )}
            {tgt.type === 'address' && <Field label={t('sites.upstreams')} hint={t('sites.upstreams_hint')}>
              <TagInput value={ups} onChange={setUps} draft={upDraft} onDraft={setUpDraft} placeholder="127.0.0.1:3000" ariaLabel={t('sites.upstreams')} />
            </Field>}
            {tgt.type === 'static' && <div className="space-y-1">
              <p className="text-[12.5px] text-mute">{t('sites.static_hint', { dir: '/srv/berth/caddy/sites/' + (primary || '<domain>') })}</p>
              <Switch checked={!!tgt.spa} onChange={(v) => set((x) => { x.target.spa = v })} label={t('sites.spa')} />
              {!site && <p className="text-[12px] text-mute">{t('sites.static_php_hint')}</p>}
            </div>}
            {tgt.type === 'php' && <PhpTarget php={tgt.php} native={!!tgt.native} rootSub={tgt.root_sub ?? ''} onRootSub={(v) => set((x) => { x.target.root_sub = v || undefined })} onPhp={(v, n) => set((x) => { x.target.php = v; x.target.native = n || undefined })} app={cms} onApp={setCms} db={cmsDb} onDb={setCmsDb} withDb={withDb} onWithDb={setWithDb} editing={!!site} />}
            {tgt.type === 'redirect' && <div className="grid gap-2 sm:grid-cols-[1fr_120px]">
              <Input value={tgt.to ?? ''} onChange={(e) => set((x) => { x.target.to = e.target.value })} placeholder="https://example.com" aria-label={t('sites.redirect_to')} />
              <Select value={String(tgt.code ?? 302)} onChange={(e) => set((x) => { x.target.code = Number(e.target.value) })} aria-label={t('sites.redirect_code')}>
                {[301, 302, 307, 308].map((c) => <option key={c} value={c}>{c}</option>)}
              </Select>
            </div>}
            {(tgt.type === 'container' || tgt.type === 'address') && <div className="mt-2 flex items-center gap-2">
              <span className="text-[12.5px] text-mute">{t('sites.scheme')}</span>
              <Segmented value={(tgt.scheme || 'http') as 'http' | 'https' | 'h2c'} onChange={(v) => set((x) => { x.target.scheme = v === 'http' ? '' : v })}
                options={[{ value: 'http', label: 'HTTP' }, { value: 'https', label: 'HTTPS' }, { value: 'h2c', label: 'gRPC (h2c)' }]} />
            </div>}
          </div>
        </div>

        <div>
          <div className="mb-1.5 text-[12.5px] font-semibold"><Num n={3} />{t('sites.access')}</div>
          {site ? <p className="text-[12.5px] text-mute">{t('sites.access_on_page')}</p>
            : primary ? <AccessPicker host={host} names={domains} value={access} onChange={setAccess} />
              : <p className="text-[12.5px] text-mute">{t('sites.access_after_name')}</p>}
        </div>

        <div>
          <div className="mb-1.5 flex items-center gap-2 text-[12.5px] font-semibold"><Num n={4} />{t('sites.tls')}
            {!tlsOpen && <span className="font-normal text-mute">{t('sites.tls_' + s.tls.mode)} · {t('sites.tls_' + s.tls.mode + '_sub')}</span>}
            {!tlsOpen && <button type="button" className="font-normal text-acc hover:underline" onClick={() => setTlsOpen(true)}>{t('sites.change')}</button>}
          </div>
          {tlsOpen && <div className="grid gap-1.5 sm:grid-cols-5">
            {tlsOptions.map((o) => (
              <button key={o.value} type="button" onClick={() => { setTlsTouched(true); set((x) => { x.tls = { mode: o.value } }) }}
                className={cx('rounded-[var(--radius-box)] border px-2 py-1.5 text-left', s.tls.mode === o.value ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
                <div className="text-[13px] font-semibold">{o.title}</div>
                <div className="text-[11.5px] text-mute">{o.sub}</div>
              </button>
            ))}
          </div>}
          {s.tls.mode === 'auto' && isLocal && <p className="mt-1 text-[12.5px] text-warn">{t('sites.tls_auto_local')}</p>}
          {s.tls.mode === 'dns' && <div className="mt-2 space-y-2">
            {(integ.data?.items ?? []).length > 0 && (
              <Select value={s.tls.dns ?? ''} onChange={(e) => set((x) => { x.tls.dns = e.target.value })} aria-label={t('sites.dns_account')}>
                <option value="">{t('sites.dns_account')}</option>
                {integ.data?.items.map((i) => <option key={i.id} value={i.id}>{i.name} ({i.kind})</option>)}
              </Select>)}
            {cf.length === 0 && (integ.data?.items ?? []).length === 0 && <InlineCreate label={t('sites.add_dns_account')} onCreated={() => void integ.reload()}>
              {(done) => <DnsAccountForm onDone={done} />}</InlineCreate>}
          </div>}
          {s.tls.mode === 'custom' && <Select className="mt-2" value={String(s.tls.cert_id ?? '')} onChange={(e) => set((x) => { x.tls.cert_id = Number(e.target.value) })} aria-label={t('sites.cert')}>
            <option value="">{t('sites.cert')}</option>
            {certs.data?.items.map((c) => <option key={c.id} value={c.id}>{c.name} · {c.info.domains.join(', ')}</option>)}
          </Select>}
        </div>

        <Field label={t('sites.note')} hint={t('sites.note_hint')}>
          <Input value={s.options.note ?? ''} maxLength={60} placeholder={t('sites.note_ph')} onChange={(e) => { const v = e.target.value; set((x) => { x.options.note = v }) }} />
        </Field>

        <StepsSummary title={<><Num n={5} />{t('sites.will_do')}</>} steps={steps} onToggle={(k, on) => k === 'monitor' && setMonitor(on)} />

        <div>
          <button type="button" className="text-[12.5px] text-acc hover:underline" onClick={() => setAdvanced(!advanced)}>{advanced ? t('sites.hide_options') : t('sites.show_options')}</button>
          {advanced && <SiteOptions s={s} set={set} />}
        </div>
        <p className="text-[12px] text-mute">{t('sites.preview_note')}</p>
      </div>
    </Dialog>
  )
}

const Num = ({ n }: { n: number }) => <span className="mr-1.5 inline-grid size-4 place-items-center rounded-full bg-tint text-[10.5px] font-semibold text-acc">{n}</span>

// SiteOptions: the less common settings, grouped.
function SiteOptions({ s, set }: { s: Site; set: (f: (x: Site) => void) => void }) {
  const bx = useBuiltin()
  const t = useT()
  const o = s.options
  const list = (v?: string[]) => (v ?? []).join(' ')
  const hdr = (v?: { op: string; name: string; value?: string }[]) => (v ?? []).map((h) => (h.op === 'del' ? `-${h.name}` : `${h.op === 'add' ? '+' : ''}${h.name}: ${h.value ?? ''}`)).join('\n')
  const parseHdr = (txt: string) => txt.split('\n').map((l) => l.trim()).filter(Boolean).map((l) => {
    if (l.startsWith('-')) return { op: 'del' as const, name: l.slice(1).trim() }
    const add = l.startsWith('+')
    const [n, ...v] = (add ? l.slice(1) : l).split(':')
    return { op: add ? 'add' as const : 'set' as const, name: n.trim(), value: v.join(':').trim() }
  })
  const [reqH, setReqH] = useState(hdr(o.req_headers))
  const [respH, setRespH] = useState(hdr(o.resp_headers))
  const [paths, setPaths] = useState(JSON.stringify(o.paths ?? [], null, 1))
  const [pathErr, setPathErr] = useState(false)
  return (
    <div className="mt-2 grid gap-3 rounded-[var(--radius-box)] border border-line p-3 sm:grid-cols-2">
      <div className="space-y-1.5">
        <h4 className="text-[12.5px] font-semibold">{t('sites.grp_basic')}</h4>
        <Switch checked={!o.no_https_redirect} onChange={(v) => set((x) => { x.options.no_https_redirect = !v })} label={t('sites.opt_https_redirect')} />
        <Switch checked={!!o.hsts} onChange={(v) => set((x) => { x.options.hsts = v })} label="HSTS" />
        <Switch checked={!!o.compress} onChange={(v) => set((x) => { x.options.compress = v })} label={t('sites.opt_compress')} />
        <Switch checked={!!o.cache_static} onChange={(v) => set((x) => { x.options.cache_static = v })} label={t('sites.opt_cache_static')} />
        <Switch checked={!!o.real_ip_cloudflare} onChange={(v) => set((x) => { x.options.real_ip_cloudflare = v })} label={t('sites.opt_real_ip')} />
        <Field label={t('sites.opt_www')}>
          <Select value={o.www ?? ''} onChange={(e) => set((x) => { x.options.www = e.target.value as '' })}>
            <option value="">{t('sites.www_none')}</option><option value="to_www">{t('sites.www_to_www')}</option><option value="to_apex">{t('sites.www_to_apex')}</option>
          </Select>
        </Field>
      </div>
      <div className="space-y-1.5 sm:col-span-2">
        <h4 className="text-[12.5px] font-semibold">WAF</h4>
        {bx.data && !bx.data.waf.installed && !o.waf ? <NeedsExtension id="waf" /> : <div className="grid gap-2 sm:grid-cols-3">
          <Field label={t('sites.waf_mode')} hint={t('sites.waf_hint')}>
            <Select value={o.waf?.mode ?? ''} onChange={(e) => set((x) => { x.options.waf = e.target.value ? { ...(x.options.waf ?? {}), mode: e.target.value as 'block' } : null })}>
              <option value="">{t('sites.waf_off')}</option><option value="detect">{t('sites.waf_detect')}</option><option value="block">{t('sites.waf_block')}</option>
            </Select>
          </Field>
          {o.waf && <>
            <Field label={t('sites.waf_paranoia')}>
              <Select value={String(o.waf.paranoia ?? 1)} onChange={(e) => set((x) => { x.options.waf = { ...x.options.waf!, paranoia: Number(e.target.value) } })}>
                {[1, 2, 3, 4].map((n) => <option key={n} value={n}>{t('sites.waf_pl', { n })}</option>)}
              </Select>
            </Field>
            <Field label={t('sites.waf_exclude_rules')}><Input className="num" defaultValue={(o.waf.exclude_rules ?? []).join(' ')} placeholder="942100 941100"
              onBlur={(e) => set((x) => { x.options.waf = { ...x.options.waf!, exclude_rules: lines(e.target.value).map(Number).filter((n) => n > 0) } })} /></Field>
            <Field label={t('sites.waf_exclude_paths')}><Input className="num" defaultValue={(o.waf.exclude_paths ?? []).join(' ')} placeholder="/api/upload"
              onBlur={(e) => set((x) => { x.options.waf = { ...x.options.waf!, exclude_paths: lines(e.target.value) } })} /></Field>
          </>}
        </div>}
      </div>
      <div className="space-y-1.5">
        <h4 className="text-[12.5px] font-semibold">{t('sites.grp_access')}</h4>
        <Field label={t('sites.opt_allow_ips')} hint={t('sites.ips_hint')}><Input defaultValue={list(o.allow_ips)} onBlur={(e) => set((x) => { x.options.allow_ips = lines(e.target.value) })} /></Field>
        <Field label={t('sites.opt_deny_ips')}><Input defaultValue={list(o.deny_ips)} onBlur={(e) => set((x) => { x.options.deny_ips = lines(e.target.value) })} /></Field>
        <Field label={t('sites.opt_rate_limit')} hint={t('sites.rate_limit_hint')}>
          <div className="flex items-center gap-2 text-[12.5px]">
            <Input type="number" min={0} className="w-24" defaultValue={o.rate_limit?.requests ?? ''} placeholder="0"
              onBlur={(e) => set((x) => { const n = Number(e.target.value) || 0; x.options.rate_limit = n > 0 ? { requests: n, window: x.options.rate_limit?.window || 60 } : null })} />
            <span>{t('sites.rl_per')}</span>
            <Select className="w-28" value={String(o.rate_limit?.window ?? 60)} onChange={(e) => set((x) => { if (x.options.rate_limit) x.options.rate_limit = { ...x.options.rate_limit, window: Number(e.target.value) } })}>
              {[[1, 'rl_1s'], [10, 'rl_10s'], [60, 'rl_1m'], [3600, 'rl_1h']].map(([v, k]) => <option key={v} value={v}>{t('sites.' + k)}</option>)}
            </Select>
          </div>
        </Field>
        <Field label={t('sites.opt_cors')} hint={t('sites.cors_hint')}><Input defaultValue={list(o.cors?.origins)} onBlur={(e) => set((x) => { const v = lines(e.target.value); x.options.cors = v.length ? { origins: v } : null })} /></Field>
        <Field label={t('sites.opt_timeouts')}>
          <div className="flex gap-2">
            <Input type="number" min={0} defaultValue={o.timeouts?.dial ?? ''} placeholder={t('sites.dial_s')} onBlur={(e) => set((x) => { x.options.timeouts = { ...x.options.timeouts, dial: Number(e.target.value) || 0 } })} />
            <Input type="number" min={0} defaultValue={o.timeouts?.read ?? ''} placeholder={t('sites.read_s')} onBlur={(e) => set((x) => { x.options.timeouts = { ...x.options.timeouts, read: Number(e.target.value) || 0 } })} />
          </div>
        </Field>
        <Field label={t('sites.opt_log_days')}><Input type="number" min={1} max={365} defaultValue={o.log_days ?? 14} onBlur={(e) => set((x) => { x.options.log_days = Number(e.target.value) || 14 })} /></Field>
      </div>
      <div className="space-y-1.5 sm:col-span-2">
        <h4 className="text-[12.5px] font-semibold">{t('sites.grp_headers')}</h4>
        <p className="text-[12px] text-mute">{t('sites.headers_hint')}</p>
        <div className="grid gap-2 sm:grid-cols-2">
          <Field label={t('sites.req_headers')}><textarea className="num h-20 w-full rounded-[var(--radius-box)] border border-line bg-bg p-2 text-[12px]" value={reqH} onChange={(e) => setReqH(e.target.value)} onBlur={() => set((x) => { x.options.req_headers = parseHdr(reqH) })} /></Field>
          <Field label={t('sites.resp_headers')}><textarea className="num h-20 w-full rounded-[var(--radius-box)] border border-line bg-bg p-2 text-[12px]" value={respH} onChange={(e) => setRespH(e.target.value)} onBlur={() => set((x) => { x.options.resp_headers = parseHdr(respH) })} /></Field>
        </div>
        <Field label={t('sites.path_rules')} hint={t('sites.path_rules_hint')}>
          <textarea className={cx('num h-24 w-full rounded-[var(--radius-box)] border bg-bg p-2 text-[12px]', pathErr ? 'border-bad' : 'border-line')} value={paths}
            onChange={(e) => setPaths(e.target.value)}
            onBlur={() => { try { const v = JSON.parse(paths || '[]'); setPathErr(false); set((x) => { x.options.paths = v }) } catch { setPathErr(true) } }} />
        </Field>
        {(o.basic_auth?.length ?? 0) > 0 && <p className="text-[12px] text-mute">{t('sites.basic_auth_set', { n: o.basic_auth!.length })} <Pill>bcrypt</Pill></p>}
      </div>
    </div>
  )
}

interface PhpRuntime { version: string; installed: boolean; running: boolean }

// The PHP part of a new site: which runtime, and what to put in it.
function PhpTarget({ php, native, rootSub, onRootSub, onPhp, app, onApp, db, onDb, withDb, onWithDb, editing }: { php?: string; native: boolean; rootSub: string; onRootSub: (v: string) => void; onPhp: (v: string, native: boolean) => void; app: string; onApp: (a: 'blank' | 'wordpress' | 'typecho' | 'discuz') => void; db: number; onDb: (n: number) => void; withDb: boolean; onWithDb: (v: boolean) => void; editing: boolean }) {
  const t = useT()
  const { host } = useHost()
  const rts = useApi<{ items: PhpRuntime[] }>(`/api/v1/hosts/${host}/php`, [host])
  const nrts = useApi<{ items: { version: string; installed: boolean }[] }>(`/api/v1/hosts/${host}/php/native`, [host])
  const nativeVers = (nrts.data?.items ?? []).filter((r) => r.installed).map((r) => r.version)
  const dbs = useApi<{ items: { id: number; name: string; engine: string }[] }>(`/api/v1/hosts/${host}/databases`, [host])
  const installed = (rts.data?.items ?? []).filter((r) => r.installed)
  const [dbNew, setDbNew] = useState(false)
  const mysql = (dbs.data?.items ?? []).filter((d) => d.engine === 'mysql' || d.engine === 'mariadb')
  // a native runtime first (each site gets its own sandboxed PHP), else a container one
  useEffect(() => {
    if (php) return
    if (nativeVers[0]) onPhp(nativeVers[nativeVers.length - 1].replace('.', ''), true)
    else if (installed[0]) onPhp(installed[0].version.replace('.', ''), false)
  }, [installed.length, nativeVers.length]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (!db && mysql[0]) onDb(mysql[0].id) }, [mysql.length]) // eslint-disable-line react-hooks/exhaustive-deps
  if (rts.data && nrts.data && installed.length === 0 && nativeVers.length === 0) return <p className="text-[12.5px] text-warn">{t('php.none_installed')}</p>
  return (
    <div className="space-y-2">
      <div className="flex items-center gap-2 text-[13px]">
        <span className="text-mute">{t('php.version')}</span>
        <Select value={(native ? 'n' : '') + (php ?? '')} onChange={(e) => onPhp(e.target.value.replace(/^n/, ''), e.target.value.startsWith('n'))} aria-label={t('php.version')}>
          {[...nativeVers].reverse().map((v) => <option key={'n' + v} value={'n' + v.replace('.', '')}>PHP {v} · {t('phps.native')}</option>)}
          {installed.map((r) => <option key={r.version} value={r.version.replace('.', '')}>PHP {r.version} · {t('phps.container')}</option>)}
        </Select>
      </div>
      {native && <div className="flex items-center gap-2 text-[13px]"><span className="text-mute">{t('phps.root_sub')}</span>
        <Input className="num h-8 w-40" value={rootSub} placeholder={t('phps.root_sub_ph')} onChange={(e) => onRootSub(e.target.value.trim())} aria-label={t('phps.root_sub')} /></div>}
      <p className="text-[12px] text-mute">{native ? t('phps.native_pick_hint') : t('phps.container_pick_hint')}</p>
      {!editing && <>
        <Segmented value={app as 'blank' | 'wordpress' | 'typecho' | 'discuz'} onChange={onApp} options={[{ value: 'blank', label: t('php.app_blank') }, { value: 'wordpress', label: 'WordPress' }, { value: 'typecho', label: 'Typecho' }, { value: 'discuz', label: 'Discuz!' }]} />
        <p className="text-[12px] text-mute">{t('php.hint_' + app)}</p>
        {app === 'blank' && <div className="flex flex-wrap items-center gap-2 text-[13px]"><span className="text-mute">{t('sites.db_q')}</span>
          <Segmented value={withDb ? 'new' : 'none'} onChange={(v) => onWithDb(v === 'new')} options={[{ value: 'none', label: t('sites.db_none') }, { value: 'new', label: t('sites.db_new') }]} /></div>}
        {(app !== 'blank' || withDb) && (mysql.length === 0 ? <div className="flex flex-wrap items-center gap-2 text-[12.5px] text-warn">{t('php.need_db')}
          <Button size="sm" onClick={() => setDbNew(true)}>{t('php.install_db')}</Button>
          {dbNew && <NativeInstallDialog onClose={() => { setDbNew(false); void dbs.reload() }} />}</div> :
          <div className="flex items-center gap-2 text-[13px]"><span className="text-mute">{t('php.db')}</span>
            <Select value={String(db)} onChange={(e) => onDb(Number(e.target.value))}>{mysql.map((d) => <option key={d.id} value={d.id}>{d.name}</option>)}</Select></div>)}
        {(app !== 'blank' || withDb) && mysql.length > 0 && <p className="text-[12px] text-mute">{t('sites.db_where')}</p>}
      </>}
    </div>
  )
}
