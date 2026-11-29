import { BadgeCheck, ShieldAlert, ShieldCheck, ShieldQuestion } from 'lucide-react'
import { cx } from '@/components/ui/cx'
import { useT } from '@/lib/i18n'

// Who stands behind a plugin or an app: Berth itself, a developer Berth has certified, a
// developer known only by their key, or nobody (unsigned).
export interface Trust { level: 'official' | 'verified' | 'developer' | 'unsigned' | 'invalid'; publisher?: string; fingerprint?: string; problem?: string }

export function TrustBadge({ trust, className }: { trust?: Trust | null; className?: string }) {
  const t = useT()
  if (!trust) return null
  const Icon = trust.level === 'official' ? BadgeCheck : trust.level === 'verified' ? ShieldCheck : trust.level === 'developer' ? ShieldQuestion : ShieldAlert
  const tone = trust.level === 'official' || trust.level === 'verified' ? 'text-acc' : trust.level === 'developer' ? 'text-warn' : 'text-bad'
  const label = t('trust.' + trust.level, { name: trust.publisher ?? '' })
  return (
    <span className={cx('inline-flex items-center gap-1 text-[12px]', tone, className)} data-trust={trust.level}
      title={[label, trust.fingerprint && t('trust.key', { fp: trust.fingerprint }), trust.problem && t('trust.problem', { p: trust.problem })].filter(Boolean).join('\n')}>
      <Icon className="size-3.5" />{label}
    </span>
  )
}

// newer: is version a later than b? (number by number, like the panel's own comparison)
export function newer(a?: string, b?: string) {
  const x = (a ?? '').match(/\d+/g) ?? [], y = (b ?? '').match(/\d+/g) ?? []
  for (let i = 0; i < Math.max(x.length, y.length); i++) {
    const p = Number(x[i] ?? 0), q = Number(y[i] ?? 0)
    if (p !== q) return p > q
  }
  return false
}
