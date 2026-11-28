import qrcode from 'qrcode-generator'
import { BarChart3, Check, Copy, Download, Inbox, Link2 } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Segmented, Select, Switch } from '@/components/ui/Field'
import { datetime } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'

export interface Share { id: string; path: string; created_by: string; created_at: number; expires_at: number; max_downloads: number; downloads: number; password: boolean; mode: string; kind: string; rate_kbps?: number; base?: string; revoked_at?: number; max_mb?: number; used_bytes?: number }

// shareURLs: every way to fetch one link (the page, the file itself, commands, a torrent)
export function shareURLs(s: Share, origin: string) {
  const base = s.base || origin
  const name = encodeURIComponent(s.path.split('/').pop() ?? 'file')
  const page = `${base}/s/${s.id}`
  const direct = `${page}/${name}`
  return { page, direct, torrent: `${base}/t/${s.id}`, main: s.kind === 'inbox' || s.mode === 'page' ? page : direct }
}

const qr = (text: string) => { const q = qrcode(0, 'M'); q.addData(text); q.make(); return q.createSvgTag({ cellSize: 4, margin: 2, scalable: true }) }

// CopyMenu: one link, in every form a downloader wants
export function CopyMenu({ s }: { s: Share }) {
  const t = useT()
  const [done, setDone] = useState('')
  const [showQr, setShowQr] = useState(false)
  const u = shareURLs(s, location.origin)
  const file = s.path.split('/').pop() ?? 'file'
  const pw = s.password ? ' ' + t('share.pw_needed') : ''
  const rows: [string, string][] = s.kind === 'inbox' ? [['page', u.page]] : [
    ['page', u.page], ['direct', u.direct + (s.password ? '?pw=…' : '')],
    ['curl', `curl -L -o '${file}' '${u.direct}'${s.password ? " -u ':密码'" : ''}`],
    ['wget', `wget -c -O '${file}' '${u.direct}'${s.password ? " --password='密码'" : ''}`],
    ['aria2', `aria2c -x8 -s8 -o '${file}' '${u.direct}'${s.password ? " --http-passwd='密码'" : ''}`],
    ...(s.password ? [] : [['torrent', u.torrent] as [string, string]]),
  ]
  const copy = (k: string, v: string) => { void navigator.clipboard?.writeText(v); setDone(k); setTimeout(() => setDone(''), 1500) }
  return (
    <div className="space-y-1.5" data-copy-menu>
      {rows.map(([k, v]) => (
        <div key={k} className="flex items-center gap-2 rounded-[var(--radius-box)] border border-line px-2.5 py-1.5 text-[12.5px]">
          <span className="w-24 shrink-0 text-mute">{t('share.c_' + k)}</span>
          <code className="num min-w-0 flex-1 truncate" title={v}>{v}</code>
          <Button size="sm" variant="ghost" onClick={() => copy(k, v)} data-copy={k}>{done === k ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}</Button>
        </div>
      ))}
      {pw && <p className="text-[12px] text-mute">{t('share.pw_note')}</p>}
      <button type="button" className="text-[12.5px] text-acc hover:underline" onClick={() => setShowQr(!showQr)}>{t('share.qr')}</button>
      {showQr && <div className="w-40 rounded bg-white p-1" dangerouslySetInnerHTML={{ __html: qr(u.main) }} />}
      {!s.password && s.kind !== 'inbox' && <p className="text-[12px] text-mute">{t('share.torrent_note')}</p>}
    </div>
  )
}

// A link to one file (download) or into one folder (upload link)
export function ShareDialog({ path, inbox = false, onClose }: { path: string; inbox?: boolean; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [hours, setHours] = useState(inbox ? '168' : '24')
  const [max, setMax] = useState('')
  const [pw, setPw] = useState('')
  const [mode, setMode] = useState<'page' | 'direct'>('page')
  const [rate, setRate] = useState('0')
  const [base, setBase] = useState('')
  const [notify, setNotify] = useState(false)
  const [maxMB, setMaxMB] = useState('1024')
  const [made, setMade] = useState<string | null>(null)
  const list = useApi<{ items: Share[] }>(`/api/v1/hosts/${host}/shares`, [host])
  useEvents(['change.done'], () => void list.reload())
  const now = Date.now() / 1000
  const mine = (list.data?.items ?? []).filter((s) => s.path === path && s.expires_at > now && !s.revoked_at && (s.kind === 'inbox') === inbox)
  const create = () => run('file.share', {
    path, hours: Number(hours), max_downloads: inbox ? 0 : Number(max || 0), password: pw || undefined, mode: inbox ? 'page' : mode, kind: inbox ? 'inbox' : 'download',
    rate_kbps: Number(rate), base, notify, max_mb: inbox ? Number(maxMB || 0) : 0,
  }, { host, onDone: (c) => { const r = c.result as { id?: string } | undefined; if (r?.id) setMade(r.id); void list.reload() } })
  const madeShare = (list.data?.items ?? []).find((s) => s.id === made)
  const name = path.split('/').pop() ?? path
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t(inbox ? 'share.inbox_title_for' : 'share.title', { name })}
      footer={<><Link to={hostPath(host, 'shares')} className="mr-auto"><Button variant="ghost"><BarChart3 className="size-3.5" />{t('share.stats')}</Button></Link>
        <Button onClick={onClose}>{t('common.close')}</Button><Button variant="primary" onClick={create} data-testid="share-create">{t(inbox ? 'share.make_inbox' : 'action.file.share')}</Button></>}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-share-dialog>
        {madeShare && <Notice><b>{t('share.made')}</b><div className="mt-2"><CopyMenu s={madeShare} /></div></Notice>}
        {!inbox && <Field label={t('share.mode')}>
          <div className="grid grid-cols-2 gap-2">{(['page', 'direct'] as const).map((m) => (
            <button key={m} type="button" onClick={() => setMode(m)} className={cx('flex items-start gap-2 rounded-[var(--radius-box)] border p-2.5 text-left', mode === m ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
              {m === 'page' ? <Link2 className="mt-0.5 size-4 text-acc" /> : <Download className="mt-0.5 size-4 text-acc" />}<span><b>{t('share.mode_' + m)}</b><span className="block text-[12px] text-mute">{t('share.mode_' + m + '_d')}</span></span></button>
          ))}</div>
        </Field>}
        {inbox && <Notice><span className="inline-flex items-start gap-1.5"><Inbox className="mt-0.5 size-4 shrink-0 text-acc" />{t('share.inbox_about')}</span></Notice>}
        <Field label={t('share.valid')}>
          <Segmented value={hours} onChange={setHours} options={[['1', '1h'], ['24', '1d'], ['168', '7d'], ['720', '30d'], ['87600', 'forever']].map(([v, l]) => ({ value: v, label: t('share.h_' + l) }))} />
        </Field>
        <div className="grid gap-3 sm:grid-cols-2">
          {!inbox && <Field label={t('share.max')}><Input type="number" min={0} value={max} placeholder={t('users.no_limit')} onChange={(e) => setMax(e.target.value)} /></Field>}
          {inbox && <Field label={t('share.max_mb')}><Input type="number" min={0} value={maxMB} onChange={(e) => setMaxMB(e.target.value)} /></Field>}
          <Field label={t('share.pw')}><Input type="password" autoComplete="new-password" value={pw} placeholder={t('share.pw_none')} onChange={(e) => setPw(e.target.value)} /></Field>
          {!inbox && <Field label={t('share.rate')}><Select value={rate} onChange={(e) => setRate(e.target.value)}>{['0', '1024', '5120', '10240', '51200'].map((r) => <option key={r} value={r}>{r === '0' ? t('share.rate_none') : `${Number(r) / 1024} MB/s`}</option>)}</Select></Field>}
          <Field label={t('share.base')} hint={t('share.base_hint')}><Select value={base} onChange={(e) => setBase(e.target.value)}>{['', 'lan', 'public'].map((b) => <option key={b} value={b}>{t('share.base_' + (b || 'auto'))}</option>)}</Select></Field>
        </div>
        <Switch checked={notify} onChange={setNotify} label={t(inbox ? 'share.notify_upload' : 'share.notify')} />
        {mine.length > 0 && <div className="space-y-2 border-t border-line pt-2">
          <p className="text-[12px] text-mute">{t('share.existing')}</p>
          {mine.map((s) => (
            <details key={s.id} className="rounded-[var(--radius-box)] border border-line px-2.5 py-1.5">
              <summary className="cursor-pointer text-[12.5px]">{s.expires_at - now > 86400 * 3650 ? t('share.forever') : t('share.until', { at: datetime(s.expires_at) })} · {s.kind === 'inbox' ? t('share.inbox') : t('share.mode_' + s.mode)} · {s.max_downloads ? `${s.downloads}/${s.max_downloads}` : s.downloads}{s.password ? ' · ' + t('share.pw') : ''}
                <button className="ml-2 text-bad hover:underline" onClick={(e) => { e.preventDefault(); run('file.unshare', { id: s.id }, { host }) }}>{t('action.file.unshare')}</button></summary>
              <div className="mt-2"><CopyMenu s={s} /></div>
            </details>
          ))}
        </div>}
      </div>
    </Dialog>
  )
}
