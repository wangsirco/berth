// Shapes of the security API (internal/panel/sec*.go)

export interface SecSpec {
  allow?: string[]; deny?: string[]; clients?: string[]; bw_names?: string[]; deny_kinds?: string[]; path?: string
  requests?: number; window?: number; waf_mode?: string; paranoia?: number; exclude_rules?: number[]; exclude_paths?: string[]
  custom?: { field: string; op: string; value: string; action: string; note?: string }[]; ban_score?: number
}
export type Scope = 'machine' | 'tag' | 'object'
export type RuleKind = 'source' | 'client' | 'path' | 'rate' | 'waf' | 'ban'
export interface SecRule { id: number; scope: Scope; target: string; kind: RuleKind; spec: SecSpec; note?: string; origin?: string }
export interface SecExc { id: number; scope: Scope; target: string; rule_id: number; note?: string }
export interface Effective {
  allow?: { rule_id: number; scope: Scope; items: string[] }[]; deny?: string[]; clients?: string[] | null; deny_kinds?: string[]
  applied: number[] | null; exempted?: number[]; looser?: string[]
}
export interface SecObject { id: string; name: string; type: 'site' | 'app' | 'panel' | 'port' | 'ssh'; app?: string; tags: string[]; sensitivity: 'public' | 'normal' | 'private'; preset?: string; effective: Effective }
export interface Problem { code: string; rule_id?: number; other?: number; object?: string }
export interface Policy { rules: SecRule[]; exceptions: SecExc[]; objects: SecObject[]; tags: { name: string; color: string }[] | null; trusted: string[] | null; problems: Problem[]; admin_ips: string[] | null }
export interface Preview { sources: number; blocked: number; humans: number; self: number; sample?: string[] }
export interface CheckResult { problems: Problem[] | null; preview: Record<string, Preview>; self_ip: boolean }

export interface Reason { code: string; n?: number; points: number; object?: string }
export interface Source {
  host: string; ip: string; first_seen: number; last_seen: number; country: string; kind: string; client: string; objects: string[]
  req: number; err: number; scans: number; denied: number; auth_fail: number; waf: number; portscan: number; rep: string[] | null; cloud: boolean
  score: number; level: string; reasons: Reason[]; trusted: boolean; note?: string; banned?: boolean
}
export interface Alert { id: number; ts: number; level: string; ip: string; object: string; country: string; reasons: Reason[] | null; action: string; handled?: string }
export interface AttackRow { object: string; name?: string; state: string; since: number; detail: { req?: number; ips?: number; why?: string } }
export interface Overview {
  from: number; to: number; refused: number; requests: number; sources: number; malicious: number; suspicious: number; newcomers: number
  countries: Record<string, number>; series: { ts: number; req: number; denied: number }[]; top: Source[]; bans: number; attack: AttackRow[]; rep_networks: number
}

export const levelTone = (s: number) => (s >= 70 ? 'bad' : s >= 40 ? 'warn' : undefined)
