import { expect, it } from 'vitest'
import zh from '../i18n/zh-CN.json'
import { describeRichRule } from './richrule'

const t = (k: string, p: Record<string, string | number> = {}) => (zh as Record<string, string>)[k].replace(/\{(\w+)\}/g, (_, x) => String(p[x]))

it('reads firewalld rich rules', () => {
  expect(describeRichRule('rule family="ipv4" source address="10.0.0.0/8" port port="7090" protocol="tcp" accept', t)).toBe('允许 10.0.0.0/8 访问 7090/tcp')
  expect(describeRichRule('rule family="ipv4" source address="203.0.113.0/24" drop', t)).toBe('丢弃 203.0.113.0/24 的所有连接')
  expect(describeRichRule('rule service name="ssh" accept', t)).toBe('允许 任何人 访问 ssh')
  expect(describeRichRule('something odd', t)).toBe('something odd')
})
