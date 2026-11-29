import { expect, it } from 'vitest'
import zh from '../i18n/zh-CN.json'
import { describeCron } from './cron'

const t = (k: string, p: Record<string, string | number> = {}) => (zh as Record<string, string>)[k].replace(/\{(\w+)\}/g, (_, x) => String(p[x]))

it('says common schedules in words', () => {
  expect(describeCron('30 3 * * *', t)).toBe('每天 03:30')
  expect(describeCron('0 4 * * 1', t)).toBe('每周一 04:00')
  expect(describeCron('0 4 * * 1,5', t)).toBe('每周一、周五 04:00')
  expect(describeCron('*/15 * * * *', t)).toBe('每 15 分钟')
  expect(describeCron('5 * * * *', t)).toBe('每小时第 05 分')
  expect(describeCron('0 2 1 * *', t)).toBe('每月 1 日 02:00')
  expect(describeCron('0 */6 * * *', t)).toBe('每 6 小时（第 00 分）')
  expect(describeCron('0 3 * 6 *', t)).toBe('0 3 * 6 *')
})
