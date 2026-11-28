import { Activity, Star } from 'lucide-react'
import { useLocation } from 'react-router-dom'
import { cx } from '@/components/ui/cx'
import { toggleStar, useHomeLayout } from '@/lib/home'
import { useT } from '@/lib/i18n'
import { ALL } from './nav'
import { ICONS, SIDE } from './Sidebar'

// PageTitle: the name of the page you are on (the same name and icon as in the sidebar) and one
// line on what it is for. The home page has its own greeting instead.
export function PageTitle() {
  const t = useT()
  const loc = useLocation()
  const seg = loc.pathname.split('/')[2] ?? ''
  const item = ALL.find((x) => x.path === seg)
  if (!item || item.key === 'overview') return null
  const Icon = ICONS[item.key] ?? Activity
  const desc = t('pagedesc.' + item.key)
  const here = loc.pathname.split('/').slice(2).join('/') + loc.search
  return (
    <div className="mb-3 flex items-center gap-3">
      <span className="grid size-9 shrink-0 place-items-center rounded-xl bg-tint text-acc"><Icon className="size-[18px]" /></span>
      <div className="min-w-0">
        <h1 className="text-[19px] font-semibold leading-tight">{t((SIDE.has(item.key) ? 'side.' : 'nav.') + item.key)}</h1>
        {/* shown with CSS so it never competes with the page's own text (tab names, buttons) */}
        {desc !== 'pagedesc.' + item.key && <p data-desc={desc} className="truncate text-[12.5px] text-mute after:content-[attr(data-desc)]" />}
      </div>
      <StarButton path={here} />
    </div>
  )
}

// StarButton: puts this page (with its folder / tab) among the shortcuts on the home page
export function StarButton({ path }: { path: string }) {
  const t = useT()
  const l = useHomeLayout()
  if (!l) return null
  const on = l.stars.some((s) => s.path === path)
  return (
    <button type="button" data-star={on ? 'on' : 'off'} onClick={() => toggleStar(path)} title={t(on ? 'home.unstar' : 'home.star')} aria-label={t(on ? 'home.unstar' : 'home.star')} aria-pressed={on}
      className={cx('ml-1 grid size-8 shrink-0 place-items-center self-start rounded-lg transition-colors hover:bg-soft', on ? 'text-[#e0a100]' : 'text-mute/60 hover:text-mute')}>
      <Star className="size-[17px]" fill={on ? 'currentColor' : 'none'} />
    </button>
  )
}

// starLabel: the page's name, plus the folder / tab / item it points at when there is one
export function starLabel(path: string, t: (k: string) => string): { key: string; name: string; detail: string } {
  const [p, q = ''] = path.split('?')
  const segs = p.split('/').filter(Boolean)
  const item = ALL.find((x) => x.path === segs[0])
  const key = item?.key ?? ''
  const name = item ? t((SIDE.has(key) ? 'side.' : 'nav.') + key) : path
  const params = new URLSearchParams(q)
  let detail = segs.length > 1 ? decodeURIComponent(segs[segs.length - 1]) : ''
  const pick = params.get('path') ?? params.get('tab') ?? ''
  if (pick) detail = pick.split('/').filter(Boolean).pop() ?? pick
  return { key, name, detail }
}
