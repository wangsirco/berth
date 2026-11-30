import { AlertTriangle, Bot, Check, Copy, ExternalLink, KeyRound, Loader2, Monitor, MonitorSmartphone, Package, Star, UserPlus, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { applyPublicAccess, PublicAccessPicker, suggestChoice, type AccessCheck, type AccessChoice } from '@/components/access/PublicAccess'
import { Field, Input, Select, Textarea } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { ApiError, get, patch, post, put } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { useAuth } from '@/lib/auth'
import { useLocale, usePick, useT } from '@/lib/i18n'
import { useTheme, type Theme } from '@/lib/theme'
import { LocalNameGuide } from '@/components/access/LocalNameGuide'
import { ChangeProvider } from '@/components/change/ChangeDialog'
import { ReauthProvider } from '../account/reauth'
import { LoginModeCard, PasskeyList, TotpSetup } from '../account/security'
import { SoftwarePicker, type DesktopInfo } from '../remote/DesktopSoftware'
import { Nics, type NIC } from '../system/Nics'
import { Disks } from '../system/Storage'
import { BEFORE, installChoices } from '../auth/SetupPage'
import { InstallerShell } from '../installer/Shell'
import { AccentPicker } from '@/components/ui/AccentPicker'

// The installer after the administrator exists (signed in): network, how people reach the
// panel, names, security, personal touches, more accounts, storage, extensions, the AI
// assistant, then everything applied with a progress bar, a short tour and the welcome.
// Choosing here is the consent: no preview dialogs (ChangeProvider auto), except where the
// person asked for a second look — changing a network card, formatting a disk.

interface Proj { name: string; dir: string; services: string[]; running: number; total: number; adopted: boolean }

const randomEntry = () => '/b-' + Array.from(crypto.getRandomValues(new Uint8Array(6)), (b) => 'abcdefghjkmnpqrstuvwxyz23456789'[b % 31]).join('')
const AFTER = ['network', 'access', 'names', 'security', 'personal', 'accounts', 'storage', 'extensions', 'ai', 'apply', 'done'] as const
const RESOURCES = ['overview', 'sites', 'containers', 'pipeline', 'files', 'terminal', 'tasks', 'audit', 'users', 'tokens', 'settings', 'system']
const PRESETS = {
  read: { scopes: RESOURCES.filter((r) => r !== 'terminal' && r !== 'tokens').map((r) => r + ':read'), policy: 'readonly' },
  ops: { scopes: ['overview:read', 'sites:write', 'containers:write', 'pipeline:write', 'files:write', 'tasks:read', 'audit:read', 'system:read'], policy: 'confirm' },
  full: { scopes: RESOURCES.filter((r) => r !== 'tokens').map((r) => r + ':write'), policy: 'confirm' },
  auto: { scopes: RESOURCES.filter((r) => r !== 'tokens').map((r) => r + ':write'), policy: 'run' },
} as const
type Preset = keyof typeof PRESETS
const GITHUB = 'https://github.com/wangsirco/berth'

interface Job { key: string; kind: string; params: Record<string, unknown>; state: 'wait' | 'run' | 'done' | 'failed'; error?: string }

export default function Welcome() {
  const t = useT()
  const pick = usePick()
  const nav = useNavigate()
  const { user, refresh } = useAuth()
  const [locale] = useLocale()
  const { theme, setTheme } = useTheme()
  const superUser = user?.role === 'super'
  const steps: string[] = superUser ? [...AFTER] : ['security', 'done']
  const rail = superUser ? [...BEFORE, ...AFTER] : steps
  const [step, setStep] = useState(() => Math.max(0, steps.indexOf(new URLSearchParams(location.search).get('step') ?? '')))
  const id = steps[step]
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  // access
  const check = useApi<AccessCheck>(superUser ? '/api/v1/access/check' : null, [superUser])
  const [reach, setReach] = useState<AccessChoice | null>(null)
  const how: AccessChoice = reach ?? (check.data ? suggestChoice(check.data) : 'lan')
  const [s, setS] = useState({ name: '', entry: '', cidrs: '', hostname: '' })
  const [origHost, setOrigHost] = useState('')
  const [clientIP, setClientIP] = useState('')
  // network: the card this browser came in through stays as it is
  const nics = useApi<{ items: NIC[] }>(superUser && id === 'network' ? '/api/v1/hosts/local/system/nics' : null, [id])
  const via = nics.data?.items.find((n) => n.addrs.some((a) => a.ip === location.hostname || (check.data?.lan_ip && a.ip === check.data.lan_ip)))
  // accounts
  const [people, setPeople] = useState<{ username: string; role: string }[]>([])
  const [np, setNp] = useState({ username: '', display_name: '', role: 'admin', password: '' })
  // extensions
  const [desk, setDesk] = useState<DesktopInfo | null>(null)
  const [deskPick, setDeskPick] = useState<string[]>([])
  const [ext, setExt] = useState<Record<string, boolean>>({ desktop: false, remote: true, vms: false })
  const [projects, setProjects] = useState<Proj[]>([])
  const [adopt, setAdopt] = useState<Record<string, boolean>>({})
  // AI
  const [preset, setPreset] = useState<Preset>('ops')
  const [autoOk, setAutoOk] = useState('')
  const [token, setToken] = useState('')
  const [copied, setCopied] = useState('')
  // apply
  const [jobs, setJobs] = useState<Job[]>([])
  const [warm, setWarm] = useState(0)

  useEffect(() => {
    if (!superUser) return
    get<{ values: Record<string, string>; client_ip: string }>('/api/v1/settings').then((r) => {
      setS((x) => ({ ...x, name: r.values['panel.name'] ?? '', entry: r.values['access.entry'] || randomEntry(), cidrs: (r.values['access.allow_cidrs'] ?? '').split(/[,\n]/).join('\n') }))
      setClientIP(r.client_ip)
    }).catch(() => {})
    get<{ info?: { hostname: string }; hostname?: string }>('/api/v1/hosts/local/system/info').then((r) => { const h = r.info?.hostname ?? r.hostname ?? ''; setOrigHost(h); setS((x) => ({ ...x, hostname: x.hostname || h })) }).catch(() => {})
    get<DesktopInfo>('/api/v1/desktop').then((r) => { setDesk(r); setDeskPick(r.presets.basic) }).catch(() => {})
    get<{ items: Proj[] }>('/api/v1/hosts/local/compose').then((r) => {
      setProjects(r.items.filter((p) => !p.adopted && !p.name.startsWith('berth-') && !p.name.startsWith('ext-')))
      setAdopt(Object.fromEntries(r.items.filter((p) => !p.adopted).map((p) => [p.name, true])))
    }).catch(() => {})
  }, [superUser])

  const finish = async (to = '/') => {
    await post('/api/v1/welcome/done').catch(() => null)
    await refresh()
    nav(to, { replace: true })
  }
  const copy = (k: string, v: string) => { void navigator.clipboard?.writeText(v); setCopied(k); setTimeout(() => setCopied(''), 1500) }
  const mcpCmd = `claude mcp add --transport http berth ${location.origin}/mcp --header "Authorization: Bearer ${token}"`
  const prompt = t('inst.ai_prompt', { url: location.origin, preset: t('inst.ai_' + preset) })

  // everything chosen, applied one change after another (each planned, audited)
  const buildJobs = (): Job[] => {
    const ch = installChoices.get()
    const l: Job[] = []
    if (ch.tz && ch.tz !== ch.machineTz) l.push({ key: 'tz', kind: 'system.timezone', params: { timezone: ch.tz }, state: 'wait' })
    if (s.hostname.trim() && s.hostname.trim() !== origHost) l.push({ key: 'hostname', kind: 'system.hostname', params: { name: s.hostname.trim() }, state: 'wait' })
    for (const p of projects.filter((p) => adopt[p.name])) l.push({ key: 'adopt:' + p.name, kind: 'compose.adopt', params: { name: p.name }, state: 'wait' })
    if (ext.remote) l.push({ key: 'remote', kind: 'rd.install', params: {}, state: 'wait' })
    if (ext.vms) l.push({ key: 'vms', kind: 'vm.install', params: {}, state: 'wait' })
    if (ext.desktop) l.push({ key: 'desktop', kind: 'desktop.install', params: { items: [...new Set([...deskPick, 'look'])] }, state: 'wait' })
    return l
  }
  const runJobs = async (list: Job[]) => {
    setJobs(list)
    for (let i = 0; i < list.length; i++) {
      const j = list[i]
      setJobs((cur) => cur.map((x, k) => (k === i ? { ...x, state: 'run' } : x)))
      try {
        let c = await post<{ id: string; status: string; error_text?: Record<string, string> }>(`/api/v1/hosts/local/changes/${j.kind}`, j.params)
        for (let n = 0; n < 900 && ['running', 'queued', 'planned'].includes(c.status); n++) {
          await new Promise((r) => setTimeout(r, 1500))
          c = await get(`/api/v1/changes/${c.id}`)
        }
        const ok = c.status === 'done' || c.status === 'pending'
        setJobs((cur) => cur.map((x, k) => (k === i ? { ...x, state: ok ? 'done' : 'failed', error: ok ? undefined : pick(c.error_text) || c.status } : x)))
      } catch (e) {
        setJobs((cur) => cur.map((x, k) => (k === i ? { ...x, state: 'failed', error: (e as ApiError).message } : x)))
      }
    }
    // warm-up: the catalogs and the checks the first pages need
    const warmers = ['/api/v1/hosts/local/store-apps', '/api/v1/store/apps', '/api/v1/access/check', '/api/v1/hosts/local/resources', '/api/v1/hosts/local/panel-services']
    for (let i = 0; i < warmers.length; i++) { await get(warmers[i]).catch(() => null); setWarm(Math.round(((i + 1) / warmers.length) * 100)) }
  }

  const next = async () => {
    setErr('')
    setBusy(true)
    try {
      if (id === 'access' && check.data) {
        const values = { 'access.entry': s.entry, 'access.allow_cidrs': s.cidrs }
        if (how === 'public' || check.data.public) {
          await applyPublicAccess(how === 'public', check.data, values, !s.entry)
          await refresh()
        } else await put('/api/v1/settings', { values })
      }
      if (id === 'personal') {
        await put('/api/v1/settings', { values: { 'panel.name': s.name, 'panel.locale': locale } })
        await patch('/api/v1/me', { locale })
      }
      if (id === 'ai' && preset === 'auto' && token === '' && autoOk) { /* chose but did not create: fine */ }
      if (steps[step + 1] === 'apply') { setStep(step + 1); setBusy(false); void runJobs(buildJobs()); return }
      if (id === 'done') { await finish(); return }
      setStep(step + 1)
    } catch (e) {
      setErr((e as ApiError).message)
    } finally { setBusy(false) }
  }
  const addPerson = async () => {
    setErr('')
    try {
      await post('/api/v1/users', { username: np.username, display_name: np.display_name || np.username, role: np.role, perms: [], password: np.password })
      setPeople([...people, { username: np.username, role: np.role }])
      setNp({ username: '', display_name: '', role: 'admin', password: '' })
    } catch (e) { setErr((e as ApiError).message) }
  }
  const makeToken = async () => {
    setErr('')
    try {
      const p = PRESETS[preset]
      const r = await post<{ token: string }>('/api/v1/tokens', { kind: 'agt', name: t('inst.ai_token_name', { preset: t('inst.ai_' + preset) }), scopes: p.scopes, danger_policy: p.policy, expires_at: 0 })
      setToken(r.token)
    } catch (e) { setErr((e as ApiError).message) }
  }
  const applying = id === 'apply' && (jobs.some((j) => j.state === 'wait' || j.state === 'run') || warm < 100)

  return (
    <ReauthProvider>
      <ChangeProvider host="local" auto>
        <InstallerShell steps={rail} step={rail.indexOf(id)} title={t('inst.t_' + id)} sub={t('inst.d_' + id)} wide={id === 'network' || id === 'storage'}
          onBack={step > 0 && id !== 'apply' && id !== 'done' ? () => setStep(step - 1) : undefined} onNext={() => void next()} busy={busy}
          nextDisabled={(id === 'security' && !!user?.needs_2fa) || applying || (id === 'ai' && preset === 'auto' && autoOk !== t('inst.ai_auto_phrase'))}
          nextLabel={id === 'done' ? t('inst.enter') : id === 'ai' && !token ? t('inst.ai_later') : undefined}
          footer={id === 'names' ? <span className="text-[12px] text-mute">{t('inst.optional')}</span> : undefined}>
          {err && <Notice tone="bad">{err}</Notice>}

          {id === 'network' && <>
            {via && <Notice>{t('inst.net_via', { nic: via.name, ip: via.addrs.find((a) => a.family === '4')?.ip ?? '' })}</Notice>}
            <ChangeProvider host="local"><Nics lock={via?.name} /></ChangeProvider>
            <p className="text-[12.5px] text-mute">{t('inst.net_note')}</p>
          </>}

          {id === 'access' && <>
            <Field label={t('welcome.public')}>
              {check.data ? <PublicAccessPicker check={check.data} choice={how} onChoice={setReach} entry={s.entry} onTunnel={() => void check.reload()} /> : <p className="text-[13px] text-mute">{t('pub.checking')}</p>}
            </Field>
            <Field label={t('welcome.entry')} hint={t('welcome.entry_hint')}>
              <div className="flex gap-2"><Input className="num" aria-label={t('welcome.entry')} value={s.entry} onChange={(e) => setS({ ...s, entry: e.target.value })} /><Button onClick={() => setS({ ...s, entry: randomEntry() })}>{t('welcome.regenerate')}</Button></div>
              <p className="mt-1 text-[12px] text-mute">{s.entry ? t('welcome.entry_bookmark', { url: location.origin + s.entry }) : t('inst.no_entry_inline')}</p>
            </Field>
            {how !== 'public' && <Field label={t('welcome.cidrs')} hint={t('welcome.cidrs_hint', { ip: clientIP })}>
              <Textarea className="num h-24 text-[12.5px]" value={s.cidrs} onChange={(e) => setS({ ...s, cidrs: e.target.value })} />
            </Field>}
          </>}

          {id === 'names' && <div className="space-y-3">
            <div className="flex items-start gap-2 rounded-[var(--radius-box)] border border-acc bg-acc/10 px-3.5 py-2.5 text-[13px]"><span className="rounded bg-acc px-1.5 py-0.5 text-[11px] font-semibold text-white">{t('welcome.recommended')}</span><span>{t('welcome.localname_why')}</span></div>
            <LocalNameGuide embedded wizard />
          </div>}

          {id === 'security' && <div className="space-y-3">{user?.needs_2fa && <Notice tone="warn">{t('pub.wizard_2fa')}</Notice>}<PasskeyList onChange={() => void refresh()} /><TotpSetup onChange={() => void refresh()} /><LoginModeCard /></div>}

          {id === 'personal' && <>
            <Field label={t('welcome.panel_name')} hint={t('welcome.panel_name_hint')}><Input value={s.name} onChange={(e) => setS({ ...s, name: e.target.value })} placeholder="mini" /></Field>
            <Field label={t('inst.hostname')} hint={t('inst.hostname_hint')}><Input className="num" value={s.hostname} onChange={(e) => setS({ ...s, hostname: e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, '') })} /></Field>
            <Field label={t('inst.theme')}>
              <div className="grid grid-cols-3 gap-2">{(['system', 'light', 'dark'] as Theme[]).map((x) => (
                <button key={x} type="button" onClick={() => setTheme(x)} className={cx('rounded-[var(--radius-box)] border p-3 text-left text-[13px]', theme === x ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>{t('inst.theme_' + x)}</button>
              ))}</div>
            </Field>
            <Field label={t('theme.accent')}><AccentPicker /></Field>
          </>}

          {id === 'accounts' && <>
            {people.length > 0 && <div className="flex flex-wrap gap-2">{people.map((p) => <Pill key={p.username} tone="ok"><Check className="mr-0.5 inline size-3" />{p.username} · {t('inst.role_' + p.role)}</Pill>)}</div>}
            <Box title={<span className="flex items-center gap-2"><UserPlus className="size-4 text-acc" />{t('inst.add_person')}</span>}>
              <div className="grid gap-3 px-4 py-3 sm:grid-cols-2">
                <Field label={t('login.username')}><Input value={np.username} onChange={(e) => setNp({ ...np, username: e.target.value })} /></Field>
                <Field label={t('setup.display_name')}><Input value={np.display_name} onChange={(e) => setNp({ ...np, display_name: e.target.value })} /></Field>
                <Field label={t('inst.role')}><Select value={np.role} onChange={(e) => setNp({ ...np, role: e.target.value })}>{['admin', 'viewer'].map((r) => <option key={r} value={r}>{t('inst.role_' + r)}</option>)}</Select></Field>
                <Field label={t('login.password')} hint={t('setup.password_hint')}><Input type="password" value={np.password} onChange={(e) => setNp({ ...np, password: e.target.value })} autoComplete="new-password" /></Field>
              </div>
              <div className="px-4 pb-3"><Button size="sm" disabled={!np.username || np.password.length < 10} onClick={() => void addPerson()}>{t('inst.add')}</Button></div>
            </Box>
            <p className="text-[12.5px] text-mute">{t('inst.accounts_note')}</p>
          </>}

          {id === 'storage' && <>
            <Notice>{t('inst.storage_note')}</Notice>
            <ChangeProvider host="local"><Disks /></ChangeProvider>
            <p className="text-[12.5px] text-mute">{t('inst.share_later')}</p>
          </>}

          {id === 'extensions' && <>
            {([['remote', MonitorSmartphone], ['vms', Monitor], ['desktop', Package]] as const).map(([k, Icon]) => (
              (k !== 'desktop' || (desk?.status.supported && !desk.status.installed)) && <label key={k} className={cx('flex items-start gap-3 rounded-[var(--radius-box)] border p-3.5', ext[k] ? 'border-acc bg-tint' : 'border-line')}>
                <input type="checkbox" className="mt-1" checked={ext[k]} onChange={(e) => setExt({ ...ext, [k]: e.target.checked })} />
                <Icon className="mt-0.5 size-5 shrink-0 text-acc" />
                <span><b className="text-[14px]">{t('inst.ext_' + k)}</b><span className="block text-[12.5px] text-mute">{t('inst.ext_' + k + '_d')}</span></span>
              </label>
            ))}
            {ext.desktop && desk && <SoftwarePicker info={desk} pick={deskPick} onChange={setDeskPick} />}
            {projects.length > 0 && <Box title={t('welcome.found')} count={projects.length}>
              {projects.map((p) => (
                <label key={p.name} className="flex cursor-pointer items-center gap-3 border-b border-line px-3.5 py-2.5 last:border-b-0">
                  <input type="checkbox" checked={!!adopt[p.name]} onChange={(e) => setAdopt({ ...adopt, [p.name]: e.target.checked })} />
                  <div className="min-w-0 flex-1"><div className="text-[13.5px] font-semibold">{p.name}</div><div className="num truncate text-[12px] text-mute">{p.dir}</div></div>
                  <Pill>{p.running}/{p.total}</Pill>
                </label>
              ))}
            </Box>}
            {projects.length === 0 && <Empty title={t('welcome.nothing_found')}>{t('welcome.nothing_found_hint')}</Empty>}
          </>}

          {id === 'ai' && <>
            <div className="flex gap-3 rounded-[var(--radius-box)] border border-line bg-card p-4"><Bot className="size-6 shrink-0 text-acc" /><p className="text-[13.5px]">{t('inst.ai_intro')}</p></div>
            <div className="grid gap-2 sm:grid-cols-2">
              {(Object.keys(PRESETS) as Preset[]).map((k) => (
                <button key={k} type="button" disabled={!!token} onClick={() => { setPreset(k); setAutoOk('') }} data-ai-preset={k}
                  className={cx('rounded-[var(--radius-box)] border p-3.5 text-left', preset === k ? (k === 'auto' ? 'border-bad bg-bad/10' : 'border-acc bg-tint') : 'border-line hover:border-acc', k === 'auto' && 'text-bad')}>
                  <span className="flex items-center gap-1.5 text-[14px] font-semibold">{k === 'auto' && <AlertTriangle className="size-4" />}{t('inst.ai_' + k)}{k === 'ops' && <span className="text-[11.5px] font-normal text-acc">{t('pub.suggested')}</span>}</span>
                  <span className={cx('block text-[12.5px]', k === 'auto' ? 'text-bad' : 'text-mute')}>{t('inst.ai_' + k + '_d')}</span>
                </button>
              ))}
            </div>
            {preset === 'auto' && !token && <div className="space-y-2 rounded-[var(--radius-box)] border border-bad bg-bad/10 p-3.5 text-[13px]">
              <p className="flex items-start gap-1.5 font-semibold text-bad"><AlertTriangle className="mt-0.5 size-4 shrink-0" />{t('inst.ai_auto_warn')}</p>
              <p className="text-[12.5px]">{t('inst.ai_auto_type', { phrase: t('inst.ai_auto_phrase') })}</p>
              <Input value={autoOk} onChange={(e) => setAutoOk(e.target.value)} placeholder={t('inst.ai_auto_phrase')} />
            </div>}
            {!token
              ? <Button variant={preset === 'auto' ? 'danger' : 'primary'} disabled={preset === 'auto' && autoOk !== t('inst.ai_auto_phrase')} onClick={() => void makeToken()}><KeyRound className="size-3.5" />{t('inst.ai_create')}</Button>
              : <div className="space-y-2">
                <Notice tone="warn">{t('inst.ai_once')}</Notice>
                {([['token', token], ['mcp', mcpCmd], ['prompt', prompt + '\n\n' + mcpCmd]] as const).map(([k, v]) => (
                  <div key={k} className="rounded-[var(--radius-box)] border border-line bg-card">
                    <div className="flex items-center gap-2 border-b border-line px-3 py-1.5 text-[12.5px] font-semibold">{t('inst.ai_copy_' + k)}
                      <Button size="sm" variant="ghost" className="ml-auto" onClick={() => copy(k, v)}>{copied === k ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}{copied === k ? t('inst.copied') : t('inst.copy')}</Button></div>
                    <pre className="num max-h-40 overflow-auto whitespace-pre-wrap break-all px-3 py-2 text-[12px]">{v}</pre>
                  </div>
                ))}
              </div>}
            <details className="text-[13px]"><summary className="cursor-pointer text-acc">{t('inst.ai_what')}</summary>
              <ul className="mt-2 list-disc space-y-1 pl-5 text-[12.5px] text-mute">{['1', '2', '3', '4', '5'].map((n) => <li key={n}>{t('inst.ai_can_' + n)}</li>)}</ul>
              <a className="mt-2 inline-flex items-center gap-1 text-[12.5px] text-acc hover:underline" href={GITHUB + '/blob/main/docs/plugins/MCP.md'} target="_blank" rel="noreferrer"><ExternalLink className="size-3.5" />{t('inst.ai_doc')}</a>
            </details>
          </>}

          {id === 'apply' && <div className="space-y-3" data-apply>
            <div className="h-2.5 overflow-hidden rounded-full bg-line"><div className="h-full rounded-full bg-acc transition-all" style={{ width: `${Math.round(((jobs.filter((j) => j.state === 'done' || j.state === 'failed').length + warm / 100) / (jobs.length + 1)) * 100)}%` }} /></div>
            <ul className="divide-y divide-line rounded-[var(--radius-box)] border border-line bg-card text-[13.5px]">
              {jobs.map((j) => (
                <li key={j.key} className="flex items-center gap-2.5 px-3.5 py-2.5">
                  {j.state === 'done' ? <Check className="size-4 text-ok" /> : j.state === 'failed' ? <X className="size-4 text-bad" /> : j.state === 'run' ? <Loader2 className="size-4 animate-spin text-acc" /> : <span className="size-4 rounded-full border border-line" />}
                  <span className="flex-1">{t('inst.job_' + j.key.split(':')[0], { name: j.key.split(':')[1] ?? '' })}</span>
                  {j.error && <span className="truncate text-[12px] text-bad">{j.error}</span>}
                </li>
              ))}
              <li className="flex items-center gap-2.5 px-3.5 py-2.5">{warm >= 100 ? <Check className="size-4 text-ok" /> : <Loader2 className="size-4 animate-spin text-acc" />}<span>{t('inst.job_warm')}</span><span className="num ml-auto text-[12px] text-mute">{warm}%</span></li>
            </ul>
            {jobs.some((j) => j.state === 'failed') && <p className="text-[12.5px] text-mute">{t('inst.job_failed_note')}</p>}
          </div>}

          {id === 'done' && <div className="space-y-5" data-done>
            <div className="grid gap-2 sm:grid-cols-2">
              {['sites', 'store', 'backup', 'resources', 'remote', 'ai'].map((k) => (
                <div key={k} className="rounded-[var(--radius-box)] border border-line bg-card p-3.5"><b className="text-[14px]">{t('inst.tour_' + k)}</b><p className="text-[12.5px] text-mute">{t('inst.tour_' + k + '_d')}</p></div>
              ))}
            </div>
            <div className="flex flex-wrap gap-2">
              <Button variant="primary" onClick={() => { localStorage.setItem('berth.tour', '1'); void finish('/local/overview?tour=1') }} data-testid="tour-start">{t('inst.tour_go')}</Button>
              <Button onClick={() => void finish()}>{t('inst.tour_skip')}</Button>
            </div>
            <div className="rounded-[var(--radius-box)] border border-line bg-soft p-5 text-center">
              <p className="text-[20px] font-semibold">{t('inst.welcome_line')}</p>
              <div className="mt-3 flex flex-wrap justify-center gap-2">
                <a href={GITHUB} target="_blank" rel="noreferrer"><Button><Star className="size-3.5" />{t('inst.star')}</Button></a>
                <a href={GITHUB + '/issues'} target="_blank" rel="noreferrer"><Button variant="ghost"><Github className="size-3.5" />{t('inst.feedback')}</Button></a>
              </div>
              <a href={GITHUB} target="_blank" rel="noreferrer" className="mt-3 inline-flex items-center gap-1.5 text-[12.5px] text-mute hover:text-fg"><Github className="size-4" />github.com/wangsirco/berth</a>
            </div>
          </div>}
        </InstallerShell>
      </ChangeProvider>
    </ReauthProvider>
  )
}

function Github({ className }: { className?: string }) {
  return <svg viewBox="0 0 16 16" fill="currentColor" className={className} aria-hidden><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z" /></svg>
}
