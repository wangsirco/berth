import { useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button } from '@/components/ui/Button'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'

// Tour: after the installer — bubbles at the places people use most, then one real change
// done together (a folder in the file manager): previewed, done, and found again in the
// audit log, where it can be undone. Every step can be skipped; it runs once (berth.tour).
type Stop = { key: string; target: string; go?: string; wait?: string /* a change kind to wait for */ }
const STOPS: Stop[] = [
  { key: 'sites', target: '[data-nav="sites"]' },
  { key: 'store', target: '[data-nav="store"]' },
  { key: 'containers', target: '[data-nav="containers"]' },
  { key: 'backup', target: '[data-nav="backup"]' },
  { key: 'resources', target: '[data-nav="resources"]' },
  { key: 'tokens', target: '[data-nav="tokens"]' },
  { key: 'try', target: '[data-new-folder]', go: '/local/files/srv', wait: 'file.mkdir' },
  { key: 'audit', target: '[data-nav="audit"]' },
]

export function Tour() {
  const t = useT()
  const nav = useNavigate()
  // the tour can arrive in the address (?tour=1): the move to the panel's main name changes the
  // origin, and with it the browser storage the tour flag lives in
  const [i, setI] = useState(() => {
    const q = new URLSearchParams(location.search)
    if (q.get('tour') === '1') {
      localStorage.setItem('berth.tour', '1')
      q.delete('tour')
      history.replaceState(null, '', location.pathname + (q.toString() ? '?' + q : ''))
    }
    return localStorage.getItem('berth.tour') === '1' ? 0 : -1
  })
  const [box, setBox] = useState<DOMRect | null>(null)
  const [busy, setBusy] = useState(false) // the person is doing the step (its dialog is open)
  const stop = i >= 0 ? STOPS[i] : null
  useEffect(() => {
    if (!stop) return
    setBusy(false)
    if (stop.go) nav(stop.go)
    let tries = 0
    const find = () => {
      const el = document.querySelector(stop.target)
      if (el) { el.scrollIntoView({ block: 'nearest' }); setBox(el.getBoundingClientRect()) } else { setBox(null); if (tries++ < 20) setTimeout(find, 250) }
    }
    const first = setTimeout(find, stop.go ? 400 : 0)
    window.addEventListener('resize', find)
    // clicking the highlighted control starts the real step: the overlay steps aside
    const click = (e: MouseEvent) => { if (stop.wait && (e.target as Element)?.closest?.(stop.target)) setBusy(true) }
    document.addEventListener('click', click, true)
    return () => { clearTimeout(first); window.removeEventListener('resize', find); document.removeEventListener('click', click, true) }
  }, [i]) // eslint-disable-line react-hooks/exhaustive-deps
  useEvents(['change.done'], (_t, c: { kind?: string; status?: string }) => {
    if (stop?.wait && c?.kind === stop.wait && c.status === 'done') setI(i + 1)
  })
  if (!stop) return null
  const end = () => { localStorage.removeItem('berth.tour'); setI(-1) }
  const next = () => (i + 1 < STOPS.length ? setI(i + 1) : end())
  const bubble = (
    <div className="pointer-events-auto absolute w-80 rounded-[var(--radius-box)] border border-line bg-card p-4 shadow-xl" data-tour={stop.key}
      style={busy || !box ? { right: 24, bottom: 48 } : { left: Math.min(box.right + 16, window.innerWidth - 340), top: Math.max(16, Math.min(box.top - 10, window.innerHeight - 220)) }}>
      <p className="text-[12px] text-mute">{i + 1} / {STOPS.length}</p>
      <p className="mt-1 text-[15px] font-semibold">{t('inst.tour_' + stop.key + '_t')}</p>
      <p className="mt-1 text-[13px] text-mute">{t(busy ? 'inst.tour_try_doing' : 'inst.tour_' + stop.key + '_b')}</p>
      <div className="mt-3 flex gap-2">
        <Button size="sm" variant="ghost" onClick={end}>{t('inst.tour_skip_all')}</Button>
        {!stop.wait && <Button size="sm" variant="primary" className="ml-auto" onClick={next} data-testid="tour-next">{i + 1 < STOPS.length ? t('common.next') : t('inst.tour_finish')}</Button>}
        {stop.wait && <Button size="sm" variant="ghost" className="ml-auto" onClick={next}>{t('inst.tour_skip_step')}</Button>}
      </div>
    </div>
  )
  return (
    <div className="pointer-events-none fixed inset-0 z-[60]">
      {!busy && box && <div className="absolute rounded-[10px] ring-2 ring-acc transition-all" style={{ left: box.left - 4, top: box.top - 4, width: box.width + 8, height: box.height + 8, boxShadow: '0 0 0 9999px rgb(0 0 0 / .45)' }} />}
      {bubble}
    </div>
  )
}
