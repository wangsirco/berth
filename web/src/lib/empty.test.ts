import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { expect, it } from 'vitest'

// An empty page that tells people what to do next should also offer the button to do it.
// The ones left here only inform (nothing to make from that page).
const INFO_ONLY = new Set(['pipeline.no_releases', 'registry.empty', 'monitor.all_good', 'monitor.no_channels', 'px.nobody', 'plugin.market_empty', 'network.no_waf',
  'network.no_traffic', 'cf.no_accounts', 'cf.no_tunnel', 'flows.objects_none', 'welcome.nothing_found', 'certs.acme_none', 'stats.empty', 'common.loading',
  'files.trash_empty', 'files.binary'])

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((n) => { const p = join(dir, n); return statSync(p).isDirectory() ? files(p) : p.endsWith('.tsx') ? [p] : [] })
}

it('gives every empty page with a hint a next step', () => {
  const missing: string[] = []
  for (const f of files(join(__dirname, '../pages'))) {
    for (const line of readFileSync(f, 'utf8').split('\n')) {
      if (!line.includes('<Empty ') || line.includes('action=') || !line.includes('_hint')) continue
      const key = /<Empty title=\{[^']*'([^']+)'/.exec(line)?.[1] ?? f
      if (!INFO_ONLY.has(key)) missing.push(key)
    }
  }
  expect(missing).toEqual([])
})
