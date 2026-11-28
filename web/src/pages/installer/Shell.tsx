import { Check } from 'lucide-react'
import { useEffect, useState, type ReactNode } from 'react'
import { BerthLockup, BerthMark } from '@/components/brand/BerthMark'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { useT } from '@/lib/i18n'

// The installer: full screen like a computer's setup assistant — the steps down the left,
// one step on the right, back and next at the bottom.

export function InstallerShell({ steps, step, title, sub, children, onBack, onNext, nextLabel, nextDisabled, busy, footer, wide }: {
  steps: string[]; step: number; title: ReactNode; sub?: ReactNode; children: ReactNode
  onBack?: () => void; onNext?: () => void; nextLabel?: string; nextDisabled?: boolean; busy?: boolean; footer?: ReactNode; wide?: boolean
}) {
  const t = useT()
  return (
    <div className="fixed inset-0 z-40 flex bg-canvas text-fg" data-installer>
      <aside className="hidden w-64 shrink-0 flex-col border-r border-line bg-soft px-5 py-6 md:flex">
        <BerthLockup size={26} />
        <ol className="mt-8 space-y-1 text-[13px]">
          {steps.map((s, i) => (
            <li key={s} className={cx('flex items-center gap-2 rounded-[var(--radius-box)] px-2.5 py-1.5', i === step ? 'bg-card font-semibold shadow-[0_0_0_1px_var(--line)]' : i < step ? 'text-fg' : 'text-mute')} aria-current={i === step ? 'step' : undefined}>
              <span className={cx('flex size-5 shrink-0 items-center justify-center rounded-full text-[11px]', i < step ? 'bg-acc text-acc-fg' : i === step ? 'border border-acc text-acc' : 'border border-line')}>{i < step ? <Check className="size-3" /> : i + 1}</span>
              {t('inst.s_' + s)}
            </li>
          ))}
        </ol>
        <p className="mt-auto text-[11.5px] text-mute">{t('inst.rail_note')}</p>
      </aside>
      <main className="flex min-w-0 flex-1 flex-col">
        <div className="flex items-center gap-2 border-b border-line px-5 py-3 md:hidden"><BerthMark size={20} /><span className="text-[12.5px] text-mute">{step + 1} / {steps.length} · {t('inst.s_' + steps[step])}</span></div>
        <div className="flex-1 overflow-y-auto">
          <div className={cx('mx-auto px-6 py-10', wide ? 'max-w-4xl' : 'max-w-2xl')}>
            <h1 className="text-[26px] font-semibold tracking-tight">{title}</h1>
            {sub && <p className="mt-1.5 text-[14px] text-mute">{sub}</p>}
            <div className="mt-6 space-y-4">{children}</div>
          </div>
        </div>
        <div className="flex items-center gap-2 border-t border-line bg-soft px-6 py-3">
          {onBack && step > 0 && <Button onClick={onBack} disabled={busy}>{t('common.back')}</Button>}
          <div className="ml-auto flex items-center gap-2">
            {footer}
            {onNext && <Button variant="primary" onClick={onNext} disabled={busy || nextDisabled} data-testid="inst-next">{nextLabel ?? t('common.next')}</Button>}
          </div>
        </div>
      </main>
    </div>
  )
}

// Splash: the mark rises, a line of welcome, about two seconds (a click skips it)
export function Splash({ onDone }: { onDone: () => void }) {
  const t = useT()
  const [out, setOut] = useState(false)
  useEffect(() => {
    const a = setTimeout(() => setOut(true), 2100)
    const b = setTimeout(onDone, 2600)
    return () => { clearTimeout(a); clearTimeout(b) }
  }, [onDone])
  return (
    <button type="button" onClick={onDone} className={cx('fixed inset-0 z-50 flex flex-col items-center justify-center bg-canvas transition-opacity duration-500', out && 'opacity-0')} data-splash aria-label={t('inst.skip')}>
      <style>{`@keyframes berthRise{0%{opacity:0;transform:translateY(24px) scale(.92)}60%{opacity:1}100%{opacity:1;transform:none}}@keyframes berthFade{0%,40%{opacity:0;transform:translateY(8px)}100%{opacity:1;transform:none}}`}</style>
      <span style={{ animation: 'berthRise 1.1s cubic-bezier(.2,.8,.2,1) both' }}><BerthMark size={96} /></span>
      <span className="mt-6 text-[28px] font-semibold tracking-tight" style={{ animation: 'berthFade 1.6s ease both' }}>{t('inst.splash')}</span>
      <span className="mt-2 text-[14px] text-mute" style={{ animation: 'berthFade 2s ease both' }}>{t('inst.splash_sub')}</span>
    </button>
  )
}
