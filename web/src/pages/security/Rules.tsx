import { Pencil, Plus, ShieldOff, Trash2, Wand2 } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { hostPath, useHost } from '@/components/shell/host'
import { useChange } from '@/components/change/ChangeDialog'
import { Box, Empty, Notice, Pill } from '@/components/ui/Box'
import { Button } from '@/components/ui/Button'
import { Dialog } from '@/components/ui/Dialog'
import { Field, Input, Segmented, Select, Switch } from '@/components/ui/Field'
import { TagInput } from '@/components/ui/TagInput'
import { cx } from '@/components/ui/cx'
import { post } from '@/lib/api'
import { can, useAuth } from '@/lib/auth'
import { useApi } from '@/lib/hooks'
import { useT } from '@/lib/i18n'
import { useEvents } from '@/lib/useEvents'
import type { CheckResult, Policy, RuleKind, Scope, SecObject, SecRule, SecSpec } from './types'

type T = ReturnType<typeof useT>

export function itemText(it: string, t: T) {
  if (it === 'lan' || it === 'trusted' || it === 'cloud') return t('secu.it_' + it)
  if (it.startsWith('country:')) return t('secu.it_country', { c: it.slice(8) })
  return it
}

export function ruleText(r: Pick<SecRule, 'kind' | 'spec'>, t: T) {
  const s = r.spec
  const items = (l?: string[]) => (l ?? []).map((x) => itemText(x, t)).join(t('list.sep'))
  switch (r.kind) {
    case 'source': return [s.allow?.length && t('secu.rt_allow', { items: items(s.allow) }), s.deny?.length && t('secu.rt_deny', { items: items(s.deny) })].filter(Boolean).join('；')
    case 'client': return [s.clients?.length && t('secu.rt_clients', { list: s.clients.map((c) => t('secu.client_' + c)).join(t('list.sep')) }), s.deny_kinds?.length && t('secu.rt_deny_kinds', { list: s.deny_kinds.map((k) => t('secu.kind_' + k)).join(t('list.sep')) })].filter(Boolean).join('；')
    case 'path': return t('secu.rt_path', { path: s.path ?? '', items: items(s.allow) })
    case 'rate': return t('secu.rt_rate', { n: s.requests ?? 0, w: s.window ?? 0 })
    case 'waf': return t('secu.rt_waf', { mode: t('secu.waf_' + (s.waf_mode || 'block')), p: s.paranoia || 1 }) + (s.custom?.length ? ' + ' + t('secu.custom_n', { n: s.custom.length }) : '')
    case 'ban': return t('secu.rt_ban', { score: s.ban_score ?? 70 })
  }
  return ''
}

const layerText = (scope: Scope, target: string, t: T, objs?: SecObject[]) =>
  scope === 'machine' ? t('secu.layer_machine') : scope === 'tag' ? t('secu.layer_tag', { name: target }) : (objs?.find((o) => o.id === target)?.name ?? target)

// 规则：整机、标签、对象三栏；例外橙色；问题就地显示
export default function Rules() {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const run = useChange()
  const manage = can(user, 'network.manage')
  const pol = useApi<Policy>(`/api/v1/hosts/${host}/security/policy`, [host])
  const presets = useApi<{ machine: string; attack: string; home_country: string }>('/api/v1/security/presets')
  useEvents(['security', 'change.done'], () => { void pol.reload(); void presets.reload() })
  const [edit, setEdit] = useState<Partial<SecRule> | null>(null)
  const [preset, setPreset] = useState<SecObject | null>(null)
  const [exc, setExc] = useState<SecObject | null>(null)
  const [tagFor, setTagFor] = useState<SecObject | null>(null)
  const [newTag, setNewTag] = useState('')
  const [trusted, setTrusted] = useState<string[] | null>(null)
  const [draft, setDraft] = useState('')
  const p = pol.data
  if (!p) return pol.error ? <Notice tone="bad">{pol.error.message}</Notice> : <div className="p-6 text-mute">{t('common.loading')}</div>
  const byScope = (s: Scope, target?: string) => p.rules.filter((r) => r.scope === s && (target === undefined || r.target === target))
  const ruleLine = (r: SecRule, extra?: ReactNode) => (
    <div key={r.id} className="flex items-start gap-2 border-t border-line py-2 text-[13px] first:border-t-0" data-rule={r.id}>
      <span className="min-w-0 flex-1">
        {ruleText(r, t)}
        {r.origin && <span className="ml-1.5 text-[11.5px] text-mute">{r.origin.startsWith('preset:') ? t('secu.from_preset', { p: t('secu.preset_' + r.origin.slice(7)) }) : t('secu.origin_' + r.origin)}</span>}
        {extra}
      </span>
      {manage && <button type="button" className="text-mute hover:text-fg" onClick={() => setEdit(r)} aria-label={t('common.edit')}><Pencil className="size-3.5" /></button>}
      {manage && <button type="button" className="text-mute hover:text-bad" onClick={() => run('sec.rule.delete', { id: r.id }, { host })} aria-label={t('common.delete')}><Trash2 className="size-3.5" /></button>}
    </div>
  )
  const problem = (code: string) => p.problems.filter((x) => x.code === code)
  return (
    <div className="space-y-4" data-security-rules>
      <div className="flex flex-wrap items-center gap-4 text-[13px]">
        <span className="flex items-center gap-2"><b>{t('secu.machine_preset')}</b>
          <Segmented value={presets.data?.machine ?? 'standard'} onChange={(v) => manage && run('sec.preset.apply', { preset: v }, { host })} options={['relaxed', 'standard', 'strict'].map((v) => ({ value: v, label: t('secu.mp_' + v) }))} /></span>
        <span className="flex items-center gap-2"><b>{t('secu.attack_preset')}</b>
          <Segmented value={presets.data?.attack ?? 'tighten'} onChange={(v) => manage && run('sec.preset.apply', { preset: 'attack:' + v }, { host })} options={['notify', 'tighten', 'tighten_cf'].map((v) => ({ value: v, label: t('secu.ap_' + v) }))} /></span>
      </div>
      <div className="grid gap-3 lg:grid-cols-2">
        <MachinePlan current={presets.data?.machine ?? 'standard'} />
        <AttackPlan preset={presets.data?.attack ?? 'tighten_cf'} />
      </div>
      <p className="text-[12.5px] text-mute">{t('secu.layers_hint')}</p>
      {problem('nobody').map((x, i) => <Notice key={'n' + i} tone="bad">{t('secu.pr_nobody', { name: p.objects.find((o) => o.id === x.object)?.name ?? x.object ?? '' })}</Notice>)}
      {problem('duplicate').map((x, i) => (
        <Notice key={'d' + i} tone="warn">{t('secu.pr_duplicate', { rule: ruleText(p.rules.find((r) => r.id === x.rule_id) ?? { kind: 'source', spec: {} }, t) })}
          {manage && <Button size="sm" className="ml-2" onClick={() => run('sec.rule.delete', { id: x.rule_id }, { host })}>{t('secu.remove_dup')}</Button>}</Notice>
      ))}
      {problem('dead_exception').map((_, i) => <Notice key={'e' + i} tone="warn">{t('secu.pr_dead_exception')}</Notice>)}
      <div className="grid gap-4 xl:grid-cols-3">
        <Box title={t('secu.layer_machine')} right={manage && <Button size="sm" onClick={() => setEdit({ scope: 'machine', target: '', kind: 'source', spec: {} })}><Plus className="size-3.5" />{t('secu.add_rule')}</Button>}>
          <div className="px-4 py-2">
            {byScope('machine').length === 0 && <p className="py-2 text-[13px] text-mute">{t('secu.no_machine_rules')}</p>}
            {byScope('machine').map((r) => ruleLine(r, p.exceptions.filter((e) => e.rule_id === r.id).length > 0 && (
              <div className="mt-1 flex flex-wrap gap-1">{p.exceptions.filter((e) => e.rule_id === r.id).map((e) => (
                <span key={e.id} className="inline-flex items-center gap-1 rounded-md bg-[color-mix(in_srgb,#f59e0b_15%,transparent)] px-1.5 text-[11.5px] text-[#b45309]" data-exception>
                  <ShieldOff className="size-3" />{t('secu.exempt', { name: layerText(e.scope, e.target, t, p.objects) })}
                  {manage && <button type="button" onClick={() => run('sec.exception.delete', { id: e.id }, { host })} aria-label={t('common.delete')}>×</button>}
                </span>
              ))}</div>
            )))}
            <div className="mt-3 border-t border-line pt-3">
              <div className="mb-1 text-[13px] font-semibold">{t('secu.trusted')}</div>
              <p className="mb-2 text-[12px] text-mute">{t('secu.trusted_hint')}</p>
              <TagInput value={trusted ?? p.trusted ?? []} onChange={setTrusted} draft={draft} onDraft={setDraft} placeholder="203.0.113.7 / 198.51.100.0/24" ariaLabel={t('secu.trusted')} />
              {trusted && manage && <Button size="sm" variant="primary" className="mt-2" onClick={() => run('sec.trusted.set', { list: trusted }, { host, onDone: () => setTrusted(null) })}>{t('common.save')}</Button>}
            </div>
          </div>
        </Box>
        <Box title={t('secu.layer_tags')}>
          <div className="px-4 py-2">
            {(p.tags ?? []).length === 0 && <p className="py-2 text-[13px] text-mute">{t('secu.no_tags')}</p>}
            {(p.tags ?? []).map((tg) => (
              <div key={tg.name} className="border-t border-line py-2 first:border-t-0" data-tag={tg.name}>
                <div className="flex items-center gap-2 text-[13px]"><Pill tone="acc">{tg.name}</Pill>
                  <span className="text-[12px] text-mute">{t('secu.tag_objects', { n: p.objects.filter((o) => o.tags.includes(tg.name)).length })}</span>
                  {manage && <Button size="sm" variant="ghost" className="ml-auto" onClick={() => setEdit({ scope: 'tag', target: tg.name, kind: 'source', spec: {} })}><Plus className="size-3.5" />{t('secu.add_rule')}</Button>}
                  {manage && byScope('tag', tg.name).length === 0 && <button type="button" className="text-mute hover:text-bad" onClick={() => run('sec.tag.delete', { name: tg.name }, { host })} aria-label={t('common.delete')}><Trash2 className="size-3.5" /></button>}
                </div>
                <div className="pl-2">{byScope('tag', tg.name).map((r) => ruleLine(r))}</div>
              </div>
            ))}
            {manage && (
              <form className="mt-3 flex gap-2 border-t border-line pt-3" onSubmit={(e) => { e.preventDefault(); if (newTag.trim()) run('sec.tag.set', { name: newTag.trim() }, { host, onDone: () => setNewTag('') }) }}>
                <Input className="h-8 flex-1" value={newTag} onChange={(e) => setNewTag(e.target.value)} placeholder={t('secu.new_tag')} data-new-tag />
                <Button size="sm" type="submit">{t('secu.add_tag')}</Button>
              </form>
            )}
          </div>
        </Box>
        <Box title={t('secu.layer_objects')} count={p.objects.length}>
          <div className="px-4 py-2">
            {p.objects.map((o) => {
              const own = byScope('object', o.id)
              const inherited = (o.effective.applied ?? []).filter((id) => !own.some((r) => r.id === id)).length
              return (
                <div key={o.id} className="border-t border-line py-2.5 first:border-t-0" data-sec-object={o.id}>
                  <div className="flex flex-wrap items-center gap-1.5 text-[13px]">
                    <b className="min-w-0 truncate">{o.name}</b>
                    <Pill>{t('secu.ot_' + o.type)}</Pill>
                    <Pill tone={o.sensitivity === 'private' ? 'warn' : undefined}>{t('secu.sens_' + o.sensitivity)}</Pill>
                    {o.preset && <span className="text-[11.5px] text-mute">{t('secu.preset_' + o.preset)}</span>}
                    {o.tags.map((x) => <Pill key={x} tone="acc">{x}</Pill>)}
                  </div>
                  <div className="text-[12px] text-mute">
                    {t('secu.inherited', { n: inherited })}
                    {(o.effective.exempted ?? []).length > 0 && <span className="ml-2 text-[#b45309]">{t('secu.exempted_n', { n: o.effective.exempted!.length })}</span>}
                    {(o.effective.looser ?? []).length > 0 && <span className="ml-2 text-warn">{t('secu.looser', { what: o.effective.looser!.map((k) => t('secu.k_' + k)).join(t('list.sep')) })}</span>}
                  </div>
                  <div className="pl-2">{own.map((r) => ruleLine(r))}</div>
                  {manage && (
                    <div className="mt-1 flex flex-wrap gap-1">
                      {o.type !== 'panel' && <Button size="sm" variant="ghost" onClick={() => setPreset(o)} data-apply-preset><Wand2 className="size-3.5" />{t('secu.apply_preset')}</Button>}
                      <Button size="sm" variant="ghost" onClick={() => setEdit({ scope: 'object', target: o.id, kind: 'source', spec: {} })}><Plus className="size-3.5" />{t('secu.add_rule')}</Button>
                      <Button size="sm" variant="ghost" onClick={() => setTagFor(o)}>{t('secu.tags_sens')}</Button>
                      {p.rules.some((r) => r.scope !== 'object' && (o.effective.applied ?? []).includes(r.id)) && <Button size="sm" variant="ghost" onClick={() => setExc(o)}><ShieldOff className="size-3.5" />{t('secu.add_exception')}</Button>}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        </Box>
      </div>
      {edit && <RuleDialog rule={edit} policy={p} home={presets.data?.home_country ?? ''} onClose={() => setEdit(null)} />}
      {preset && <PresetDialog object={preset} home={presets.data?.home_country ?? ''} onClose={() => setPreset(null)} />}
      {exc && <ExceptionDialog object={exc} policy={p} onClose={() => setExc(null)} />}
      {tagFor && <TagsDialog object={tagFor} tags={(p.tags ?? []).map((x) => x.name)} onClose={() => setTagFor(null)} />}
    </div>
  )
}

// ---- one rule ----
const CLIENTS = ['bitwarden', 'jellyfin', 'browser']
const BW = ['web', 'browser', 'desktop', 'mobile', 'cli']
const KINDS = ['scanner', 'tool', 'ai', 'search', 'other']

function Checks({ all, value, onChange, label }: { all: string[]; value: string[]; onChange: (v: string[]) => void; label: (x: string) => string }) {
  return (
    <div className="flex flex-wrap gap-x-4 gap-y-1">
      {all.map((x) => (
        <label key={x} className="flex items-center gap-1.5 text-[13px]">
          <input type="checkbox" checked={value.includes(x)} onChange={(e) => onChange(e.target.checked ? [...value, x] : value.filter((y) => y !== x))} />{label(x)}
        </label>
      ))}
    </div>
  )
}

function SourceItems({ value, onChange, home, label }: { value: string[]; onChange: (v: string[]) => void; home: string; label: string }) {
  const t = useT()
  const [draft, setDraft] = useState('')
  const quick = ['lan', 'trusted', home && 'country:' + home, 'cloud'].filter(Boolean) as string[]
  return (
    <Field label={label} hint={t('secu.items_hint')}>
      <TagInput value={value} onChange={onChange} draft={draft} onDraft={setDraft} placeholder="country:NZ / 203.0.113.0/24" ariaLabel={label} />
      <div className="mt-1.5 flex flex-wrap gap-1">{quick.filter((q) => !value.includes(q)).map((q) => (
        <button key={q} type="button" className="rounded-md border border-line px-2 text-[12px] hover:border-acc" onClick={() => onChange([...value, q])}>+ {itemText(q, t)}</button>
      ))}</div>
    </Field>
  )
}

function RuleDialog({ rule, policy, home, onClose }: { rule: Partial<SecRule>; policy: Policy; home: string; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const [r, setR] = useState<Partial<SecRule>>(rule)
  const [confirmSelf, setConfirmSelf] = useState(false)
  const [check, setCheck] = useState<CheckResult | null>(null)
  const [checkErr, setCheckErr] = useState('')
  const s = r.spec ?? {}
  const set = (p: Partial<SecSpec>) => setR({ ...r, spec: { ...s, ...p } })
  const body = useMemo(() => JSON.stringify({ id: r.id ?? 0, scope: r.scope, target: r.target, kind: r.kind, spec: s }), [r, s])
  useEffect(() => {
    const h = setTimeout(() => {
      post<CheckResult>(`/api/v1/hosts/${host}/security/check`, JSON.parse(body)).then((c) => { setCheck(c); setCheckErr('') }).catch((e) => { setCheck(null); setCheckErr((e as Error).message) })
    }, 400)
    return () => clearTimeout(h)
  }, [body, host])
  const blocked = Object.values(check?.preview ?? {}).reduce((a, p) => a + p.blocked, 0)
  const self = Object.values(check?.preview ?? {}).reduce((a, p) => a + p.self, 0)
  const nobody = (check?.problems ?? []).some((p) => p.code === 'nobody' || p.code === 'client_none')
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={r.id ? t('secu.edit_rule') : t('secu.add_rule')}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={nobody || !!checkErr || check?.self_ip || (self > 0 && !confirmSelf)} data-save-rule
          onClick={() => run('sec.rule.set', { ...JSON.parse(body), note: r.note, confirm_self: confirmSelf }, { host, onDone: onClose })}>{t('common.save')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <div className="grid gap-3 sm:grid-cols-2">
          <Field label={t('secu.where')}>
            <Select value={r.scope + '|' + (r.target ?? '')} onChange={(e) => { const [sc, ...tg] = e.target.value.split('|'); setR({ ...r, scope: sc as Scope, target: tg.join('|') }) }}>
              <option value="machine|">{t('secu.layer_machine')}</option>
              {(policy.tags ?? []).map((x) => <option key={x.name} value={'tag|' + x.name}>{t('secu.layer_tag', { name: x.name })}</option>)}
              {policy.objects.map((o) => <option key={o.id} value={'object|' + o.id}>{o.name}</option>)}
            </Select>
          </Field>
          <Field label={t('secu.rule_kind')}>
            <Select value={r.kind} onChange={(e) => setR({ ...r, kind: e.target.value as RuleKind, spec: {} })} data-rule-kind>
              {(['source', 'client', 'path', 'rate', 'waf', 'ban'] as RuleKind[]).filter((k) => r.target !== 'panel' || k === 'source').map((k) => <option key={k} value={k}>{t('secu.k_' + k)}</option>)}
            </Select>
          </Field>
        </div>
        {r.kind === 'source' && <>
          <SourceItems label={t('secu.allow_only')} value={s.allow ?? []} onChange={(v) => set({ allow: v })} home={home} />
          <SourceItems label={t('secu.deny')} value={s.deny ?? []} onChange={(v) => set({ deny: v })} home={home} />
        </>}
        {r.kind === 'client' && <>
          <Field label={t('secu.only_clients')} hint={t('secu.clients_hint')}><Checks all={CLIENTS} value={s.clients ?? []} onChange={(v) => set({ clients: v })} label={(x) => t('secu.client_' + x)} /></Field>
          {(s.clients ?? []).includes('bitwarden') && <Field label={t('secu.bw_apps')}><Checks all={BW} value={s.bw_names ?? ['web', 'browser', 'desktop', 'mobile']} onChange={(v) => set({ bw_names: v })} label={(x) => t('secu.bw_' + x)} /></Field>}
          <Field label={t('secu.deny_kinds')}><Checks all={KINDS} value={s.deny_kinds ?? []} onChange={(v) => set({ deny_kinds: v })} label={(x) => t('secu.kind_' + x)} /></Field>
        </>}
        {r.kind === 'path' && <>
          <Field label={t('secu.path')}><Input value={s.path ?? ''} placeholder="/admin" onChange={(e) => set({ path: e.target.value.trim() })} /></Field>
          <SourceItems label={t('secu.path_only_from')} value={s.allow ?? []} onChange={(v) => set({ allow: v })} home={home} />
        </>}
        {r.kind === 'rate' && (
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('secu.rate_n')}><Input type="number" min={1} value={s.requests ?? ''} onChange={(e) => set({ requests: +e.target.value })} /></Field>
            <Field label={t('secu.rate_w')}><Input type="number" min={1} max={3600} value={s.window ?? ''} onChange={(e) => set({ window: +e.target.value })} /></Field>
          </div>
        )}
        {r.kind === 'waf' && <>
          <div className="grid grid-cols-2 gap-3">
            <Field label={t('secu.waf_mode')}><Segmented value={s.waf_mode || 'block'} onChange={(v) => set({ waf_mode: v })} options={['detect', 'block'].map((v) => ({ value: v, label: t('secu.waf_' + v) }))} /></Field>
            <Field label={t('secu.paranoia')} hint={t('secu.paranoia_hint')}><Select value={s.paranoia || 1} onChange={(e) => set({ paranoia: +e.target.value })}>{[1, 2, 3, 4].map((n) => <option key={n} value={n}>{n}</option>)}</Select></Field>
          </div>
          <Field label={t('secu.custom_rules')} hint={t('secu.custom_hint')}>
            <div className="space-y-1.5">
              {(s.custom ?? []).map((c, i) => (
                <div key={i} className="flex gap-1.5">
                  <Select value={c.field} onChange={(e) => set({ custom: s.custom!.map((x, j) => (j === i ? { ...x, field: e.target.value } : x)) })}>
                    {['path', 'query', 'method', 'body', 'header:User-Agent', 'header:Referer'].map((f) => <option key={f} value={f}>{t('secu.cf_' + f.replace(':', '_').replace('-', '_'))}</option>)}
                  </Select>
                  <Select value={c.op} onChange={(e) => set({ custom: s.custom!.map((x, j) => (j === i ? { ...x, op: e.target.value } : x)) })}>
                    {['contains', 'equals', 'prefix', 'regex'].map((o) => <option key={o} value={o}>{t('secu.op_' + o)}</option>)}
                  </Select>
                  <Input className="flex-1" value={c.value} onChange={(e) => set({ custom: s.custom!.map((x, j) => (j === i ? { ...x, value: e.target.value } : x)) })} />
                  <Select value={c.action} onChange={(e) => set({ custom: s.custom!.map((x, j) => (j === i ? { ...x, action: e.target.value } : x)) })}>
                    <option value="block">{t('secu.act_block')}</option><option value="log">{t('secu.act_log')}</option>
                  </Select>
                  <Button size="sm" variant="ghost" onClick={() => set({ custom: s.custom!.filter((_, j) => j !== i) })} aria-label={t('common.delete')}><Trash2 className="size-3.5" /></Button>
                </div>
              ))}
              <Button size="sm" onClick={() => set({ custom: [...(s.custom ?? []), { field: 'path', op: 'contains', value: '', action: 'block' }] })}><Plus className="size-3.5" />{t('secu.add_custom')}</Button>
            </div>
          </Field>
        </>}
        {r.kind === 'ban' && <Field label={t('secu.ban_score')} hint={t('secu.ban_score_hint')}><Input type="number" min={20} max={100} value={s.ban_score ?? 70} onChange={(e) => set({ ban_score: +e.target.value })} /></Field>}
        <Field label={t('secu.note')}><Input value={r.note ?? ''} onChange={(e) => setR({ ...r, note: e.target.value })} /></Field>
        <div className="rounded-xl bg-soft px-3 py-2.5 text-[13px]" data-rule-preview>
          {checkErr && <span className="text-bad">{checkErr}</span>}
          {check && !checkErr && <>
            <div>{t('secu.preview', { objects: Object.keys(check.preview).length, blocked, humans: Object.values(check.preview).reduce((a, p) => a + p.humans, 0) })}</div>
            {(check.problems ?? []).filter((p) => p.code === 'nobody' || p.code === 'client_none').map((p, i) => <div key={i} className="text-bad">{t('secu.pr_' + p.code, { name: policy.objects.find((o) => o.id === p.object)?.name ?? p.object ?? '' })}</div>)}
            {(check.problems ?? []).filter((p) => p.code === 'duplicate' && (p.rule_id === -1 || p.rule_id === r.id)).map((_, i) => <div key={'d' + i} className="text-warn">{t('secu.pr_dup_here')}</div>)}
            {check.self_ip && <div className="text-bad">{t('secu.pr_self_panel')}</div>}
            {self > 0 && <div className="mt-1 text-warn">{t('secu.pr_self', { n: self })} <Switch checked={confirmSelf} onChange={setConfirmSelf} label={t('secu.save_anyway')} /></div>}
          </>}
        </div>
      </div>
    </Dialog>
  )
}

// ---- presets for one object ----
export function PresetDialog({ object, home, onClose }: { object: Pick<SecObject, 'id' | 'name' | 'preset'>; home: string; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const list = useApi<{ objects: { id: string; rules: SecRule[]; sensitivity: string; needs_where: boolean }[] }>('/api/v1/security/presets')
  const [pick, setPick] = useState(object.preset || '')
  const [countries, setCountries] = useState<string[]>(home ? [home] : [])
  const [ips, setIps] = useState<string[]>([])
  const [d1, setD1] = useState('')
  const [d2, setD2] = useState('')
  const cur = list.data?.objects.find((p) => p.id === pick)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} wide title={t('secu.preset_for', { name: object.name })}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={!pick || (cur?.needs_where && countries.length === 0 && ips.length === 0)} data-preset-save
          onClick={() => run('sec.preset.apply', { object: object.id, preset: pick, countries, ips }, { host, onDone: onClose })}>{t('secu.apply')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <div className="grid gap-2 sm:grid-cols-2">
          {list.data?.objects.map((p) => (
            <button key={p.id} type="button" onClick={() => setPick(p.id)} data-preset={p.id}
              className={cx('rounded-xl border p-3 text-left', pick === p.id ? 'border-acc bg-tint' : 'border-line hover:border-acc')}>
              <div className="text-[14px] font-semibold">{t('secu.preset_' + p.id)}</div>
              <p className="text-[12px] text-mute">{t('secu.presetd_' + p.id)}</p>
            </button>
          ))}
        </div>
        {cur && <ul className="list-disc space-y-0.5 pl-5 text-[12.5px] text-mute">{cur.rules.map((r, i) => <li key={i}>{ruleText({ kind: r.kind, spec: { ...r.spec, allow: r.spec.allow?.map((x) => (x === 'country:XX' ? 'country:' + (countries.join('/') || '?') : x)) } }, t)}</li>)}</ul>}
        {cur?.needs_where !== undefined && pick && (
          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('secu.countries_allowed')} hint={t('secu.countries_hint')}><TagInput value={countries} onChange={(v) => setCountries(v.map((x) => x.toUpperCase()))} draft={d1} onDraft={setD1} placeholder="CN / NZ" ariaLabel={t('secu.countries_allowed')} /></Field>
            <Field label={t('secu.ips_allowed')}><TagInput value={ips} onChange={setIps} draft={d2} onDraft={setD2} placeholder="203.0.113.7" ariaLabel={t('secu.ips_allowed')} /></Field>
          </div>
        )}
      </div>
    </Dialog>
  )
}

function ExceptionDialog({ object, policy, onClose }: { object: SecObject; policy: Policy; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const options = policy.rules.filter((r) => r.scope !== 'object' && (object.effective.applied ?? []).includes(r.id))
  const [rule, setRule] = useState(options[0]?.id ?? 0)
  const [note, setNote] = useState('')
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={t('secu.exception_for', { name: object.name })}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" disabled={!rule} onClick={() => run('sec.exception.set', { scope: 'object', target: object.id, rule_id: rule, note }, { host, onDone: onClose })}>{t('secu.add_exception')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <p className="text-[13px] text-mute">{t('secu.exception_hint')}</p>
        <Field label={t('secu.exception_rule')}><Select value={rule} onChange={(e) => setRule(+e.target.value)}>{options.map((r) => <option key={r.id} value={r.id}>{layerText(r.scope, r.target, t)}：{ruleText(r, t)}</option>)}</Select></Field>
        <Field label={t('secu.note')}><Input value={note} onChange={(e) => setNote(e.target.value)} /></Field>
      </div>
    </Dialog>
  )
}

function TagsDialog({ object, tags, onClose }: { object: SecObject; tags: string[]; onClose: () => void }) {
  const t = useT()
  const { host } = useHost()
  const run = useChange()
  const [v, setV] = useState(object.tags)
  const [sens, setSens] = useState(object.sensitivity)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={object.name}
      footer={<><Button onClick={onClose}>{t('common.cancel')}</Button><Button variant="primary" onClick={() => run('sec.object.set', { object: object.id, tags: v, sensitivity: sens }, { host, onDone: onClose })}>{t('common.save')}</Button></>}>
      <div className="space-y-3 px-4 py-3">
        <Field label={t('secu.sensitivity')} hint={t('secu.sens_hint')}><Segmented value={sens} onChange={(x) => setSens(x as SecObject['sensitivity'])} options={['public', 'normal', 'private'].map((x) => ({ value: x, label: t('secu.sens_' + x) }))} /></Field>
        <Field label={t('secu.layer_tags')}>{tags.length === 0 ? <p className="text-[13px] text-mute">{t('secu.no_tags')}</p> : <Checks all={tags} value={v} onChange={setV} label={(x) => x} />}</Field>
      </div>
    </Dialog>
  )
}

// ObjectSecurity: the security card on a site's or an app's own page
export function ObjectSecurity({ object: objectId, app, name }: { object?: string; app?: string; name: string }) {
  const t = useT()
  const { host } = useHost()
  const { user } = useAuth()
  const pol = useApi<Policy>(`/api/v1/hosts/${host}/security/policy`, [host])
  const home = useApi<{ home_country: string }>('/api/v1/security/presets')
  const o = pol.data?.objects.find((x) => (objectId ? x.id === objectId : x.app === app))
  const object = o?.id ?? ''
  const src = useApi<{ items: { score: number }[] }>(object ? `/api/v1/hosts/${host}/security/sources?object=${encodeURIComponent(object)}` : null, [host, object])
  useEvents(['security', 'change.done'], () => void pol.reload())
  const [preset, setPreset] = useState(false)
  if (!o) return null
  const flagged = (src.data?.items ?? []).filter((x) => x.score >= 40).length
  return (
    <Box title={t('secu.object_card')} right={<Link to={hostPath(host, 'security?tab=rules')} className="text-[13px] text-acc hover:underline">{t('secu.all_rules')} →</Link>}>
      <div className="space-y-2 px-4 py-3 text-[13px]" data-object-security={object}>
        <div className="flex flex-wrap items-center gap-2">
          <Pill tone={o.sensitivity === 'private' ? 'warn' : undefined}>{t('secu.sens_' + o.sensitivity)}</Pill>
          <span>{o.preset ? t('secu.preset_' + o.preset) : t('secu.no_preset')}</span>
          <span className="text-mute">{t('secu.inherited', { n: (o.effective.applied ?? []).length })}</span>
          {can(user, 'network.manage') && <Button size="sm" className="ml-auto" onClick={() => setPreset(true)}><Wand2 className="size-3.5" />{t('secu.apply_preset')}</Button>}
        </div>
        <div className="text-mute">{t('secu.object_sources', { n: src.data?.items.length ?? 0, flagged })}</div>
        {!o.preset && (o.effective.applied ?? []).length === 0 && <Empty title={t('secu.unprotected')} />}
      </div>
      {preset && <PresetDialog object={{ id: o.id, name, preset: o.preset }} home={home.data?.home_country ?? ''} onClose={() => setPreset(false)} />}
    </Box>
  )
}

// AttackPlan: what happens in a traffic flood, in proportion to its size — and, without
// Cloudflare in front, what the edge on this machine can and cannot do about it.
// MachinePlan spells out what each whole-machine level does, with the current one marked.
function MachinePlan({ current }: { current: string }) {
  const t = useT()
  return (
    <div className="rounded-md border border-line px-4 py-3 text-[12.5px]" data-machine-plan>
      <div className="mb-1.5 font-semibold text-[13px]">{t('secu.mplan_title')}</div>
      <ul className="space-y-1.5">
        {['relaxed', 'standard', 'strict'].map((v) => (
          <li key={v} className={v === current ? 'text-fg' : 'text-mute'}>
            <b className="font-semibold">{t('secu.mp_' + v)}</b>
            {v === current && <span className="ml-1.5 rounded bg-acc/15 px-1 text-[11px] text-acc">{t('secu.mplan_current')}</span>}
            <span className="ml-1.5">{t('secu.mplan_' + v)}</span>
          </li>
        ))}
      </ul>
      <p className="mt-2 text-mute">{t('secu.mplan_note')}</p>
    </div>
  )
}

function AttackPlan({ preset }: { preset: string }) {
  const t = useT()
  const { host } = useHost()
  const d = useApi<{ factor: number; cloudflare: { connected: boolean; covered: string[]; uncovered: string[] } }>(`/api/v1/hosts/${host}/security/attack`, [host])
  if (!d.data) return null
  const cf = d.data.cloudflare
  const wantCF = preset === 'tighten_cf'
  return (
    <div className="space-y-2" data-attack-plan>
      <div className="rounded-md border border-line px-4 py-3 text-[12.5px]">
        <div className="mb-1.5 font-semibold text-[13px]">{t('secu.plan_title')}</div>
        <ul className="space-y-1 text-mute">
          <li>🟡 {t('secu.plan_surge')}</li>
          <li>🔴 {t(preset === 'notify' ? 'secu.plan_attack_notify' : wantCF ? 'secu.plan_attack_cf' : 'secu.plan_attack', { n: d.data.factor })}</li>
          <li>↩︎ {t('secu.plan_after')}</li>
        </ul>
      </div>
      {wantCF && !cf.connected && cf.uncovered.length > 0 && (
        <Notice tone="warn">
          {t('secu.cf_missing')} <Link className="text-acc hover:underline" to={hostPath(host, 'cloudflare')}>{t('secu.cf_connect')}</Link>
        </Notice>
      )}
      {wantCF && cf.connected && cf.uncovered.length > 0 && (
        <Notice tone="warn">{t('secu.cf_partial', { sites: cf.uncovered.slice(0, 5).join(t('list.sep')) + (cf.uncovered.length > 5 ? ` +${cf.uncovered.length - 5}` : '') })}</Notice>
      )}
    </div>
  )
}
