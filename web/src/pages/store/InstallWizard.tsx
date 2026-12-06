import { ArchiveRestore, BadgeCheck, Check, FolderOpen, Globe, ShieldAlert, ShieldCheck, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { TagInput } from '@/components/ui/TagInput'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Segmented, Select } from '@/components/ui/Field'
import { AccessPicker } from '@/components/access/AccessPicker'
import type { AccessChoice } from '@/components/access/access'
import { FolderPicker } from '@/components/pick/FolderPicker'
import { InlineCreate } from '@/components/inline/InlineCreate'
import { TargetDialog } from '../backup/BackupPage'
import { get, post } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useLocale, useT } from '@/lib/i18n'
import { FOLDER_ORDER, tx, type Grant, type Manifest } from './native'

// InstallWizard: like installing software on Windows — what it is (version, where it comes
// from), what it may touch, where to open it, whether to back it up, then one confirmation.

const STEPS = ['about', 'perms', 'address', 'backup', 'confirm'] as const

interface Targets { targets: { id: number; name: string; where: string }[] }

export function InstallWizard({ app, host, root, onClose, onDone }: { app: Manifest; host: string; root: string; onClose: () => void; onDone: (id: string) => void }) {
  const t = useT()
  const [locale] = useLocale()
  const run = useChange()
  const [step, setStep] = useState(0)
  const [port, setPort] = useState(String(app.port.default))
  const [grants, setGrants] = useState<Grant[]>((app.grants ?? []).filter((g) => g.required).map((g) => ({ key: g.key, path: '', write: g.write })))
  // where to open it: not yet, a local name (the router answers it), or a public domain
  const localHost = /\.(lan|local|home\.arpa|internal)$/.test(location.hostname) ? location.hostname : 'server.lan'
  const [addrMode, setAddrMode] = useState<'none' | 'local' | 'public'>('local')
  const [localName, setLocalName] = useState(app.id.split('-')[0] + '.' + localHost)
  const [publicName, setPublicName] = useState('')
  const [access, setAccess] = useState<AccessChoice | null>(null)
  const domain = addrMode === 'local' ? localName : addrMode === 'public' ? publicName : ''
  const [results, setResults] = useState<{ key: string; label: string; ok?: boolean; error?: string }[] | null>(null)
  // who may reach it once it has an address (the app's protection preset)
  const secPreset = app.security?.preset ?? ''
  const home = useApi<{ home_country: string }>(secPreset ? '/api/v1/security/presets' : null)
  const [countries, setCountries] = useState<string[] | null>(null)
  const [ips, setIps] = useState<string[]>([])
  const [cDraft, setCDraft] = useState('')
  const [iDraft, setIDraft] = useState('')
  const where = countries ?? (home.data?.home_country ? [home.data.home_country] : [])
  const critical = app.importance === 'critical'
  const [backup, setBackup] = useState(critical)
  const [parts, setParts] = useState<Record<string, boolean>>(() => Object.fromEntries(FOLDER_ORDER.filter((f) => app.folders[f]).map((f) => [f, app.folders[f].backup !== 'never' && (critical || app.folders[f].backup === 'required')])))
  const backups = useApi<Targets>(backup ? '/api/v1/backups' : null, [backup])
  const [target, setTarget] = useState('')
  const [warnNoBackup, setWarnNoBackup] = useState(false)
  const dir = root + '/' + app.id
  const portN = Number(port)
  const portOk = Number.isInteger(portN) && portN > 0 && portN < 65536
  const grantsOk = grants.every((g) => g.path.startsWith('/'))
  const targetId = Number(target || backups.data?.targets[0]?.id || 0)
  const id = STEPS[step]
  const can = id === 'perms' ? portOk && grantsOk : id === 'backup' ? !backup || targetId > 0 : true

  const next = () => {
    if (id === 'backup' && critical && !backup && !warnNoBackup) { setWarnNoBackup(true); return }
    setStep(step + 1)
  }
  // one follow-up change, waited for, so a failure is shown instead of lost
  const waitChange = async (kind: string, params: unknown): Promise<string | undefined> => {
    try {
      let c = await post<{ id: string; status: string; error?: { message?: string } }>(`/api/v1/hosts/${host}/changes/${kind}`, params)
      for (let i = 0; i < 120 && c.status !== 'done' && c.status !== 'failed'; i++) {
        await new Promise((r) => setTimeout(r, 500))
        c = await get(`/api/v1/changes/${c.id}`)
      }
      return c.status === 'done' ? undefined : c.error?.message || t('nstore.step_failed')
    } catch (e) { return (e as Error).message }
  }
  const followUps = () => {
    const name = domain.trim().toLowerCase()
    const list: { key: string; label: string; run: () => Promise<string | undefined> }[] = []
    if (name) {
      const tls = addrMode === 'local' || access?.mode === 'tunnel' ? 'internal' : 'auto'
      list.push({ key: 'site', label: t('nstore.fu_site', { name }), run: () => waitChange('site.create', { domains: [name], target: { type: 'address', upstreams: ['127.0.0.1:' + portN] }, tls: { mode: tls }, options: { hsts: true, compress: true }, access: addrMode === 'local' ? { mode: 'lan' } : access ?? undefined }) })
      list.push({ key: 'url', label: t('nstore.fu_url'), run: () => waitChange('napp.set', { id: app.id, url: 'https://' + name }) })
      if (secPreset && (where.length || ips.length)) list.push({ key: 'sec', label: t('nstore.fu_sec'), run: async () => {
        const sites = await get<{ items: { id: number; domains: string[] }[] }>(`/api/v1/hosts/${host}/sites`).catch(() => null)
        const site = sites?.items.find((x) => x.domains.includes(name))
        return site ? waitChange('sec.preset.apply', { object: 'site:' + site.id, preset: secPreset, countries: where, ips, confirm_self: true }) : t('nstore.fu_no_site')
      } })
    }
    if (backup && targetId) {
      const sources = FOLDER_ORDER.filter((f) => parts[f]).map((f) => ({ type: 'path', ref: dir + '/' + f }))
      if (sources.length) list.push({ key: 'backup', label: t('nstore.fu_backup'), run: () => waitChange('backup.job.set', { name: app.name, target: targetId, sources, cron: '0 3 * * *', keep: { daily: 7, weekly: 4, monthly: 6 }, enabled: true }) })
    }
    return list
  }
  const runFollowUps = async (only?: string) => {
    const list = followUps().filter((f) => !only || f.key === only)
    setResults((r) => r ?? list.map((f) => ({ key: f.key, label: f.label })))
    let failed = false
    for (const f of list) {
      setResults((r) => r!.map((x) => (x.key === f.key ? { ...x, ok: undefined, error: undefined } : x)))
      const error = await f.run()
      failed ||= !!error
      setResults((r) => r!.map((x) => (x.key === f.key ? { ...x, ok: !error, error } : x)))
    }
    // all done: straight on to the app; something failed: stay and say what
    if (!failed && !only) setTimeout(() => onDone(app.id), 800)
  }
  const install = () => run('napp.install', { id: app.id, port: portN, grants }, {
    host,
    onDone: async () => {
      // what the wizard was asked for besides the app itself: each its own change, already confirmed here
      if (followUps().length === 0) { onDone(app.id); return }
      await runFollowUps()
    },
  })
  const allOk = results !== null && results.every((r) => r.ok)
  const busy = results !== null && results.some((r) => r.ok === undefined && !r.error)

  const row = (icon: React.ReactNode, text: React.ReactNode, sub?: React.ReactNode) => (
    <li className="flex gap-2.5 border-t border-line py-2 first:border-t-0">{icon}<span className="min-w-0"><span className="block">{text}</span>{sub && <span className="num block break-all text-[12px] text-mute">{sub}</span>}</span></li>
  )
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('nstore.install_title', { name: app.name })}
      footer={<>
        {step > 0 && <Button onClick={() => { setStep(step - 1); setWarnNoBackup(false) }}>{t('common.back')}</Button>}
        <Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        {results ? <Button variant="primary" disabled={busy} onClick={() => onDone(app.id)}>{allOk ? t('nstore.finish') : t('nstore.finish_anyway')}</Button>
          : id === 'confirm' ? <Button variant="primary" onClick={install} data-testid="napp-install">{t('nstore.install')}</Button>
          : <Button variant="primary" disabled={!can} onClick={next}>{warnNoBackup ? t('nstore.skip_backup_anyway') : t('common.next')}</Button>}
      </>}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-install-wizard={app.id}>
        <ol className="flex flex-wrap gap-1.5 text-[12px]">
          {STEPS.map((s, i) => <li key={s} className={cx('flex items-center gap-1 rounded-full border px-2.5 py-0.5', i <= step ? 'border-acc text-acc' : 'border-line text-mute')}>{i < step ? <Check className="size-3" /> : `${i + 1}.`} {t('nstore.step_' + s)}</li>)}
        </ol>

        {id === 'about' && <div className="space-y-2">
          <p className="text-[14px] font-semibold">{app.name} <span className="num font-normal text-mute">{app.version}</span></p>
          <p>{tx(app.summary, locale)}</p>
          <ul>
            {row(<BadgeCheck className={cx('mt-0.5 size-4 shrink-0', app.third_party ? 'text-warn' : 'text-acc')} />, app.third_party ? t('nstore.third_party') : t('nstore.official'), app.origin)}
            {row(<ShieldCheck className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.sha_pinned'), t('nstore.sha_pinned_d'))}
            {row(<FolderOpen className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.size', { size: app.size_mb, mem: app.memory_mb }), t('nstore.license', { license: app.license }))}
          </ul>
          {app.docker && <p className="text-[12px] text-mute">{t('nstore.also_docker')}</p>}
        </div>}

        {id === 'perms' && <div className="space-y-3">
          <p>{t('nstore.perms_intro')}</p>
          <ul>
            {row(<ShieldCheck className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.p_user', { user: 'app-' + app.id }))}
            {row(<FolderOpen className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.p_own'), dir + '/{data,config,cache,logs}')}
            {row(<ShieldCheck className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.p_system'))}
            {row(<Globe className="mt-0.5 size-4 shrink-0 text-acc" />, app.lan ? t('nstore.p_lan') : t('nstore.p_port'))}
            {(app.packages?.dnf?.length || app.packages?.apt?.length) ? row(<ShieldCheck className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.p_packages'), [...(app.packages?.dnf ?? []), ...(app.packages?.apt ?? [])].join(', ')) : null}
          </ul>
          <Field label={t('nstore.port')} hint={t('nstore.port_hint')}><Input className="num w-28" value={port} onChange={(e) => setPort(e.target.value.replace(/\D/g, ''))} /></Field>
          {(app.grants ?? []).map((g) => (
            <Field key={g.key} label={tx(g.name, locale)} hint={tx(g.note, locale) || (g.write ? t('nstore.grant_rw') : t('nstore.grant_ro'))}>
              {grants.filter((x) => x.key === g.key).map((x, i) => (
                <div key={i} className="mb-1.5 flex gap-1.5">
                  <FolderPicker host={host} value={x.path} onChange={(v) => setGrants(grants.map((y) => (y === x ? { ...y, path: v } : y)))} />
                  <Button size="sm" variant="ghost" onClick={() => setGrants(grants.filter((y) => y !== x))}><Trash2 className="size-3.5" /></Button>
                </div>
              ))}
              {(g.multiple || !grants.some((x) => x.key === g.key)) && <Button size="sm" onClick={() => setGrants([...grants, { key: g.key, path: '', write: g.write }])}>{t('nstore.add_folder')}</Button>}
            </Field>
          ))}
          <p className="text-[12px] text-mute">{t('nstore.same_path')}</p>
        </div>}

        {id === 'address' && <div className="space-y-2">
          <p>{t('nstore.address_intro')}</p>
          <Segmented value={addrMode} onChange={setAddrMode} options={[{ value: 'local', label: t('nstore.addr_local') }, { value: 'public', label: t('nstore.addr_public') }, { value: 'none', label: t('nstore.addr_none') }]} />
          {addrMode === 'local' && <Field label={t('nstore.local_name')} hint={t('nstore.local_name_hint')}><Input className="num" value={localName} onChange={(e) => setLocalName(e.target.value.trim().toLowerCase())} /></Field>}
          {addrMode === 'public' && <>
            <Field label={t('nstore.domain')} hint={t('nstore.public_hint')}><Input className="num" placeholder={app.id.split('-')[0] + '.example.com'} value={publicName} onChange={(e) => setPublicName(e.target.value.trim().toLowerCase())} /></Field>
            {publicName.includes('.') && <AccessPicker host={host} names={[publicName]} value={access} onChange={setAccess} />}
          </>}
          {addrMode === 'none' && <p className="text-[12.5px] text-mute">{t('nstore.addr_none_d', { port })}</p>}
          {app.needs_https && !domain.trim() && <Notice tone="warn">{t('nstore.needs_https')}</Notice>}
          {secPreset && domain.trim() && (
            <div className="space-y-2 rounded-xl bg-soft p-3" data-install-security>
              <b className="text-[13px]">{t('nstore.sec_title', { preset: t('secu.preset_' + secPreset) })}</b>
              <p className="text-[12.5px] text-mute">{t('secu.presetd_' + secPreset)}</p>
              <Field label={t('secu.countries_allowed')} hint={t('secu.countries_hint')}><TagInput value={where} onChange={(v) => setCountries(v.map((x) => x.toUpperCase()))} draft={cDraft} onDraft={setCDraft} placeholder="CN / NZ" ariaLabel={t('secu.countries_allowed')} /></Field>
              <Field label={t('secu.ips_allowed')}><TagInput value={ips} onChange={setIps} draft={iDraft} onDraft={setIDraft} placeholder="203.0.113.7" ariaLabel={t('secu.ips_allowed')} /></Field>
              {where.length === 0 && ips.length === 0 && <Notice tone="warn">{t('nstore.sec_none')}</Notice>}
            </div>
          )}
          <p className="text-[12px] text-mute">{t('nstore.address_later')}</p>
        </div>}

        {id === 'backup' && <div className="space-y-2.5">
          {critical
            ? <Notice tone="warn"><span className="inline-flex items-start gap-1.5"><ShieldAlert className="mt-0.5 size-4 shrink-0 text-warn" /><span><b>{t('nstore.critical_title', { name: app.name })}</b><br />{t('nstore.critical_d')}</span></span></Notice>
            : <p>{t('nstore.backup_ask')}</p>}
          <label className="flex items-center gap-2 font-semibold"><input type="checkbox" checked={backup} onChange={(e) => { setBackup(e.target.checked); setWarnNoBackup(false) }} /><ArchiveRestore className="size-4 text-acc" />{t('nstore.backup_yes')}</label>
          {backup && <div className="space-y-2 pl-6">
            {FOLDER_ORDER.filter((f) => app.folders[f]).map((f) => (
              <label key={f} className="flex items-start gap-2">
                <input type="checkbox" className="mt-0.5" checked={!!parts[f]} disabled={app.folders[f].backup === 'never'} onChange={(e) => setParts({ ...parts, [f]: e.target.checked })} />
                <span><span className="font-semibold">{t('nstore.folder_' + f)}</span> <Pill tone={app.folders[f].backup === 'required' ? 'warn' : undefined}>{t('nstore.b_' + app.folders[f].backup)}</Pill>
                  {app.folders[f].note && <span className="block text-[12px] text-mute">{tx(app.folders[f].note, locale)}</span>}</span>
              </label>
            ))}
            {backups.data && (backups.data.targets.length
              ? <Field label={t('nstore.backup_target')} hint={t('nstore.backup_when')}><Select value={String(targetId)} onChange={(e) => setTarget(e.target.value)}>{backups.data.targets.map((x) => <option key={x.id} value={x.id}>{x.name} · {x.where}</option>)}</Select></Field>
              : <div className="space-y-1.5"><Notice tone="warn">{t('nstore.no_target')}</Notice>
                <InlineCreate label={t('nstore.add_target')} onCreated={() => void backups.reload()}>{(done) => <TargetDialog onClose={() => done()} onDone={() => done()} />}</InlineCreate></div>)}
          </div>}
          {warnNoBackup && <Notice tone="bad">{t('nstore.no_backup_warn')}</Notice>}
        </div>}

        {results && <div className="space-y-1.5" data-install-results>
          <p className="font-semibold">{t('nstore.after_install')}</p>
          <ul className="space-y-1 text-[12.5px]">{results.map((r) => (
            <li key={r.key} className="flex flex-wrap items-center gap-2">
              {r.ok ? <Check className="size-3.5 text-ok" /> : r.error ? <ShieldAlert className="size-3.5 text-bad" /> : <span className="size-3.5 animate-pulse rounded-full bg-line" />}
              <span>{r.label}</span>
              {r.error && <><span className="text-bad">{r.error}</span><Button size="sm" onClick={() => void runFollowUps(r.key)}>{t('nstore.retry_step')}</Button></>}
            </li>))}</ul>
        </div>}
        {id === 'confirm' && !results && <div className="space-y-2">
          <p>{t('nstore.confirm_intro')}</p>
          <ul>
            {row(<BadgeCheck className="mt-0.5 size-4 shrink-0 text-acc" />, `${app.name} ${app.version}`, app.origin)}
            {row(<FolderOpen className="mt-0.5 size-4 shrink-0 text-acc" />, t('nstore.c_where'), dir)}
            {row(<Globe className="mt-0.5 size-4 shrink-0 text-acc" />, domain.trim() ? 'https://' + domain.trim().toLowerCase() : t('nstore.c_no_address'), '127.0.0.1:' + port)}
            {grants.map((g) => row(<FolderOpen key={g.path} className="mt-0.5 size-4 shrink-0 text-acc" />, g.write ? t('nstore.c_rw') : t('nstore.c_ro'), g.path))}
            {row(<ArchiveRestore className="mt-0.5 size-4 shrink-0 text-acc" />, backup ? t('nstore.c_backup', { parts: FOLDER_ORDER.filter((f) => parts[f]).map((f) => t('nstore.folder_' + f)).join(t('list.sep')) }) : t('nstore.c_no_backup'))}
          </ul>
        </div>}
      </div>
    </Dialog>
  )
}
