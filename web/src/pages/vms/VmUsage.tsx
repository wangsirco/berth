import { useMemo, useState } from 'react'
import { useHost } from '@/components/shell/host'
import { cx } from '@/components/ui/cx'
import { bytes, clock, rate } from '@/lib/format'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'

// Resource use of virtual machines and system containers: the page asks every 5 seconds and
// the panel turns the readings into CPU use and network speed, keeping 10 minutes of them.

export interface VMUsage { ts: number; cpu: number; cpu_pct: number; mem_used: number; mem_total: number; disk_used: number; disk_size: number; rx_bps: number; tx_bps: number }
export type UsageMap = Record<string, VMUsage[]>

export function useVmUsage(on: boolean) {
  const { host } = useHost()
  const u = useApi<{ items: UsageMap }>(on ? `/api/v1/hosts/${host}/vms/usage` : null, [host, on])
  useInterval(() => void u.reload(), on ? 5000 : null)
  return u.data?.items ?? {}
}

export const lastOf = (l?: VMUsage[]) => (l && l.length ? l[l.length - 1] : undefined)

// fixed order, one colour per machine (never repainted when the list changes)
export const SERIES = ['#2f6fd6', '#d9622b', '#2f9a6a', '#8b5cc8', '#c4970f', '#d2457d', '#2f9aad', '#6b7280']
export const colorFor = (names: string[], name: string) => SERIES[Math.max(0, [...names].sort().indexOf(name)) % SERIES.length]

// LineChart: thin lines over time, one axis, hover shows every series at that moment
// segments splits a series where the time between two samples is far longer than usual.
export function segments<P extends { ts: number }>(pts: P[]): P[][] {
  if (pts.length < 3) return [pts]
  const steps = pts.slice(1).map((p, i) => p.ts - pts[i].ts).sort((a, b) => a - b)
  const usual = steps[Math.floor(steps.length / 2)] || 1
  const out: P[][] = [[pts[0]]]
  for (let i = 1; i < pts.length; i++) {
    if (pts[i].ts - pts[i - 1].ts > usual * 3) out.push([])
    out[out.length - 1].push(pts[i])
  }
  return out
}

export function LineChart({ series, height = 140, fmt, max, label }: {
  series: { name: string; color: string; points: { ts: number; v: number }[] }[]; height?: number; fmt: (v: number) => string; max?: number; label: string
}) {
  const t = useT()
  const [hover, setHover] = useState<number | null>(null)
  const all = series.flatMap((s) => s.points)
  const W = 600
  if (all.length < 2) return <div className="grid place-items-center text-[12.5px] text-mute" style={{ height }}>{t('vmu.collecting')}</div>
  const t0 = Math.min(...all.map((p) => p.ts))
  const t1 = Math.max(...all.map((p) => p.ts))
  const top = Math.max(max ?? 0, ...all.map((p) => p.v)) || 1
  const x = (ts: number) => ((ts - t0) / Math.max(1, t1 - t0)) * W
  const y = (v: number) => height - 4 - (v / top) * (height - 12)
  const times = [...new Set(all.map((p) => p.ts))].sort((a, b) => a - b)
  const at = hover != null ? times[hover] : null
  return (
    <div className="relative" role="img" aria-label={label}>
      <svg viewBox={`0 0 ${W} ${height}`} preserveAspectRatio="none" className="block w-full" style={{ height }}
        onMouseMove={(e) => {
          const r = (e.currentTarget as SVGElement).getBoundingClientRect()
          const ts = t0 + ((e.clientX - r.left) / r.width) * (t1 - t0)
          let best = 0
          times.forEach((tt, i) => { if (Math.abs(tt - ts) < Math.abs(times[best] - ts)) best = i })
          setHover(best)
        }} onMouseLeave={() => setHover(null)}>
        {[0.5, 1].map((f) => <line key={f} x1={0} x2={W} y1={y(top * f)} y2={y(top * f)} stroke="var(--line)" strokeDasharray="3 4" vectorEffect="non-scaling-stroke" />)}
        {series.map((s) => (
          // a gap in the samples (the VM was off, the panel restarted) stays a gap, not a slope
          segments(s.points).map((seg, i) => <polyline key={s.name + i} fill="none" stroke={s.color} strokeWidth={2} vectorEffect="non-scaling-stroke" strokeLinejoin="round"
            points={seg.map((p) => `${x(p.ts).toFixed(1)},${y(p.v).toFixed(1)}`).join(' ')} />)
        ))}
        {at != null && <line x1={x(at)} x2={x(at)} y1={0} y2={height} stroke="var(--mute)" strokeWidth={1} vectorEffect="non-scaling-stroke" />}
      </svg>
      <div className="pointer-events-none absolute left-1 top-0 text-[10.5px] text-mute">{fmt(top)}</div>
      {at != null && (
        <div className="pointer-events-none absolute top-1 z-10 rounded-lg border border-line bg-card px-2 py-1 text-[11.5px] shadow-sm" style={{ left: `min(calc(${(x(at) / W) * 100}% + 8px), calc(100% - 170px))` }}>
          <div className="text-mute">{clock(at)}</div>
          {series.map((s) => {
            const p = s.points.find((q) => q.ts === at)
            return p ? <div key={s.name} className="num flex items-center gap-1.5"><i className="inline-block h-[2px] w-3" style={{ background: s.color }} /><span className="max-w-[90px] truncate">{s.name}</span><b className="ml-auto pl-2 font-medium">{fmt(p.v)}</b></div> : null
          })}
        </div>
      )}
      <div className="mt-1 flex justify-between text-[10.5px] text-mute"><span>{clock(t0)}</span><span>{clock(t1)}</span></div>
    </div>
  )
}

export function Legend({ items }: { items: { name: string; color: string }[] }) {
  return (
    <div className="flex flex-wrap gap-x-3 gap-y-1 text-[12px]">
      {items.map((s) => <span key={s.name} className="inline-flex items-center gap-1.5"><i className="inline-block h-[3px] w-3.5 rounded-full" style={{ background: s.color }} />{s.name}</span>)}
    </div>
  )
}

// UseBar: used of total, with the numbers beside it
export function UseBar({ label, used, total, fmt = bytes, warnAt = 0.85 }: { label: string; used: number; total: number; fmt?: (n: number) => string; warnAt?: number }) {
  const f = total > 0 ? Math.min(1, used / total) : 0
  return (
    <div>
      <div className="flex items-baseline justify-between gap-2 text-[12px]">
        <span className="text-mute">{label}</span>
        <span className="num"><b className="font-semibold">{fmt(used)}</b>{total > 0 && <span className="text-mute"> / {fmt(total)}</span>}</span>
      </div>
      <div className="mt-1 h-[6px] overflow-hidden rounded-full bg-soft">
        <div className={cx('h-full rounded-full', f >= warnAt ? 'bg-warn' : 'bg-acc')} style={{ width: (total > 0 ? f * 100 : 0) + '%' }} />
      </div>
    </div>
  )
}

// MiniSpark: a small line of one value over time
export function MiniSpark({ values, color = 'var(--acc)', max }: { values: number[]; color?: string; max?: number }) {
  if (values.length < 2) return <div className="h-7" />
  const top = Math.max(max ?? 0, ...values) || 1
  const pts = values.map((v, i) => `${((i / (values.length - 1)) * 100).toFixed(1)},${(26 - (v / top) * 24).toFixed(1)}`).join(' ')
  return <svg viewBox="0 0 100 28" preserveAspectRatio="none" className="block h-7 w-full"><polyline fill="none" stroke={color} strokeWidth={1.6} vectorEffect="non-scaling-stroke" points={pts} /></svg>
}

export const cores = (c: number) => (c < 0.01 ? '0' : c < 1 ? c.toFixed(2) : c.toFixed(1))

// series helpers
export function useSeries(usage: UsageMap, names: string[], pick: (u: VMUsage) => number) {
  return useMemo(() => names.map((n) => ({ name: n, color: colorFor(names, n), points: (usage[n] ?? []).map((u) => ({ ts: u.ts, v: pick(u) })) })), [usage, names, pick])
}

export const fmtRate = (v: number) => rate(v)
