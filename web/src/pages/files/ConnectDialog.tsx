import { Apple, Check, Copy, Globe, HardDrive, Link2, MonitorSmartphone, Trash2, UserPlus } from 'lucide-react'
import { useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Box, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Switch } from '@/components/ui/Field'
import { post } from '@/lib/api'
import { useAuth } from '@/lib/auth'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { SftpButton } from './Sftp'

// ConnectDialog: every way to reach one folder, in one place — a network drive on the LAN
// (SMB: Mac Finder, Windows, phones, Time Machine), WebDAV (an address over HTTPS), SFTP, and
// links to send people.

interface SmbShare { name: string; path: string; write: boolean; users: string[]; guest?: boolean; recycle?: boolean; time_machine?: boolean }
interface SmbUser { name: string; enabled: boolean; note?: string }
interface Dav { name: string; path: string; write: boolean; port: number; user: string }
interface Shares { smb: { installed: boolean; running: boolean; hostname: string } | null; smb_shares: SmbShare[]; smb_users: SmbUser[]; webdav: Dav[]; lan_name: string; lan_ip: string }

const slug = (s: string) => s.toLowerCase().replace(/[^a-z0-9-]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 24) || 'share'

export function ConnectDialog({ path, onClose, onShareLink, onInbox }: { path: string; onClose: () => void; onShareLink: () => void; onInbox?: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const { user } = useAuth()
  const d = useApi<Shares>(`/api/v1/hosts/${host}/net-shares`, [host])
  const reload = () => void d.reload()
  const base = path.split('/').filter(Boolean).pop() ?? 'root'
  const [tab, setTab] = useState<'smb' | 'webdav' | 'sftp' | 'links'>('smb')
  const [copied, setCopied] = useState('')
  const copy = (k: string, v: string) => { void navigator.clipboard?.writeText(v); setCopied(k); setTimeout(() => setCopied(''), 1500) }
  // SMB form
  const [sname, setSname] = useState(base)
  const [write, setWrite] = useState(true)
  const [pick, setPick] = useState<Record<string, boolean>>({})
  const [tm, setTm] = useState(false)
  const [recycle, setRecycle] = useState(true)
  const [nu, setNu] = useState({ name: '', password: '' })
  // WebDAV form
  const [dv, setDv] = useState({ user: slug(user?.username ?? 'me'), password: '', write: true, domain: '' })
  if (!d.data) return null
  const s = d.data
  const where = s.lan_name || s.lan_ip
  const smbHere = s.smb_shares.find((x) => x.path === path)
  const davHere = s.webdav.find((x) => x.path === path)
  const addUser = () => run('smb.user.set', { name: nu.name, password: nu.password, enabled: true }, { host, onDone: () => { setPick({ ...pick, [nu.name]: true }); setNu({ name: '', password: '' }); reload() } })
  const share = () => run('smb.share.set', { name: sname.trim(), path, write, users: Object.keys(pick).filter((k) => pick[k]), recycle, time_machine: tm }, { host, onDone: reload })
  const dav = () => run('webdav.set', { name: slug(base), path, write: dv.write, user: dv.user, password: dv.password }, {
    host, onDone: async (c) => {
      const port = (c.result as { port?: number } | undefined)?.port
      if (dv.domain.trim() && port) await post(`/api/v1/hosts/${host}/changes/site.create`, { domains: [dv.domain.trim().toLowerCase()], target: { type: 'address', upstreams: ['127.0.0.1:' + port] }, tls: { mode: /\.(lan|local|home\.arpa|internal)$/.test(dv.domain) ? 'internal' : 'auto' }, options: { hsts: true, compress: true } }).catch(() => null)
      reload()
    },
  })
  const tabs = [['smb', HardDrive], ['webdav', Globe], ['sftp', MonitorSmartphone], ['links', Link2]] as const
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('conn.title')} description={<span className="num">{path}</span>}>
      <div className="px-4 py-3 text-[13px]" data-connect-dialog>
        <div className="mb-3 flex flex-wrap gap-1.5">
          {tabs.map(([k, Icon]) => {
            const on = (k === 'smb' && smbHere) || (k === 'webdav' && davHere)
            return <button key={k} type="button" onClick={() => setTab(k)} className={cx('flex items-center gap-1.5 rounded-[var(--radius-box)] border px-3 py-1.5', tab === k ? 'border-acc bg-tint font-semibold' : 'border-line hover:border-acc')} data-conn-tab={k}>
              <Icon className="size-4 text-acc" />{t('conn.t_' + k)}{on && <span className="size-1.5 rounded-full bg-ok" />}</button>
          })}
        </div>

        {tab === 'smb' && (smbHere ? <div className="space-y-3">
          <Notice><b>{t('conn.smb_on', { name: smbHere.name })}</b> · {smbHere.write ? t('conn.rw') : t('conn.ro')} · {smbHere.users.join(t('list.sep')) || t('conn.guest')}</Notice>
          <Box title={t('conn.how_connect')}>
            <div className="space-y-2 px-4 py-3">
              {[['mac', `smb://${where}/${smbHere.name}`, Apple], ['win', `\\\\${where}\\${smbHere.name}`, MonitorSmartphone]].map(([k, url]) => (
                <div key={k as string} className="flex items-center gap-2"><span className="w-24 text-mute">{t('conn.os_' + k)}</span><code className="num flex-1 break-all">{url as string}</code>
                  <Button size="sm" variant="ghost" onClick={() => copy(k as string, url as string)}>{copied === k ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}</Button></div>
              ))}
              <p className="text-[12px] text-mute">{t('conn.smb_steps')}</p>
              {smbHere.time_machine && <p className="text-[12px] text-mute">{t('conn.tm_steps')}</p>}
            </div>
          </Box>
          <Button variant="danger" size="sm" onClick={() => run('smb.share.delete', { name: smbHere.name }, { host, onDone: reload })}><Trash2 className="size-3.5" />{t('conn.smb_stop')}</Button>
        </div> : <div className="space-y-3">
          <p className="text-mute">{t('conn.smb_intro')}</p>
          <Field label={t('conn.share_name')} hint={t('conn.share_name_hint', { url: `smb://${where}/${sname}` })}><Input value={sname} onChange={(e) => setSname(e.target.value)} /></Field>
          <div className="flex flex-wrap gap-4"><Switch checked={write} onChange={setWrite} label={t('conn.can_write')} /><Switch checked={recycle} onChange={setRecycle} label={t('conn.recycle')} /><Switch checked={tm} onChange={setTm} label={t('conn.time_machine')} /></div>
          <Field label={t('conn.accounts')} hint={t('conn.accounts_hint')}>
            <div className="flex flex-wrap gap-2">
              {s.smb_users.map((u) => <label key={u.name} className={cx('flex items-center gap-1.5 rounded-[var(--radius-box)] border px-2.5 py-1', pick[u.name] ? 'border-acc bg-tint' : 'border-line')}>
                <input type="checkbox" checked={!!pick[u.name]} onChange={(e) => setPick({ ...pick, [u.name]: e.target.checked })} />{u.name}{!u.enabled && <Pill>{t('conn.disabled')}</Pill>}</label>)}
              {s.smb_users.length === 0 && <span className="text-mute">{t('conn.no_accounts')}</span>}
            </div>
          </Field>
          <div className="flex flex-wrap items-end gap-2 rounded-[var(--radius-box)] border border-dashed border-line p-3">
            <UserPlus className="mb-2 size-4 text-acc" />
            <Field label={t('conn.new_account')}><Input className="w-40" value={nu.name} onChange={(e) => setNu({ ...nu, name: e.target.value.toLowerCase().replace(/[^a-z0-9_-]/g, '') })} placeholder={slug(user?.username ?? 'mac')} /></Field>
            <Field label={t('conn.password')} hint={t('conn.password_hint')}><Input type="password" className="w-44" value={nu.password} onChange={(e) => setNu({ ...nu, password: e.target.value })} autoComplete="new-password" /></Field>
            <Button size="sm" disabled={!/^[a-z][a-z0-9_-]{0,24}$/.test(nu.name) || nu.password.length < 8} onClick={addUser}>{t('conn.add_account')}</Button>
          </div>
          <Notice>{t('conn.lan_only')}</Notice>
          <Button variant="primary" disabled={!sname.trim() || !Object.values(pick).some(Boolean)} onClick={share} data-testid="smb-share">{t('conn.smb_share')}</Button>
        </div>)}

        {tab === 'webdav' && (davHere ? <div className="space-y-3">
          <Notice><b>{t('conn.dav_on')}</b> · {davHere.write ? t('conn.rw') : t('conn.ro')} · {t('conn.dav_user', { user: davHere.user })}</Notice>
          <p className="text-mute">{t('conn.dav_where', { port: davHere.port })}</p>
          <Button variant="danger" size="sm" onClick={() => run('webdav.delete', { name: davHere.name }, { host, onDone: reload })}><Trash2 className="size-3.5" />{t('conn.dav_stop')}</Button>
        </div> : <div className="space-y-3">
          <p className="text-mute">{t('conn.dav_intro')}</p>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('conn.dav_account')}><Input value={dv.user} onChange={(e) => setDv({ ...dv, user: e.target.value.toLowerCase().replace(/[^a-z0-9_-]/g, '') })} /></Field>
            <Field label={t('conn.password')} hint={t('conn.password_hint')}><Input type="password" value={dv.password} onChange={(e) => setDv({ ...dv, password: e.target.value })} autoComplete="new-password" /></Field>
          </div>
          <Field label={t('conn.dav_domain')} hint={t('conn.dav_domain_hint')}><Input className="num" placeholder={'dav.' + (s.lan_name || 'server.lan')} value={dv.domain} onChange={(e) => setDv({ ...dv, domain: e.target.value })} /></Field>
          <Switch checked={dv.write} onChange={(v) => setDv({ ...dv, write: v })} label={t('conn.can_write')} />
          <Button variant="primary" disabled={!dv.user || dv.password.length < 8} onClick={dav}>{t('conn.dav_start')}</Button>
        </div>)}

        {tab === 'sftp' && <div className="space-y-3"><p className="text-mute">{t('conn.sftp_intro')}</p><SftpButton dir={path} /></div>}

        {tab === 'links' && <div className="space-y-2">
          <button type="button" onClick={onShareLink} className="flex w-full items-start gap-3 rounded-[var(--radius-box)] border border-line p-3 text-left hover:border-acc"><Link2 className="mt-0.5 size-4 text-acc" /><span><b>{t('conn.share_link')}</b><span className="block text-[12.5px] text-mute">{t('conn.share_link_d')}</span></span></button>
          {onInbox && <button type="button" onClick={onInbox} className="flex w-full items-start gap-3 rounded-[var(--radius-box)] border border-line p-3 text-left hover:border-acc" data-inbox-open><UserPlus className="mt-0.5 size-4 text-acc" /><span><b>{t('conn.inbox')}</b><span className="block text-[12.5px] text-mute">{t('conn.inbox_d')}</span></span></button>}
        </div>}
      </div>
    </Dialog>
  )
}
