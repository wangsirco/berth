import { Plus, X } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'

// InlineCreate: when something a form needs does not exist yet (a DNS account, a database,
// a backup destination), make it right there instead of sending the person to another
// page. The button opens the form in place; once made, it closes and hands the new thing
// back so the outer form can pick it.
export function InlineCreate({ label, children, onCreated, open: start = false }: {
  label: ReactNode; children: (done: (result?: unknown) => void, cancel: () => void) => ReactNode; onCreated?: (result?: unknown) => void; open?: boolean
}) {
  const [open, setOpen] = useState(start)
  if (!open) return <Button size="sm" onClick={() => setOpen(true)}><Plus className="size-3.5" />{label}</Button>
  return (
    <div className="relative rounded-[var(--radius-box)] border border-dashed border-acc p-3">
      <button type="button" className="absolute right-2 top-2 text-mute hover:text-fg" aria-label="close" onClick={() => setOpen(false)}><X className="size-3.5" /></button>
      {children((r) => { setOpen(false); onCreated?.(r) }, () => setOpen(false))}
    </div>
  )
}
