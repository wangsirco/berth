// describeCron turns the common five-field schedules into words ("每天 03:30"). Anything
// it does not recognise comes back unchanged, so the exact expression is never lost.
type T = (k: string, p?: Record<string, string | number>) => string

const two = (n: string) => n.padStart(2, '0')
const isNum = (s: string) => /^\d+$/.test(s)

export function describeCron(expr: string, t: T): string {
  const f = expr.trim().split(/\s+/)
  if (f.length !== 5) return expr
  const [min, hour, dom, mon, dow] = f
  if (mon !== '*') return expr
  const at = isNum(min) && isNum(hour) ? `${two(hour)}:${two(min)}` : ''
  // every N minutes / hours
  let m = /^\*\/(\d+)$/.exec(min)
  if (m && hour === '*' && dom === '*' && dow === '*') return t('cron.every_min', { n: m[1] })
  if (min === '*' && hour === '*' && dom === '*' && dow === '*') return t('cron.every_min', { n: 1 })
  m = /^\*\/(\d+)$/.exec(hour)
  if (m && isNum(min) && dom === '*' && dow === '*') return t('cron.every_hour', { n: m[1], m: two(min) })
  if (isNum(min) && hour === '*' && dom === '*' && dow === '*') return t('cron.hourly', { m: two(min) })
  if (!at) return expr
  if (dom === '*' && dow === '*') return t('cron.daily', { at })
  if (dom === '*' && /^[0-7](,[0-7])*$/.test(dow)) {
    const days = dow.split(',').map((d) => t('cron.dow_' + (Number(d) % 7))).join(t('list.sep'))
    return t('cron.weekly', { days, at })
  }
  if (dow === '*' && isNum(dom)) return t('cron.monthly', { d: dom, at })
  return expr
}
