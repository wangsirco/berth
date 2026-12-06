import { ArrowUp, Check, ChevronRight, File as FileIcon, FileArchive, Folder, FolderPlus, Plus, X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Input } from '@/components/ui/Field'
import { cx } from '@/components/ui/cx'
import { ApiError, get } from '@/lib/api'
import { bytes } from '@/lib/format'
import { useT } from '@/lib/i18n'
import type { Entry } from './FilesPage'

export const join = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name
export const parent = (p: string) => p.replace(/\/[^/]+\/?$/, '') || '/'
export const ARCHIVE = /\.(zip|tar\.gz|tgz|tar\.zst|tzst|tar|7z)$/i

// FolderBrowser: walk the server's folders and pick one (folders only). The person can
// also make a new folder on the way.
function FolderBrowser({ start, top, value, onChange, avoid = [] }: { start: string; top: string; value: string; onChange: (p: string) => void; avoid?: string[] }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [dirs, setDirs] = useState<Entry[]>([])
  const [err, setErr] = useState('')
  const [making, setMaking] = useState<string | null>(null)
  const load = () => get<{ result: Entry[] }>(`/api/v1/hosts/${host}/files/list?path=${encodeURIComponent(value)}`)
    .then((r) => { setErr(''); setDirs((r.result ?? []).filter((e) => e.dir).sort((a, b) => a.name.localeCompare(b.name))) })
    .catch((e: ApiError) => { setDirs([]); setErr(e.message) })
  useEffect(() => { void load() }, [value, host]) // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => { if (!value) onChange(start) }, []) // eslint-disable-line react-hooks/exhaustive-deps
  const crumbs = value.split('/').filter(Boolean)
  // a folder being moved cannot take itself or anything inside it
  const blocked = (p: string) => avoid.some((a) => p === a || p.startsWith(a + '/'))
  return (
    <div className="rounded-[var(--radius-box)] border border-line">
      <div className="flex items-center gap-1 border-b border-line bg-soft px-2 py-1.5">
        <Button size="sm" variant="ghost" disabled={value === top || value === '/'} onClick={() => onChange(parent(value))} aria-label={t('files.up')}><ArrowUp className="size-3.5" /></Button>
        <nav className="flex min-w-0 flex-1 flex-wrap items-center gap-0.5 text-[12.5px]" aria-label={t('files.path')}>
          <button type="button" className="rounded px-1 hover:bg-canvas" onClick={() => onChange(top === '/' ? '/' : top)}>{top === '/' ? '/' : top}</button>
          {crumbs.map((c, i) => {
            const p = '/' + crumbs.slice(0, i + 1).join('/')
            if (top !== '/' && !p.startsWith(top + '/')) return null
            return <span key={p} className="inline-flex items-center"><ChevronRight className="size-3 text-mute" />
              <button type="button" className={cx('rounded px-1 hover:bg-canvas', i === crumbs.length - 1 && 'font-semibold')} onClick={() => onChange(p)}>{c}</button></span>
          })}
        </nav>
        <Button size="sm" variant="ghost" onClick={() => setMaking('')} aria-label={t('files.new_folder')} title={t('files.new_folder')}><FolderPlus className="size-3.5" /></Button>
      </div>
      {making !== null && (
        <form className="flex gap-2 border-b border-line px-2 py-1.5" onSubmit={(e) => {
          e.preventDefault()
          if (!making || making.includes('/')) return
          const p = join(value, making)
          setMaking(null)
          run('file.mkdir', { path: p }, { host, onDone: () => onChange(p) })
        }}>
          <Input autoFocus className="h-8" value={making} onChange={(e) => setMaking(e.target.value)} placeholder={t('files.prompt_dir')} aria-label={t('files.new_folder')} />
          <Button size="sm" type="submit" variant="primary" disabled={!making}>{t('fops.mkdir_go')}</Button>
          <Button size="sm" onClick={() => setMaking(null)}>{t('common.cancel')}</Button>
        </form>
      )}
      <ul className="max-h-[42vh] min-h-32 overflow-auto py-1" data-folder-list>
        {err && <li className="px-3 py-2 text-[12.5px] text-bad">{err}</li>}
        {!err && dirs.length === 0 && <li className="px-3 py-2 text-[12.5px] text-mute">{t('fops.no_subfolders')}</li>}
        {dirs.map((d) => (
          <li key={d.path}>
            <button type="button" disabled={blocked(d.path)} onClick={() => onChange(d.path)}
              className="flex w-full items-center gap-2 px-3 py-1.5 text-left text-[13px] hover:bg-soft disabled:opacity-40">
              <Folder className="size-4 shrink-0 text-acc" /><span className="truncate">{d.name}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  )
}

// MoveDialog: put the chosen files and folders into another folder, moved or copied.
export function MoveDialog({ op, items, dir, top, onClose, onDone }: { op: 'move' | 'copy'; items: Entry[]; dir: string; top: string; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [dest, setDest] = useState(dir)
  const same = op === 'move' && dest === dir
  return (
    <Dialog open wide onOpenChange={(o) => !o && onClose()} title={t('fops.' + op + '_title', { n: items.length })}
      description={<span className="num">{items.slice(0, 3).map((e) => e.name).join(t('list.sep'))}{items.length > 3 ? t('fops.and_more', { n: items.length - 3 }) : ''}</span>}
      footer={<>
        <span className="num min-w-0 truncate text-[12.5px] text-mute">{t('fops.to', { dir: dest })}</span>
        <Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={same} data-move-here onClick={() => { onClose(); run('file.' + op, { paths: items.map((e) => e.path), dest }, { host, onDone }) }}>
          {t('fops.' + op + '_here', { n: items.length })}</Button>
      </>}>
      <div className="space-y-2 px-4 py-3">
        <FolderBrowser start={dir} top={top} value={dest} onChange={setDest} avoid={op === 'move' ? items.filter((e) => e.dir).map((e) => e.path) : []} />
        {same && <p className="text-[12px] text-mute">{t('fops.same_folder')}</p>}
      </div>
    </Dialog>
  )
}

// ExtractDialog: unpack an archive into a new folder next to it, right here, or anywhere.
export function ExtractDialog({ entry, dir, top, onClose, onDone }: { entry: Entry; dir: string; top: string; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const base = entry.name.replace(ARCHIVE, '')
  const [where, setWhere] = useState<'sub' | 'here' | 'other'>('sub')
  const [name, setName] = useState(base)
  const [other, setOther] = useState(dir)
  const dest = where === 'sub' ? join(dir, name) : where === 'here' ? dir : other
  const opt = (k: typeof where, label: string, sub: string) => (
    <button key={k} type="button" role="radio" aria-checked={where === k} onClick={() => setWhere(k)}
      className={cx('rounded-[var(--radius-box)] border px-3 py-2 text-left', where === k ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
      <div className="text-[13px] font-semibold">{label}</div><div className="num truncate text-[11.5px] text-mute">{sub}</div>
    </button>
  )
  return (
    <Dialog open wide onOpenChange={(o) => !o && onClose()} title={t('fops.extract_title', { name: entry.name })}
      footer={<>
        <span className="num min-w-0 truncate text-[12.5px] text-mute">{t('fops.to', { dir: dest })}</span>
        <Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={where === 'sub' && (!name || name.includes('/'))} data-extract-go
          onClick={() => { onClose(); run('file.extract', { path: entry.path, dest }, { host, onDone }) }}>{t('files.extract')}</Button>
      </>}>
      <div className="space-y-3 px-4 py-3">
        <div className="grid gap-2 sm:grid-cols-3" role="radiogroup">
          {opt('sub', t('fops.x_sub'), join(dir, name || '…'))}
          {opt('here', t('fops.x_here'), dir)}
          {opt('other', t('fops.x_other'), where === 'other' ? other : t('fops.x_other_d'))}
        </div>
        {where === 'sub' && <Input value={name} onChange={(e) => setName(e.target.value)} aria-label={t('fops.x_sub')} />}
        {where === 'here' && <p className="text-[12px] text-mute">{t('fops.x_here_d')}</p>}
        {where === 'other' && <FolderBrowser start={dir} top={top} value={other} onChange={setOther} />}
      </div>
    </Dialog>
  )
}

export interface UpItem { key: string; file: File; rel: string; p: number; state: 'wait' | 'up' | 'done' | 'err'; err?: string }

// UploadDialog: what is about to be uploaded, where to, and each file's progress. More
// files can be added before starting; the dialog can be closed while it runs (the
// progress stays at the top of the folder).
export function UploadDialog({ items, dir, existing, busy, onAdd, onAddFolder, onRemove, onStart, onClose, onExtract }: {
  items: UpItem[]; dir: string; existing: Set<string>; busy: boolean
  onAdd: () => void; onAddFolder: () => void; onRemove: (key: string) => void; onStart: () => void; onClose: () => void; onExtract: (rel: string) => void
}) {
  const t = useT()
  const waiting = items.filter((x) => x.state === 'wait')
  const done = items.filter((x) => x.state === 'done').length
  const failed = items.filter((x) => x.state === 'err').length
  const total = items.reduce((n, x) => n + x.file.size, 0)
  const sent = items.reduce((n, x) => n + x.file.size * (x.state === 'done' ? 1 : x.p), 0)
  const finished = !busy && items.length > 0 && waiting.length === 0
  const clash = waiting.filter((x) => existing.has(x.rel.split('/')[0])).length
  return (
    <Dialog open wide onOpenChange={(o) => !o && onClose()} title={t('fops.up_title', { dir })}
      description={items.length ? t('fops.up_summary', { n: items.length, size: bytes(total) }) : undefined}
      footer={<>
        {!finished && <Button size="sm" onClick={onAdd} disabled={busy}><Plus className="size-3.5" />{t('fops.up_add')}</Button>}
        {!finished && <Button size="sm" variant="ghost" onClick={onAddFolder} disabled={busy}>{t('files.upload_folder')}</Button>}
        <Button className="ml-auto" onClick={onClose}>{busy ? t('fops.up_background') : finished ? t('common.close') : t('common.cancel')}</Button>
        {!finished && <Button variant="primary" disabled={busy || waiting.length === 0} onClick={onStart} data-upload-start>
          {busy ? t('fops.up_running', { done, n: items.length }) : t('fops.up_start', { n: waiting.length })}</Button>}
      </>}>
      <div className="px-4 py-3">
        {(busy || finished) && (
          <div className="mb-3">
            <div className="mb-1 flex justify-between text-[12px] text-mute"><span>{t('fops.up_progress', { done, n: items.length })}</span><span className="num">{bytes(sent)} / {bytes(total)}</span></div>
            <div className="h-1.5 overflow-hidden rounded-full bg-soft"><div className={cx('h-full', failed ? 'bg-warn' : 'bg-acc')} style={{ width: (total ? (sent / total) * 100 : 0) + '%' }} /></div>
          </div>
        )}
        {clash > 0 && <Notice tone="warn">{t('fops.up_clash', { n: clash })}</Notice>}
        {items.length === 0 && <p className="py-6 text-center text-[13px] text-mute">{t('fops.up_empty')}</p>}
        <ul className="max-h-[48vh] divide-y divide-line overflow-auto" data-upload-list>
          {items.map((x) => (
            <li key={x.key} className="flex items-center gap-3 py-1.5 text-[12.5px]">
              {ARCHIVE.test(x.rel) ? <FileArchive className="size-4 shrink-0 text-mute" /> : <FileIcon className="size-4 shrink-0 text-mute" />}
              <span className="min-w-0 flex-1 truncate" title={x.rel}>{x.rel}
                {x.state === 'wait' && existing.has(x.rel.split('/')[0]) && <span className="ml-1.5 text-warn">{t('fops.up_exists')}</span>}
                {x.err && <span className="ml-1.5 text-bad">{x.err}</span>}</span>
              <span className="num w-16 text-right text-mute">{bytes(x.file.size)}</span>
              <span className="flex w-36 items-center gap-2">
                {x.state === 'wait' ? <span className="text-mute">{t('fops.up_wait')}</span>
                  : x.state === 'done' ? <><Check className="size-3.5 text-ok" /><span className="text-mute">{t('fops.up_done')}</span>
                    {ARCHIVE.test(x.rel) && !x.rel.includes('/') && <button type="button" className="text-acc hover:underline" onClick={() => onExtract(x.rel)}>{t('files.extract')}</button>}</>
                    : x.state === 'err' ? <span className="text-bad">{t('fops.up_failed')}</span>
                      : <><span className="h-1.5 flex-1 overflow-hidden rounded-full bg-soft"><span className="block h-full bg-acc" style={{ width: x.p * 100 + '%' }} /></span><span className="num w-9 text-right">{Math.round(x.p * 100)}%</span></>}
              </span>
              <button type="button" className="text-mute hover:text-fg disabled:invisible" disabled={x.state !== 'wait'} onClick={() => onRemove(x.key)} aria-label={t('fops.up_remove')}><X className="size-3.5" /></button>
            </li>
          ))}
        </ul>
      </div>
    </Dialog>
  )
}
