import { ChevronRight, Folder, FolderUp } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Input } from '@/components/ui/Field'
import { get } from '@/lib/api'
import { useT } from '@/lib/i18n'

interface Entry { name: string; path: string; dir: boolean }

// FolderPicker: choose a folder on the server by browsing, not by typing a path from memory.
// The path can still be typed (or pasted); browsing starts where it points.
export function FolderPicker({ host, value, onChange, start = '/srv' }: { host: string; value: string; onChange: (p: string) => void; start?: string }) {
  const t = useT()
  const [open, setOpen] = useState(false)
  const [at, setAt] = useState(value || start)
  const [list, setList] = useState<Entry[] | null>(null)
  const [err, setErr] = useState('')
  useEffect(() => {
    if (!open) return
    setList(null); setErr('')
    get<{ result: Entry[] }>(`/api/v1/hosts/${host}/files/list?path=${encodeURIComponent(at)}`)
      .then((r) => setList(r.result.filter((e) => e.dir))).catch((e: Error) => setErr(e.message))
  }, [open, at, host])
  const up = at.replace(/\/[^/]+\/?$/, '') || '/'
  return (
    <div className="min-w-0 flex-1 space-y-1">
      <div className="flex gap-1.5">
        <Input className="num" placeholder="/data/…" value={value} onChange={(e) => onChange(e.target.value)} />
        <Button size="sm" onClick={() => { setAt(value || start); setOpen(!open) }}><Folder className="size-3.5" />{t('fpick.browse')}</Button>
      </div>
      {open && (
        <div className="rounded-[var(--radius-box)] border border-line text-[12.5px]">
          <div className="flex items-center gap-1 border-b border-line px-2 py-1">
            <button type="button" className="rounded p-0.5 hover:bg-soft" onClick={() => setAt(up)} aria-label={t('fpick.up')}><FolderUp className="size-3.5" /></button>
            <span className="num min-w-0 flex-1 truncate text-mute">{at}</span>
            <Button size="sm" variant="primary" onClick={() => { onChange(at); setOpen(false) }}>{t('fpick.use_this')}</Button>
          </div>
          <div className="max-h-48 overflow-auto p-1">
            {err && <p className="p-1 text-bad">{err}</p>}
            {list?.length === 0 && <p className="p-1 text-mute">{t('fpick.empty')}</p>}
            {list?.map((e) => (
              <button key={e.path} type="button" onClick={() => setAt(e.path)} className="flex w-full items-center gap-1.5 rounded px-1.5 py-1 text-left hover:bg-soft">
                <Folder className="size-3.5 text-acc" />{e.name}<ChevronRight className="ml-auto size-3 text-mute" />
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}
