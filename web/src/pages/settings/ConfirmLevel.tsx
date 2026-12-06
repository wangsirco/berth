import { ShieldCheck } from 'lucide-react'
import { useState } from 'react'
import { setConfirmLevel, useChange, type ConfirmLevel } from '@/components/change/ChangeDialog'
import { Box, Notice } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { cx } from '@/components/ui/cx'
import { useAuth } from '@/lib/auth'
import { useT } from '@/lib/i18n'

const LEVELS: ConfirmLevel[] = ['strict', 'standard', 'relaxed']
const rank = (l: ConfirmLevel) => LEVELS.indexOf(l) // 0 asks the most

// ConfirmLevelBox: when a change opens its preview before running, for the whole panel.
// Picking another level asks first, saying what will be different.
export function ConfirmLevelBox({ value, onSaved }: { value: string; onSaved: () => void }) {
  const t = useT()
  const run = useChange()
  const { refresh } = useAuth()
  const cur = (LEVELS.includes(value as ConfirmLevel) ? value : 'standard') as ConfirmLevel
  const [ask, setAsk] = useState<ConfirmLevel | null>(null)
  const save = (to: ConfirmLevel) => {
    setAsk(null)
    run('settings.update', { values: { 'ui.confirm': to } }, {
      url: '/api/v1/settings', confirmed: true,
      onDone: (c) => { if (c.status === 'done') { setConfirmLevel(to); void refresh() } onSaved() },
    })
  }
  return (
    <Box title={t('confirm.title')}>
      <p className="px-4 pt-3 text-[12.5px] text-mute">{t('confirm.hint')}</p>
      <div className="grid gap-2 p-4 sm:grid-cols-3" role="radiogroup" aria-label={t('confirm.title')}>
        {LEVELS.map((l) => (
          <button key={l} type="button" role="radio" aria-checked={cur === l} onClick={() => l !== cur && setAsk(l)}
            className={cx('rounded-[var(--radius-box)] border p-3 text-left', cur === l ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
            <div className="flex items-center gap-1.5 text-[13.5px] font-semibold">{t('confirm.' + l)}{l === 'standard' && <span className="text-[11.5px] font-normal text-mute">{t('confirm.recommended')}</span>}</div>
            <div className="mt-1 text-[12px] text-mute">{t('confirm.' + l + '_d')}</div>
          </button>
        ))}
      </div>
      {ask && (
        <Dialog open onOpenChange={(o) => !o && setAsk(null)} title={t('confirm.ask_title', { from: t('confirm.' + cur), to: t('confirm.' + ask) })}
          footer={<><Button className="ml-auto" onClick={() => setAsk(null)}>{t('common.cancel')}</Button>
            <Button variant="primary" onClick={() => save(ask)} data-confirm-level>{t('confirm.ask_ok', { to: t('confirm.' + ask) })}</Button></>}>
          <div className="space-y-3 px-4 py-3 text-[13px]">
            <p>{t('confirm.after')}</p>
            <ul className="space-y-1.5">
              {(['low', 'medium', 'high', 'destructive'] as const).map((r) => (
                <li key={r} className="flex items-start gap-2">
                  <span className="w-16 shrink-0 text-mute">{t('risk.' + r)}</span>
                  <span>{t(asks(ask, r) ? 'confirm.will_ask' : 'confirm.will_run')}
                    {asks(ask, r) !== asks(cur, r) && <b className="ml-1.5 font-semibold text-acc">{t(asks(ask, r) ? 'confirm.now_asks' : 'confirm.now_runs')}</b>}</span>
                </li>
              ))}
            </ul>
            {rank(ask) > rank(cur) ? <Notice tone="warn">{t('confirm.looser')}</Notice> : <Notice><ShieldCheck className="mr-1 inline size-3.5" />{t('confirm.stricter')}</Notice>}
            <p className="text-[12px] text-mute">{t('confirm.audit')}</p>
          </div>
        </Dialog>
      )}
    </Box>
  )
}

// asks: whether a change of this risk opens the preview at that level (mirrors the change dialog)
const asks = (l: ConfirmLevel, risk: 'low' | 'medium' | 'high' | 'destructive') =>
  risk === 'destructive' || l === 'strict' || (l === 'standard' && risk === 'high')
