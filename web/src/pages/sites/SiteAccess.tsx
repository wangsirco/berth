import { Check, CircleAlert, Loader2 } from 'lucide-react'
import { useState } from 'react'
import { AccessPicker, accessText } from '@/components/access/AccessPicker'
import type { AccessChoice, SiteAccess as Access } from '@/components/access/access'
import { useChange } from '@/components/change/ChangeDialog'
import { Box, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import type { Site } from './types'

// SiteAccess: how this site is reached, as it really is (what each name's DNS says, whether
// the router forwards 443, the certificate and real-IP settings that go with it), and one
// button to move it to another way — DNS, tunnel, router and site settings change together.
export function SiteAccess({ s, host, manage }: { s: Site; host: string; manage: boolean }) {
  const t = useT()
  const run = useChange()
  const d = useApi<Access>(`/api/v1/hosts/${host}/sites/${s.id}/access`, [host, s.id])
  useEvents(['change.done'], () => void d.reload())
  const [editing, setEditing] = useState(false)
  const [choice, setChoice] = useState<AccessChoice | null>(null)
  if (d.error) return <Notice tone="bad">{d.error.message}</Notice>
  if (!d.data) return <Box title={t('sitep.s_access')}><div className="flex items-center gap-2 p-4 text-[13px] text-mute"><Loader2 className="size-3.5 animate-spin" />{t('acc.looking')}</div></Box>
  const a = d.data
  const ok = a.mode === 'tunnel' || a.mode === 'cname_ddns' || a.mode === 'a_record' || a.mode === 'lan'
  const needsPorts = (a.mode === 'a_record' || a.mode === 'cname_ddns') && !a.published
  const apply = () => choice && run('site.access.set', { id: s.id, ...choice }, { host, onDone: () => { setEditing(false); void d.reload() } })
  return (
    <Box title={t('sitep.s_access')} right={manage && !editing && <Button size="sm" onClick={() => { setChoice(null); setEditing(true) }}>{t('acc.switch')}</Button>}>
      <div className="space-y-3 px-4 py-3 text-[13px]">
        <div className="flex flex-wrap items-center gap-2">
          {ok ? <Check className="size-4 text-ok" /> : <CircleAlert className="size-4 text-warn" />}
          <b>{accessText(a, t)}</b>
          {a.real_ip && <Pill>{t('acc.real_ip_on')}</Pill>}
          {a.tls && <Pill>{t('sites.tls_' + a.tls)}</Pill>}
        </div>
        {!ok && <p className="text-warn">{t('acc.state_' + a.mode)}</p>}
        {a.names.some((n) => n.lan_dns === 'missing') && manage && <div className="flex flex-wrap items-center gap-2 text-warn">{t('acc.lan_dns_fix_hint')}
          <Button size="sm" onClick={() => run('site.access.set', { id: s.id, mode: a.mode === 'lan' ? 'lan' : (a.mode as AccessChoice['mode']) }, { host, onDone: () => void d.reload() })}>{t('acc.fix')}</Button></div>}
        {needsPorts && <p className="text-warn">{a.options.wharf ? t('acc.ports_missing_wharf') : t('acc.ports_by_hand', { ip: a.options.lan_ip || '…' })}</p>}
        <div className="rounded-[var(--radius-box)] border border-line">
          {a.names.map((n) => (
            <div key={n.name} className="flex flex-wrap items-center gap-2 border-b border-line px-3 py-1.5 text-[12.5px] last:border-b-0">
              <span className="num min-w-40 font-medium">{n.name}</span>
              <span className={cx(n.mode === 'elsewhere' || n.mode === 'none' ? 'text-warn' : 'text-mute')}>{accessText({ mode: n.mode, proxied: n.proxied, target: n.target }, t)}</span>
              {!n.account && n.mode !== 'lan' && <span className="text-mute">· {t('acc.no_account_short')}</span>}
              {n.lan_dns === 'ok' && <span className="text-mute">· {t('acc.lan_dns_ok', { ip: n.target ?? '' })}</span>}
              {n.lan_dns === 'missing' && <span className="text-warn">· {t('acc.lan_dns_missing')}</span>}
            </div>
          ))}
        </div>
        {editing && <>
          <AccessPicker host={host} names={s.domains} value={choice ?? { mode: (ok ? a.mode : a.options.recommend) as AccessChoice['mode'], proxied: a.proxied, ddns: a.mode === 'cname_ddns' ? a.target : undefined, ip: a.mode === 'a_record' ? a.target : undefined }}
            onChange={setChoice} data={a} />
          <div className="flex gap-2">
            <Button variant="primary" disabled={!choice} onClick={apply}>{t('acc.apply')}</Button>
            <Button onClick={() => setEditing(false)}>{t('common.cancel')}</Button>
          </div>
          <p className="text-[12px] text-mute">{t('acc.apply_note')}</p>
        </>}
      </div>
    </Box>
  )
}
