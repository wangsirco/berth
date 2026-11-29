// describeRichRule turns a firewalld rich rule into words, e.g.
//   rule family="ipv4" source address="10.0.0.0/8" port port="7090" protocol="tcp" accept
//   → 允许 10.0.0.0/8 访问 7090/tcp
// Rules it cannot read come back as they are.
type T = (k: string, p?: Record<string, string | number>) => string

export function describeRichRule(rule: string, t: T): string {
  const attr = (re: RegExp) => re.exec(rule)?.[1]
  const action = /\b(accept|reject|drop)\b\s*$/.exec(rule.trim())?.[1]
  if (!action) return rule
  const from = attr(/source\s+(?:NOT\s+)?address="([^"]+)"/) ?? t('fw.anyone')
  const port = attr(/port\s+port="([^"]+)"/)
  const proto = attr(/protocol="([^"]+)"/)
  const service = attr(/service\s+name="([^"]+)"/)
  const what = port ? `${port}${proto ? '/' + proto : ''}` : service ?? t('fw.everything')
  return t('fw.rule_' + action, { from, what })
}
