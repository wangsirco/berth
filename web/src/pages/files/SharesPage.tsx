import { Ban, Clock, Download, Inbox, Link2, ShieldAlert, ShieldCheck, ShieldQuestion } from 'lucide-react'
import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { bytes, datetime } from '@/lib/format'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { CopyMenu, type Share } from './ShareDialog'

// 分享: every link and every download — how many, which links expire soon or already did, and
// who downloaded (address, country, client, how much, how long, whether the address is clean)

interface Hit { at: number; ip: string; country: string; client: string; ua: string; bytes: number; ms: number; status: string; name: string; verdict: 'clean' | 'watch' | 'bad'; why?: string[] }
interface Link extends Share { state: 'active' | 'expiring' | 'expired' | 'used_up' | 'revoked'; bytes: number; hits: number }
interface Stats { links: Link[]; hits: Hit[]; per_link: Record<string, Hit[]>; days: { downloads: number; bytes: number }[]; reputation: boolean }

const STATES = ['active', 'expiring', 'expired', 'used_up', 'revoked'] as const
const flag = (cc: string) => (cc && cc.length === 2 ? String.fromCodePoint(...[...cc.toUpperCase()].map((c) => 0x1f1a5 + c.charCodeAt(0))) : '')

export default function SharesPage() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const d = useApi<Stats>(`/api/v1/hosts/${host}/share-stats`, [host])
  useEvents(['change.done'], () => void d.reload())
  const [open, setOpen] = useState<string | null>(null)
  const [state, setState] = useState<string>('')
  const sum = useMemo(() => {
    const days = d.data?.days ?? []
    const add = (n: number) => days.slice(-n).reduce((a, x) => ({ downloads: a.downloads + x.downloads, bytes: a.bytes + x.bytes }), { downloads: 0, bytes: 0 })
    return { today: add(1), week: add(7), month: add(30) }
  }, [d.data])
  if (!d.data) return d.error ? <Notice tone="bad">{d.error.message}</Notice> : null
  const s = d.data
  const top = Math.max(1, ...s.days.map((x) => x.downloads))
  const links = s.links.filter((l) => !state || l.state === state)
  const ban = (ip: string) => run('ban.add', { addr: ip, reason: 'share', minutes: 1440 }, { host })
  const verdict = (h: Hit) => (
    <span className={cx('inline-flex items-center gap-1', h.verdict === 'bad' ? 'text-bad' : h.verdict === 'watch' ? 'text-warn' : 'text-ok')} title={(h.why ?? []).map((w) => t('shst.why_' + w)).join(t('list.sep'))}>
      {h.verdict === 'bad' ? <ShieldAlert className="size-3.5" /> : h.verdict === 'watch' ? <ShieldQuestion className="size-3.5" /> : <ShieldCheck className="size-3.5" />}{t('shst.v_' + h.verdict)}</span>
  )
  const hitRow = (h: Hit, i: number) => (
    <tr key={i} className="border-t border-line">
      <td className="num px-3 py-1.5 text-mute">{datetime(h.at)}</td>
      <td className="px-3 py-1.5"><span className="num">{h.ip}</span> {flag(h.country)} <span className="text-mute">{h.country}</span></td>
      <td className="px-3 py-1.5" title={h.ua}>{t('shst.c_' + h.client)}</td>
      <td className="px-3 py-1.5">{t('shst.s_' + h.status)}{h.name && <span className="block truncate text-[11.5px] text-mute">{h.name}</span>}</td>
      <td className="num px-3 py-1.5 text-right">{bytes(h.bytes)}</td>
      <td className="num px-3 py-1.5 text-right">{h.ms >= 1000 ? (h.ms / 1000).toFixed(1) + ' s' : h.ms + ' ms'}</td>
      <td className="px-3 py-1.5">{verdict(h)}</td>
      <td className="px-3 py-1.5 text-right">{h.verdict !== 'clean' && <Button size="sm" variant="ghost" onClick={() => ban(h.ip)}><Ban className="size-3.5" />{t('shst.ban')}</Button>}</td>
    </tr>
  )
  const table = (hits: Hit[]) => hits.length === 0 ? <Empty title={t('shst.no_hits')} /> : (
    <div className="overflow-x-auto"><table className="w-full text-[12.5px]">
      <thead className="text-left text-mute"><tr>{['when', 'who', 'client', 'what', 'size', 'time', 'verdict', ''].map((k) => <th key={k} className={cx('px-3 py-1.5 font-normal', (k === 'size' || k === 'time') && 'text-right')}>{k && t('shst.h_' + k)}</th>)}</tr></thead>
      <tbody>{hits.map(hitRow)}</tbody>
    </table></div>
  )
  return (
    <div className="space-y-3" data-shares-page>
      <div className="grid gap-3 sm:grid-cols-3">
        {([['today', sum.today], ['week', sum.week], ['month', sum.month]] as const).map(([k, v]) => (
          <Box key={k}><div className="px-4 py-3"><div className="text-[12px] text-mute">{t('shst.k_' + k)}</div><div className="num text-[22px] font-semibold">{v.downloads}</div><div className="num text-[12px] text-mute">{bytes(v.bytes)}</div></div></Box>
        ))}
      </div>
      <Box title={t('shst.daily')}>
        <div className="flex h-24 items-end gap-[3px] px-4 py-3">{s.days.map((x, i) => (
          <span key={i} title={`${x.downloads} · ${bytes(x.bytes)}`} className="flex-1 rounded-t-[3px] bg-acc" style={{ height: `${Math.max(2, (x.downloads / top) * 100)}%`, opacity: x.downloads ? 1 : 0.2 }} />
        ))}</div>
      </Box>
      <Box title={t('shst.links')} count={s.links.length} right={<div className="flex flex-wrap gap-1">{['', ...STATES].map((x) => (
        <Button key={x} size="sm" variant={state === x ? 'primary' : 'ghost'} onClick={() => setState(x)}>{t('shst.st_' + (x || 'all'))} <span className="num text-[11px] opacity-70">{x ? s.links.filter((l) => l.state === x).length : s.links.length}</span></Button>
      ))}</div>}>
        {links.length === 0 && <Empty title={t('shst.no_links')} action={s.links.length === 0 ? <Link to={hostPath(host, 'files')}><Button variant="primary">{t('shst.go_files')}</Button></Link> : undefined}>{s.links.length === 0 ? t('shst.no_links_hint') : undefined}</Empty>}
        <div className="divide-y divide-line text-[13px]">
          {links.map((l) => (
            <div key={l.id} className="px-4 py-2.5" data-share-link={l.id}>
              <div className="flex flex-wrap items-center gap-2">
                {l.kind === 'inbox' ? <Inbox className="size-4 text-acc" /> : l.mode === 'direct' ? <Download className="size-4 text-acc" /> : <Link2 className="size-4 text-acc" />}
                <span className="num min-w-0 truncate font-medium">{l.path}</span>
                <Pill tone={l.state === 'active' ? 'ok' : l.state === 'expiring' ? 'warn' : undefined}>{t('shst.st_' + l.state)}</Pill>
                {l.password && <Pill>{t('share.pw')}</Pill>}
                <span className="text-[12px] text-mute">{l.created_by} · {datetime(l.created_at)}</span>
                <span className="ml-auto flex items-center gap-1 text-[12px] text-mute"><Clock className="size-3.5" />{l.expires_at - Date.now() / 1000 > 86400 * 3650 ? t('share.forever') : datetime(l.expires_at)}</span>
              </div>
              <div className="mt-1 flex flex-wrap items-center gap-3 text-[12px] text-mute">
                <span>{l.kind === 'inbox' ? t('shst.uploads', { n: l.hits }) : t('shst.downloads', { n: l.downloads, max: l.max_downloads || '∞' })}</span>
                <span className="num">{bytes(l.bytes)}</span>
                {l.rate_kbps ? <span>{t('shst.rate', { r: (l.rate_kbps / 1024).toFixed(0) })}</span> : null}
                <button className="text-acc hover:underline" onClick={() => setOpen(open === l.id ? null : l.id)}>{open === l.id ? t('shst.hide') : t('shst.details')}</button>
                {(l.state === 'active' || l.state === 'expiring' || l.state === 'expired') && <button className="text-acc hover:underline" onClick={() => run('file.share.extend', { id: l.id, hours: 168 }, { host })}>{t('shst.extend')}</button>}
                {l.state !== 'revoked' && <button className="text-bad hover:underline" onClick={() => run('file.unshare', { id: l.id }, { host })}>{t('action.file.unshare')}</button>}
              </div>
              {open === l.id && <div className="mt-2 space-y-2">{l.state !== 'revoked' && <CopyMenu s={l} />}{table(s.per_link[l.id] ?? [])}</div>}
            </div>
          ))}
        </div>
      </Box>
      <Box title={t('shst.recent')} count={s.hits.length}>
        {!s.reputation && <p className="px-4 pt-2 text-[12px] text-mute">{t('shst.local_only')}</p>}
        {table(s.hits)}
      </Box>
    </div>
  )
}
