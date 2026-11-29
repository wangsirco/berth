import { fireEvent, render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { defaultChoice } from '../access/access'
import { PickList } from './PickList'

const items = [
  { id: 'web', title: 'web-1', options: [{ id: '22', label: '22' }, { id: '3000', label: '3000', recommended: true }] },
  { id: 'one', title: 'one-1', options: [{ id: '8080', label: '8080' }] },
  { id: 'db', title: 'db-1', other: true, options: [{ id: '5432', label: '5432' }] },
]

it('picks the recommended port, a lone port at once, and folds the rest away', () => {
  const change = vi.fn()
  render(<PickList items={items} onChange={change} searchPlaceholder="s" otherLabel={(n) => `other ${n}`} />)
  fireEvent.click(screen.getByText('web-1'))
  expect(change).toHaveBeenLastCalledWith({ id: 'web', option: '3000' })
  fireEvent.click(screen.getByText('one-1'))
  expect(change).toHaveBeenLastCalledWith({ id: 'one', option: '8080' })
  expect(screen.queryByText('db-1')).toBeNull()
  fireEvent.click(screen.getByText('other 1'))
  expect(screen.getByText('db-1')).toBeTruthy()
})

it('fills the recommended way in', () => {
  const o = { ddns: [{ name: 'ip.example.com', by: 'wharf' as const }], ips: [{ ip: '203.0.113.5', via: 'auto' }], tunnel: false, cf_account: false, zone_cf: false, zone_acct: true, wharf: true, recommend: 'cname_ddns' as const }
  expect(defaultChoice(o)).toEqual({ mode: 'cname_ddns', ddns: 'ip.example.com', proxied: false, open_ports: true })
  expect(defaultChoice({ ...o, recommend: 'tunnel' })).toEqual({ mode: 'tunnel' })
})
