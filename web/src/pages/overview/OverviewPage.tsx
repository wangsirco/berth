import { ArrowLeft, ArrowRight, GripVertical, LayoutGrid, Plus, RotateCcw, X } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { AIActivityCard } from '@/components/ai/Activity'
import { useHost } from '@/components/shell/host'
import { Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { cx } from '@/components/ui/cx'
import { resetHomeLayout, setHomeLayout, useHomeLayout, WIDGET_ORDER, WIDGETS, type Size, type Widget, type WidgetType } from '@/lib/home'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import type { Berth, Host, TaskView } from '@/lib/types'
import { useEvents } from '@/lib/useEvents'
import { Tiles, type Summary } from './Dashboard'
import { fixHost, TaskStrip } from './HostDashboard'
import { AppsVms, Greeting, MemByUse, ServerBox, SiteCards, Todo } from './home/Home'
import { card, HealthWidget, LoadWidget, SecurityWidget, Shortcuts, SiteReport, TrafficWidget, WCard } from './home/Widgets'

interface Overview { host: Host; berths: Berth[]; tasks: TaskView[]; berths_error?: string }

const SPAN: Record<Size, string> = { s: 'col-span-1', m: 'md:col-span-2', l: 'md:col-span-2 xl:col-span-4' }

// 首页：每个人自己摆的小组件（像 iOS 桌面）——要处理的事、快捷入口、负载、网站报告……
// 「编辑首页」里加、删、换位置、改大小；页面标题旁的星标把页面收进快捷入口。
export default function OverviewPage() {
  const t = useT()
  const { host } = useHost()
  const layout = useHomeLayout()
  const [editing, setEditing] = useState(false)
  const [gallery, setGallery] = useState(false)
  const [drag, setDrag] = useState<string | null>(null)
  const ov = useApi<Overview>(`/api/v1/hosts/${encodeURIComponent(host)}/overview`, [host])
  const [cur, setCur] = useState<Host>()
  const [live, setLive] = useState<Host[]>([])
  useEffect(() => { setCur(undefined); setLive([]) }, [host])
  useEffect(() => { if (ov.data) setCur((c) => c ?? fixHost(ov.data!.host)) }, [ov.data])
  useInterval(() => void ov.reload(), 15000)
  useEvents(['metrics.tick'], (_t, e: { host: string; sample: Host }) => {
    if (e.host !== host) return
    const h = fixHost(e.sample)
    setCur(h)
    setLive((l) => [...l.slice(-59), h])
  })
  useEvents(['task.update'], () => void ov.reload())

  const move = (id: string, to: number) => setHomeLayout((l) => {
    const ws = l.widgets.filter((w) => w.id !== id)
    const w = l.widgets.find((x) => x.id === id)!
    ws.splice(Math.max(0, Math.min(ws.length, to)), 0, w)
    return { ...l, widgets: ws }
  })
  const update = (id: string, p: Partial<Widget>) => setHomeLayout((l) => ({ ...l, widgets: l.widgets.map((w) => (w.id === id ? { ...w, ...p } : w)) }))
  const remove = (id: string) => setHomeLayout((l) => ({ ...l, widgets: l.widgets.filter((w) => w.id !== id) }))

  const render = (w: Widget): ReactNode => {
    switch (w.type) {
      case 'todo': return <div className="[&>*]:mb-0"><Todo /></div>
      case 'shortcuts': return layout && <Shortcuts layout={layout} editing={editing} />
      case 'load': return <LoadWidget h={cur} live={live} size={w.size} />
      case 'traffic': return <TrafficWidget />
      case 'health': return <HealthWidget />
      case 'security': return <SecurityWidget size={w.size} />
      case 'site_report': return <SiteReport size={w.size} />
      case 'summary': return <SummaryWidget compact={w.size === 'm'} />
      case 'apps': return <AppsVms berths={ov.data?.berths} />
      case 'server': return <ServerBox host={cur} />
      case 'memory': return <WCard title={t('home.w.memory')}><MemByUse bare /></WCard>
      case 'sites': return <div className="[&>section]:mb-0"><SiteCards /></div>
      case 'ai': return <div className="[&>*]:mb-0"><AIActivityCard /></div>
    }
  }

  return (
    <div>
      <Greeting right={
        editing
          ? <><Button onClick={resetHomeLayout} data-home-reset><RotateCcw className="size-4" />{t('home.reset')}</Button>
            <Button variant="primary" onClick={() => setEditing(false)} data-home-done>{t('home.done')}</Button></>
          : <Button onClick={() => setEditing(true)} data-home-edit><LayoutGrid className="size-4" />{t('home.edit')}</Button>
      } />
      {editing && <p className="mb-3 text-[12.5px] text-mute">{t('home.edit_hint')}</p>}
      {ov.error && <div className="mb-4"><Notice tone="bad">{ov.error.message}</Notice></div>}
      <div className="mb-4 mt-3"><TaskStrip tasks={ov.data?.tasks ?? []} /></div>
      {layout && (
        <div className="grid grid-flow-row-dense grid-cols-1 gap-3.5 md:grid-cols-2 xl:grid-cols-4" data-home-grid>
          {layout.widgets.map((w, i) => (
            <div key={w.id} data-widget={w.type} draggable={editing}
              onDragStart={(e) => { setDrag(w.id); e.dataTransfer.effectAllowed = 'move' }}
              onDragOver={(e) => { if (drag && drag !== w.id) { e.preventDefault(); move(drag, i) } }}
              onDragEnd={() => setDrag(null)}
              className={cx('relative min-w-0', SPAN[w.size], !editing && '[&:not(:has(>div>div>*))]:hidden', editing && 'min-h-[72px] rounded-2xl outline-dashed outline-[1.5px] outline-offset-4 outline-line', drag === w.id && 'opacity-50')}>
              <div className={cx('h-full', editing && 'pointer-events-none select-none')}>{render(w)}</div>
              {editing && <WidgetBar w={w} first={i === 0} last={i === layout.widgets.length - 1}
                onMove={(d) => move(w.id, i + d)} onSize={(s) => update(w.id, { size: s })} onRemove={() => remove(w.id)} />}
            </div>
          ))}
          {editing && (
            <button type="button" onClick={() => setGallery(true)} data-add-widget
              className="flex min-h-[120px] flex-col items-center justify-center gap-1.5 rounded-2xl border-[1.5px] border-dashed border-line text-mute hover:border-acc hover:text-acc md:col-span-2">
              <Plus className="size-5" />{t('home.add_widget')}
            </button>
          )}
        </div>
      )}
      {layout && layout.widgets.length === 0 && !editing && (
        <div className={cx(card, 'p-8 text-center text-mute')}>{t('home.empty')} <button type="button" className="text-acc hover:underline" onClick={() => { setEditing(true); setGallery(true) }}>{t('home.add_widget')}</button></div>
      )}
      {gallery && layout && <Gallery have={new Set(layout.widgets.map((w) => w.type))} onClose={() => setGallery(false)}
        onAdd={(type) => setHomeLayout((l) => ({ ...l, widgets: [...l.widgets, { id: type + '-' + Date.now().toString(36), type, size: WIDGETS[type].includes('m') ? 'm' : WIDGETS[type][0] }] }))} />}
    </div>
  )
}

function SummaryWidget({ compact }: { compact: boolean }) {
  const t = useT()
  const { host } = useHost()
  const s = useApi<Summary>(`/api/v1/hosts/${encodeURIComponent(host)}/summary`, [host])
  useInterval(() => void s.reload(), 60000)
  return <WCard title={t('home.w.summary')}>{s.data ? <Tiles s={s.data} host={host} compact={compact} /> : <div className="h-20" />}</WCard>
}

function WidgetBar({ w, first, last, onMove, onSize, onRemove }: { w: Widget; first: boolean; last: boolean; onMove: (d: number) => void; onSize: (s: Size) => void; onRemove: () => void }) {
  const t = useT()
  const b = 'grid size-7 place-items-center rounded-md hover:bg-soft disabled:opacity-30'
  return (
    <div className="absolute -top-3 right-3 z-10 flex items-center gap-0.5 rounded-lg border border-line bg-card px-1 py-0.5 shadow-sm" data-widget-bar>
      <span className="grid size-7 cursor-grab place-items-center text-mute" title={t('home.drag')}><GripVertical className="size-4" /></span>
      <button type="button" className={b} disabled={first} onClick={() => onMove(-1)} aria-label={t('home.move_left')} title={t('home.move_left')}><ArrowLeft className="size-3.5" /></button>
      <button type="button" className={b} disabled={last} onClick={() => onMove(1)} aria-label={t('home.move_right')} title={t('home.move_right')}><ArrowRight className="size-3.5" /></button>
      {WIDGETS[w.type].length > 1 && WIDGETS[w.type].map((s) => (
        <button key={s} type="button" onClick={() => onSize(s)} data-size={s} aria-pressed={w.size === s} title={t('home.size_' + s)}
          className={cx('h-7 rounded-md px-1.5 text-[12px] font-medium', w.size === s ? 'bg-tint text-acc' : 'text-mute hover:bg-soft')}>{t('home.size_' + s)}</button>
      ))}
      <button type="button" className={cx(b, 'text-bad')} onClick={onRemove} aria-label={t('home.remove')} title={t('home.remove')} data-widget-remove><X className="size-4" /></button>
    </div>
  )
}

function Gallery({ have, onAdd, onClose }: { have: Set<WidgetType>; onAdd: (t: WidgetType) => void; onClose: () => void }) {
  const t = useT()
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('home.add_widget')} wide>
      <div className="grid gap-2.5 sm:grid-cols-2" data-widget-gallery>
        {WIDGET_ORDER.map((type) => {
          const on = have.has(type)
          return (
            <button key={type} type="button" disabled={on} onClick={() => { onAdd(type); onClose() }} data-gallery={type}
              className="rounded-xl border border-line p-3 text-left hover:border-acc disabled:cursor-default disabled:opacity-50 disabled:hover:border-line">
              <div className="flex items-center gap-2 text-[14px] font-semibold">{t('home.w.' + type)}
                <span className="ml-auto text-[11.5px] font-normal text-mute">{on ? t('home.on_page') : WIDGETS[type].map((s) => t('home.size_' + s)).join(' / ')}</span></div>
              <p className="mt-0.5 text-[12.5px] text-mute">{t('home.wd.' + type)}</p>
            </button>
          )
        })}
      </div>
    </Dialog>
  )
}
