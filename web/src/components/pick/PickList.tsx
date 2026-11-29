import { ChevronDown, ChevronRight, Search } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { Pill } from '@/components/ui/Box'
import { Input } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'

export interface PickOption { id: string; label: ReactNode; recommended?: boolean; hint?: string }
export interface PickItem { id: string; title: string; sub?: string; badge?: ReactNode; warn?: string; other?: boolean; options?: PickOption[]; search?: string }

// PickList: choose one thing (and, when it has several, one of its options — a container
// and its port). Each thing is one line; its options open only when it is chosen. With a
// single option, choosing the thing chooses that too. Things that are rarely the answer
// (databases, the panel's own containers) wait folded under "other".
export function PickList({ items, value, onChange, searchPlaceholder, otherLabel, empty }: {
  items: PickItem[]; value?: { id: string; option?: string }; onChange: (v: { id: string; option?: string }) => void
  searchPlaceholder: string; otherLabel: (n: number) => string; empty?: ReactNode
}) {
  const [q, setQ] = useState('')
  const [showOther, setShowOther] = useState(false)
  const shown = useMemo(() => items.filter((i) => !q || (i.title + ' ' + (i.sub ?? '') + ' ' + (i.search ?? '')).toLowerCase().includes(q.toLowerCase())), [items, q])
  const main = shown.filter((i) => !i.other || i.id === value?.id)
  const other = shown.filter((i) => i.other && i.id !== value?.id)
  const pick = (i: PickItem) => {
    const rec = i.options?.find((o) => o.recommended) ?? (i.options?.length === 1 ? i.options[0] : undefined)
    onChange({ id: i.id, option: value?.id === i.id ? value.option : rec?.id })
  }
  const row = (i: PickItem) => {
    const on = value?.id === i.id
    const many = (i.options?.length ?? 0) > 1
    return (
      <div key={i.id} className={cx('rounded', on && 'bg-tint')}>
        <button type="button" onClick={() => pick(i)} aria-pressed={on} className={cx('flex w-full items-center gap-2 rounded px-2 py-1.5 text-left', !on && 'hover:bg-soft')}>
          {many ? (on ? <ChevronDown className="size-3.5 shrink-0 text-mute" /> : <ChevronRight className="size-3.5 shrink-0 text-mute" />) : <span className={cx('size-3 shrink-0 rounded-full border', on ? 'border-acc bg-acc' : 'border-line')} />}
          <b className="truncate font-semibold">{i.title}</b>
          {i.sub && <span className="min-w-0 truncate text-[12px] text-mute">{i.sub}</span>}
          {i.badge}
          {i.warn && <span className="ml-auto shrink-0 text-[12px] text-warn">{i.warn}</span>}
          {!many && i.options?.length === 1 && !i.warn && <span className="num ml-auto shrink-0 text-[12px] text-mute">{i.options[0].label}</span>}
        </button>
        {on && many && (
          <div className="flex flex-wrap gap-1 px-2 pb-2 pl-7">
            {i.options!.map((o) => (
              <button key={o.id} type="button" title={o.hint} onClick={() => onChange({ id: i.id, option: o.id })}
                className={cx('num inline-flex items-center gap-1 rounded border px-1.5 text-[12px]', value?.option === o.id ? 'border-acc bg-acc text-white' : 'border-line hover:border-acc')}>
                {o.label}{o.recommended && value?.option !== o.id && <Pill tone="acc">★</Pill>}
              </button>
            ))}
          </div>
        )}
      </div>
    )
  }
  return (
    <div className="rounded-[var(--radius-box)] border border-line">
      {items.length > 6 && (
        <div className="relative border-b border-line p-1.5">
          <Search className="absolute left-3.5 top-1/2 size-3.5 -translate-y-1/2 text-mute" />
          <Input className="h-7 pl-7 text-[12.5px]" value={q} onChange={(e) => setQ(e.target.value)} placeholder={searchPlaceholder} aria-label={searchPlaceholder} />
        </div>
      )}
      <div className="max-h-64 space-y-0.5 overflow-auto p-1">
        {main.length === 0 && other.length === 0 && <div className="p-2 text-[12.5px] text-mute">{empty}</div>}
        {main.map(row)}
        {other.length > 0 && <>
          <button type="button" onClick={() => setShowOther(!showOther)} className="flex w-full items-center gap-1 px-2 py-1 text-[12px] text-mute hover:text-fg">
            {showOther ? <ChevronDown className="size-3" /> : <ChevronRight className="size-3" />}{otherLabel(other.length)}
          </button>
          {showOther && other.map(row)}
        </>}
      </div>
    </div>
  )
}
