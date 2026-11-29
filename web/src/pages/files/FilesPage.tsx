import { folderLabel } from './labels'
import { ArrowLeft, ArrowRight, ArrowUp, ChevronRight, Download, Pencil, RotateCw, File, FileArchive, Folder, FolderPlus, FilePlus, CloudDownload, Link2, MoreHorizontal, Network, Search, Star, Trash2, Upload as UploadIcon } from 'lucide-react'
import { useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate, useParams } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { CodeEditor, languageOf, type EditorApi } from '@/components/code/CodeEditor'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog, Drawer } from '@/components/ui/Dialog'
import { Input, Switch } from '@/components/ui/Field'
import { Menu } from '@/components/ui/Menu'
import { cx } from '@/components/ui/cx'
import { ApiError, get } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { bytes, datetime } from '@/lib/format'
import { useT } from '@/lib/i18n'
import { AvScanButton } from './AvScan'
import { ConnectDialog } from './ConnectDialog'
import { DownloadDialog } from './Downloads'
import { PermDialog } from './PermDialog'
import { useAppFolders } from './appfolders'
import { SyncButton } from './Sync'
import { ShareDialog } from './ShareDialog'
import { runQueue, uploadFile } from './Upload'


// the folders people actually look for, one click each
const PLACES: [string, string][] = [['/srv/berth/caddy/sites', 'sites'], ['/srv/apps', 'apps'], ['/srv/code', 'code'], ['/srv/berth/backups', 'backups'], ['/home', 'home'], ['/', 'root']]
export interface Entry { name: string; path: string; dir: boolean; link?: boolean; link_target?: string; size: number; mtime: number; mode: string; perm: string; owner: string; group: string }

const join = (dir: string, name: string) => (dir === '/' ? '' : dir) + '/' + name
const parent = (p: string) => p.replace(/\/[^/]+\/?$/, '') || '/'
const ARCHIVE = /\.(zip|tar\.gz|tgz|tar\.zst|tzst|tar|7z)$/i
const PREVIEW = /\.(png|jpe?g|gif|webp|avif|pdf|mp4|webm|mov|mp3|ogg|wav|m4a)$/i

export default function FilesPage() {
  const t = useT()
  const nav = useNavigate()
  const run = useChange()
  const { host } = useHost()
  const { user } = useAuth()
  const write = can(user, 'files.write')
  const canSftp = can(user, 'system.manage')
  const star = useParams()['*'] ?? ''
  const [roots, setRoots] = useState<string[]>([])
  const path = '/' + star.replace(/^\/+|\/+$/g, '')
  const [entries, setEntries] = useState<Entry[]>([])
  const [err, setErr] = useState('')
  const [hidden, setHidden] = useState(() => localStorage.getItem('berth.files.hidden') === '1')
  const [sort, setSort] = useState<'name' | 'size' | 'mtime'>('name')
  const [sel, setSel] = useState<Set<string>>(new Set())
  const [edit, setEdit] = useState<Entry | null>(null)
  const [perm, setPerm] = useState<Entry | null>(null)
  const [share, setShare] = useState<string | null>(null)
  const [inbox, setInbox] = useState(false)
  const [connect, setConnect] = useState(false)
  const [dl, setDl] = useState(false)
  const [prompt, setPrompt] = useState<{ kind: 'file' | 'dir' | 'rename' | 'archive' | 'extract'; entry?: Entry } | null>(null)
  const [uploads, setUploads] = useState<Record<string, number>>({})
  const [search, setSearch] = useState<{ q: string; content: boolean; results?: string[] } | null>(null)
  const [favs, setFavs] = useState<string[]>(() => JSON.parse(localStorage.getItem('berth.files.favs') ?? '[]'))
  const fileInput = useRef<HTMLInputElement>(null)
  const dirInput = useRef<HTMLInputElement>(null)
  const go = (p: string) => { setSel(new Set()); nav(hostPath(host, 'files' + p)) }
  const appFolder = useAppFolders(host, can(user, 'store.install'))
  const lab = (p: string) => appFolder(p) ?? folderLabel(p)

  useEffect(() => { get<{ roots: string[] }>(`/api/v1/hosts/${host}/files/roots`).then((r) => setRoots(r.roots)).catch(() => {}) }, [host])
  useEffect(() => {
    if (roots.length && path === '/' && !roots.includes('/')) go(roots[0])
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [roots, path])
  const load = async () => {
    setErr('')
    try {
      const r = await get<{ result: Entry[] }>(`/api/v1/hosts/${host}/files/list?path=${encodeURIComponent(path)}${hidden ? '&hidden=1' : ''}`)
      setEntries(r.result ?? [])
    } catch (e) { setEntries([]); setErr((e as ApiError).message) }
  }
  useEffect(() => { void load() }, [path, hidden, host]) // eslint-disable-line react-hooks/exhaustive-deps
  const sorted = useMemo(() => [...entries].sort((a, b) => (a.dir !== b.dir ? (a.dir ? -1 : 1) : sort === 'size' ? b.size - a.size : sort === 'mtime' ? b.mtime - a.mtime : a.name.localeCompare(b.name))), [entries, sort])
  const crumbs = path.split('/').filter(Boolean)
  // back and forward like a file explorer (its own history: other pages are not in it)
  const [hist, setHist] = useState<{ list: string[]; i: number }>({ list: [path], i: 0 })
  const stepping = useRef(false)
  useEffect(() => {
    if (stepping.current) { stepping.current = false; return }
    setHist((h) => (h.list[h.i] === path ? h : { list: [...h.list.slice(0, h.i + 1), path], i: h.i + 1 }))
  }, [path])
  const step = (d: number) => { const i = hist.i + d; if (i < 0 || i >= hist.list.length) return; stepping.current = true; setHist({ ...hist, i }); go(hist.list[i]) }
  const [typing, setTyping] = useState<string | null>(null) // the path bar being edited
  const jump = (p: string) => { setTyping(null); const c = '/' + p.trim().replace(/^\/+|\/+$/g, ''); if (c !== path) go(c) }
  const done = () => { setSel(new Set()); void load() }
  const selected = sorted.filter((e) => sel.has(e.path))

  const upload = async (files: FileList | null) => {
    if (!files?.length) return
    const list = [...files]
    const errs = await runQueue(list, (f) => uploadFile({
      host, file: f, dest: join(path, (f as File & { webkitRelativePath?: string }).webkitRelativePath || f.name),
      onProgress: (s, total) => setUploads((u) => ({ ...u, [f.name]: s / total })),
    }))
    setUploads({})
    if (errs.length) setErr((errs[0] as Error).message)
    void load()
  }
  const toggleFav = () => {
    const next = favs.includes(path) ? favs.filter((f) => f !== path) : [...favs, path]
    setFavs(next)
    localStorage.setItem('berth.files.favs', JSON.stringify(next))
  }
  const download = (paths: string[]) => {
    const q = paths.map((p) => 'path=' + encodeURIComponent(p)).join('&')
    window.location.href = `/api/v1/hosts/${host}/files/download?${q}`
  }
  const rowMenu = (e: Entry) => [
    ...(!e.dir ? [{ label: t('files.edit'), onClick: () => setEdit(e) }, { label: t('files.download'), onClick: () => download([e.path]) }, { label: t('share.make'), onClick: () => setShare(e.path) }] : []),
    ...(write ? [
      { label: t('files.rename'), onClick: () => setPrompt({ kind: 'rename', entry: e }) },
      { label: t('files.permissions'), onClick: () => setPerm(e) },
      ...(ARCHIVE.test(e.name) ? [{ label: t('files.extract'), onClick: () => setPrompt({ kind: 'extract', entry: e }) }] : []),
      'sep' as const,
      { label: t('files.trash'), danger: true, onClick: () => run('file.trash', { paths: [e.path] }, { host, onDone: done }) },
    ] : []),
  ]
  const [dragging, setDragging] = useState(false)
  return (
    <div className={cx('space-y-3', dragging && 'rounded-[var(--radius-box)] outline-2 outline-dashed outline-acc')}
      onDragOver={(e) => { if (write && e.dataTransfer.types.includes('Files')) { e.preventDefault(); setDragging(true) } }}
      onDragLeave={(e) => { if (e.currentTarget === e.target) setDragging(false) }}
      onDrop={(e) => { e.preventDefault(); setDragging(false); if (write) void upload(e.dataTransfer.files) }}>
      {err && <Notice tone="bad">{err}</Notice>}
      {dragging && <Notice>{t('files.drop_here', { dir: path })}</Notice>}
      {(() => { const l = lab(path); return l && (
        <div className={cx('rounded-[var(--radius-box)] border px-3.5 py-2 text-[12.5px]', l.danger ? 'border-warn/50 bg-warn/10' : 'border-line bg-soft')}>
          <b className="font-semibold">{t('flabel.' + l.key, { name: l.arg ?? '' })}</b>：{t('flabel.' + l.key + '_d', { name: l.arg ?? '' })}{l.danger ? ' ' + t('flabel.danger_d') : ''}
        </div>) })()}
      <div className="flex flex-wrap items-center gap-1.5 text-[12.5px]" data-files-places>
        <span className="text-mute">{t('files.places')}</span>
        {PLACES.filter(([p]) => !roots.length || roots.includes('/') || roots.some((r) => p.startsWith(r))).map(([p, k]) => (
          <button key={p} type="button" onClick={() => go(p)} className={cx('rounded-full border px-2.5 py-0.5', path === p ? 'border-acc bg-tint text-acc' : 'border-line hover:border-acc')}>{t('files.place_' + k)}</button>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <div className="flex items-center gap-0.5" data-files-nav>
          <Button size="sm" variant="ghost" disabled={hist.i === 0} onClick={() => step(-1)} aria-label={t('files.back')} title={t('files.back')}><ArrowLeft className="size-4" /></Button>
          <Button size="sm" variant="ghost" disabled={hist.i >= hist.list.length - 1} onClick={() => step(1)} aria-label={t('files.forward')} title={t('files.forward')}><ArrowRight className="size-4" /></Button>
          <Button size="sm" variant="ghost" disabled={path === '/'} onClick={() => go(parent(path))} aria-label={t('files.up')} title={t('files.up')}><ArrowUp className="size-4" /></Button>
          <Button size="sm" variant="ghost" onClick={() => void load()} aria-label={t('files.refresh')} title={t('files.refresh')}><RotateCw className="size-4" /></Button>
        </div>
        {typing !== null ? <form className="min-w-0 flex-1" onSubmit={(e) => { e.preventDefault(); jump(typing) }}>
          <Input autoFocus className="num h-8" value={typing} onChange={(e) => setTyping(e.target.value)} onBlur={() => setTyping(null)} onKeyDown={(e) => { if (e.key === 'Escape') setTyping(null) }} aria-label={t('files.path')} data-path-input />
        </form> :
        <nav className="flex min-w-0 flex-1 cursor-text flex-wrap items-center gap-0.5 rounded-[var(--radius-box)] border border-transparent px-1 text-[13.5px] hover:border-line" aria-label={t('files.path')} onClick={(e) => { if (e.target === e.currentTarget) setTyping(path) }} title={t('files.path_edit')} data-path-bar>
          <button className="rounded px-1 hover:bg-soft" onClick={() => go('/')}>/</button>
          {crumbs.map((c, i) => (
            <span key={i} className="inline-flex items-center">
              {i > 0 && <ChevronRight className="size-3.5 text-mute" />}
              <button className={cx('rounded px-1 hover:bg-soft', i === crumbs.length - 1 && 'font-semibold')} onClick={() => go('/' + crumbs.slice(0, i + 1).join('/'))}>{c}</button>
            </span>
          ))}
          <button aria-label={t('files.favorite')} onClick={toggleFav} className="ml-1 text-mute hover:text-fg"><Star className={cx('size-4', favs.includes(path) && 'fill-[#f2c94c] text-[#f2c94c]')} /></button>
          <button aria-label={t('files.path_edit')} onClick={() => setTyping(path)} className="ml-1 text-mute hover:text-fg"><Pencil className="size-3.5" /></button>
        </nav>}
        <Button size="sm" onClick={() => setSearch({ q: '', content: false })}><Search className="size-3.5" /><span className="max-sm:hidden">{t('common.search')}</span></Button>
        {canSftp && <AvScanButton paths={sel.size ? [...sel] : [path]} />}
        {write && <Button size="sm" onClick={() => setDl(true)} data-download-here><CloudDownload className="size-3.5" /><span className="max-sm:hidden">{t('dl.here')}</span></Button>}
        {canSftp && <Button size="sm" onClick={() => setConnect(true)} data-connect><Network className="size-3.5" /><span className="max-sm:hidden">{t('conn.button')}</span></Button>}
        {canSftp && <SyncButton path={path} />}
        {write && <>
          <Button size="sm" onClick={() => setPrompt({ kind: 'dir' })} data-new-folder><FolderPlus className="size-3.5" /><span className="max-sm:hidden">{t('files.new_folder')}</span></Button>
          <Button size="sm" onClick={() => setPrompt({ kind: 'file' })}><FilePlus className="size-3.5" /><span className="max-sm:hidden">{t('files.new_file')}</span></Button>
          <Menu trigger={<Button size="sm" variant="primary"><UploadIcon className="size-3.5" />{t('files.upload')}</Button>} items={[
            { label: t('files.upload_files'), onClick: () => fileInput.current?.click() },
            { label: t('files.fetch_url'), onClick: () => { const u = window.prompt(t('files.fetch_prompt')); if (u) run('file.fetch', { url: u.trim(), path }, { host, onDone: done }) } },
            { label: t('files.upload_folder'), onClick: () => dirInput.current?.click() },
          ]} />
          <input ref={fileInput} type="file" multiple hidden onChange={(e) => void upload(e.target.files)} />
          <input ref={dirInput} type="file" hidden {...{ webkitdirectory: '' }} onChange={(e) => void upload(e.target.files)} />
        </>}
      </div>
      {favs.length > 0 && (
        <div className="flex flex-wrap gap-1.5 text-[12.5px]">{favs.map((f) => <button key={f} onClick={() => go(f)} className="num rounded-full border border-line px-2 hover:bg-soft">{f}</button>)}</div>
      )}
      {Object.keys(uploads).length > 0 && (
        <Box>{Object.entries(uploads).map(([n, p]) => (
          <div key={n} className="flex items-center gap-3 px-3.5 py-2 text-[12.5px]"><span className="min-w-0 flex-1 truncate">{n}</span>
            <span className="h-1.5 w-40 overflow-hidden rounded-full bg-soft"><span className="block h-full bg-acc" style={{ width: p * 100 + '%' }} /></span><span className="num w-10 text-right">{Math.round(p * 100)}%</span></div>
        ))}</Box>
      )}
      <Box
        title={sel.size ? t('files.selected', { n: sel.size }) : undefined}
        right={sel.size > 0 ? <>
          <Button size="sm" onClick={() => download(selected.map((e) => e.path))}><Download className="size-3.5" />{t('files.download')}</Button>
          {write && <Button size="sm" onClick={() => setPrompt({ kind: 'archive' })}><FileArchive className="size-3.5" />{t('files.compress')}</Button>}
          {write && <Button size="sm" variant="danger" onClick={() => run('file.trash', { paths: [...sel] }, { host, onDone: done, confirmName: undefined })}><Trash2 className="size-3.5" />{t('files.trash')}</Button>}
        </> : undefined}>
        <div className="flex items-center gap-3 border-b border-line bg-soft px-3.5 py-1.5 text-[12px] text-mute">
          <input type="checkbox" aria-label={t('files.select_all')} checked={sel.size > 0 && sel.size === sorted.length} onChange={(e) => setSel(e.target.checked ? new Set(sorted.map((x) => x.path)) : new Set())} />
          <button className="flex-1 text-left" onClick={() => setSort('name')}>{t('files.name')}{sort === 'name' && ' ↑'}</button>
          <button className="w-20 text-right" onClick={() => setSort('size')}>{t('files.size')}{sort === 'size' && ' ↓'}</button>
          <button className="hidden w-32 text-right md:block" onClick={() => setSort('mtime')}>{t('files.mtime')}{sort === 'mtime' && ' ↓'}</button>
          <span className="hidden w-36 lg:block">{t('files.perm')}</span>
          <label className="flex items-center gap-1"><input type="checkbox" checked={hidden} onChange={(e) => { setHidden(e.target.checked); localStorage.setItem('berth.files.hidden', e.target.checked ? '1' : '0') }} />{t('files.hidden')}</label>
          <span className="w-8" />
        </div>
        {path !== '/' && !roots.includes(path) && (
          <div className="flex cursor-pointer items-center gap-3 border-b border-line px-3.5 py-2 text-[13.5px] hover:bg-soft" onClick={() => go(parent(path))}>
            <span className="w-[13px]" /><Folder className="size-4 text-mute" />..</div>
        )}
        {sorted.length === 0 && !err && <Empty title={t('files.empty')} />}
        {sorted.map((e) => (
          <div key={e.path} className={cx('flex items-center gap-3 border-b border-line px-3.5 py-2 text-[13.5px] last:border-b-0 hover:bg-soft', sel.has(e.path) && 'bg-tint')}>
            <input type="checkbox" aria-label={e.name} checked={sel.has(e.path)} onChange={(x) => { const n = new Set(sel); if (x.target.checked) n.add(e.path); else n.delete(e.path); setSel(n) }} />
            <button className="flex min-w-0 flex-1 items-center gap-2 text-left" onClick={() => (e.dir ? go(e.path) : setEdit(e))}>
              {e.dir ? <Folder className="size-4 shrink-0 text-acc" /> : <File className="size-4 shrink-0 text-mute" />}
              <span className="truncate">{e.name}</span>
              {e.link && <span title={e.link_target}><Link2 className="size-3.5 text-mute" /></span>}
              {(() => { const l = e.dir ? lab(e.path) : null; return l && (
                <span title={t('flabel.' + l.key + '_d', { name: l.arg ?? '' })} className={cx('shrink-0 truncate rounded px-1.5 text-[11.5px]', l.danger ? 'bg-warn/15 text-warn' : 'bg-tint text-acc')}>
                  {t('flabel.' + l.key, { name: l.arg ?? '' })}{l.danger ? ' · ' + t('flabel.danger') : ''}</span>) })()}
            </button>
            <span className="num w-20 text-right text-[12px] text-mute">{e.dir ? '' : bytes(e.size)}</span>
            <span className="num hidden w-32 text-right text-[12px] text-mute md:block">{datetime(e.mtime)}</span>
            <span className="num hidden w-36 truncate text-[12px] text-mute lg:block">{e.perm} {e.owner}:{e.group}</span>
            <span onClick={(x) => x.stopPropagation()}><Menu trigger={<Button size="sm" variant="ghost" aria-label={t('common.more')}><MoreHorizontal className="size-4" /></Button>} items={rowMenu(e)} /></span>
          </div>
        ))}
      </Box>
      <div className="text-right"><button className="text-[12.5px] text-acc hover:underline" onClick={() => nav(hostPath(host, 'files-trash'))}>{t('files.open_trash')}</button></div>
      {edit && <FileEditor entry={edit} onClose={() => setEdit(null)} onSaved={done} />}
      {perm && <PermDialog entry={perm} onClose={() => setPerm(null)} onDone={done} warn={(() => { const l = lab(perm.path); return l?.key.startsWith('napp_') ? t('perm.app_warn', { name: l.arg ?? '' }) : undefined })()} />}
      {share && <ShareDialog path={share} inbox={inbox} onClose={() => { setShare(null); setInbox(false) }} />}
      {dl && <DownloadDialog dir={path} onClose={() => setDl(false)} />}
      {connect && <ConnectDialog path={path} onClose={() => setConnect(false)} onShareLink={() => { setConnect(false); setShare(path) }} onInbox={() => { setConnect(false); setInbox(true); setShare(path) }} />}
      {prompt && <NamePrompt kind={prompt.kind} entry={prompt.entry} dir={path} selected={selected} onClose={() => setPrompt(null)} onDone={done} />}
      {search && <SearchDialog dir={path} top={roots.includes('/') ? '/' : roots[0] ?? path} onClose={() => setSearch(null)} onOpen={(p) => { setSearch(null); go(parent(p)) }} />}
    </div>
  )
}

function NamePrompt({ kind, entry, dir, selected, onClose, onDone }: { kind: 'file' | 'dir' | 'rename' | 'archive' | 'extract'; entry?: Entry; dir: string; selected: Entry[]; onClose: () => void; onDone: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const initial = kind === 'rename' ? entry!.name : kind === 'archive' ? (selected[0]?.name ?? 'archive') + '.tar.zst' : kind === 'extract' ? entry!.name.replace(ARCHIVE, '') : ''
  const [name, setName] = useState(initial)
  const submit = () => {
    onClose()
    const target = join(dir, name)
    if (kind === 'dir') run('file.mkdir', { path: target }, { host, onDone })
    if (kind === 'file') run('file.write', { path: target, content: '' }, { host, onDone })
    if (kind === 'rename') run('file.rename', { path: entry!.path, to: target }, { host, onDone })
    if (kind === 'archive') run('file.archive', { paths: selected.map((e) => e.path), dest: target }, { host, onDone })
    if (kind === 'extract') run('file.extract', { path: entry!.path, dest: target }, { host, onDone })
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('files.prompt_' + kind)}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!name || name.includes('/')} onClick={submit}>{t('common.next')}</Button></>}>
      <form onSubmit={(e) => { e.preventDefault(); if (name) submit() }} className="px-4 py-3">
        <Input autoFocus value={name} onChange={(e) => setName(e.target.value)} aria-label={t('files.name')} />
        {kind === 'archive' && <p className="mt-1.5 text-[12px] text-mute">{t('files.archive_formats')}</p>}
      </form>
    </Dialog>
  )
}

function FileEditor({ entry, onClose, onSaved }: { entry: Entry; onClose: () => void; onSaved: () => void }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const { user } = useAuth()
  const [state, setState] = useState<{ text: string; mtime: number; truncated: boolean; binary: boolean; size: number } | null>(null)
  const [draft, setDraft] = useState('')
  const [err, setErr] = useState('')
  const preview = PREVIEW.test(entry.name)
  const src = `/api/v1/hosts/${host}/files/download?inline=1&path=${encodeURIComponent(entry.path)}`
  useEffect(() => {
    if (preview) return
    get<{ result: { content: string; mtime: number; truncated: boolean; binary: boolean; size: number } }>(`/api/v1/hosts/${host}/files/read?path=${encodeURIComponent(entry.path)}&max=2097152`)
      .then(({ result: r }) => {
        const text = r.binary ? '' : new TextDecoder().decode(Uint8Array.from(atob(r.content ?? ''), (c) => c.charCodeAt(0)))
        setState({ text, mtime: r.mtime, truncated: r.truncated, binary: r.binary, size: r.size })
        setDraft(text)
      }).catch((e: ApiError) => setErr(e.message))
  }, [entry.path, host, preview])
  const readOnly = !can(user, 'files.write') || !!state?.truncated || !!state?.binary
  const save = () => run('file.write', { path: entry.path, content: draft, expect_mtime: state!.mtime }, { host, onDone: () => { onSaved(); onClose() } })
  // Ctrl/⌘+S: save and keep editing
  const saveKeep = () => { if (!state || readOnly || draft === state.text) return; run('file.write', { path: entry.path, content: draft, expect_mtime: state.mtime }, { host, onDone: () => { setState({ ...state, text: draft, mtime: Math.floor(Date.now() / 1000) }); onSaved() } }) }
  const api = useRef<EditorApi | null>(null)
  const [wrap, setWrap] = useState(() => localStorage.getItem('berth.ed.wrap') === '1')
  const [size, setSize] = useState(() => Number(localStorage.getItem('berth.ed.size')) || 12.5)
  const [lang, setLang] = useState(languageOf(entry.name))
  const [full, setFull] = useState(false)
  useEffect(() => { localStorage.setItem('berth.ed.wrap', wrap ? '1' : '0'); localStorage.setItem('berth.ed.size', String(size)) }, [wrap, size])
  const lines = draft.split('\n').length
  return (
    <Drawer open onOpenChange={(o) => !o && onClose()} title={<span className="num">{entry.path}</span>}
      right={<a href={`/api/v1/hosts/${host}/files/download?path=${encodeURIComponent(entry.path)}`}><Button size="sm"><Download className="size-3.5" />{t('files.download')}</Button></a>}
      footer={!preview && state && !readOnly && <>
        <span className="text-[12.5px] text-mute">{draft !== state.text ? t('compose.unsaved') : bytes(state.size)}</span>
        <Button className="ml-auto" variant="primary" disabled={draft === state.text} onClick={save}>{t('action.file.write')}</Button>
      </>}>
      <div className="h-full p-3">
        {err && <Notice tone="bad">{err}</Notice>}
        {preview && (/\.pdf$/i.test(entry.name) ? <iframe title={entry.name} src={src} className="h-[80vh] w-full rounded border border-line" />
          : /\.(mp4|webm|mov)$/i.test(entry.name) ? <video src={src} controls className="max-h-[80vh] max-w-full" />
            : /\.(mp3|ogg|wav|m4a)$/i.test(entry.name) ? <audio src={src} controls />
              : <img src={src} alt={entry.name} className="max-h-[80vh] max-w-full rounded border border-line" />)}
        {state?.binary && <Empty title={t('files.binary')}>{t('files.binary_hint')}</Empty>}
        {state && !state.binary && <>
          {state.truncated && <div className="mb-2"><Pill tone="warn">{t('files.too_large')}</Pill></div>}
          <div className={cx(full && 'fixed inset-0 z-[80] flex flex-col bg-canvas p-3')} data-editor>
            <div className="mb-2 flex flex-wrap items-center gap-1 text-[12px]" data-editor-toolbar>
              <Button size="sm" variant="ghost" onClick={() => api.current?.find()} title="⌘F"><Search className="size-3.5" />{t('ed.find')}</Button>
              <Button size="sm" variant="ghost" onClick={() => api.current?.gotoLine()} title="⌘⌥G">{t('ed.goto')}</Button>
              <Button size="sm" variant={wrap ? 'primary' : 'ghost'} onClick={() => setWrap(!wrap)}>{t('ed.wrap')}</Button>
              <Button size="sm" variant="ghost" onClick={() => setSize(Math.max(10, size - 1))} aria-label={t('ed.smaller')}>A−</Button>
              <span className="num w-8 text-center text-mute">{size}</span>
              <Button size="sm" variant="ghost" onClick={() => setSize(Math.min(22, size + 1))} aria-label={t('ed.bigger')}>A+</Button>
              <select className="rounded-[var(--radius-box)] border border-line bg-canvas px-1.5 py-1" value={lang} onChange={(e) => setLang(e.target.value)} aria-label={t('ed.language')}>
                {['text', 'yaml', 'json', 'js', 'ts', 'py', 'md', 'html', 'css'].map((l) => <option key={l} value={l}>{l}</option>)}</select>
              <span className="num ml-auto text-mute">{t('ed.lines', { n: lines })}{!readOnly && ' · ⌘S ' + t('ed.save')}</span>
              {full && !readOnly && state && <Button size="sm" variant="primary" disabled={draft === state.text} onClick={saveKeep}>{t('action.file.write')}</Button>}
              <Button size="sm" variant="ghost" onClick={() => setFull(!full)}>{full ? t('ed.exit_full') : t('ed.full')}</Button>
            </div>
            <CodeEditor value={draft} onChange={setDraft} language={lang} readOnly={readOnly} height={full ? 'calc(100vh - 70px)' : 'calc(100vh - 210px)'} wrap={wrap} fontSize={size} onSave={saveKeep} api={api} />
          </div>
        </>}
      </div>
    </Drawer>
  )
}

function SearchDialog({ dir, top, onClose, onOpen }: { dir: string; top: string; onClose: () => void; onOpen: (p: string) => void }) {
  const t = useT()
  const { host } = useHost()
  const [scope, setScope] = useState<'here' | 'all'>('here')
  const where = scope === 'all' ? top : dir
  const [q, setQ] = useState('')
  const [content, setContent] = useState(false)
  const [res, setRes] = useState<string[] | null>(null)
  const [busy, setBusy] = useState(false)
  const go = async () => {
    setBusy(true)
    try {
      const r = await get<{ result: string[] }>(`/api/v1/hosts/${host}/files/search?path=${encodeURIComponent(where)}&${content ? 'q' : 'name'}=${encodeURIComponent(q)}`)
      setRes(r.result ?? [])
    } finally { setBusy(false) }
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('files.search_in', { dir: where })} wide>
      <div className="flex gap-1 px-4 pt-3" data-search-scope>{(['here', 'all'] as const).map((s) => (
        <Button key={s} size="sm" variant={scope === s ? 'primary' : 'ghost'} onClick={() => { setScope(s); setRes(null) }}>{t('files.scope_' + s)}</Button>
      ))}</div>
      <form onSubmit={(e) => { e.preventDefault(); void go() }} className="flex items-center gap-2 px-4 py-3">
        <Input autoFocus value={q} onChange={(e) => setQ(e.target.value)} aria-label={t('common.search')} />
        <Switch checked={content} onChange={setContent} label={t('files.search_content')} />
        <Button type="submit" variant="primary" disabled={!q || busy}>{t('common.search')}</Button>
      </form>
      {res && (res.length === 0 ? <Empty title={t('files.no_results')} /> : (
        <ul className="max-h-[50vh] overflow-auto border-t border-line">{res.map((p) => <li key={p}><button onClick={() => onOpen(p)} className="num w-full truncate px-4 py-1.5 text-left text-[12.5px] hover:bg-soft">{p}</button></li>)}</ul>
      ))}
    </Dialog>
  )
}
