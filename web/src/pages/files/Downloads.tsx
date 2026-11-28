import { CheckCircle2, CloudDownload, FolderOpen, Pause, Play, Trash2, TriangleAlert } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router-dom'
import { useChange } from '@/components/change/ChangeDialog'
import { hostPath, useHost } from '@/components/shell/host'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Select, Switch, Textarea } from '@/components/ui/Field'
import { bytes, datetime, rate } from '@/lib/format'
import { useApi, useInterval } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'

// The server's downloader: paste links (http, ftp, magnet, Thunder…) or a torrent, pick the
// folder and who the files belong to; the server downloads them itself.

interface Task {
  gid: string; status: string; name: string; totalLength: string; completedLength: string; downloadSpeed: string; uploadSpeed: string; connections: string; numSeeders?: string
  errorMessage?: string; dir: string; owner?: string; mode?: string; added_by?: string; added_at?: number; finished?: boolean; source?: string
}
interface Data { status: { installed: boolean; running: boolean; default: string } | null; tasks: Task[]; ready: boolean; error?: string }

export function useDownloads(on = true) {
  const d = useApi<Data>(on ? '/api/v1/downloads' : null, [on])
  useInterval(() => { if (document.visibilityState === 'visible') void d.reload() }, 3000)
  useEvents(['change.done'], () => void d.reload())
  return d
}

// DownloadDialog: what to download, where, and who it belongs to afterwards
export function DownloadDialog({ dir, onClose, onDone }: { dir: string; onClose: () => void; onDone?: () => void }) {
  const t = useT()
  const run = useChange()
  const d = useDownloads()
  const [urls, setUrls] = useState('')
  const [torrent, setTorrent] = useState('')
  const [tname, setTname] = useState('')
  const [to, setTo] = useState(dir)
  const [owner, setOwner] = useState('')
  const [mode, setMode] = useState('')
  const [extract, setExtract] = useState(false)
  const [scan, setScan] = useState(true)
  const [seed, setSeed] = useState(false)
  const [limit, setLimit] = useState('0')
  const ready = d.data?.ready
  const list = urls.split('\n').map((x) => x.trim()).filter(Boolean)
  const ed2k = list.some((u) => u.toLowerCase().startsWith('ed2k://'))
  const pick = async (f: File | undefined) => {
    if (!f) return
    const b = new Uint8Array(await f.arrayBuffer())
    let s = ''
    for (let i = 0; i < b.length; i++) s += String.fromCharCode(b[i])
    setTorrent(btoa(s)); setTname(f.name)
  }
  const go = () => run('download.add', { urls: list, torrent: torrent || undefined, dir: to, owner, group: owner, mode, extract, scan, seed, limit_kbps: Number(limit) }, { host: 'local', onDone: () => { onDone?.(); onClose() } })
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('dl.title')}
      footer={<><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        {ready ? <Button variant="primary" disabled={(!list.length && !torrent) || ed2k} onClick={go} data-testid="dl-start"><CloudDownload className="size-3.5" />{t('dl.start')}</Button>
          : <Button variant="primary" onClick={() => run('download.setup', {}, { host: 'local', onDone: () => void d.reload() })} data-testid="dl-setup">{t('dl.setup')}</Button>}</>}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-download-dialog>
        {d.data && !ready && <Notice>{t('dl.setup_note')}</Notice>}
        <Field label={t('dl.links')} hint={t('dl.links_hint')}><Textarea className="num h-28 text-[12.5px]" value={urls} onChange={(e) => setUrls(e.target.value)} placeholder={'https://…\nmagnet:?xt=…\nthunder://…'} /></Field>
        {ed2k && <Notice tone="warn">{t('dl.ed2k')}</Notice>}
        <label className="inline-flex cursor-pointer items-center gap-2 text-acc"><input type="file" accept=".torrent" className="hidden" onChange={(e) => void pick(e.target.files?.[0])} />{tname ? t('dl.torrent_picked', { name: tname }) : t('dl.torrent')}</label>
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('dl.to')}><Input className="num" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
          <Field label={t('dl.owner')} hint={t('dl.owner_hint')}><Input value={owner} onChange={(e) => setOwner(e.target.value)} placeholder={t('dl.owner_keep')} /></Field>
          <Field label={t('dl.mode')}><Select value={mode} onChange={(e) => setMode(e.target.value)}>{['', '755', '775', '750', '700'].map((m) => <option key={m} value={m}>{m ? `${m} · ${t('perm.m' + m)}` : t('dl.mode_keep')}</option>)}</Select></Field>
          <Field label={t('share.rate')}><Select value={limit} onChange={(e) => setLimit(e.target.value)}>{['0', '1024', '5120', '10240'].map((r) => <option key={r} value={r}>{r === '0' ? t('share.rate_none') : `${Number(r) / 1024} MB/s`}</option>)}</Select></Field>
        </div>
        <div className="flex flex-wrap gap-4"><Switch checked={extract} onChange={setExtract} label={t('dl.extract')} /><Switch checked={scan} onChange={setScan} label={t('dl.scan')} /><Switch checked={seed} onChange={setSeed} label={t('dl.seed')} /></div>
      </div>
    </Dialog>
  )
}

export default function DownloadsPage() {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const d = useDownloads()
  const [adding, setAdding] = useState(false)
  if (!d.data) return d.error ? <Notice tone="bad">{d.error.message}</Notice> : null
  const s = d.data
  const pct = (x: Task) => (Number(x.totalLength) > 0 ? (Number(x.completedLength) / Number(x.totalLength)) * 100 : 0)
  const groups: [string, Task[]][] = [['active', s.tasks.filter((x) => ['active', 'waiting', 'paused'].includes(x.status))], ['complete', s.tasks.filter((x) => x.status === 'complete')], ['error', s.tasks.filter((x) => x.status === 'error' || x.status === 'removed')]]
  return (
    <div className="space-y-3" data-downloads-page>
      <div className="flex items-center gap-2">
        <p className="text-[12.5px] text-mute">{t('dl.intro')}</p>
        <Button className="ml-auto" variant="primary" onClick={() => setAdding(true)}><CloudDownload className="size-3.5" />{t('dl.new')}</Button>
      </div>
      {!s.ready && <Notice>{t('dl.setup_note')} <Button size="sm" className="ml-2" onClick={() => run('download.setup', {}, { host: 'local', onDone: () => void d.reload() })}>{t('dl.setup')}</Button></Notice>}
      {groups.map(([k, l]) => (
        <Box key={k} title={t('dl.g_' + k)} count={l.length} right={k !== 'active' && l.length > 0 ? <Button size="sm" variant="ghost" onClick={() => run('download.control', { action: 'clear' }, { host: 'local' })}>{t('dl.clear')}</Button> : undefined}>
          {l.length === 0 && <Empty title={t('dl.none')} />}
          <div className="divide-y divide-line text-[13px]">
            {l.map((x) => (
              <div key={x.gid} className="px-4 py-2.5" data-download={x.gid}>
                <div className="flex items-center gap-2">
                  {x.status === 'complete' ? <CheckCircle2 className="size-4 text-ok" /> : x.status === 'error' ? <TriangleAlert className="size-4 text-bad" /> : <CloudDownload className="size-4 text-acc" />}
                  <span className="min-w-0 flex-1 truncate font-medium" title={x.source}>{x.name}</span>
                  <Pill tone={x.status === 'complete' ? 'ok' : x.status === 'error' ? 'bad' : undefined}>{t('dl.st_' + x.status)}</Pill>
                  {x.status === 'active' && <Button size="sm" variant="ghost" onClick={() => run('download.control', { gid: x.gid, action: 'pause' }, { host: 'local' })}><Pause className="size-3.5" /></Button>}
                  {x.status === 'paused' && <Button size="sm" variant="ghost" onClick={() => run('download.control', { gid: x.gid, action: 'resume' }, { host: 'local' })}><Play className="size-3.5" /></Button>}
                  <Link to={hostPath(host, 'files' + x.dir)}><Button size="sm" variant="ghost"><FolderOpen className="size-3.5" /></Button></Link>
                  <Button size="sm" variant="ghost" onClick={() => run('download.control', { gid: x.gid, action: 'remove' }, { host: 'local' })}><Trash2 className="size-3.5" /></Button>
                </div>
                {x.status !== 'complete' && <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-line"><div className="h-full rounded-full bg-acc" style={{ width: pct(x) + '%' }} /></div>}
                <div className="num mt-1 flex flex-wrap gap-3 text-[12px] text-mute">
                  <span>{bytes(Number(x.completedLength))} / {Number(x.totalLength) ? bytes(Number(x.totalLength)) : '?'}</span>
                  {x.status === 'active' && <span>↓ {rate(Number(x.downloadSpeed))}{Number(x.uploadSpeed) > 0 ? ' · ↑ ' + rate(Number(x.uploadSpeed)) : ''}</span>}
                  <span>{x.dir}</span>
                  {x.owner && <span>{t('dl.owned_by', { owner: x.owner })}</span>}
                  {x.added_at ? <span>{x.added_by} · {datetime(x.added_at)}</span> : null}
                  {x.errorMessage && <span className="text-bad">{x.errorMessage}</span>}
                </div>
              </div>
            ))}
          </div>
        </Box>
      ))}
      {adding && <DownloadDialog dir={s.status?.default ?? '/srv/downloads'} onClose={() => setAdding(false)} onDone={() => void d.reload()} />}
    </div>
  )
}
