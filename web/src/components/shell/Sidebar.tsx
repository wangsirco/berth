import {
  Activity, ArchiveRestore, Gauge, Share2, CloudDownload, ChevronDown, ListChecks, PanelLeftClose, PanelLeftOpen, AtSign, CalendarClock, Cloud, Rocket, Bell, Boxes, ChevronsUpDown, Code2, Database, Folder, GitBranch, Globe, House, KeyRound, LogOut, Monitor, MonitorSmartphone,
  Link2, Moon, Plus, Puzzle, ScrollText, Search, Server, ServerCog, Settings, ShieldAlert, ShieldCheck, Sparkles, SquareTerminal, Store, Sun, UserRound, Users, Waypoints, type LucideIcon,
} from 'lucide-react'
import { WharfMark } from '@/components/brand/WharfMark'
import { TaskButton } from './TaskButton'
import { useTokenActivity } from '@/components/ai/Activity'
import { NavLink, useLocation, useNavigate } from 'react-router-dom'
import { useState } from 'react'
import { askAI, useAIReady } from '@/components/ai/AiDrawer'
import { can, useAuth } from '@/lib/auth'
import { patch } from '@/lib/api'
import { useApi } from '@/lib/hooks'
import { LOCALES, useLocale, useT } from '@/lib/i18n'
import { useTheme } from '@/lib/theme'
import { extName, type Ext } from '@/pages/extensions/ExtensionsPage'
import { BerthLockup, BerthMark } from '@/components/brand/BerthMark'
import { SignalFlag } from '../flag/FlagIcon'
import { Kbd } from '../ui/Box'
import { Menu } from '../ui/Menu'
import { cx } from '../ui/cx'
import { hostPath, useHost } from './host'
import { navGroups } from './nav'


// hostLabel: "local" is an internal name; people see 本机 (this server).
export const hostLabel = (name: string, t: (k: string) => string) => (name === 'local' ? t('shell.this_host') : name)
export const ICONS: Record<string, LucideIcon> = {
  overview: House, sites: Globe, projects: Rocket, domains: AtSign, containers: Boxes, store: Store, vms: Monitor, db: Database, files: Folder,
  pipeline: GitBranch, dev: Code2, remote: MonitorSmartphone, backup: ArchiveRestore, network: ShieldCheck, security: ShieldAlert, monitor: Bell,
  audit: ScrollText, system: Server, resources: Gauge, shares: Share2, downloads: CloudDownload, hosts: ServerCog, links: Link2, extensions: Puzzle, plugins: Puzzle, cron: CalendarClock, cloudflare: Cloud, proxy: Waypoints, wharf: WharfMark as unknown as LucideIcon, users: Users, tokens: KeyRound, settings: Settings,
}

// names that read better in the sidebar than the page titles do
export const SIDE = new Set(['overview', 'containers', 'network', 'monitor', 'users', 'audit', 'pipeline', 'dev'])

// Sidebar: host, search, the grouped pages and the account. Used fixed on wide screens and in a drawer on narrow ones.
// rail: only icons (the sidebar dragged narrow, or ⌘B); groups fold on their titles otherwise
export function Sidebar({ onSearch, onTerminal, onTasks, counts, panelName, onNavigate, rail = false, onRail }: {
  onSearch: () => void; onTerminal: () => void; onTasks: (changeId?: string) => void; counts: Record<string, number>; panelName: string; onNavigate?: () => void
  rail?: boolean; onRail?: () => void
}) {
  const t = useT()
  const nav = useNavigate()
  const { user, logout } = useAuth()
  const { host, hosts } = useHost()
  const { theme, setTheme } = useTheme()
  const [locale, setLocale] = useLocale()
  const aiReady = useAIReady()
  const aiWorking = (useTokenActivity().data?.items ?? []).some((x) => x.working)
  const info = hosts.find((h) => h.name === host)
  const exts = useApi<{ items: Ext[] }>(can(user, 'extensions.use') ? '/api/v1/extensions' : null)
  const groups = navGroups((perm) => !perm || can(user, perm))
  const go = (p: string) => { nav(p); onNavigate?.() }
  const sys = info?.caps ? [info.caps.OS && `${info.caps.OS} ${info.caps.OSVersion}`, info.caps.Arch].filter(Boolean).join(' · ') : ''
  const loc = useLocation()
  const [folded, setFolded] = useState<Record<string, boolean>>(() => {
    try { return JSON.parse(localStorage.getItem('berth.nav.fold') ?? '') } catch { return {} } // every group open at first: nothing hidden from a newcomer
  })
  const fold = (k: string) => { const n = { ...folded, [k]: !folded[k] }; setFolded(n); localStorage.setItem('berth.nav.fold', JSON.stringify(n)) }
  const here = (path: string) => loc.pathname.startsWith(hostPath(host, path))
  const link = (key: string, path: string, label: string, Icon: LucideIcon) => (
    <NavLink key={key} to={hostPath(host, path)} onClick={onNavigate} data-nav={key} title={rail ? label : undefined}
      className={({ isActive }) => cx('relative flex items-center gap-2.5 rounded-[9px] py-[7px] text-[14px]', rail ? 'justify-center px-0' : 'px-2.5',
        isActive ? 'bg-card font-semibold shadow-[0_0_0_1px_var(--line)] [&>svg]:text-acc' : 'hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)] [&>svg]:text-mute')}>
      <Icon className="size-[17px] shrink-0" strokeWidth={1.75} />
      {rail ? (counts[key] ? <span className="absolute right-1 top-0.5 size-1.5 rounded-full bg-acc" /> : null) : <>
      <span className="min-w-0 flex-1 truncate">{label}</span>
      {key === 'tokens' && aiWorking && <span className="relative inline-flex size-2" title={t('ai.someone_working')}><span className="absolute inline-flex size-full animate-ping rounded-full bg-acc opacity-60" /><span className="relative inline-flex size-2 rounded-full bg-acc" /></span>}
      {counts[key] !== undefined && <span className="num text-[12px] text-mute">{counts[key]}</span>}
      </>}
    </NavLink>
  )
  return (
    <div className={cx('flex h-full w-full flex-col py-4', rail ? 'px-2' : 'px-3')} data-sidebar={rail ? 'rail' : 'full'}>
      <div className={cx('flex items-center gap-2.5 pb-3.5', rail ? 'justify-center' : 'px-2')}>
        {rail ? <BerthMark size={24} /> : <BerthLockup size={24} />}
        {!rail && panelName && panelName !== 'berth' && <span className="min-w-0 truncate text-[12.5px] text-mute" title={panelName}>{panelName}</span>}
      </div>
      {rail ? <button className="mb-2 flex justify-center rounded-xl border border-line bg-card py-2" title={host} aria-label={t('shell.switch_host')} onClick={() => go('/local/hosts')}><span className={cx('size-2 rounded-full', info?.online === false ? 'bg-mute' : 'bg-ok')} /></button> :
      <Menu align="start" trigger={
        <button className="mb-2 flex w-full items-center gap-2.5 rounded-xl border border-line bg-card px-2.5 py-2 text-left" aria-label={t('shell.switch_host')}>
          <span className={cx('size-2 shrink-0 rounded-full', info?.online === false ? 'bg-mute' : 'bg-ok')} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13.5px] font-semibold leading-tight">{hostLabel(host, t)}</span>
            {sys && <span className="block truncate text-[12px] text-mute">{sys}</span>}
          </span>
          <ChevronsUpDown className="size-4 shrink-0 text-mute" />
        </button>}
        items={[
          ...hosts.filter((h) => !h.peer).map((h) => ({ label: <span className="inline-flex items-center gap-2"><SignalFlag name={h.name} size={14} />{hostLabel(h.name, t)}{!h.online && <span className="text-xs text-mute">{t('shell.offline')}</span>}</span>, onClick: () => go(hostPath(h.name, 'overview')) })),
          // servers handed over by linked panels, one group per panel
          ...[...new Set(hosts.filter((h) => h.peer).map((h) => h.peer!.name))].flatMap((peer) => ['sep' as const,
            { label: <span className="text-[11.5px] text-mute">{t('shell.from_panel', { name: peer })}</span>, onClick: () => go('/local/links'), disabled: false },
            ...hosts.filter((h) => h.peer?.name === peer).map((h) => ({
              label: <span className="inline-flex items-center gap-2"><Link2 className="size-3.5 text-acc" />{h.name.split('@')[0]}<span className="text-xs text-mute">@{h.peer!.slug}</span>{!h.online && <span className="text-xs text-mute">{t('shell.offline')}</span>}</span>,
              onClick: () => go(hostPath(h.name, 'overview')),
            }))]),
          // adding a server belongs where servers are picked, not only under the Hosts page
          ...(can(user, 'settings.manage') ? ['sep' as const,
            { label: <span className="inline-flex items-center gap-2 text-acc"><Plus className="size-3.5" />{t('hosts.add')}</span>, onClick: () => go('/local/hosts?add=1') },
            { label: <span className="inline-flex items-center gap-2 text-mute"><Link2 className="size-3.5" />{t('shell.link_panel')}</span>, onClick: () => go('/local/links') },
            { label: <span className="inline-flex items-center gap-2 text-mute"><Server className="size-3.5" />{t('shell.manage_hosts')}</span>, onClick: () => go('/local/hosts') }] : []),
        ]} />}
      <button onClick={onSearch} title={rail ? t('shell.search') + ' ⌘K' : undefined} className={cx('mb-1 flex items-center gap-2 rounded-[9px] py-[7px] text-[13px] text-mute hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)]', rail ? 'justify-center' : 'px-2.5')}>
        <Search className="size-4" />{!rail && <><span className="flex-1 text-left">{t('shell.search')}</span><Kbd>⌘K</Kbd></>}
      </button>
      {rail ? <button onClick={() => onTasks()} title={t('shell.tasks')} className="mb-1 flex justify-center rounded-[9px] py-[7px] text-mute hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)]"><ListChecks className="size-4" /></button> : <TaskButton onOpen={onTasks} />}
      <nav aria-label={t('shell.nav')} className="-mx-1 min-h-0 flex-1 overflow-y-auto px-1">
        {groups.map((g) => {
          const shut = !rail && g.key !== 'home' && !!folded[g.key]
          const items = g.items.filter((x) => !shut || here(x.path))
          return (
            <div key={g.key} data-nav-group={g.key}>
              {g.key !== 'home' && (rail ? <div className="mx-2 my-2.5 border-t border-line" />
                : <button type="button" onClick={() => fold(g.key)} aria-expanded={!shut} className="flex w-full items-center gap-1 px-2.5 pb-1 pt-3.5 text-[11.5px] tracking-wide text-mute hover:text-fg">
                  {t('navgrp.' + g.key)}<ChevronDown className={cx('size-3 transition-transform', shut && '-rotate-90')} /></button>)}
              {items.map((x) => link(x.key, x.path, t((SIDE.has(x.key) ? 'side.' : 'nav.') + x.key), ICONS[x.key] ?? Activity))}
              {g.key === 'server' && !shut && (exts.data?.items ?? []).map((e) => link('ext-' + e.id, 'ext/' + e.id, extName(e, locale), Puzzle))}
            </div>
          )
        })}
      </nav>
      <div className={cx('mt-2 flex items-center gap-1.5 border-t border-line pt-2.5', rail && 'flex-col')}>
        <Menu align="start" trigger={
          <button className="flex min-w-0 flex-1 items-center gap-2 rounded-[9px] px-1.5 py-1 text-left hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)]" aria-label={t('shell.account')}>
            <span className="inline-flex size-7 shrink-0 items-center justify-center rounded-full bg-tint text-[12px] font-bold text-acc">{(user?.display_name || user?.username || '?').slice(0, 1).toUpperCase()}</span>
            {!rail && <span className="truncate text-[13px]">{user?.display_name || user?.username}</span>}
          </button>}
          items={[
            { label: <><UserRound className="size-4" />{t('shell.account')}</>, onClick: () => go('/account') },
            'sep',
            { label: <><Sun className="size-4" />{t('theme.light')}{theme === 'light' && ' ✓'}</>, onClick: () => setTheme('light') },
            { label: <><Moon className="size-4" />{t('theme.dark')}{theme === 'dark' && ' ✓'}</>, onClick: () => setTheme('dark') },
            { label: <><Monitor className="size-4" />{t('theme.system')}{theme === 'system' && ' ✓'}</>, onClick: () => setTheme('system') },
            'sep',
            ...LOCALES.map((l) => ({ label: <>{t('locale.' + l)}{locale === l && ' ✓'}</>, onClick: () => { setLocale(l); void patch('/api/v1/me', { locale: l }).catch(() => {}) } })), // the panel's own messages (errors, alerts) follow too
            'sep',
            { label: <><LogOut className="size-4" />{t('shell.logout')}</>, onClick: () => void logout() },
          ]} />
        {aiReady && <button onClick={() => askAI('', '')} aria-label={t('ai.title')} className="rounded-[9px] p-1.5 text-mute hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)] hover:text-fg"><Sparkles className="size-4" /></button>}
        {onRail && <button onClick={onRail} aria-label={t(rail ? 'shell.expand' : 'shell.collapse')} title={t(rail ? 'shell.expand' : 'shell.collapse') + ' (⌘B)'} className="rounded-[9px] p-1.5 text-mute hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)] hover:text-fg" data-rail-toggle>{rail ? <PanelLeftOpen className="size-4" /> : <PanelLeftClose className="size-4" />}</button>}
        {can(user, 'terminal.use') && <button onClick={onTerminal} aria-label={t('shell.terminal')} title={t('shell.terminal') + ' (`)'} className="rounded-[9px] p-1.5 text-mute hover:bg-[color-mix(in_srgb,var(--line)_45%,transparent)] hover:text-fg"><SquareTerminal className="size-4" /></button>}
      </div>
    </div>
  )
}
