import { Cloud, Globe, Home, Loader2, Waypoints } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { Button } from '@/components/ui/Button'
import { Pill } from '@/components/ui/Box'
import { Select, Switch } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { DdnsSetup } from '@/pages/sites/DnsTab'
import { defaultChoice, isLocalName, type AccessChoice, type SiteAccess } from './access'

// AccessPicker: how the site is reached from outside. It looks at what this server already
// has (DDNS names, public addresses, a tunnel, a paired Wharf) and shows the ways that
// can work, the recommended one first and chosen. Whatever a way needs and is missing
// (a tunnel, a DDNS name) can be set up right here.
export function AccessPicker({ host, names, value, onChange, data: given }: {
  host: string; names: string[]; value: AccessChoice | null; onChange: (c: AccessChoice) => void; data?: SiteAccess
}) {
  const t = useT()
  const run = useChange()
  const list = names.filter((n) => n && !n.startsWith('*.'))
  const key = list.join(',')
  const [debounced, setDebounced] = useState(key)
  useEffect(() => { const id = setTimeout(() => setDebounced(key), 600); return () => clearTimeout(id) }, [key])
  const q = useApi<SiteAccess>(!given && debounced ? `/api/v1/hosts/${host}/sites/access?names=${encodeURIComponent(debounced)}` : null, [host, debounced])
  const d = given ?? q.data
  const cf = useApi<{ items: { id: string; kind: string; name: string }[] }>(d && !d.options.tunnel && d.options.cf_account ? '/api/v1/integrations' : null)
  const [ddnsNew, setDdnsNew] = useState(false)
  // the recommended way, once the facts are in (and whenever the names change)
  useEffect(() => { if (d && !given) onChange(defaultChoice(d.options)) }, [d?.options.recommend, debounced]) // eslint-disable-line react-hooks/exhaustive-deps

  if (!key) return null
  if (!d) return <div className="flex items-center gap-2 rounded-[var(--radius-box)] border border-line px-3 py-2 text-[12.5px] text-mute"><Loader2 className="size-3.5 animate-spin" />{t('acc.looking')}</div>
  const o = d.options
  const local = isLocalName(list[0])
  const c = value ?? defaultChoice(o)
  const set = (p: Partial<AccessChoice>) => onChange({ ...c, ...p })
  const cfAcct = (cf.data?.items ?? []).find((i) => i.kind === 'cloudflare')

  const card = (mode: AccessChoice['mode'], Icon: typeof Globe, title: string, sub: string, ok: boolean, why: ReactNode, body: ReactNode) => {
    const on = c.mode === mode
    return (
      <div className={cx('rounded-[var(--radius-box)] border', on ? 'border-acc bg-tint' : 'border-line', !ok && 'opacity-70')}>
        <button type="button" disabled={!ok} onClick={() => onChange({ ...defaultChoice({ ...o, recommend: mode }) })}
          className="flex w-full items-start gap-2.5 px-3 py-2 text-left disabled:cursor-not-allowed">
          <Icon className={cx('mt-0.5 size-4 shrink-0', on ? 'text-acc' : 'text-mute')} aria-hidden />
          <span className="min-w-0 flex-1">
            <span className="flex flex-wrap items-center gap-1.5 text-[13px] font-semibold">{title}{o.recommend === mode && <Pill tone="acc">{t('acc.recommended')}</Pill>}</span>
            <span className="block text-[12px] text-mute">{sub}</span>
            {!ok && <span className="mt-0.5 block text-[12px] text-warn">{why}</span>}
          </span>
        </button>
        {on && ok && body && <div className="space-y-2 border-t border-line px-3 py-2 text-[12.5px]">{body}</div>}
        {!ok && mode === 'tunnel' && o.zone_cf && !o.tunnel && cfAcct && (
          <div className="border-t border-line px-3 py-2"><Button size="sm" onClick={() => run('cf.tunnel.create', { integration: cfAcct.id }, { host, onDone: () => void q.reload() })}>{t('acc.make_tunnel')}</Button></div>)}
        {!ok && mode === 'cname_ddns' && <div className="border-t border-line px-3 py-2"><Button size="sm" onClick={() => setDdnsNew(true)}>{t('acc.make_ddns')}</Button></div>}
      </div>
    )
  }

  const ports = (
    o.wharf
      ? <Switch checked={!!c.open_ports} onChange={(v) => set({ open_ports: v })} label={t('acc.open_ports', { ip: o.lan_ip ?? '' })} />
      : <p className="text-mute">{t('acc.ports_by_hand', { ip: o.lan_ip || '…' })}</p>
  )
  const orange = o.zone_cf && <Switch checked={!!c.proxied} onChange={(v) => set({ proxied: v })} label={t('acc.proxied')} />
  const manual = !o.zone_acct && !local && <p className="text-warn">{t('acc.no_account')}</p>

  return (
    <div className="space-y-1.5">
      {local ? card('lan', Home, t('acc.lan'), t('acc.lan_d'), true, null, null) : <>
        {card('tunnel', Waypoints, t('acc.tunnel'), t('acc.tunnel_d'), o.tunnel && o.zone_cf,
          !o.zone_cf ? t('acc.tunnel_need_zone') : t('acc.tunnel_need'), <p className="text-mute">{t('acc.tunnel_more')}</p>)}
        {card('cname_ddns', Cloud, t('acc.ddns'), t('acc.ddns_d'), o.ddns.length > 0, t('acc.ddns_need'), <>
          <label className="flex items-center gap-2"><span className="shrink-0 text-mute">{t('acc.ddns_name')}</span>
            <Select value={c.ddns ?? ''} onChange={(e) => set({ ddns: e.target.value })}>
              {o.ddns.map((x) => <option key={x.name} value={x.name}>{x.name} · {t('acc.kept_by_' + x.by)}{x.ip ? ' · ' + x.ip : ''}</option>)}
            </Select></label>
          {orange}{ports}{manual}
        </>)}
        {card('a_record', Globe, t('acc.a'), t('acc.a_d'), o.ips.length > 0, t('acc.a_need'), <>
          {o.ips.length > 1 ? <label className="flex items-center gap-2"><span className="shrink-0 text-mute">{t('acc.ip')}</span>
            <Select value={c.ip ?? ''} onChange={(e) => set({ ip: e.target.value })}>
              {o.ips.map((x) => <option key={x.ip} value={x.ip}>{x.ip} · {x.via === 'wharf' ? t('acc.via_wharf') : x.via === 'auto' ? t('acc.via_auto') : t('acc.via_iface', { name: x.via })}</option>)}
            </Select></label> : <p className="num text-mute">{o.ips[0]?.ip}</p>}
          {orange}{ports}{manual}
        </>)}
      </>}
      {ddnsNew && <DdnsSetup onClose={() => setDdnsNew(false)} onDone={() => { setDdnsNew(false); void q.reload() }} />}
    </div>
  )
}

// AccessBadge: one short line for lists and titles, the same words everywhere.
export function accessText(a: Pick<SiteAccess, 'mode' | 'proxied' | 'target' | 'published'>, t: (k: string, p?: Record<string, string | number>) => string) {
  const base = t('accb.' + a.mode, { target: a.target ?? '' })
  const parts = [a.proxied && a.mode !== 'tunnel' ? t('accb.proxied') + ' · ' + base : base]
  if (a.published && (a.mode === 'a_record' || a.mode === 'cname_ddns')) parts.push(t('accb.port_open'))
  return parts.join(' · ')
}
