import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { useT } from '@/lib/i18n'

// A time range for records: today, 7 days, 30 days, or any from–to the person picks.
export interface Range { from: number; to: number; key: string }

const day = 86400
export const presetRange = (key: string): Range => {
  const now = Math.floor(Date.now() / 1000)
  if (key === 'today') {
    const d = new Date(); d.setHours(0, 0, 0, 0)
    return { from: Math.floor(d.getTime() / 1000), to: now, key }
  }
  const n = key === '30d' ? 30 : key === '24h' ? 1 : 7
  return { from: now - n * day, to: now, key }
}

const local = (ts: number) => {
  const d = new Date(ts * 1000)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

export function RangePicker({ value, onChange }: { value: Range; onChange: (r: Range) => void }) {
  const t = useT()
  const [custom, setCustom] = useState(value.key === 'custom')
  return (
    <div className="flex flex-wrap items-center gap-1.5" data-range>
      {['today', '24h', '7d', '30d'].map((k) => (
        <Button key={k} size="sm" variant={value.key === k && !custom ? 'primary' : 'ghost'} onClick={() => { setCustom(false); onChange(presetRange(k)) }}>{t('secu.range_' + k)}</Button>
      ))}
      <Button size="sm" variant={custom ? 'primary' : 'ghost'} onClick={() => setCustom(true)}>{t('secu.range_custom')}</Button>
      {custom && (
        <span className={cx('flex items-center gap-1 text-[12.5px] text-mute')}>
          <Input type="datetime-local" className="h-8 w-[190px]" value={local(value.from)} onChange={(e) => onChange({ from: Math.floor(new Date(e.target.value).getTime() / 1000), to: value.to, key: 'custom' })} data-range-from />
          –
          <Input type="datetime-local" className="h-8 w-[190px]" value={local(value.to)} onChange={(e) => onChange({ from: value.from, to: Math.floor(new Date(e.target.value).getTime() / 1000), key: 'custom' })} />
        </span>
      )}
    </div>
  )
}

export const rangeQS = (r: Range) => `from=${r.from}&to=${r.to}`
