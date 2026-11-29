import { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Button } from '@/components/ui/Button'
import { Dialog, Drawer } from '@/components/ui/Dialog'
import { Box, Dot, Empty, Notice, Pill, Row } from '@/components/ui/Box'
import { Field, Input, Segmented, Textarea } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { errText, post } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { bytes, datetime, duration, rate } from '@/lib/format'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import { openTerminal } from '@/pages/terminal/store'
import { NewSiteDialog } from '@/pages/sites/NewSiteDialog'
import { Copy } from 'lucide-react'
import { FlowsView } from '@/components/FlowsView'
import { ReauthProvider, useReauth } from '../account/reauth'
import { openVmScreen } from './ScreenPage'
import { PveSection } from './PvePanel'
import { NetworkBox, PermsBox, type VmNet, type VmPerms } from './VmNetwork'
import { colorFor, cores, lastOf, Legend, LineChart, MiniSpark, UseBar, useVmUsage, type UsageMap, type VMUsage } from './VmUsage'

interface VmStatus { installed: boolean; running: boolean; kvm: boolean; vms: boolean; containers: boolean; network: boolean; page_size: number; arch: string; supported: boolean; version?: string; problems?: string[] }
interface Img { alias: string; os: string; name: string; vm: boolean; cloud: boolean; default?: boolean }
interface Inst {
  name: string; type: 'container' | 'virtual-machine'; status: string; description?: string; created_at: string; image?: string
  cpus?: string; memory?: string; disk?: string; ipv4: string[]; mem_used?: number; disk_used?: number
  snapshots: { name: string; created_at: string }[]; forwards: { name: string; proto: string; host_port: number; target_port: number }[]
  net?: VmNet; perms?: VmPerms; vnc?: boolean; agent?: boolean; booted_at?: number; processes?: number
}
interface Data { status: VmStatus; images: Img[]; items: Inst[]; has_password: Record<string, boolean>; sizes: Record<string, [number, number, number]>; my_keys: number; agent_fix?: string }

const running = (i: Inst) => i.status === 'Running'
// a VM whose incus-agent never answered: Incus then knows no address outside NAT and no shell opens
const noAgent = (i: Inst) => i.type === 'virtual-machine' && running(i) && i.agent === false && !!i.booted_at && Date.now() / 1000 - i.booted_at > 90
const shellOK = (i: Inst) => i.type !== 'virtual-machine' || i.agent !== false

// AddrTag says which network an address is on, so 10.x behind NAT does not look like a mistake
function AddrTag({ i }: { i: Inst }) {
  const t = useT()
  const m = i.net?.mode
  if (m !== 'nat' && m !== 'lan') return null
  return <span title={t('vms.addr_' + m + '_d')} className={cx('ml-1.5 rounded px-1 py-px align-[1px] text-[10.5px] font-medium', m === 'lan' ? 'bg-ok/15 text-ok' : 'bg-line text-mute')}>{t('vms.addr_' + m)}</span>
}

function addrText(i: Inst, t: ReturnType<typeof useT>) {
  if (i.ipv4[0]) return i.ipv4[0]
  if (!running(i)) return t('vms.no_ip')
  return noAgent(i) ? t('vms.addr_unknown') : i.net?.mode === 'lan' ? t('vmnet.lan_waiting') : t('vms.no_ip')
}

// ScreenButton opens the screen, or offers to turn it on (one restart) for machines made before it existed
function ScreenButton({ i, variant }: { i: Inst; variant?: 'primary' | 'ghost' }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  return i.vnc
    ? <Button size="sm" variant={variant} title={t('vms.screen_d')} onClick={() => openVmScreen(host, i.name)}>{t('vms.screen')}</Button>
    : <Button size="sm" variant={variant} title={t('vms.screen_enable_d')} onClick={() => run('vm.screen.enable', { name: i.name }, { host })}>{t('action.vm.screen.enable')}</Button>
}
const kindLabel = (i: Inst, t: ReturnType<typeof useT>) => (i.type === 'virtual-machine' ? t('vms.type_vm') : t('vms.type_ct'))

export default function VmsPage() {
  return <ReauthProvider><Vms /></ReauthProvider>
}

function Vms() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const { user } = useAuth()
  const manage = can(user, 'vms.manage')
  const d = useApi<Data>(`/api/v1/hosts/${host}/vms`, [host])
  useEvents(['change.done', 'task.update'], () => void d.reload())
  // a machine that just started gets its address a few seconds later: keep looking until it has one
  const waiting = d.data?.items.some((i) => running(i) && i.ipv4.length === 0) ?? false
  useInterval(() => void d.reload(), waiting ? 5000 : null)
  const [creating, setCreating] = useState(false)
  const [open, setOpen] = useState<string | null>(null)
  const [made, setMade] = useState<string | null>(null)
  const usageAll = useVmUsage(!!d.data?.status.running && (d.data?.items.length ?? 0) > 0)
  if (!d.data) return d.error ? <Notice tone="bad">{d.error.message}</Notice> : <div className="p-6 text-[13px] text-mute">{t('common.loading')}</div>
  const st = d.data.status
  if (!st.running) {
    return (
      <div className="space-y-4">
      <Box title={t('nav.vms')}>
        <Empty title={st.installed ? t('vms.not_running') : t('vms.not_installed')} action={manage && st.supported ? (
          <Button variant="primary" onClick={() => run('vm.install', {}, { host, onDone: () => void d.reload() })}>{t('action.vm.install')}</Button>) : undefined}>
          <span className="block max-w-xl">{t('vms.install_hint')}</span>
          {!st.kvm && <span className="mt-2 block text-warn">{t('vms.no_kvm_hint')}</span>}
        </Empty>
      </Box>
      <PveSection />
      </div>
    )
  }
  const items = d.data.items
  const inst = items.find((i) => i.name === open)
  const usage = usageAll
  return (
    <div className="space-y-4">
      {(st.problems?.length ?? 0) > 0 && manage && <Notice tone="warn"><div className="flex flex-wrap items-center gap-2"><span>{t('vms.problems')}</span>
        <Button size="sm" onClick={() => run('vm.install', {}, { host, onDone: () => void d.reload() })}>{t('vms.fix')}</Button></div></Notice>}
      <VmOverview items={items} usage={usage} />
      <div className="flex items-center gap-2">
        <h2 className="text-[15px] font-semibold">{t('nav.vms')}</h2><span className="text-[12.5px] text-mute">{items.length}</span>
        {manage && <Button size="sm" variant="primary" className="ml-auto" onClick={() => setCreating(true)}>{t('vms.new')}</Button>}
      </div>
      {items.length === 0 && <Box><Empty title={t('vms.none')} action={manage ? <Button variant="primary" onClick={() => setCreating(true)}>{t('vms.new')}</Button> : undefined}>{t('vms.none_hint')}</Empty></Box>}
      <div className="grid gap-3.5 sm:grid-cols-2 xl:grid-cols-3" data-vm-cards>
        {items.map((i) => <VmCard key={i.name} i={i} names={items.map((x) => x.name)} hist={usage[i.name] ?? []} manage={manage} onOpen={() => setOpen(i.name)} />)}
      </div>
      <PveSection />
      {creating && <CreateDialog data={d.data} onClose={() => setCreating(false)} onDone={(name) => { setCreating(false); void d.reload(); setMade(name) }} />}
      {made && <CreatedDialog inst={items.find((i) => i.name === made)} name={made} onScreen={() => openVmScreen(host, made)} onClose={() => { setMade(null); setOpen(made) }} />}
      {inst && !made && <VmDrawer usage={usage[inst.name] ?? []} inst={inst} agentFix={d.data.agent_fix ?? ''} hasPassword={!!d.data.has_password[inst.name]} onClose={() => setOpen(null)} />}
    </div>
  )
}

function CreateDialog({ data, onClose, onDone }: { data: Data; onClose: () => void; onDone: (name: string) => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const def = data.images.find((i) => i.default) ?? data.images[0]
  const [img, setImg] = useState(def)
  const [vm, setVm] = useState(false)
  const [size, setSize] = useState('small')
  const [custom, setCustom] = useState({ cpus: 2, memory_mb: 2048, disk_gb: 20 })
  const used = useMemo(() => new Set(data.items.map((i) => i.name)), [data.items])
  const suggest = (os: string) => { for (let n = 1; ; n++) { const c = `${os}-${n}`; if (!used.has(c)) return c } }
  const [name, setName] = useState(suggest(def.os))
  const [touched, setTouched] = useState(false)
  const pick = (i: Img) => { setImg(i); if (!i.vm) setVm(false); if (!touched) setName(suggest(i.os)) }
  const canVM = data.status.vms && img.vm
  // how root logs in: keys (mine, picked, plus one pasted), a password (generated or own), SSH with the password or not
  const myKeys = useApi<{ items: { id: number; name: string; key: string }[] }>('/api/v1/me/ssh-keys', [])
  const keys = myKeys.data?.items ?? []
  const [unpicked, setUnpicked] = useState<Set<number>>(new Set())
  const [extraKey, setExtraKey] = useState('')
  const [pwMode, setPwMode] = useState<'auto' | 'own'>('auto')
  const [pw, setPw] = useState('')
  const [pwSSHSet, setPwSSH] = useState<boolean | null>(null)
  const nKeys = keys.length - unpicked.size + (extraKey.trim() ? 1 : 0)
  const pwSSH = pwSSHSet ?? nKeys === 0
  const login = img.cloud ? { key_ids: keys.filter((k) => !unpicked.has(k.id)).map((k) => k.id), ...(extraKey.trim() ? { ssh_key: extraKey.trim() } : {}), ...(pwMode === 'own' ? { password: pw } : {}), password_ssh: pwSSH } : {}
  const loginBad = img.cloud && pwMode === 'own' && pw.length < 8
  const params = { name, image: img.alias, vm, size, ...(size === 'custom' ? custom : {}), ...login }
  const lan = useApi<{ ports: { name: string; wireless: boolean; bridge: boolean; default: boolean }[] }>(`/api/v1/hosts/${host}/vms-lan`, [host])
  const lanPort = (lan.data?.ports ?? []).find((p) => !p.wireless || p.bridge)
  const [netMode, setNetMode] = useState<'nat' | 'lan'>('nat')
  return (
    <Dialog open wide onOpenChange={(o) => !o && onClose()} title={t('vms.new')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={!name || loginBad} onClick={() => run('vm.create', { ...params, ...(netMode === 'lan' && lanPort ? { lan: lanPort.name } : {}) }, {
          host,
          onStart: onClose, // the form closes as soon as the change is accepted; the task log shows progress
          onDone: (c) => { if (c.status === 'done') onDone(name) },
        })}>{t('action.vm.create')}</Button></>}>
      <div className="space-y-4 px-4 py-3 text-[13px]">
        <div>
          <div className="mb-1.5 font-semibold">{t('vms.system')}</div>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {data.images.map((i) => (
              <button key={i.alias} onClick={() => pick(i)} className={cx('rounded-[var(--radius-box)] border p-2 text-left', img.alias === i.alias ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
                <div className="font-semibold">{i.name}</div>
                <div className="text-[11.5px] text-mute">{i.vm ? t('vms.ct_and_vm') : t('vms.ct_only')}</div>
              </button>
            ))}
          </div>
        </div>
        <Field label={t('vms.kind')} hint={vm ? t('vms.kind_vm_hint') : t('vms.kind_ct_hint')}>
          <Segmented value={vm ? 'vm' : 'ct'} options={[{ value: 'ct', label: t('vms.type_ct') }, ...(canVM ? [{ value: 'vm', label: t('vms.type_vm') }] : [])]} onChange={(v) => setVm(v === 'vm')} />
        </Field>
        <div>
          <div className="mb-1.5 font-semibold">{t('vms.size')}</div>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
            {(['small', 'medium', 'large'] as const).map((s) => {
              const [c, m, g] = data.sizes[s]
              return (
                <button key={s} onClick={() => setSize(s)} className={cx('rounded-[var(--radius-box)] border p-2 text-left', size === s ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
                  <div className="font-semibold">{t('vms.size_' + s)}</div>
                  <div className="num text-[11.5px] text-mute">{c} {t('vms.cpu_unit')} · {m >= 1024 ? m / 1024 + ' GB' : m + ' MB'} · {g} GB</div>
                </button>
              )
            })}
            <button onClick={() => setSize('custom')} className={cx('rounded-[var(--radius-box)] border p-2 text-left', size === 'custom' ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
              <div className="font-semibold">{t('vms.size_custom')}</div><div className="text-[11.5px] text-mute">{t('vms.size_custom_hint')}</div>
            </button>
          </div>
          {size === 'custom' && <div className="mt-2 grid grid-cols-3 gap-2">
            <Field label={t('vms.cpus')}><Input type="number" min={1} value={custom.cpus} onChange={(e) => setCustom({ ...custom, cpus: Number(e.target.value) })} /></Field>
            <Field label={t('vms.memory_mb')}><Input type="number" min={128} step={128} value={custom.memory_mb} onChange={(e) => setCustom({ ...custom, memory_mb: Number(e.target.value) })} /></Field>
            <Field label={t('vms.disk_gb')}><Input type="number" min={2} value={custom.disk_gb} onChange={(e) => setCustom({ ...custom, disk_gb: Number(e.target.value) })} /></Field>
          </div>}
        </div>
        <Field label={t('vmnet.title')} hint={netMode === 'lan' ? t('vmnet.create_lan_hint', { port: lanPort?.name ?? '' }) : t('vmnet.create_nat_hint')}>
          <Segmented value={netMode} onChange={setNetMode} options={[{ value: 'nat', label: t('vmnet.m_nat') }, ...(lanPort ? [{ value: 'lan' as const, label: t('vmnet.m_lan') }] : [])]} />
        </Field>
        <Field label={t('vms.name')} hint={t('vms.name_hint')}><Input className="num" value={name} onChange={(e) => { setTouched(true); setName(e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, '')) }} /></Field>
        {img.cloud ? <div className="space-y-3 rounded-[var(--radius-box)] border border-line p-3">
          <div className="font-semibold">{t('vms.login')} <span className="font-normal text-mute">· root</span></div>
          <div>
            <div className="mb-1 text-[12.5px] font-medium">{t('vms.login_keys_t')}</div>
            {keys.length === 0 && <p className="text-[12px] text-mute">{t('vms.login_no_keys')}</p>}
            {keys.map((k) => (
              <label key={k.id} className="flex items-center gap-2 py-0.5 text-[12.5px]">
                <input type="checkbox" checked={!unpicked.has(k.id)} onChange={(e) => { const n = new Set(unpicked); if (e.target.checked) n.delete(k.id); else n.add(k.id); setUnpicked(n) }} />
                <span>{k.name}</span><span className="num truncate text-mute">{k.key}</span>
              </label>
            ))}
            <Textarea className="num mt-1.5 text-[12px]" rows={2} placeholder={t('vms.login_paste_key')} value={extraKey} onChange={(e) => setExtraKey(e.target.value)} />
          </div>
          <Field label={t('vms.login_pw')} hint={pwMode === 'auto' ? t('vms.login_pw_auto_d') : t('vms.login_pw_own_d')}>
            <div className="flex flex-wrap items-center gap-2">
              <Segmented value={pwMode} onChange={setPwMode} options={[{ value: 'auto', label: t('vms.login_pw_auto') }, { value: 'own', label: t('vms.login_pw_own') }]} />
              {pwMode === 'own' && <Input className="num w-56" type="text" autoComplete="new-password" value={pw} placeholder={t('vms.login_pw_min')} onChange={(e) => setPw(e.target.value)} />}
            </div>
          </Field>
          <label className="flex items-start gap-2 text-[12.5px]">
            <input type="checkbox" className="mt-0.5" checked={pwSSH} onChange={(e) => setPwSSH(e.target.checked)} />
            <span>{t('vms.login_pw_ssh')}<span className="block text-mute">{nKeys > 0 ? t('vms.login_pw_ssh_keys') : t('vms.login_pw_ssh_nokeys')}</span></span>
          </label>
        </div> : <Notice>{t('vms.login_console')}</Notice>}
      </div>
    </Dialog>
  )
}

// CreatedDialog: what is needed to log in, shown once right after the machine is made
function CreatedDialog({ inst: i, name, onScreen, onClose }: { inst?: Inst; name: string; onScreen: () => void; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const [login, setLogin] = useState<{ user: string; password: string } | null>(null)
  const [none, setNone] = useState(false)
  useEffect(() => {
    post<{ user: string; password: string }>(`/api/v1/hosts/${host}/vms/${name}/first-login`).then(setLogin).catch(() => setNone(true))
  }, [host, name])
  const ip = i?.ipv4[0]
  const kv = (k: string, v: React.ReactNode) => <div className="flex gap-3 py-1 text-[13px]"><span className="w-24 shrink-0 text-mute">{k}</span><span className="min-w-0 flex-1">{v}</span></div>
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('vms.made', { name })}
      footer={<>{i?.type === 'virtual-machine' && i.vnc && <Button onClick={onScreen}>{t('vms.screen')}</Button>}
        <Button className="ml-auto" variant="primary" onClick={onClose}>{t('vms.made_ok')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <div>
          {kv(t('vms.address'), <span className="num">{i ? addrText(i, t) : t('vms.no_ip')}{i && <AddrTag i={i} />}</span>)}
          {kv(t('vms.user'), <span className="num select-all">root</span>)}
          {login && kv(t('vms.password'), <span className="num select-all font-semibold">{login.password}</span>)}
          {ip && kv('SSH', <span className="num select-all text-[12.5px]">{i?.net?.mode === 'lan' ? `ssh root@${ip}` : `ssh -J root@${location.hostname} root@${ip}`}</span>)}
        </div>
        {login && <Notice tone="warn">{t('vms.made_once')}</Notice>}
        {none && <Notice>{t('vms.made_no_pw')}</Notice>}
      </div>
    </Dialog>
  )
}

function VmDrawer({ inst: i, usage, agentFix, hasPassword, onClose }: { inst: Inst; usage: VMUsage[]; agentFix: string; hasPassword: boolean; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const reauth = useReauth()
  const { host } = useHost()
  const { user } = useAuth()
  const manage = can(user, 'vms.manage')
  const [pw, setPw] = useState('')
  const [err, setErr] = useState('')
  const [site, setSite] = useState(false)
  const [resize, setResize] = useState(false)
  const [clone, setClone] = useState(false)
  const nav = useNavigate()
  const ip = i.ipv4[0]
  const isVM = i.type === 'virtual-machine'
  const kv = (k: string, v: React.ReactNode) => <div className="flex gap-3 py-1 text-[13px]"><span className="w-24 shrink-0 text-mute">{k}</span><span className="min-w-0 flex-1">{v}</span></div>
  const showPw = async () => {
    setErr('')
    try { const r = await reauth(() => post<{ password: string }>(`/api/v1/hosts/${host}/vms/${i.name}/password`)); setPw(r.password) } catch (e) { setErr(errText(e)) }
  }
  return (
    <Drawer open onOpenChange={(o) => !o && onClose()} title={<span className="flex items-center gap-2">{i.name}<Pill tone={isVM ? 'acc' : undefined}>{kindLabel(i, t)}</Pill></span>}>
      <div className="space-y-4 p-4">
        {err && <Notice tone="bad">{err}</Notice>}
        <VmResources i={i} usage={usage} />
        {manage && <div className="flex flex-wrap gap-2">
          {running(i) ? <>
            {isVM && <ScreenButton i={i} variant="primary" />}
            {can(user, 'terminal.use') && shellOK(i) && <Button size="sm" variant={isVM ? undefined : 'primary'} onClick={() => openTerminal({ target: 'instance', container: i.name })}>{t('vms.shell')}</Button>}
            {ip && can(user, 'sites.manage') && <Button size="sm" onClick={() => setSite(true)}>{t('vms.make_site')}</Button>}
            {ip && host === 'local' && can(user, 'remote.use') && <Button size="sm" onClick={() => nav(`/${host}/remote?` + new URLSearchParams({ add: 'rdp', name: i.name, addr: ip, group: t('nav.vms') }))}>{t('vms.remote_desktop')}</Button>}
            <Button size="sm" onClick={() => run('vm.restart', { name: i.name }, { host })}>{t('action.vm.restart')}</Button>
            <Button size="sm" onClick={() => run('vm.stop', { name: i.name }, { host })}>{t('action.vm.stop')}</Button>
            <Button size="sm" variant="ghost" onClick={() => run('vm.kill', { name: i.name }, { host })}>{t('action.vm.kill')}</Button>
          </> : <Button size="sm" variant="primary" onClick={() => run('vm.start', { name: i.name }, { host })}>{t('action.vm.start')}</Button>}
        </div>}
        {noAgent(i) && <Notice tone="warn">
          <div className="space-y-2">
            <div>{t('vms.no_agent', { mode: i.net?.mode === 'lan' ? t('vms.no_agent_lan') : '' })}</div>
            <div>{t(i.vnc ? 'vms.no_agent_how' : 'vms.no_agent_how_noscreen', { mac: i.net?.mac ?? '' })}</div>
            <div className="flex items-start gap-2">
              <code className="num block min-w-0 flex-1 select-all break-all rounded bg-bg px-2 py-1.5 text-[11.5px]" data-agent-fix>{agentFix}</code>
              <button type="button" aria-label={t('common.copy')} className="mt-1 text-mute hover:text-fg" onClick={() => void navigator.clipboard?.writeText(agentFix)}><Copy className="size-3.5" /></button>
            </div>
            {!i.vnc && manage && <Button size="sm" onClick={() => run('vm.screen.enable', { name: i.name }, { host })}>{t('action.vm.screen.enable')}</Button>}
          </div>
        </Notice>}
        <div>
          {kv(t('vms.status'), <span className="flex items-center gap-1.5"><Dot state={running(i) ? 'ok' : 'off'} />{t('vms.st_' + i.status.toLowerCase())}</span>)}
          {kv(t('vms.system'), i.image || '—')}
          {kv(t('vms.size'), <span className="num">{i.cpus ?? '—'} {t('vms.cpu_unit')} · {i.memory ?? '—'} · {i.disk ?? '—'}{manage && <button className="ml-2 text-acc hover:underline" onClick={() => setResize(true)}>{t('vms.change')}</button>}</span>)}
          {running(i) && kv(t('vms.usage'), <span className="num">{i.mem_used ? t('vms.mem_used', { v: bytes(i.mem_used) }) : '—'}{(i.disk_used ?? 0) > 1 << 20 ? ' · ' + t('vms.disk_used', { v: bytes(i.disk_used) }) : '' /* btrfs pools report next to nothing: better no number than a wrong one */}</span>)}
          {kv(t('vms.address'), <span className="num">{addrText(i, t)}<AddrTag i={i} />{!ip && i.net?.mode === 'lan' && i.net.mac && <span className="ml-2 text-[12px] text-mute">MAC {i.net.mac}</span>}</span>)}
          {ip && kv('SSH', <div className="num space-y-1 text-[12px]">
            {i.net?.mode === 'lan'
              ? <div><span className="text-mute">{t('vms.ssh_from_lan')}</span> <span className="select-all">ssh root@{ip}</span></div>
              : <><div><span className="text-mute">{t('vms.ssh_here')}</span> <span className="select-all">ssh root@{ip}</span></div>
                <div><span className="text-mute">{t('vms.ssh_from_pc')}</span> <span className="select-all">ssh -J root@{location.hostname} root@{ip}</span></div></>}
          </div>)}
          {hasPassword && kv(t('vms.password'), pw ? <span className="num select-all">{pw}</span> : <button className="text-acc hover:underline" onClick={() => void showPw()}>{t('vms.show_password')}</button>)}
          {kv(t('vms.created'), datetime(Date.parse(i.created_at) / 1000))}
        </div>

        <NetworkBox inst={i} manage={manage} />
        <Box title={t('flows.tab')}><FlowsView obj={'vm:' + i.name} /></Box>
        <Box title={t('vms.snapshots')} count={i.snapshots.length} right={manage && <Button size="sm" onClick={() => run('vm.snapshot', { name: i.name }, { host })}>{t('action.vm.snapshot')}</Button>}>
          {i.snapshots.length === 0 && <div className="px-4 py-3 text-[12.5px] text-mute">{t('vms.no_snapshots')}</div>}
          {[...i.snapshots].reverse().map((s) => (
            <Row key={s.name}>
              <span className="num min-w-0 flex-1 truncate text-[13px]">{s.name}</span>
              <span className="num text-[12px] text-mute">{datetime(Date.parse(s.created_at) / 1000)}</span>
              {manage && <><Button size="sm" variant="ghost" onClick={() => run('vm.restore', { name: i.name, snapshot: s.name }, { host })}>{t('action.vm.restore')}</Button>
                <Button size="sm" variant="ghost" onClick={() => run('vm.snapshot.delete', { name: i.name, snapshot: s.name }, { host })}>{t('common.delete')}</Button></>}
            </Row>
          ))}
        </Box>

        <PermsBox inst={i} manage={manage} />

        {manage && <div className="flex flex-wrap gap-2 border-t border-line pt-3">
          <Button size="sm" variant="ghost" onClick={() => setClone(true)}>{t('action.vm.clone')}</Button>
          <Button size="sm" variant="ghost" onClick={() => run('vm.delete', { name: i.name }, { host, confirmName: i.name, onDone: onClose })}>{t('action.vm.delete')}</Button>
        </div>}
      </div>
      {site && ip && <NewSiteDialog preset={{ type: 'address', upstreams: [ip + ':80'] }} onClose={() => setSite(false)} onDone={() => setSite(false)} />}
      {resize && <ResizeDialog inst={i} onClose={() => setResize(false)} />}
      {clone && <CloneDialog inst={i} onClose={() => setClone(false)} />}
    </Drawer>
  )
}

const num = (s?: string) => Number((s ?? '').replace(/[^0-9]/g, '')) || 0
const memMB = (s?: string) => (!s ? 0 : s.endsWith('GiB') ? num(s) * 1024 : num(s))

function ResizeDialog({ inst, onClose }: { inst: Inst; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [v, setV] = useState({ cpus: num(inst.cpus) || 1, memory_mb: memMB(inst.memory) || 512, disk_gb: num(inst.disk) || 10 })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('kind.vm.resize')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" onClick={() => run('vm.resize', { name: inst.name, ...v }, { host, onDone: onClose })}>{t('action.vm.resize')}</Button></>}>
      <div className="grid grid-cols-3 gap-2 px-4 py-3">
        <Field label={t('vms.cpus')}><Input type="number" min={1} value={v.cpus} onChange={(e) => setV({ ...v, cpus: Number(e.target.value) })} /></Field>
        <Field label={t('vms.memory_mb')}><Input type="number" min={128} step={128} value={v.memory_mb} onChange={(e) => setV({ ...v, memory_mb: Number(e.target.value) })} /></Field>
        <Field label={t('vms.disk_gb')} hint={t('vms.disk_grow_only')}><Input type="number" min={num(inst.disk) || 2} value={v.disk_gb} onChange={(e) => setV({ ...v, disk_gb: Number(e.target.value) })} /></Field>
      </div>
    </Dialog>
  )
}

function CloneDialog({ inst, onClose }: { inst: Inst; onClose: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [to, setTo] = useState(inst.name + '-copy')
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('action.vm.clone')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" onClick={() => run('vm.clone', { name: inst.name, to }, { host, onDone: onClose })}>{t('action.vm.clone')}</Button></>}>
      <div className="px-4 py-3"><Field label={t('vms.clone_name')}><Input className="num" value={to} onChange={(e) => setTo(e.target.value.toLowerCase())} /></Field></div>
    </Dialog>
  )
}

// ---- overview: what all machines use, at the top of the page ----
function VmOverview({ items, usage }: { items: Inst[]; usage: UsageMap }) {
  const t = useT()
  const { host } = useHost()
  const hostInfo = useApi<{ host: { cores: number; mem_total: number } }>(`/api/v1/hosts/${host}/overview`, [host])
  const names = items.map((i) => i.name)
  const on = items.filter(running)
  const cpuGiven = items.reduce((a, i) => a + (Number(i.cpus) || 0), 0)
  const now = items.map((i) => lastOf(usage[i.name]))
  const cpuBusy = now.reduce((a, u) => a + (u?.cpu ?? 0), 0)
  const memGiven = now.reduce((a, u) => a + (u?.mem_total ?? 0), 0)
  const memUsed = on.reduce((a, i) => a + (lastOf(usage[i.name])?.mem_used ?? i.mem_used ?? 0), 0)
  const diskUsed = items.reduce((a, i) => a + (i.disk_used ?? 0), 0)
  const hc = hostInfo.data?.host
  const cpuSeries = names.map((n) => ({ name: n, color: colorFor(names, n), points: (usage[n] ?? []).map((u) => ({ ts: u.ts, v: u.cpu })) }))
  const memSeries = names.map((n) => ({ name: n, color: colorFor(names, n), points: (usage[n] ?? []).map((u) => ({ ts: u.ts, v: u.mem_used })) }))
  const tile = (label: string, big: React.ReactNode, sub?: React.ReactNode) => (
    <div className="rounded-[var(--radius-box)] border border-line bg-card px-3.5 py-3">
      <div className="text-[12px] text-mute">{label}</div>
      <div className="num text-[20px] font-semibold">{big}</div>
      {sub && <div className="num text-[11.5px] text-mute">{sub}</div>}
    </div>
  )
  if (items.length === 0) return null
  return (
    <section className="space-y-3" data-vm-overview>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-5">
        {tile(t('vmu.running'), `${on.length} / ${items.length}`)}
        {tile(t('vmu.cpu_busy'), t('vmu.cores_v', { v: cores(cpuBusy) }), t('vmu.cpu_given', { n: cpuGiven || '—', host: hc?.cores ?? '—' }))}
        {tile(t('vmu.mem_used'), bytes(memUsed), memGiven ? t('vmu.of_given', { v: bytes(memGiven) }) : undefined)}
        {tile(t('vmu.mem_host'), hc ? Math.round((memGiven / Math.max(1, hc.mem_total)) * 100) + '%' : '—', hc ? t('vmu.mem_host_d', { v: bytes(hc.mem_total) }) : undefined)}
        {tile(t('vmu.disk_used'), bytes(diskUsed))}
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <Box title={t('vmu.cpu_chart')} right={<span className="text-[12px] text-mute">{t('vmu.last_10m')}</span>}>
          <div className="space-y-2 px-4 py-3"><LineChart label={t('vmu.cpu_chart')} series={cpuSeries} max={1} fmt={(v) => t('vmu.cores_v', { v: cores(v) })} /><Legend items={cpuSeries} /></div>
        </Box>
        <Box title={t('vmu.mem_chart')} right={<span className="text-[12px] text-mute">{t('vmu.last_10m')}</span>}>
          <div className="space-y-2 px-4 py-3"><LineChart label={t('vmu.mem_chart')} series={memSeries} fmt={(v) => bytes(v)} /><Legend items={memSeries} /></div>
        </Box>
      </div>
    </section>
  )
}

// ---- one card per machine ----
function VmCard({ i, names, hist, manage, onOpen }: { i: Inst; names: string[]; hist: VMUsage[]; manage: boolean; onOpen: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const { user } = useAuth()
  const u = lastOf(hist)
  const on = running(i)
  const color = colorFor(names, i.name)
  const given = Number(i.cpus) || 0
  return (
    <div className="flex cursor-pointer flex-col rounded-2xl border border-line bg-card p-4 transition-colors hover:border-mute" onClick={onOpen} data-vm-card={i.name}>
      <div className="flex items-start gap-2.5">
        <span className="mt-1.5 h-[10px] w-[3px] shrink-0 rounded-full" style={{ background: color }} />
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-1.5"><b className="truncate text-[14.5px]">{i.name}</b><Dot state={on ? 'ok' : i.status === 'Frozen' ? 'warn' : 'off'} /></div>
          <div className="truncate text-[12px] text-mute">{i.image || '—'}</div>
          <div className="num truncate text-[12px] text-mute">{addrText(i, t)}<AddrTag i={i} /></div>
        </div>
        <Pill tone={i.type === 'virtual-machine' ? 'acc' : undefined}>{kindLabel(i, t)}</Pill>
      </div>
      {on ? (
        <div className="mt-3 space-y-2.5">
          <div>
            <div className="flex items-baseline justify-between text-[12px]"><span className="text-mute">CPU</span>
              <span className="num"><b className="font-semibold">{u ? (given ? Math.round(u.cpu_pct) + '%' : t('vmu.cores_v', { v: cores(u.cpu) })) : '—'}</b>
                <span className="text-mute">{given ? ` · ${t('vmu.cores_of', { v: cores(u?.cpu ?? 0), n: given })}` : ''}</span></span></div>
            <MiniSpark values={hist.map((x) => x.cpu)} color={color} max={given || undefined} />
          </div>
          <UseBar label={t('vmu.memory')} used={u?.mem_used ?? i.mem_used ?? 0} total={u?.mem_total ?? 0} />
          <UseBar label={t('vmu.disk')} used={i.disk_used ?? 0} total={u?.disk_size ?? 0} />
          <div className="num flex justify-between text-[12px] text-mute"><span>↓ {u ? rate(u.rx_bps) : '—'}</span><span>↑ {u ? rate(u.tx_bps) : '—'}</span></div>
        </div>
      ) : (
        <div className="mt-3 flex-1 text-[12.5px] text-mute">{t('vmu.stopped', { cpus: i.cpus || '—', mem: i.memory || '—', disk: i.disk || '—' })}</div>
      )}
      {manage && (
        <div className="mt-3 flex flex-wrap gap-1 border-t border-line pt-2.5" onClick={(e) => e.stopPropagation()}>
          {on ? <>
            {i.type === 'virtual-machine' && <ScreenButton i={i} variant="ghost" />}
            {can(user, 'terminal.use') && shellOK(i) && <Button size="sm" variant="ghost" onClick={() => openTerminal({ target: 'instance', container: i.name })}>{t('vms.shell')}</Button>}
            <Button size="sm" variant="ghost" onClick={() => run('vm.stop', { name: i.name }, { host })}>{t('action.vm.stop')}</Button>
          </> : <Button size="sm" onClick={() => run('vm.start', { name: i.name }, { host })}>{t('action.vm.start')}</Button>}
          <Button size="sm" variant="ghost" className="ml-auto" onClick={onOpen}>{t('vmu.details')}</Button>
        </div>
      )}
    </div>
  )
}

// ---- in the side panel: the machine's resources in detail ----
function VmResources({ i, usage }: { i: Inst; usage: VMUsage[] }) {
  const t = useT()
  const u = lastOf(usage)
  const given = Number(i.cpus) || 0
  const peak = (f: (x: VMUsage) => number) => usage.reduce((a, x) => Math.max(a, f(x)), 0)
  const avg = (f: (x: VMUsage) => number) => (usage.length ? usage.reduce((a, x) => a + f(x), 0) / usage.length : 0)
  if (!running(i)) return null
  const cpu = [{ name: 'CPU', color: '#2f6fd6', points: usage.map((x) => ({ ts: x.ts, v: x.cpu })) }]
  const mem = [{ name: t('vmu.memory'), color: '#2f9a6a', points: usage.map((x) => ({ ts: x.ts, v: x.mem_used })) }]
  const net = [
    { name: t('vmu.down'), color: '#2f6fd6', points: usage.map((x) => ({ ts: x.ts, v: x.rx_bps })) },
    { name: t('vmu.up'), color: '#d9622b', points: usage.map((x) => ({ ts: x.ts, v: x.tx_bps })) },
  ]
  const stat = (k: string, v: React.ReactNode) => <div className="rounded-lg bg-soft px-2.5 py-1.5"><div className="text-[11.5px] text-mute">{k}</div><div className="num text-[13.5px] font-semibold">{v}</div></div>
  return (
    <section className="space-y-3" data-vm-resources>
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {stat(t('vmu.cpu_now'), u ? (given ? `${Math.round(u.cpu_pct)}%` : t('vmu.cores_v', { v: cores(u.cpu) })) : '—')}
        {stat(t('vmu.cpu_avg_peak'), `${cores(avg((x) => x.cpu))} / ${cores(peak((x) => x.cpu))}`)}
        {stat(t('vmu.memory'), u ? bytes(u.mem_used) : '—')}
        {stat(t('vmu.uptime'), i.booted_at ? duration(Date.now() / 1000 - i.booted_at, t) : '—')}
        {stat(t('vmu.cpu_given_one'), given ? t('vmu.n_cores', { n: given }) : t('vmu.unlimited'))}
        {stat(t('vmu.mem_given'), u?.mem_total ? bytes(u.mem_total) : i.memory || t('vmu.unlimited'))}
        {stat(t('vmu.disk'), `${bytes(i.disk_used ?? 0)}${u?.disk_size ? ' / ' + bytes(u.disk_size) : ''}`)}
        {stat(t('vmu.processes'), i.processes ?? '—')}
      </div>
      <div>
        <div className="mb-1 flex justify-between text-[12.5px]"><b>CPU</b><span className="text-mute">{given ? t('vmu.cores_of', { v: cores(u?.cpu ?? 0), n: given }) : ''}</span></div>
        <LineChart label="CPU" series={cpu} height={110} max={given || undefined} fmt={(v) => t('vmu.cores_v', { v: cores(v) })} />
      </div>
      <div>
        <div className="mb-1 flex justify-between text-[12.5px]"><b>{t('vmu.memory')}</b><span className="num text-mute">{u ? `${bytes(u.mem_used)}${u.mem_total ? ' / ' + bytes(u.mem_total) : ''}` : ''}</span></div>
        <LineChart label={t('vmu.memory')} series={mem} height={110} max={u?.mem_total || undefined} fmt={(v) => bytes(v)} />
      </div>
      <div>
        <div className="mb-1 flex items-center justify-between text-[12.5px]"><b>{t('vmu.network')}</b><Legend items={net} /></div>
        <LineChart label={t('vmu.network')} series={net} height={100} fmt={(v) => rate(v)} />
      </div>
      <UseBar label={t('vmu.disk')} used={i.disk_used ?? 0} total={u?.disk_size ?? 0} />
    </section>
  )
}
