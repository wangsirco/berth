import { Cpu, HardDrive, MemoryStick, MonitorCog, Server, ShieldCheck } from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { Notice } from '@/components/ui/Box'
import { cx } from '@/components/ui/cx'
import { Field, Input, Select } from '@/components/ui/Field'
import { ApiError, get, post } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { bytes } from '@/lib/format'
import { LOCALES, useLocale, useT, type Locale } from '@/lib/i18n'
import type { User } from '@/lib/types'
import { InstallerShell, Splash } from '../installer/Shell'

// The installer, before anyone can sign in (the one-time link): welcome, language, region,
// this machine, the administrator. The rest of it (/welcome) runs signed in.

export const BEFORE = ['language', 'region', 'machine', 'account'] as const

interface SetupInfo {
  info?: { hostname: string; os: string; kernel: string; arch: string; model?: string; cpu?: string; cores: number; mem_total: number; virt?: string; timezone: string; page_size: number }
  storage?: { disks?: { name: string; size: number; model?: string; rota?: boolean; system?: boolean }[] }
  client_ip: string
}

// what is chosen before the account exists, applied once it does (welcome → 准备就绪)
export const installChoices = {
  get: (): { tz?: string; region?: string; machineTz?: string } => JSON.parse(sessionStorage.getItem('berth.install') ?? '{}'),
  set: (v: { tz?: string; region?: string; machineTz?: string }) => sessionStorage.setItem('berth.install', JSON.stringify({ ...installChoices.get(), ...v })),
}

const REGIONS = ['CN', 'TW', 'HK', 'SG', 'JP', 'US', 'EU', 'OTHER'] as const

export default function SetupPage() {
  const t = useT()
  const nav = useNavigate()
  const { code = '' } = useParams()
  const { signedIn } = useAuth()
  const [locale, setLocale] = useLocale()
  const [splash, setSplash] = useState(true)
  const [step, setStep] = useState(0)
  const [info, setInfo] = useState<SetupInfo | null>(null)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const browserTz = Intl.DateTimeFormat().resolvedOptions().timeZone
  const [tz, setTz] = useState(browserTz)
  const [region, setRegion] = useState<string>(browserTz === 'Asia/Shanghai' ? 'CN' : browserTz === 'Asia/Taipei' ? 'TW' : browserTz === 'Asia/Hong_Kong' ? 'HK' : 'OTHER')
  const [f, setF] = useState({ username: '', display_name: '', password: '', again: '' })
  const zones = useMemo(() => { try { return (Intl as unknown as { supportedValuesOf: (k: string) => string[] }).supportedValuesOf('timeZone') } catch { return [browserTz] } }, [browserTz])

  useEffect(() => {
    get<SetupInfo>('/api/v1/setup/info?code=' + encodeURIComponent(code)).then(setInfo).catch((e: ApiError) => setErr(e.message))
  }, [code])

  const id = BEFORE[step]
  const strong = f.password.length >= 10
  const next = async () => {
    setErr('')
    if (id === 'region') installChoices.set({ tz, region, machineTz: info?.info?.timezone })
    if (id !== 'account') { setStep(step + 1); return }
    if (f.password !== f.again) { setErr(t('setup.mismatch')); return }
    setBusy(true)
    try {
      const r = await post<{ user: User; csrf: string }>('/api/v1/setup', { code, username: f.username, display_name: f.display_name, password: f.password })
      signedIn(r.user, r.csrf)
      nav('/welcome', { replace: true })
    } catch (e) {
      setErr((e as ApiError).message)
    } finally { setBusy(false) }
  }
  if (splash) return <Splash onDone={() => setSplash(false)} />
  const steps = [...BEFORE, 'network', 'access', 'names', 'security', 'personal', 'accounts', 'storage', 'extensions', 'ai', 'apply', 'done']
  const m = info?.info
  return (
    <InstallerShell steps={steps} step={step} title={t('inst.t_' + id)} sub={t('inst.d_' + id)} onBack={() => setStep(step - 1)} onNext={() => void next()} busy={busy}
      nextDisabled={id === 'account' && (!f.username || !strong || f.password !== f.again)} nextLabel={id === 'account' ? t('inst.create_admin') : undefined}>
      {err && <Notice tone="bad">{err}</Notice>}
      {id === 'language' && <div className="grid gap-2 sm:grid-cols-3">
        {LOCALES.map((l) => (
          <button key={l} type="button" onClick={() => setLocale(l as Locale)} className={cx('rounded-[var(--radius-box)] border p-4 text-left', locale === l ? 'border-acc bg-tint' : 'border-line hover:border-acc')} data-locale={l}>
            <span className="block text-[16px] font-semibold">{t('locale.' + l)}</span>
          </button>
        ))}
      </div>}
      {id === 'region' && <>
        <Field label={t('inst.region')} hint={t('inst.region_hint')}>
          <Select value={region} onChange={(e) => setRegion(e.target.value)}>{REGIONS.map((r) => <option key={r} value={r}>{t('inst.region_' + r)}</option>)}</Select>
        </Field>
        <Field label={t('inst.timezone')} hint={t('inst.timezone_hint', { tz: m?.timezone ?? '—' })}>
          <Select value={tz} onChange={(e) => setTz(e.target.value)}>{zones.map((z) => <option key={z} value={z}>{z}</option>)}</Select>
        </Field>
      </>}
      {id === 'machine' && (m ? <>
        <div className="grid gap-3 sm:grid-cols-2">
          {([[Server, t('inst.m_model'), m.model || m.hostname], [Cpu, t('inst.m_cpu'), `${m.cpu ?? m.arch} · ${t('res.cores', { n: m.cores })}`], [MemoryStick, t('inst.m_memory'), bytes(m.mem_total)],
            [MonitorCog, t('inst.m_system'), `${m.os} · ${m.kernel}`], [ShieldCheck, t('inst.m_virt'), m.virt && m.virt !== 'none' ? t('inst.m_in_vm', { v: m.virt }) : t('inst.m_bare')]] as const).map(([Icon, k, v]) => (
            <div key={k} className="flex gap-3 rounded-[var(--radius-box)] border border-line bg-card p-3.5"><Icon className="mt-0.5 size-5 shrink-0 text-acc" /><div className="min-w-0"><div className="text-[12px] text-mute">{k}</div><div className="truncate text-[14px] font-medium">{v}</div></div></div>
          ))}
          {(info?.storage?.disks ?? []).map((d) => (
            <div key={d.name} className="flex gap-3 rounded-[var(--radius-box)] border border-line bg-card p-3.5"><HardDrive className="mt-0.5 size-5 shrink-0 text-acc" /><div className="min-w-0"><div className="text-[12px] text-mute">{t('inst.m_disk')} {d.name}{d.system ? ' · ' + t('inst.m_system_disk') : ''}</div><div className="truncate text-[14px] font-medium">{bytes(d.size)} {d.model ?? ''}</div></div></div>
          ))}
        </div>
        <Notice>{m.mem_total < 3 * 2 ** 30 ? t('inst.m_advice_small') : m.mem_total < 9 * 2 ** 30 ? t('inst.m_advice_mid') : t('inst.m_advice_big')}</Notice>
      </> : !err && <p className="text-[13px] text-mute">{t('inst.reading')}</p>)}
      {id === 'account' && <>
        <Field label={t('login.username')} hint={t('setup.username_hint')}><Input value={f.username} onChange={(e) => setF({ ...f, username: e.target.value })} autoComplete="username" autoFocus /></Field>
        <Field label={t('setup.display_name')}><Input value={f.display_name} onChange={(e) => setF({ ...f, display_name: e.target.value })} /></Field>
        <Field label={t('login.password')} hint={strong || !f.password ? t('setup.password_hint') : t('inst.pw_short')}><Input type="password" value={f.password} onChange={(e) => setF({ ...f, password: e.target.value })} autoComplete="new-password" /></Field>
        <Field label={t('setup.again')}><Input type="password" value={f.again} onChange={(e) => setF({ ...f, again: e.target.value })} autoComplete="new-password" /></Field>
        <p className="text-[12.5px] text-mute">{t('inst.account_note')}</p>
      </>}
    </InstallerShell>
  )
}
