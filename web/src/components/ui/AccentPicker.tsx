import { Check } from 'lucide-react'
import { cx } from './cx'
import { ACCENTS, useTheme, type Accent } from '@/lib/theme'
import { useT } from '@/lib/i18n'

// AccentPicker: the panel's accent colour, a row of swatches (kept per browser)
export function AccentPicker() {
  const t = useT()
  const { accent, setAccent, dark } = useTheme()
  return (
    <div className="flex flex-wrap gap-2.5" role="radiogroup" aria-label={t('theme.accent')} data-accent-picker>
      {(Object.keys(ACCENTS) as Accent[]).map((a) => (
        <button key={a} type="button" role="radio" aria-checked={accent === a} title={t('theme.accent_' + a)} onClick={() => setAccent(a)} data-accent={a}
          className={cx('flex size-9 items-center justify-center rounded-full ring-offset-2 ring-offset-canvas transition', accent === a ? 'ring-2 ring-fg' : 'hover:ring-2 hover:ring-line')}
          style={{ background: ACCENTS[a][dark ? 'dark' : 'light'][0] }}>
          {accent === a && <Check className="size-4" style={{ color: ACCENTS[a][dark ? 'dark' : 'light'][2] }} />}
        </button>
      ))}
    </div>
  )
}
