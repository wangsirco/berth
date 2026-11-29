import { hostPath } from '@/components/shell/host'
import { TabBar } from '@/components/ui/Tabs'
import { useT } from '@/lib/i18n'

// ServersTabs: hosts with an agent, other Berth panels and the paired Wharf are all "other
// machines this panel manages" — one place, two tabs.
export function ServersTabs({ value }: { value: 'hosts' | 'links' }) {
  const t = useT()
  return <TabBar label={t('nav.servers')} value={value} items={[
    { value: 'hosts', label: t('servers.tab_hosts'), to: hostPath('local', 'hosts') },
    { value: 'links', label: t('servers.tab_links'), to: hostPath('local', 'links') },
  ]} />
}
