// What /sites/access and /sites/{id}/access say (internal/panel/siteaccess.go).
export type AccessMode = 'tunnel' | 'cname_ddns' | 'a_record' | 'lan' | 'none' | 'elsewhere' | 'mixed' | 'unknown'
export interface DdnsName { name: string; by: 'berth' | 'wharf'; ip?: string }
export interface PubIP { ip: string; via: string }
export interface AccessOpts { ddns: DdnsName[]; ips: PubIP[]; tunnel: boolean; cf_account: boolean; zone_cf: boolean; zone_acct: boolean; wharf: boolean; lan_ip?: string; recommend: AccessMode }
export interface NameAccess { name: string; mode: AccessMode; proxied: boolean; target?: string; account?: string; provider?: string; records: { type: string; content: string; proxied?: boolean }[]; lan_dns?: 'ok' | 'missing' }
export interface SiteAccess { mode: AccessMode; proxied: boolean; target?: string; names: NameAccess[]; published?: string; real_ip: boolean; tls?: string; options: AccessOpts }
// what site.access.set (and site.create's "access") takes
export interface AccessChoice { mode: 'tunnel' | 'cname_ddns' | 'a_record' | 'lan'; proxied?: boolean; ddns?: string; ip?: string; open_ports?: boolean }

export const isLocalName = (n: string) => /\.(lan|local|home\.arpa|internal|test|localhost)$/i.test(n)

// defaultChoice: the recommended way, filled in from what this server has.
export function defaultChoice(o: AccessOpts): AccessChoice {
  switch (o.recommend) {
    case 'lan': return { mode: 'lan' }
    case 'tunnel': return { mode: 'tunnel' }
    case 'cname_ddns': return { mode: 'cname_ddns', ddns: o.ddns[0]?.name, proxied: false, open_ports: o.wharf }
    default: return { mode: 'a_record', ip: o.ips[0]?.ip, proxied: false, open_ports: o.wharf }
  }
}
