import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import { cx } from '../ui/cx'

// SideFrame: the sidebar's width, set by dragging its edge (like Telegram's chat list):
// dragged narrow it snaps to an icon rail. Pointer capture and a cover over the page keep the
// drag alive over terminals and remote desktops; double-click resets; arrow keys work on the
// handle; ⌘B / Ctrl+B toggles the rail; the width is kept per browser.
const MIN = 196, MAX = 380, DEF = 244, RAIL = 64

export function SideFrame({ children }: { children: (rail: boolean, toggle: () => void) => ReactNode }) {
  const [w, setW] = useState(() => Number(localStorage.getItem('berth.nav.w')) || DEF)
  const [rail, setRail] = useState(() => localStorage.getItem('berth.nav.rail') === '1')
  const [drag, setDrag] = useState(false)
  const box = useRef<HTMLElement>(null)
  const raf = useRef(0)
  const save = (nw: number, nr: boolean) => { localStorage.setItem('berth.nav.w', String(nw)); localStorage.setItem('berth.nav.rail', nr ? '1' : '0') }
  const toggle = useCallback(() => setRail((r) => { save(w, !r); return !r }), [w])
  useEffect(() => {
    const on = (e: KeyboardEvent) => { if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'b' && !e.shiftKey) { e.preventDefault(); toggle() } }
    window.addEventListener('keydown', on)
    return () => window.removeEventListener('keydown', on)
  }, [toggle])
  const width = rail ? RAIL : w
  const down = (e: React.PointerEvent) => {
    e.preventDefault()
    ;(e.target as HTMLElement).setPointerCapture(e.pointerId)
    setDrag(true)
    const left = box.current?.getBoundingClientRect().left ?? 0
    const x0 = e.clientX
    let last = width
    let moved = false
    const move = (ev: PointerEvent) => {
      if (!moved && Math.abs(ev.clientX - x0) < 4) return // a click, not a drag
      moved = true
      last = ev.clientX - left
      cancelAnimationFrame(raf.current)
      raf.current = requestAnimationFrame(() => box.current?.style.setProperty('width', Math.max(RAIL, Math.min(MAX, last)) + 'px'))
    }
    const up = (ev: PointerEvent) => {
      (e.target as HTMLElement).releasePointerCapture?.(ev.pointerId)
      window.removeEventListener('pointermove', move)
      window.removeEventListener('pointerup', up)
      cancelAnimationFrame(raf.current)
      setDrag(false)
      box.current?.style.removeProperty('width')
      if (!moved) return
      const toRail = last < (MIN + RAIL) / 2
      const nw = toRail ? w : Math.max(MIN, Math.min(MAX, Math.round(last)))
      box.current?.style.removeProperty('width')
      setRail(toRail); setW(nw); save(nw, toRail)
    }
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', up)
  }
  const key = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowLeft' || e.key === 'ArrowRight') {
      e.preventDefault()
      if (rail && e.key === 'ArrowRight') { setRail(false); save(w, false); return }
      const nw = w + (e.key === 'ArrowRight' ? 16 : -16)
      if (nw < MIN) { setRail(true); save(w, true); return }
      const c = Math.min(MAX, nw)
      setW(c); save(c, false)
    }
  }
  return (
    <aside ref={box} className={cx('sticky top-0 hidden h-[calc(100vh-40px)] shrink-0 border-r border-line bg-soft lg:flex', !drag && 'transition-[width] duration-150')} style={{ width }} data-side-frame>
      {children(rail, toggle)}
      <div role="separator" aria-orientation="vertical" aria-valuemin={RAIL} aria-valuemax={MAX} aria-valuenow={width} tabIndex={0}
        onPointerDown={down} onDoubleClick={() => { setRail(false); setW(DEF); save(DEF, false) }} onKeyDown={key} data-side-handle
        className="absolute -right-1 top-0 z-20 h-full w-2 cursor-col-resize touch-none outline-none hover:bg-acc/30 focus-visible:bg-acc/40" />
      <button type="button" onClick={toggle} aria-label={rail ? 'expand' : 'collapse'} title="⌘B" data-side-toggle
        className="absolute -right-3 top-1/2 z-30 flex size-6 -translate-y-1/2 items-center justify-center rounded-full border border-line bg-card text-mute shadow-sm hover:border-acc hover:text-acc">
        {rail ? <ChevronRight className="size-3.5" /> : <ChevronLeft className="size-3.5" />}
      </button>
      {drag && <div className="fixed inset-0 z-[70] cursor-col-resize select-none" />}
    </aside>
  )
}
