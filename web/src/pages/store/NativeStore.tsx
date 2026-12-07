import { ArchiveRestore, ArrowUpCircle, BadgeCheck, ChevronLeft, RefreshCw, Settings2, ExternalLink, Eye, FolderOpen, KeyRound, Lock, Play, RotateCcw, ShieldCheck, Square, Trash2, Upload } from 'lucide-react'
import { lazy, Suspense, useState } from 'react'

const ContainerApps = lazy(() => import('./StorePage'))
import { Link, useNavigate, useParams } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Switch, Textarea } from '@/components/ui/Field'
import { newer, TrustBadge } from '@/components/TrustBadge'
import { TabBar } from '@/components/ui/Tabs'
import { get, post } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { ago, bytes } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useLocale, useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { InstallWizard } from './InstallWizard'
import { JobDialog } from '../backup/BackupPage'
import { ObjectSecurity } from '../security/Rules'
import { FOLDER_ORDER, tx, type Installed, type Manifest, type StoreData } from './native'

// The store: our own native apps (sandboxed, folders at their real paths, port changeable at
// any time). Docker templates live under Docker → 模板.
// Routes: store, store/installed, store/app/:id
export default function NativeStore() {
  const t = useT()
  const [locale] = useLocale()
  const nav = useNavigate()
  const { host } = useHost()
  const rest = (useParams()['*'] ?? '').split('/')
  const tab = rest[0] === 'app' ? 'app' : rest[0]
  const d = useApi<StoreData>(`/api/v1/hosts/${host}/store-apps`, [host])
  const capps = useApi<{ items: unknown[] }>(`/api/v1/hosts/${host}/apps`, [host]) // container apps count as installed too
  useEvents(['change.done'], () => { void d.reload(); void capps.reload() })
  const [wizard, setWizard] = useState<Manifest | null>(null)
  if (!d.data) return d.error ? <Notice tone="bad">{d.error.message}</Notice> : null
  const inst = (id: string) => d.data!.installed.find((x) => x.id === id)
  if (tab === 'app') {
    const m = d.data.catalog.find((x) => x.id === rest[1])
    const i = inst(rest[1] ?? '')
    if (!m || !i) return <Notice>{t('nstore.not_installed')}</Notice>
    return <AppDetail app={m} inst={i} root={d.data.root} onBack={() => nav(hostPath(host, 'store/installed'))} reload={() => void d.reload()} />
  }
  const list = tab === 'installed' ? d.data.catalog.filter((m) => inst(m.id)) : d.data.catalog
  const nContainer = capps.data?.items.length ?? 0
  const tabs = (
    <TabBar label={t('nav.store')} value={tab ?? ''} items={['', 'containers', 'installed'].map((x) => ({ value: x, label: t('nstore.tab_' + (x || 'browse')) + (x === 'installed' ? ` (${d.data!.installed.length + nContainer})` : ''), to: hostPath(host, 'store' + (x ? '/' + x : '')) }))} />
  )
  // the container-based apps are part of the store too, under their own tab
  if (tab === 'containers') return <div className="space-y-3">{tabs}<p className="text-[12.5px] text-mute">{t('nstore.containers_intro')}</p><Suspense fallback={null}><ContainerApps base="store/containers" sub={rest[1] ?? ''} /></Suspense></div>
  return (
    <div className="space-y-3">
      {tabs}
      <p className="text-[12.5px] text-mute">{t('nstore.intro')} <Link className="text-acc hover:underline" to={hostPath(host, 'store/containers')}>{t('nstore.docker_link')}</Link></p>
      <CatalogStatus onChecked={() => void d.reload()} />
      {tab === 'installed' && nContainer > 0 && <Link className="block text-[13px] text-acc hover:underline" to={hostPath(host, 'store/containers/installed')}>{t('nstore.containers_installed', { n: nContainer })}</Link>}
      {list.length === 0 && !(tab === 'installed' && nContainer > 0) && <Notice>{t('nstore.none_installed')}</Notice>}
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
        {list.map((m) => {
          const i = inst(m.id)
          return (
            <div key={m.id} className="flex flex-col rounded-[var(--radius-box)] border border-line bg-card p-3.5" data-store-app={m.id}>
              <div className="flex items-center gap-2">
                <span className="text-[14px] font-semibold">{m.name}</span><span className="num text-[12px] text-mute">{m.version}</span>
                {m.importance === 'critical' && <Pill tone="warn"><Lock className="mr-0.5 inline size-3" />{t('nstore.critical_tag')}</Pill>}
                {i && <Pill tone={i.active === 'active' ? 'ok' : 'bad'}>{t('nstore.st_' + (i.active === 'active' ? 'running' : 'stopped'))}</Pill>}
                {i && newer(m.version, i.version) && <Pill tone="acc" data-update-available>{t('nstore.update_to', { v: m.version })}</Pill>}
              </div>
              {m.third_party && <TrustBadge trust={m.trust ?? { level: 'unsigned' }} className="mt-0.5" />}
              <p className="mt-1 flex-1 text-[12.5px] text-mute">{tx(m.summary, locale)}</p>
              <p className="mt-2 flex items-center gap-1 text-[11.5px] text-mute">{!m.third_party && <ShieldCheck className="size-3.5 text-acc" />}{t(m.third_party ? 'nstore.card_meta_third' : 'nstore.card_meta', { size: m.size_mb, mem: m.memory_mb })}</p>
              <div className="mt-2.5 flex gap-2">
                {i ? <Button size="sm" variant="primary" onClick={() => nav(hostPath(host, 'store/app/' + m.id))}>{t('nstore.manage')}</Button>
                  : <Button size="sm" variant="primary" onClick={() => setWizard(m)}>{t('nstore.install')}</Button>}
                <a href={m.homepage} target="_blank" rel="noreferrer"><Button size="sm" variant="ghost"><ExternalLink className="size-3.5" />{t('nstore.homepage')}</Button></a>
              </div>
            </div>
          )
        })}
        {tab !== 'installed' && (d.data.pointers ?? []).map((p) => (
          <div key={p.id} className="flex flex-col rounded-[var(--radius-box)] border border-dashed border-line bg-card p-3.5" data-store-pointer={p.id}>
            <div className="flex items-center gap-2"><span className="text-[14px] font-semibold">{p.name}</span><Pill>{t('nstore.container_version')}</Pill></div>
            <p className="mt-1 text-[12.5px] text-mute">{tx(p.summary, locale)}</p>
            <p className="mt-2 flex-1 text-[12px] text-mute">{tx(p.why, locale)}</p>
            <div className="mt-2.5"><Link to={hostPath(host, 'store/containers')}><Button size="sm" variant="primary">{t('nstore.install_container')}</Button></Link></div>
          </div>
        ))}
      </div>
      {wizard && <InstallWizard app={wizard} host={host} root={d.data.root} onClose={() => setWizard(null)} onDone={(id) => { setWizard(null); void d.reload(); nav(hostPath(host, 'store/app/' + id)) }} />}
    </div>
  )
}

function AppDetail({ app, inst, root, onBack, reload }: { app: Manifest; inst: Installed; root: string; onBack: () => void; reload: () => void }) {
  const t = useT()
  const [locale] = useLocale()
  const run = useChange()
  const { host } = useHost()
  const [portEdit, setPortEdit] = useState<string | null>(null)
  const [addr, setAddr] = useState<string | null>(null)
  const [grantPath, setGrantPath] = useState('')
  const [grantWrite, setGrantWrite] = useState(false)
  const [secret, setSecret] = useState<Record<string, string>>({})
  const [removing, setRemoving] = useState(false)
  const dir = root + '/' + app.id
  const running = inst.active === 'active'
  const set = (p: Record<string, unknown>) => run('napp.set', { id: app.id, ...p }, { host, onDone: reload })
  const reveal = async (k: string) => { const r = await get<{ value: string }>(`/api/v1/hosts/${host}/store-apps/${app.id}/secret/${k}`); setSecret({ ...secret, [k]: r.value }) }
  const base = inst.url || ''
  return (
    <div className="space-y-3" data-app-detail={app.id}>
      <button type="button" className="inline-flex items-center gap-1 text-[12.5px] text-mute hover:text-ink" onClick={onBack}><ChevronLeft className="size-3.5" />{t('nstore.tab_installed')}</button>
      {inst.url && <ObjectSecurity app={app.id} name={app.name} />}
      <Box title={<span className="flex items-center gap-2">{app.name}<span className="num text-[12px] font-normal text-mute">{inst.version}</span><Pill tone={running ? 'ok' : 'bad'}>{t('nstore.st_' + (running ? 'running' : 'stopped'))}</Pill></span>}
        right={<div className="flex gap-1.5">
          {running ? <Button size="sm" onClick={() => run('napp.power', { id: app.id, action: 'stop' }, { host, onDone: reload })}><Square className="size-3.5" />{t('nstore.stop')}</Button>
            : <Button size="sm" onClick={() => run('napp.power', { id: app.id, action: 'start' }, { host, onDone: reload })}><Play className="size-3.5" />{t('nstore.start')}</Button>}
          {newer(app.version, inst.version) && <Button size="sm" variant="primary" onClick={() => run('napp.upgrade', { id: app.id }, { host, onDone: reload })} data-upgrade><ArrowUpCircle className="size-3.5" />{t('nstore.update_to', { v: app.version })}</Button>}
          {inst.previous && <Button size="sm" onClick={() => run('napp.rollback', { id: app.id }, { host, onDone: reload })}><RotateCcw className="size-3.5" />{t('nstore.rollback', { v: inst.previous })}</Button>}
          <Button size="sm" variant="danger" onClick={() => setRemoving(true)}><Trash2 className="size-3.5" />{t('nstore.uninstall')}</Button>
        </div>}>
        <div className="space-y-3 px-4 py-3 text-[13px]">
          <p className="text-mute">{tx(app.summary, locale)}</p>
          <div className="flex flex-wrap gap-2">
            {(app.actions ?? []).map((a) => base
              ? <a key={a.id} href={base + a.path} target="_blank" rel="noreferrer"><Button size="sm" variant={a.id === 'open' ? 'primary' : 'default'}><ExternalLink className="size-3.5" />{t('nstore.act_' + a.id)}</Button></a>
              : null)}
            {!base && <Notice tone="warn">{t('nstore.no_address')}</Notice>}
          </div>
          <dl className="grid grid-cols-[7rem_1fr] gap-x-3 gap-y-2">
            <dt className="text-mute">{t('nstore.address')}</dt>
            <dd>{base ? <a className="num text-acc hover:underline" href={base} target="_blank" rel="noreferrer">{base}</a> : <span className="text-mute">—</span>}
              <Button size="sm" variant="ghost" className="ml-2" onClick={() => setAddr(base.replace(/^https:\/\//, ''))}>{t('nstore.change')}</Button></dd>
            <dt className="text-mute">{t('nstore.port')}</dt>
            <dd><span className="num">127.0.0.1:{inst.port}</span><Button size="sm" variant="ghost" className="ml-2" onClick={() => setPortEdit(String(inst.port))}>{t('nstore.change')}</Button></dd>
            <dt className="text-mute">{t('nstore.memory')}</dt>
            <dd className="num">{inst.mem_bytes ? bytes(inst.mem_bytes) : '—'}</dd>
            <dt className="text-mute">{t('nstore.source')}</dt>
            <dd className="text-[12.5px]">{app.origin}</dd>
          </dl>
          {(app.secrets ?? []).map((k) => (
            <div key={k} className="flex items-center gap-2 rounded-[var(--radius-box)] border border-line px-3 py-2">
              <KeyRound className="size-4 text-acc" /><span className="font-semibold">{t('nstore.secret_' + k.toLowerCase(), { key: k })}</span>
              {secret[k] ? <code className="num break-all text-[12px]">{secret[k]}</code> : <Button size="sm" variant="ghost" onClick={() => void reveal(k)}><Eye className="size-3.5" />{t('nstore.reveal')}</Button>}
            </div>
          ))}
        </div>
      </Box>

      <Box title={t('nstore.folders')}>
        <div className="divide-y divide-line text-[13px]">
          {FOLDER_ORDER.filter((f) => app.folders[f]).map((f) => (
            <div key={f} className="flex items-start gap-2.5 px-4 py-2.5">
              <FolderOpen className="mt-0.5 size-4 shrink-0 text-acc" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5"><b>{t('nstore.folder_' + f)}</b><Pill tone={app.folders[f].backup === 'required' ? 'warn' : undefined}>{t('nstore.b_' + app.folders[f].backup)}</Pill>
                  {f === 'data' && <span className="num text-[12px] text-mute">{bytes(inst.data_size)}</span>}</div>
                {app.folders[f].note && <div className="text-[12px] text-mute">{tx(app.folders[f].note, locale)}</div>}
                <div className="num text-[12px] text-mute">{dir}/{f}</div>
              </div>
            </div>
          ))}
          <div className="flex items-start gap-2.5 px-4 py-2.5"><Lock className="mt-0.5 size-4 shrink-0 text-mute" /><div><b>{t('nstore.folder_app')}</b><div className="text-[12px] text-mute">{t('nstore.folder_app_d')}</div><div className="num text-[12px] text-mute">{dir}/app</div></div></div>
        </div>
      </Box>

      <Box title={t('nstore.granted')}>
        <div className="space-y-2 px-4 py-3 text-[13px]">
          <p className="text-[12.5px] text-mute">{t('nstore.granted_d')}</p>
          {inst.grants.length === 0 && <p className="text-mute">{t('nstore.granted_none')}</p>}
          {inst.grants.map((g) => (
            <div key={g.path} className="flex items-center gap-2"><FolderOpen className="size-4 text-acc" /><span className="num">{g.path}</span><Pill>{g.write ? t('nstore.rw') : t('nstore.ro')}</Pill>
              <Button size="sm" variant="ghost" className="ml-auto" onClick={() => set({ grants: inst.grants.filter((x) => x.path !== g.path) })}>{t('nstore.revoke')}</Button></div>
          ))}
          <div className="flex flex-wrap items-center gap-2 pt-1">
            <Input className="num max-w-xs" placeholder="/data/…" value={grantPath} onChange={(e) => setGrantPath(e.target.value)} />
            <label className="flex items-center gap-1 text-[12.5px]"><input type="checkbox" checked={grantWrite} onChange={(e) => setGrantWrite(e.target.checked)} />{t('nstore.rw')}</label>
            <Button size="sm" disabled={!grantPath.startsWith('/')} onClick={() => { set({ grants: [...inst.grants, { key: 'extra', path: grantPath.trim(), write: grantWrite }] }); setGrantPath('') }}>{t('nstore.grant')}</Button>
          </div>
        </div>
      </Box>

      {app.import && <Box title={t('nstore.import')}>
        <div className="space-y-2 px-4 py-3 text-[13px]">
          <p>{app.import.where === 'browser' ? t('nstore.import_browser', { name: app.name }) : t('nstore.import_server')}</p>
          <ul className="list-disc pl-5 text-[12.5px] text-mute">{app.import.formats.map((f) => <li key={f}>{f}</li>)}</ul>
          {base && app.import.where === 'browser' && <a href={base + ((app.actions ?? []).find((a) => a.id === 'import')?.path ?? '/')} target="_blank" rel="noreferrer"><Button size="sm"><Upload className="size-3.5" />{t('nstore.import_open')}</Button></a>}
        </div>
      </Box>}

      <AppBackup app={app} dir={dir} />

      {portEdit !== null && <Dialog open onOpenChange={(o) => !o && setPortEdit(null)} title={t('nstore.port_title')}
        footer={<><Button className="ml-auto" onClick={() => setPortEdit(null)}>{t('common.cancel')}</Button><Button variant="primary" disabled={!(Number(portEdit) > 0 && Number(portEdit) < 65536)} onClick={() => { set({ port: Number(portEdit) }); setPortEdit(null) }}>{t('nstore.change')}</Button></>}>
        <div className="space-y-2 px-4 py-3 text-[13px]"><Field label={t('nstore.port')} hint={t('nstore.port_change_hint')}><Input className="num w-28" value={portEdit} onChange={(e) => setPortEdit(e.target.value.replace(/\D/g, ''))} /></Field></div>
      </Dialog>}
      {addr !== null && <Dialog open onOpenChange={(o) => !o && setAddr(null)} title={t('nstore.address_title')}
        footer={<><Button className="ml-auto" onClick={() => setAddr(null)}>{t('common.cancel')}</Button><Button variant="primary" onClick={() => { set({ url: addr.trim() ? 'https://' + addr.trim().toLowerCase() : '' }); setAddr(null) }}>{t('nstore.change')}</Button></>}>
        <div className="space-y-2 px-4 py-3 text-[13px]"><Field label={t('nstore.domain')} hint={t('nstore.address_note')}><Input className="num" value={addr} onChange={(e) => setAddr(e.target.value)} /></Field></div>
      </Dialog>}
      {removing && <UninstallWizard app={app} dir={dir} grants={inst.grants.map((g) => g.path)} onClose={() => setRemoving(false)} onDone={onBack} />}
    </div>
  )
}

// UninstallWizard: what goes, what stays, and what to do with the data
function UninstallWizard({ app, dir, grants, onClose, onDone }: { app: Manifest; dir: string; grants: string[]; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [mode, setMode] = useState<'keep' | 'delete'>('keep')
  const [typed, setTyped] = useState('')
  const ok = mode === 'keep' || typed.trim() === app.name
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('nstore.un_title', { name: app.name })}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="danger" disabled={!ok} onClick={() => run('napp.remove', { id: app.id, keep_data: mode === 'keep' }, { host, onDone: () => { onClose(); onDone() } })}>{t('nstore.uninstall')}</Button></>}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-uninstall-wizard>
        <div><b>{t('nstore.un_goes')}</b><p className="text-mute">{t('nstore.un_goes_d')}</p></div>
        {grants.length > 0 && <div><b>{t('nstore.un_grants')}</b><p className="num text-[12px] text-mute">{grants.join(t('list.sep'))}</p></div>}
        <div className="space-y-1.5">
          <b>{t('nstore.un_data')}</b>
          <label className="flex items-start gap-2"><input type="radio" className="mt-0.5" checked={mode === 'keep'} onChange={() => setMode('keep')} /><span>{t('nstore.un_keep')}<span className="num block text-[12px] text-mute">{dir}/data · {dir}/config</span></span></label>
          <label className="flex items-start gap-2"><input type="radio" className="mt-0.5" checked={mode === 'delete'} onChange={() => setMode('delete')} /><span className="text-bad">{t('nstore.un_delete')}</span></label>
          {mode === 'delete' && <div className="pl-6"><Notice tone="bad">{t(app.importance === 'critical' ? 'nstore.un_delete_critical' : 'nstore.un_delete_d', { name: app.name })}</Notice><Input className="mt-2" placeholder={app.name} value={typed} onChange={(e) => setTyped(e.target.value)} /></div>}
        </div>
      </div>
    </Dialog>
  )
}

interface BJob { id: number; name: string; sources: { type: string; ref: string }[]; last_run?: { status: string; finished?: number } }

// AppBackup: which of the app's folders are backed up, by what they hold, and a plan for it
function AppBackup({ app, dir }: { app: Manifest; dir: string }) {
  const t = useT()
  const b = useApi<{ targets: { id: number; name: string; kind: string; where: string }[]; jobs: BJob[] }>('/api/v1/backups')
  const [making, setMaking] = useState(false)
  const jobs = (b.data?.jobs ?? []).filter((j) => j.sources.some((s) => s.type === 'path' && (s.ref === dir || s.ref.startsWith(dir + '/'))))
  const covered = (f: string) => jobs.some((j) => j.sources.some((s) => s.ref === dir || s.ref === dir + '/' + f))
  const parts = FOLDER_ORDER.filter((f) => app.folders[f] && app.folders[f].backup !== 'never')
  return (
    <Box title={t('nstore.backup')} right={<Button size="sm" onClick={() => setMaking(true)} disabled={!b.data?.targets.length}><ArchiveRestore className="size-3.5" />{t('nstore.backup_make')}</Button>}>
      <div className="space-y-1.5 px-4 py-3 text-[13px]" data-app-backup>
        {parts.map((f) => (
          <div key={f} className="flex items-center gap-2">
            <span className={'size-2 rounded-full ' + (covered(f) ? 'bg-ok' : app.folders[f].backup === 'required' ? 'bg-bad' : 'bg-line')} />
            <b>{t('nstore.folder_' + f)}</b><span className="text-mute">{covered(f) ? t('nstore.backed_up_by', { jobs: jobs.filter((j) => j.sources.some((s) => s.ref === dir || s.ref === dir + '/' + f)).map((j) => j.name).join(t('list.sep')) }) : t('nstore.not_backed_up')}</span>
          </div>
        ))}
        {b.data && !b.data.targets.length && <p className="text-[12.5px] text-mute">{t('nstore.no_target')} <a className="text-acc underline" href="/local/backup">{t('nstore.add_target')}</a></p>}
      </div>
      {making && b.data && <JobDialog targets={b.data.targets as never} prefill={{ name: app.name, sources: parts.filter((f) => app.folders[f].backup !== 'never').map((f) => ({ type: 'path', ref: dir + '/' + f })) as never }} onClose={() => setMaking(false)} onDone={() => void b.reload()} />}
    </Box>
  )
}

// CatalogStatus: where newer versions come from and when Berth last looked.
function CatalogStatus({ onChecked }: { onChecked: () => void }) {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const run = useChange()
  const d = useApi<{ checked_at: number; serial: number; error: string; error_code?: string; hours: number; developer_mode: boolean; key: string }>('/api/v1/store-apps/catalog')
  const [busy, setBusy] = useState(false)
  const [settings, setSettings] = useState(false)
  const [err, setErr] = useState('')
  if (!d.data) return null
  const s = d.data
  const check = async () => {
    setBusy(true); setErr('')
    try { await post('/api/v1/store-apps/catalog/check', {}); onChecked() } catch (e) { setErr((e as Error).message) }
    setBusy(false); void d.reload()
  }
  return (
    <div className="flex flex-wrap items-center gap-2 rounded-[var(--radius-box)] bg-soft px-3 py-2 text-[12.5px]" data-catalog-status title={t('nstore.catalog_key', { fp: s.key })}>
      <BadgeCheck className="size-4 text-acc" />
      <span>{t('nstore.catalog_line', { h: s.hours })}</span>
      <span className="text-mute">{s.checked_at ? t('nstore.catalog_checked', { ago: ago(s.checked_at, t) }) : t('nstore.catalog_never')}{s.serial ? ' · ' + t('nstore.catalog_serial', { n: s.serial }) : ''}</span>
      {(err || s.error) && <span className={!err && s.error_code === 'store.catalog_none' ? 'text-mute' : 'text-bad'}>{err || s.error}</span>}
      <Button size="sm" variant="ghost" className="ml-auto" disabled={busy} onClick={() => void check()} data-catalog-check><RefreshCw className={busy ? 'size-3.5 animate-spin' : 'size-3.5'} />{t('nstore.check_now')}</Button>
      {can(user, 'settings.manage') && <Button size="sm" variant="ghost" onClick={() => setSettings(true)}><Settings2 className="size-3.5" />{t('nstore.settings')}</Button>}
      {settings && <StoreSettings dev={s.developer_mode} hours={s.hours} onClose={() => { setSettings(false); void d.reload(); onChecked() }} host={host} run={run} />}
    </div>
  )
}

function StoreSettings({ dev, hours, onClose, host, run }: { dev: boolean; hours: number; onClose: () => void; host: string; run: ReturnType<typeof useChange> }) {
  const t = useT()
  const [h, setH] = useState(hours)
  const [d, setD] = useState(dev)
  const [man, setMan] = useState('')
  const [sig, setSig] = useState('')
  const [cert, setCert] = useState('')
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('nstore.settings')}
      footer={<><Button onClick={onClose}>{t('common.close')}</Button>
        <Button variant="primary" disabled={h === hours && d === dev} onClick={() => run('store.settings.set', { developer_mode: d, catalog_hours: h }, { host, onDone: onClose })}>{t('common.save')}</Button></>}>
      <div className="space-y-4 px-4 py-3 text-[13px]">
        <Field label={t('nstore.catalog_hours')} hint={t('nstore.catalog_hours_hint')}><Input type="number" min={1} max={24} value={h} onChange={(e) => setH(+e.target.value)} /></Field>
        <div>
          <Switch checked={d} onChange={setD} label={t('nstore.dev_mode')} />
          <p className="mt-1 text-[12px] text-mute">{t('nstore.dev_mode_hint')}</p>
        </div>
        <div className="space-y-2 border-t border-line pt-3" data-add-third-party>
          <b>{t('nstore.add_third')}</b>
          <p className="text-[12px] text-mute">{t('nstore.add_third_hint')}</p>
          <Field label={t('nstore.third_manifest')}><Textarea rows={6} className="num text-[12px]" value={man} onChange={(e) => setMan(e.target.value)} /></Field>
          <div className="grid gap-2 sm:grid-cols-2">
            <Field label={t('nstore.third_sig')}><Textarea rows={3} className="num text-[12px]" value={sig} onChange={(e) => setSig(e.target.value)} /></Field>
            <Field label={t('nstore.third_cert')}><Textarea rows={3} className="num text-[12px]" value={cert} onChange={(e) => setCert(e.target.value)} /></Field>
          </div>
          <Button disabled={!man.trim()} onClick={() => run('napp.thirdparty.add', { manifest: man, signature: sig, cert }, { host, onDone: onClose })}>{t('action.napp.thirdparty.add')}</Button>
        </div>
      </div>
    </Dialog>
  )
}
