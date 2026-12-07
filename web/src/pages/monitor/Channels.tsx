import { Bell, BellOff, Bot, ChevronDown, Globe, History, Undo2, Mail, MessageCircle, Send, Settings2, Smartphone, Webhook } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Box, Dot, Empty, Notice, Pill, Row } from '@/components/ui/Box'
import { Field, Input, Segmented, Switch, Textarea } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { del, errText, post } from '@/lib/api'
import { datetime } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { usePick, useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { currentSubscription, pushSupported, subscribePush, unsubscribePush } from '@/lib/push'

export interface Prefs { min_severity?: '' | 'warn' | 'critical'; off?: string[]; on?: string[]; quiet?: string; paused_until?: number; control?: boolean; login?: boolean; snooze?: Record<string, number> }
export interface Channel { id: number; kind: string; name: string; categories: string[]; last_sent?: number; last_error?: string; hint?: string; bot?: string; prefs: Prefs }
interface Data { items: Channel[]; categories: string[]; rules: Record<string, string[]>; opt_in: string[]; vapid: string }

// The channels people use most come first; Telegram is the one that also answers.
const MAIN = ['telegram', 'webpush', 'serverchan', 'pushplus', 'bark', 'ntfy', 'gotify', 'email', 'discord', 'webhook'] as const
const MORE = ['wecom', 'dingtalk', 'feishu'] as const
const ICON: Record<string, typeof Bell> = { telegram: Send, webpush: Globe, serverchan: MessageCircle, pushplus: MessageCircle, bark: Smartphone, ntfy: Bell, gotify: Bell, email: Mail, discord: MessageCircle, webhook: Webhook }

const FIELDS: Record<string, { key: string; secret?: boolean; ph?: string; area?: boolean }[]> = {
  email: [{ key: 'smtp_host', ph: 'smtp.example.com:465' }, { key: 'smtp_user' }, { key: 'smtp_pass', secret: true }, { key: 'from', ph: 'berth@example.com' }, { key: 'to', ph: 'me@example.com' }],
  bark: [{ key: 'url', ph: 'https://api.day.app/<key>' }],
  serverchan: [{ key: 'key', secret: true, ph: 'SCT… / sctp…' }],
  pushplus: [{ key: 'key', secret: true, ph: 'token' }],
  wecom: [{ key: 'url', ph: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…' }],
  dingtalk: [{ key: 'url', ph: 'https://oapi.dingtalk.com/robot/send?access_token=…' }, { key: 'secret', secret: true, ph: 'SEC…' }],
  feishu: [{ key: 'url', ph: 'https://open.feishu.cn/open-apis/bot/v2/hook/…' }, { key: 'secret', secret: true }],
  ntfy: [{ key: 'url', ph: 'https://ntfy.sh/my-topic' }, { key: 'token', secret: true }],
  gotify: [{ key: 'url', ph: 'https://gotify.example.com' }, { key: 'token', secret: true, ph: 'A…' }],
  discord: [{ key: 'url', ph: 'https://discord.com/api/webhooks/…' }],
  webhook: [{ key: 'url', ph: 'https://…' }, { key: 'template', area: true, ph: '{"title": {{json .Title}}, "text": {{json .Body}}}' }],
}

function browserName() {
  const ua = navigator.userAgent
  const b = /Edg\//.test(ua) ? 'Edge' : /Firefox\//.test(ua) ? 'Firefox' : /Chrome\//.test(ua) ? 'Chrome' : /Safari\//.test(ua) ? 'Safari' : 'Browser'
  const os = /iPhone|iPad/.test(ua) ? 'iOS' : /Android/.test(ua) ? 'Android' : /Mac OS X/.test(ua) ? 'macOS' : /Windows/.test(ua) ? 'Windows' : /Linux/.test(ua) ? 'Linux' : ''
  return [b, os].filter(Boolean).join(' · ')
}

export function Channels() {
  const t = useT()
  const data = useApi<Data>('/api/v1/me/channels')
  const [add, setAdd] = useState<string | null>(null)
  const [open, setOpen] = useState<number | null>(null)
  const [msg, setMsg] = useState<{ tone: 'acc' | 'bad'; text: string } | null>(null)
  const [here, setHere] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  useEffect(() => { void currentSubscription().then((s) => setHere(s?.endpoint ?? null)) }, [data.data])
  const items = data.data?.items ?? []
  const enablePush = async () => {
    setBusy(true); setMsg(null)
    try {
      const id = await subscribePush(data.data!.vapid, browserName())
      await post(`/api/v1/me/channels/${id}/test`)
      setMsg({ tone: 'acc', text: t('monitor.push_on') })
    } catch (e) {
      setMsg({ tone: 'bad', text: errText(e) === 'denied' ? t('monitor.push_denied') : errText(e) })
    } finally { setBusy(false); void data.reload() }
  }
  const test = async (c: Channel) => {
    setMsg(null)
    try { await post(`/api/v1/me/channels/${c.id}/test`); setMsg({ tone: 'acc', text: t('monitor.test_sent', { name: c.name }) }) } catch (e) { setMsg({ tone: 'bad', text: errText(e) }) }
    void data.reload()
  }
  const remove = async (c: Channel) => {
    if (c.kind === 'webpush' && here && c.hint && here.includes(c.hint)) await unsubscribePush().catch(() => {})
    await del(`/api/v1/me/channels/${c.id}`)
    void data.reload()
  }
  const pick = (k: string) => (k === 'webpush' ? void enablePush() : setAdd(k))
  const card = (k: string) => {
    const Icon = ICON[k] ?? Webhook
    const disabled = k === 'webpush' && (!pushSupported() || busy || !data.data)
    return (
      <button key={k} type="button" disabled={disabled} onClick={() => pick(k)} data-add-channel={k}
        className={cx('flex items-start gap-2.5 rounded-[var(--radius-box)] border px-3 py-2.5 text-left hover:bg-soft disabled:opacity-60', k === 'telegram' ? 'border-acc' : 'border-line')}>
        <Icon className="mt-0.5 size-4 shrink-0 text-acc" />
        <span className="min-w-0">
          <span className="flex flex-wrap items-center gap-1.5 text-[13px] font-semibold">{t('monitor.kind_' + k)}{k === 'telegram' && <Pill tone="acc">{t('monitor.tg_badge')}</Pill>}</span>
          <span className="block text-[12px] text-mute">{k === 'webpush' && !pushSupported() ? t('monitor.push_unsupported') : t('monitor.kind_d_' + k)}</span>
        </span>
      </button>
    )
  }
  return (
    <>
      {msg && <Notice tone={msg.tone}>{msg.text}</Notice>}
      <Box title={t('monitor.my_channels')} count={items.length}>
        {items.length === 0 && <Empty title={t('monitor.no_channels')}>{t('monitor.no_channels_hint2')}</Empty>}
        {items.map((c) => (
          <div key={c.id} className="border-b border-line last:border-b-0" data-channel={c.kind}>
            <Row>
              <Dot state={c.last_error ? 'bad' : c.last_sent ? 'ok' : 'off'} />
              <div className="min-w-0 flex-1">
                <div className="text-[13.5px] font-semibold">{c.name} <span className="font-normal text-mute">{[c.name !== t('monitor.kind_' + c.kind) && t('monitor.kind_' + c.kind), c.bot && '@' + c.bot, c.hint].filter(Boolean).map((x) => ' · ' + x).join('')}</span>
                  {c.kind === 'webpush' && here && c.hint && here.includes(c.hint) && <Pill tone="acc" className="ml-2">{t('monitor.this_browser')}</Pill>}
                  {(c.prefs.paused_until ?? 0) > Date.now() / 1000 && <Pill tone="warn" className="ml-2"><BellOff className="mr-1 inline size-3" />{t('monitor.paused_until', { at: datetime(c.prefs.paused_until!) })}</Pill>}
                  {c.kind === 'telegram' && c.prefs.control !== false && <Pill className="ml-2"><Bot className="mr-1 inline size-3" />{t('monitor.tg_control_on')}</Pill>}</div>
                <div className="text-[12px] text-mute">{summary(c, data.data ?? undefined, t)}</div>
                {c.last_error && <div className="truncate text-[12px] text-bad">{c.last_error}</div>}
              </div>
              <Button size="sm" variant="ghost" onClick={() => setOpen(open === c.id ? null : c.id)} data-channel-settings><Settings2 className="size-3.5" />{t('monitor.what_to_send')}</Button>
              <Button size="sm" variant="ghost" onClick={() => void test(c)}>{t('monitor.test')}</Button>
              <Button size="sm" variant="ghost" onClick={() => void remove(c)}>{t('common.delete')}</Button>
            </Row>
            {open === c.id && data.data && <ChannelPrefs c={c} d={data.data} onSaved={() => void data.reload()} />}
            <ChannelLog c={c} />
          </div>
        ))}
      </Box>
      <Box title={t('monitor.add_channel')}>
        <div className="space-y-2 p-3">
          <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">{MAIN.map(card)}</div>
          <details>
            <summary className="cursor-pointer text-[12.5px] text-mute">{t('monitor.more_channels')}</summary>
            <div className="mt-2 grid gap-2 sm:grid-cols-2 lg:grid-cols-3">{MORE.map(card)}</div>
          </details>
        </div>
      </Box>
      {add === 'telegram' && <TelegramDialog onClose={() => setAdd(null)} onDone={() => { setAdd(null); void data.reload() }} />}
      {add && add !== 'telegram' && <ChannelDialog kind={add} onClose={() => setAdd(null)} onDone={() => { setAdd(null); void data.reload() }} />}
    </>
  )
}

const wants = (p: Prefs, rule: string, optIn: string[]) => (optIn.includes(rule) ? (p.on ?? []).includes(rule) : !(p.off ?? []).includes(rule))

// summary: what a channel is told, in one line.
function summary(c: Channel, d: Data | undefined, t: ReturnType<typeof useT>) {
  if (!d) return ''
  const level = t('monitor.level_' + (c.prefs.min_severity || 'all'))
  const cats = c.categories.filter((x) => d.categories.includes(x)).length
  const off = (c.prefs.off ?? []).length
  return [t('monitor.sum_cats', { n: cats, total: d.categories.length }), off ? t('monitor.sum_off', { n: off }) : '', level, c.prefs.quiet ? t('monitor.sum_quiet', { range: c.prefs.quiet }) : ''].filter(Boolean).join(' · ')
}

// ChannelPrefs: what this channel is told — by category and item, how important, when.
function ChannelPrefs({ c, d, onSaved }: { c: Channel; d: Data; onSaved: () => void }) {
  const t = useT()
  const [cats, setCats] = useState(c.categories)
  const [p, setP] = useState<Prefs>(c.prefs)
  const [err, setErr] = useState('')
  const save = async (nc: string[], np: Prefs) => {
    setCats(nc); setP(np); setErr('')
    try { await post('/api/v1/me/channels', { id: c.id, name: c.name, categories: nc, prefs: np }); onSaved() } catch (e) { setErr(errText(e)) }
  }
  const [qa, qb] = (p.quiet || '23:00-07:00').split('-')
  const toggleRule = (r: string) => {
    const on = !wants(p, r, d.opt_in)
    const list = (k: 'on' | 'off', inIt: boolean) => { const l = (p[k] ?? []).filter((x) => x !== r); return inIt ? [...l, r] : l }
    void save(cats, d.opt_in.includes(r) ? { ...p, on: list('on', on) } : { ...p, off: list('off', !on) })
  }
  return (
    <div className="space-y-3 border-t border-line bg-soft/40 px-4 py-3 text-[13px]" data-channel-prefs>
      {err && <Notice tone="bad">{err}</Notice>}
      <div className="flex flex-wrap items-center gap-3">
        <span className="text-mute">{t('monitor.level')}</span>
        <Segmented value={p.min_severity || ''} onChange={(v) => void save(cats, { ...p, min_severity: v })}
          options={[{ value: '', label: t('monitor.level_all') }, { value: 'warn', label: t('monitor.level_warn') }, { value: 'critical', label: t('monitor.level_critical') }]} />
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Switch checked={!!p.quiet} onChange={(v) => void save(cats, { ...p, quiet: v ? '23:00-07:00' : '' })} label={t('monitor.quiet_hours')} />
        {p.quiet && <>
          <Input type="time" className="w-28" value={qa} onChange={(e) => void save(cats, { ...p, quiet: e.target.value + '-' + qb })} />
          <span>–</span>
          <Input type="time" className="w-28" value={qb} onChange={(e) => void save(cats, { ...p, quiet: qa + '-' + e.target.value })} />
          <span className="text-[12px] text-mute">{t('monitor.quiet_note')}</span>
        </>}
      </div>
      {(p.paused_until ?? 0) > Date.now() / 1000 && <div className="flex items-center gap-2 text-warn"><BellOff className="size-4" />{t('monitor.paused_until', { at: datetime(p.paused_until!) })}
        <Button size="sm" onClick={() => void save(cats, { ...p, paused_until: 0 })}>{t('monitor.resume')}</Button></div>}
      {c.kind === 'telegram' && <Switch checked={p.control !== false} onChange={(v) => void save(cats, { ...p, control: v })} label={t('monitor.tg_control')} />}
      {c.kind === 'telegram' && <div>
        <Switch checked={!!p.login && p.control !== false} disabled={p.control === false} onChange={(v) => void save(cats, { ...p, login: v })} label={t('monitor.tg_login')} />
        <p className="mt-0.5 text-[12px] text-mute">{t('monitor.tg_login_note')}</p>
      </div>}
      <div className="grid gap-2 md:grid-cols-2">
        {d.categories.map((cat) => {
          const on = cats.includes(cat)
          const rules = d.rules[cat] ?? []
          return (
            <div key={cat} className="rounded-[var(--radius-box)] border border-line bg-card px-3 py-2">
              <label className="flex cursor-pointer items-center gap-2 font-semibold">
                <input type="checkbox" checked={on} onChange={() => void save(on ? cats.filter((x) => x !== cat) : [...cats, cat], p)} data-cat={cat} />
                {t('monitor.cat_' + cat)}
              </label>
              {on && rules.length > 0 && <div className="mt-1.5 flex flex-wrap gap-1 pl-6">
                {rules.map((r) => {
                  const w = wants(p, r, d.opt_in)
                  return <button key={r} type="button" onClick={() => toggleRule(r)} data-rule={r} aria-pressed={w} title={t('monitor.rule_' + r + '_d', { value: '', minutes: '' })}
                    className={cx('rounded-full border px-2 py-[1px] text-[12px]', w ? 'border-acc bg-acc/10 text-acc' : 'border-line text-mute line-through')}>{t('monitor.rule_' + r)}</button>
                })}
              </div>}
            </div>
          )
        })}
      </div>
    </div>
  )
}

// TelegramDialog: a bot in three steps — its token, the chat (found for you after /start),
// and whether it may be used to look and act, not only to notify.
function TelegramDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const t = useT()
  const [token, setToken] = useState('')
  const [chat, setChat] = useState('')
  const [bot, setBot] = useState('')
  const [chatName, setChatName] = useState('')
  const [control, setControl] = useState(true)
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const find = async () => {
    setBusy(true); setErr('')
    try {
      const r = await post<{ bot: string; chat_id: string; chat_name: string }>('/api/v1/me/channels/telegram/find', { bot_token: token.trim() })
      setBot(r.bot)
      if (r.chat_id) { setChat(r.chat_id); setChatName(r.chat_name) } else setErr(t('monitor.tg_no_chat', { bot: r.bot }))
    } catch (e) { setErr(errText(e)) } finally { setBusy(false) }
  }
  const save = async () => {
    setBusy(true); setErr('')
    try {
      const r = await post<{ id: number }>('/api/v1/me/channels', { name: bot ? '@' + bot : 'Telegram', config: { kind: 'telegram', bot_token: token.trim(), chat_id: chat.trim() }, prefs: { control } })
      try { await post(`/api/v1/me/channels/${r.id}/test`) } catch (e) { setErr(t('monitor.saved_test_failed', { error: errText(e) })); onDone(); return }
      onDone()
    } catch (e) { setErr(errText(e)) } finally { setBusy(false) }
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('monitor.add_channel') + ' · Telegram'}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={busy || !token.trim() || !chat.trim()} onClick={save} data-tg-save>{t('monitor.save_test')}</Button></>}>
      <div className="space-y-3 px-4 py-3 text-[13px]">
        {err && <Notice tone="bad">{err}</Notice>}
        <ol className="list-decimal space-y-1 pl-5 text-mute">
          <li>{t('monitor.tg_step1')}</li>
          <li>{t('monitor.tg_step2')}</li>
          <li>{t('monitor.tg_step3')}</li>
        </ol>
        <Field label={t('monitor.f_bot_token')}><Input className="num" type="password" autoComplete="off" placeholder="123456:ABC…" value={token} onChange={(e) => { setToken(e.target.value); setBot('') }} data-tg-token /></Field>
        <Field label={t('monitor.f_chat_id')} hint={chatName ? t('monitor.tg_found', { name: chatName, bot }) : bot ? t('monitor.tg_bot_ok', { bot }) : t('monitor.tg_chat_hint')}>
          <div className="flex gap-2">
            <Input className="num" placeholder="123456789" value={chat} onChange={(e) => setChat(e.target.value)} data-tg-chat />
            <Button disabled={busy || !token.trim()} onClick={find} data-tg-find>{t('monitor.tg_find')}</Button>
          </div>
        </Field>
        <Switch checked={control} onChange={setControl} label={t('monitor.tg_control')} />
        <p className="text-[12px] text-mute">{t('monitor.tg_control_note')}</p>
      </div>
    </Dialog>
  )
}

function ChannelDialog({ kind, onClose, onDone }: { kind: string; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const [name, setName] = useState(t('monitor.kind_' + kind))
  const [cfg, setCfg] = useState<Record<string, string>>({})
  const [err, setErr] = useState('')
  const [busy, setBusy] = useState(false)
  const save = async () => {
    setBusy(true); setErr('')
    try {
      const r = await post<{ id: number }>('/api/v1/me/channels', { name, config: { kind, ...cfg } })
      try { await post(`/api/v1/me/channels/${r.id}/test`) } catch (e) { setErr(t('monitor.saved_test_failed', { error: errText(e) })); onDone(); return }
      onDone()
    } catch (e) { setErr(errText(e)) } finally { setBusy(false) }
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('monitor.add_channel') + ' · ' + t('monitor.kind_' + kind)}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={busy} onClick={save}>{t('monitor.save_test')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        {err && <Notice tone="bad">{err}</Notice>}
        <Notice>{t('monitor.how_' + kind)}</Notice>
        <Field label={t('monitor.channel_name')}><Input value={name} onChange={(e) => setName(e.target.value)} /></Field>
        {FIELDS[kind]?.map((f) => (
          <Field key={f.key} label={t((kind === 'gotify' && f.key === 'token' ? 'monitor.f_app_token' : 'monitor.f_' + f.key))}>
            {f.area ? <Textarea rows={3} className="num" placeholder={f.ph} value={cfg[f.key] ?? ''} onChange={(e) => setCfg({ ...cfg, [f.key]: e.target.value })} />
              : <Input className="num" type={f.secret ? 'password' : 'text'} autoComplete="off" placeholder={f.ph} value={cfg[f.key] ?? ''} onChange={(e) => setCfg({ ...cfg, [f.key]: e.target.value })} />}
          </Field>
        ))}
      </div>
    </Dialog>
  )
}


interface Op { id: string; ts: number; who: string; via: string; title: Record<string, string>; summary: Record<string, string>; status: string; risk: string; undoable: boolean; error?: Record<string, string> }

// ChannelLog: what was done through this channel (its bot) and to it (its settings) — when,
// by whom, what, whether it can still be undone and how risky it was. A bot that can act
// with someone's permissions shows this open, so misuse of a leaked token is seen.
function ChannelLog({ c }: { c: Channel }) {
  const t = useT()
  const pick = usePick()
  const acting = c.kind === 'telegram' && c.prefs.control !== false
  const [show, setShow] = useState(acting)
  const [all, setAll] = useState(false)
  const log = useApi<{ items: Op[]; week: number }>(show ? `/api/v1/me/channels/${c.id}/log` : null, [show, c.id])
  useEvents(['change.done'], () => { if (show) void log.reload() })
  const [err, setErr] = useState('')
  const undo = async (id: string) => {
    setErr('')
    try { await post(`/api/v1/changes/${id}/revert`); void log.reload() } catch (e) { setErr(errText(e)) }
  }
  const items = log.data?.items ?? []
  const list = all ? items : items.slice(0, 5)
  const riskTone = (r: string) => (r === 'high' || r === 'destructive' ? 'bad' : r === 'medium' ? 'warn' : undefined)
  return (
    <div className="px-4 pb-3 text-[12.5px]" data-channel-log={c.id}>
      <button type="button" onClick={() => setShow(!show)} className="flex items-center gap-1 text-mute hover:text-fg">
        <History className="size-3.5" />{acting ? t('monitor.log_bot') : t('monitor.log_settings')}
        {log.data && acting && <span>· {t('monitor.log_week', { n: log.data.week })}</span>}
        <ChevronDown className={cx('size-3 transition-transform', !show && '-rotate-90')} />
      </button>
      {show && <div className="mt-1.5 space-y-1.5">
        {acting && <p className="text-mute">{t('monitor.log_guard')}</p>}
        {err && <Notice tone="bad">{err}</Notice>}
        {log.data && items.length === 0 && <p className="text-mute">{t('monitor.log_none')}</p>}
        {list.length > 0 && <div className="divide-y divide-line rounded-[var(--radius-box)] border border-line bg-card">
          {list.map((o) => (
            <div key={o.id} className="flex flex-wrap items-center gap-x-2 gap-y-0.5 px-3 py-1.5" data-op={o.id}>
              <span className="num w-[7.5rem] shrink-0 text-mute">{datetime(o.ts)}</span>
              <span className="min-w-0 flex-1"><b className="font-semibold">{pick(o.title)}</b> <span className="text-mute">— {pick(o.summary)}</span>
                {o.status === 'failed' && o.error && <span className="block text-bad">{pick(o.error)}</span>}</span>
              <span className="text-mute">{o.who} · {t('via.' + o.via)}</span>
              <Pill tone={o.status === 'done' ? 'ok' : o.status === 'failed' || o.status === 'rejected' ? 'bad' : undefined}>{t('status_change.' + o.status)}</Pill>
              <Pill tone={riskTone(o.risk)}>{t('monitor.log_risk_' + (o.risk || 'low'))}</Pill>
              {o.undoable ? <Button size="sm" variant="ghost" onClick={() => void undo(o.id)}><Undo2 className="size-3.5" />{t('timeline.undo')}</Button>
                : <span className="text-mute">{t('monitor.log_no_undo')}</span>}
            </div>
          ))}
        </div>}
        {items.length > 5 && <button type="button" className="text-acc hover:underline" onClick={() => setAll(!all)}>{all ? t('monitor.log_less') : t('monitor.log_all', { n: items.length })}</button>}
      </div>}
    </div>
  )
}
