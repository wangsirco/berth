import { Check } from 'lucide-react'
import type { ReactNode } from 'react'

export interface Step { key: string; text: ReactNode; optional?: boolean; on?: boolean }

// StepsSummary: everything that will happen when the person confirms, as a checklist.
// The optional steps can be switched off; the others are part of what was chosen.
export function StepsSummary({ title, steps, onToggle }: { title: ReactNode; steps: Step[]; onToggle?: (key: string, on: boolean) => void }) {
  if (steps.length === 0) return null
  return (
    <div className="rounded-[var(--radius-box)] border border-line bg-soft px-3 py-2 text-[12.5px]">
      <div className="mb-1 font-semibold">{title}</div>
      <ul className="space-y-0.5">
        {steps.map((s) => (
          <li key={s.key} className="flex items-start gap-2">
            {s.optional
              ? <input type="checkbox" className="mt-0.5" checked={s.on !== false} onChange={(e) => onToggle?.(s.key, e.target.checked)} aria-label={typeof s.text === 'string' ? s.text : s.key} />
              : <Check className="mt-0.5 size-3.5 shrink-0 text-acc" aria-hidden />}
            <span className={s.optional && s.on === false ? 'text-mute line-through' : ''}>{s.text}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}
