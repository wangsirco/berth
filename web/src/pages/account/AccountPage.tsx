import { AccentPicker } from '@/components/ui/AccentPicker'
import { Bot } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Box, Notice, Pill, Row } from '@/components/ui/Box'
import { ago } from '@/lib/format'
import { useApi } from '@/lib/hooks'

import { Button } from '@/components/ui/Button'
import { Field, Input, Segmented, Select, Switch } from '@/components/ui/Field'
import { ApiError, patch, post } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { LOCALES, useLocale, useT, type Locale } from '@/lib/i18n'
import { useTheme, type Theme } from '@/lib/theme'
import { ReauthProvider } from './reauth'
import { DeviceList, LoginModeCard, PasskeyList, TotpSetup } from './security'
import { SshKeys } from './SshKeys'
import { confirmLevel } from '@/components/change/ChangeDialog'

export default function AccountPage() {
  const movedHere = new URLSearchParams(location.search).get('passkey') === 'add' // arrived from the move to the new name
  const t = useT()
  const { user, refresh } = useAuth()
  const [locale, setLocale] = useLocale()
  const { theme, setTheme } = useTheme()
  const [name, setName] = useState(user?.display_name ?? '')
  const [pw, setPw] = useState({ current: '', next: '' })
  const [note, setNote] = useState<{ tone: 'acc' | 'bad'; text: string } | null>(null)
  const saveProfile = async () => {
    await patch('/api/v1/me', { display_name: name, locale })
    await refresh()
    setNote({ tone: 'acc', text: t('account.saved') })
  }
  const changePw = async () => {
    try {
      await post('/api/v1/me/password', { current: pw.current, new: pw.next })
      setPw({ current: '', next: '' })
      setNote({ tone: 'acc', text: t('account.password_changed') })
    } catch (e) { setNote({ tone: 'bad', text: (e as ApiError).message }) }
  }
  return (
    <ReauthProvider>
      <div className="mx-auto grid max-w-5xl gap-4 lg:grid-cols-2">
        <div className="space-y-4">
          {note && <Notice tone={note.tone}>{note.text}</Notice>}
          <AccountInfo />
          <MyQuota />
          <AiSettings />
          <Box title={t('account.profile')}>
            <Field label={t('setup.display_name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
            <Field label={t('account.language')}>
              <Select value={locale} onChange={(e) => setLocale(e.target.value as Locale)}>{LOCALES.map((l) => <option key={l} value={l}>{t('locale.' + l)}</option>)}</Select>
            </Field>
            <Field label={t('account.theme')}>
              <Segmented<Theme> value={theme} onChange={setTheme} options={(['system', 'light', 'dark'] as Theme[]).map((v) => ({ value: v, label: t('theme.' + v) }))} />
            </Field>
            <Field label={t('theme.accent')}><AccentPicker /></Field>
            <div className="px-4 py-2"><QuickToggle /></div>
            <div className="px-4 py-3"><Button variant="primary" onClick={() => void saveProfile()}>{t('common.save')}</Button></div>
          </Box>
          <Box title={t('account.password')}>
            <Field label={t('account.current_password')}><Input type="password" autoComplete="current-password" value={pw.current} onChange={(e) => setPw({ ...pw, current: e.target.value })} /></Field>
            <Field label={t('account.new_password')} hint={t('setup.password_hint')}><Input type="password" autoComplete="new-password" value={pw.next} onChange={(e) => setPw({ ...pw, next: e.target.value })} /></Field>
            <div className="px-4 py-3"><Button onClick={() => void changePw()} disabled={!pw.current || !pw.next}>{t('account.change_password')}</Button></div>
          </Box>
          <DeviceList />
        </div>
        <div className="space-y-4">
          {movedHere && <Notice tone="acc">{t('move.add_here', { host: location.hostname })}</Notice>}
          <PasskeyList onChange={refresh} highlight={movedHere} />
          <TotpSetup onChange={refresh} />
          <LoginModeCard />
          <TelegramLogin />
          <SshKeys />
        </div>
      </div>
    </ReauthProvider>
  )
}

// The person's own quota, shown only when one is set.
function MyQuota() {
  const t = useT()
  const d = useApi<{ quota: Record<string, number>; usage: Record<string, number>; unlimited: boolean }>('/api/v1/me/usage')
  const keys = Object.keys(d.data?.quota ?? {}).filter((k) => (d.data!.quota[k] ?? 0) > 0)
  if (!d.data || d.data.unlimited || keys.length === 0) return null
  return (
    <Box title={t('users.quota')}>
      <div className="space-y-2 px-4 py-3">
        {keys.map((k) => {
          const used = d.data!.usage[k] ?? 0
          const lim = d.data!.quota[k]
          return (
            <div key={k} className="text-[12.5px]">
              <div className="flex"><span className="flex-1">{t('users.q_' + k)}</span><span className="num">{used} / {lim}</span></div>
              <div className="mt-1 h-1.5 overflow-hidden rounded-full bg-soft"><div className={'h-full rounded-full ' + (used >= lim ? 'bg-bad' : used / lim > 0.8 ? 'bg-warn' : 'bg-acc')} style={{ width: Math.min(100, (used / lim) * 100) + '%' }} /></div>
            </div>
          )
        })}
      </div>
    </Box>
  )
}

// The AI assistant (方案 §9.1): off until you save your own key. It only proposes changes.
function AiSettings() {
  const t = useT()
  const d = useApi<{ config: { provider: string; base_url: string; model: string; monthly_limit: number; has_key: boolean }; month: number; providers: Record<string, [string, string]> }>('/api/v1/ai')
  const [f, setF] = useState<{ provider: string; base_url: string; model: string; key: string; limit: string } | null>(null)
  const [note, setNote] = useState('')
  if (!d.data) return null
  const c = d.data.config
  const v = f ?? { provider: c.has_key ? c.provider : '', base_url: c.provider === 'openai' ? c.base_url : '', model: c.has_key ? c.model : '', key: '', limit: c.monthly_limit ? String(c.monthly_limit) : '' }
  const save = async () => {
    setNote('')
    try {
      await post('/api/v1/hosts/local/changes/ai.set', { provider: v.provider, base_url: v.provider === 'openai' ? v.base_url : '', model: v.model, key: v.key, monthly_limit: Number(v.limit || 0) })
      setF(null); await d.reload(); setNote(t('account.saved'))
    } catch (e) { setNote((e as ApiError).message) }
  }
  const def = d.data.providers[v.provider]
  return (
    <Box title={t('ai.settings')}>
      <p className="px-4 pt-3 text-[12.5px] text-mute">{t('ai.settings_hint')}</p>
      <Field label={t('ai.provider')}>
        <Select value={v.provider} onChange={(e) => setF({ ...v, provider: e.target.value, model: '' })}>
          <option value="">{t('ai.off')}</option><option value="anthropic">Anthropic Claude</option><option value="openai">{t('ai.openai')}</option><option value="xai">xAI Grok</option>
        </Select>
      </Field>
      {v.provider && <>
        {v.provider === 'openai' && <Field label={t('ai.base_url')} hint={t('ai.base_url_hint')}><Input className="num" value={v.base_url} placeholder={def?.[0]} onChange={(e) => setF({ ...v, base_url: e.target.value })} /></Field>}
        <Field label={t('ai.model')}><Input className="num" value={v.model} placeholder={def?.[1]} onChange={(e) => setF({ ...v, model: e.target.value })} /></Field>
        <Field label={t('ai.key')} hint={c.has_key ? t('ai.key_saved') : ''}><Input type="password" autoComplete="off" value={v.key} onChange={(e) => setF({ ...v, key: e.target.value })} /></Field>
        <Field label={t('ai.limit')} hint={t('ai.used', { n: d.data.month.toLocaleString() })}><Input type="number" min={0} value={v.limit} placeholder={t('users.no_limit')} onChange={(e) => setF({ ...v, limit: e.target.value })} /></Field>
      </>}
      <div className="flex items-center gap-2 px-4 pb-3">
        <span className="flex-1 text-[12.5px] text-mute">{note}</span>
        <Button size="sm" variant="primary" disabled={!f || (!!v.provider && !c.has_key && !v.key)} onClick={() => void save()}>{t('common.save')}</Button>
      </div>
    </Box>
  )
}

// QuickToggle: how often changes are shown for a look first (set for the whole panel in Settings)
function QuickToggle() {
  const t = useT()
  const { user } = useAuth()
  return <p className="text-[12.5px] text-mute">{t('account.confirm_now', { level: t('confirm.' + confirmLevel()) })}
    {can(user, 'settings.manage') && <> <Link className="text-acc hover:underline" to="/local/settings#set-confirm">{t('account.confirm_change')}</Link></>}</p>
}

// AccountInfo: who you are here — the same facts an administrator sees in the member list
function AccountInfo() {
  const t = useT()
  const { user } = useAuth()
  if (!user) return null
  const u = user as typeof user & { created_at?: number; last_login_at?: number }
  const row = (k: string, v: React.ReactNode) => <div className="flex gap-3 py-1 text-[13px]"><span className="w-24 shrink-0 text-mute">{k}</span><span className="min-w-0 flex-1">{v}</span></div>
  return (
    <Box title={t('account.info')}>
      <div className="px-4 py-2" data-account-info>
        {row(t('account.username'), <span className="num">@{user.username}</span>)}
        {row(t('users.role'), <Pill tone={user.role === 'super' ? 'acc' : undefined}>{t('role.' + user.role)}</Pill>)}
        {u.last_login_at ? row(t('account.last_login'), ago(u.last_login_at, t)) : null}
        {u.created_at ? row(t('account.created'), new Date(u.created_at * 1000).toLocaleDateString()) : null}
        <p className="pt-1 text-[12px] text-mute">{user.role === 'super' ? t('account.info_super') : t('account.info_member')}</p>
      </div>
    </Box>
  )
}

// TelegramLogin: sign in by confirming in your own Telegram bot, switched on per bot
interface Channel { id: number; name: string; kind: string; categories?: string[]; prefs: { control?: boolean; login?: boolean } & Record<string, unknown> }
function TelegramLogin() {
  const t = useT()
  const ch = useApi<{ items: Channel[] }>('/api/v1/me/channels')
  const [err, setErr] = useState('')
  const bots = (ch.data?.items ?? []).filter((c) => c.kind === 'telegram')
  const set = async (c: Channel, login: boolean) => {
    setErr('')
    try {
      await post('/api/v1/me/channels', { id: c.id, name: c.name, categories: c.categories, prefs: { ...c.prefs, login, control: login ? true : c.prefs.control } })
      await ch.reload()
    } catch (e) { setErr((e as ApiError).message) }
  }
  return (
    <Box title={<span className="inline-flex items-center gap-2"><Bot className="size-4 text-acc" />{t('account.tg_login')}</span>}>
      <div className="px-4 pt-2 text-[12.5px] text-mute">{t('account.tg_login_d')}</div>
      {err && <div className="px-4 pt-2"><Notice tone="bad">{err}</Notice></div>}
      {ch.data && bots.length === 0 && (
        <div className="px-4 py-3 text-[13px]">{t('account.tg_none')} <Link className="text-acc hover:underline" to="/local/monitor?tab=channels">{t('account.tg_add')} →</Link></div>
      )}
      {bots.map((c) => (
        <Row key={c.id}>
          <div className="min-w-0 flex-1">
            <div className="text-[13.5px] font-semibold">{c.name}</div>
            {c.prefs.control === false && <div className="text-[12px] text-mute">{t('account.tg_control_off')}</div>}
          </div>
          <span data-tg-login={c.id}><Switch checked={!!c.prefs.login && c.prefs.control !== false} onChange={(v) => void set(c, v)} label={<span className="sr-only">{t('account.tg_login')}</span>} /></span>
        </Row>
      ))}
      {bots.length > 0 && <p className="px-4 pb-3 text-[12px] text-mute">{t('account.tg_login_note')}</p>}
    </Box>
  )
}
