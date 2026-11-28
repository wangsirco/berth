import { ShieldAlert } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useChange } from '@/components/change/ChangeDialog'
import { useHost } from '@/components/shell/host'
import { Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { cx } from '@/components/ui/cx'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Select, Switch } from '@/components/ui/Field'
import { get } from '@/lib/api'
import { useT } from '@/lib/i18n'

// PermDialog: who may do what with a file or folder, in words first (none / read / read and
// write for its owner, its group, everyone else) and in numbers for those who want them;
// owner and group picked from the system's; applied to everything inside with folders and
// files set apart (folders need "x" to be opened, files usually must not have it).

export interface PermEntry { path: string; name: string; dir: boolean; mode: string; owner: string; group: string }
type Level = 0 | 1 | 2 | 3 // none, read, read-write, read-write-run

const PRESETS = [['normal', '755', '644'], ['private', '700', '600'], ['team', '775', '664'], ['public', '777', '666']] as const

const levelOf = (bits: number, dir: boolean): Level => (bits & 4 ? (bits & 2 ? (!dir && bits & 1 ? 3 : 2) : 1) : 0)
const bitsOf = (l: Level, dir: boolean) => [0, dir ? 5 : 4, dir ? 7 : 6, 7][l]

export function PermDialog({ entry, onClose, onDone, warn }: { entry: PermEntry; onClose: () => void; onDone: () => void; warn?: string }) {
  const t = useT()
  const run = useChange()
  const { host } = useHost()
  const [mode, setMode] = useState(entry.mode.replace(/^0(?=\d{3}$)/, '').padStart(3, '0'))
  const [fileMode, setFileMode] = useState('644')
  const [owner, setOwner] = useState(entry.owner)
  const [group, setGroup] = useState(entry.group)
  const [recursive, setRecursive] = useState(false)
  const [numeric, setNumeric] = useState(false)
  const [users, setUsers] = useState<string[]>([])
  useEffect(() => { get<{ items: { name: string }[] }>(`/api/v1/hosts/${host}/system/users`).then((r) => setUsers(r.items.map((u) => u.name))).catch(() => {}) }, [host])
  const n = parseInt(mode.slice(-3), 8) || 0
  const who = [[2, 'perm.owner'], [1, 'perm.group'], [0, 'perm.others']] as const
  const setLevel = (w: number, l: Level) => setMode(((n & ~(7 << (w * 3))) | (bitsOf(l, entry.dir) << (w * 3))).toString(8).padStart(3, '0'))
  const ok = /^[0-7]{3,4}$/.test(mode) && (!recursive || /^[0-7]{3,4}$/.test(fileMode))
  const submit = () => {
    onClose()
    run('file.chmod', { path: entry.path, mode, file_mode: recursive ? fileMode : '', owner: owner !== entry.owner ? owner : '', group: group !== entry.group ? group : '', recursive }, { host, onDone })
  }
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('files.permissions')} description={<span className="num">{entry.path}</span>}
      footer={<><Button variant="ghost" onClick={() => setNumeric(!numeric)}>{numeric ? t('perm.words') : t('perm.numbers')}</Button><Button className="ml-auto" onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={!ok} onClick={submit}>{t('common.next')}</Button></>}>
      <div className="space-y-3 px-4 py-3 text-[13px]" data-perm-dialog>
        {warn && <Notice tone="warn"><span className="inline-flex items-start gap-1.5"><ShieldAlert className="mt-0.5 size-4 shrink-0 text-warn" />{warn}</span></Notice>}
        {!numeric ? <div className="space-y-2">
          {who.map(([w, label]) => {
            const lv = levelOf((n >> (w * 3)) & 7, entry.dir)
            return (
              <div key={label} className="flex items-center gap-3">
                <span className="w-24 text-mute">{t(label)}{w === 2 && <span className="num ml-1 text-fg">{owner}</span>}{w === 1 && <span className="num ml-1 text-fg">{group}</span>}</span>
                <div className="flex gap-1">{([0, 1, 2, ...(entry.dir ? [] : [3])] as Level[]).map((l) => (
                  <button key={l} type="button" onClick={() => setLevel(w, l)} className={cx('rounded-[var(--radius-box)] border px-2.5 py-1 text-[12.5px]', lv === l ? 'border-acc bg-tint font-semibold' : 'border-line hover:border-acc')}>{t('perm.lv' + l + (entry.dir ? '_dir' : ''))}</button>
                ))}</div>
              </div>
            )
          })}
        </div> : <Field label={t(recursive ? 'perm.dir_mode' : 'perm.numeric')}><Input className="num w-24" value={mode} onChange={(e) => setMode(e.target.value.replace(/[^0-7]/g, '').slice(0, 4))} /></Field>}
        <div className="grid grid-cols-2 gap-3">
          <Field label={t('perm.owner')}><Input list="perm-users" value={owner} onChange={(e) => setOwner(e.target.value)} /></Field>
          <Field label={t('perm.group')}><Input list="perm-users" value={group} onChange={(e) => setGroup(e.target.value)} /></Field>
          <datalist id="perm-users">{users.map((u) => <option key={u} value={u} />)}</datalist>
        </div>
        {entry.dir && <div className="space-y-2 rounded-[var(--radius-box)] border border-line p-3">
          <Switch checked={recursive} onChange={setRecursive} label={t('perm.recursive')} />
          {recursive && <>
            <p className="text-[12px] text-mute">{t('perm.split_note')}</p>
            <div className="flex flex-wrap gap-1.5">{PRESETS.map(([k, d, f]) => (
              <button key={k} type="button" onClick={() => { setMode(d); setFileMode(f) }} className={cx('rounded-[var(--radius-box)] border px-2.5 py-1 text-[12.5px]', mode === d && fileMode === f ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
                {t('perm.preset_' + k)} <span className="num text-mute">{d}/{f}</span></button>
            ))}</div>
            <div className="grid grid-cols-2 gap-3">
              <Field label={t('perm.dir_mode')}><Select value={mode} onChange={(e) => setMode(e.target.value)}>{[...new Set([mode, '755', '750', '700', '775', '777'])].map((m) => <option key={m} value={m}>{m} · {t('perm.m' + m)}</option>)}</Select></Field>
              <Field label={t('perm.file_mode')}><Select value={fileMode} onChange={(e) => setFileMode(e.target.value)}>{[...new Set([fileMode, '644', '640', '600', '664', '666', '755'])].map((m) => <option key={m} value={m}>{m} · {t('perm.m' + m)}</option>)}</Select></Field>
            </div>
            <p className="text-[12px] text-mute">{t('perm.undo_note')}</p>
          </>}
        </div>}
      </div>
    </Dialog>
  )
}
