import { describe, expect, it } from 'vitest'
import { compareLedgerDecimal, formatLedgerDecimal, ledgerSign, parseLedgerDecimal } from './decimal'

describe('parseLedgerDecimal（T-098：輸入保留原始字串、⛔ 不經過浮點）', () => {
  it('超過 4 位小數要拒絕，即使浮點會把它捨成 4 位', () => {
    // Number('1234567890.12340001') === 1234567890.1234，浮點會讓它通過
    expect(parseLedgerDecimal('1234567890.12340001')).toEqual({ ok: false, error: '小數最多 4 位' })
    expect(parseLedgerDecimal('0.00001').ok).toBe(false)
  })

  it('4 位以內照原字串送出；尾端的 0 不算位數', () => {
    expect(parseLedgerDecimal(' 1234567890.1234 ')).toEqual({ ok: true, value: '1234567890.1234' })
    expect(parseLedgerDecimal('10.50000')).toEqual({ ok: true, value: '10.50000' })
    expect(parseLedgerDecimal('.5')).toEqual({ ok: true, value: '.5' })
  })

  it('整數最多 14 位、預設不收負數、不收科學記號與千分位', () => {
    expect(parseLedgerDecimal('99999999999999.9999').ok).toBe(true)
    expect(parseLedgerDecimal('100000000000000').ok).toBe(false)
    expect(parseLedgerDecimal('-1').ok).toBe(false)
    expect(parseLedgerDecimal('-1', { allowNegative: true })).toEqual({ ok: true, value: '-1' })
    expect(parseLedgerDecimal('1e3').ok).toBe(false)
    expect(parseLedgerDecimal('1,000').ok).toBe(false)
    expect(parseLedgerDecimal('.').ok).toBe(false)
  })

  it('空白用 fallback，沒有 fallback 就是必填', () => {
    expect(parseLedgerDecimal('  ', { fallback: '0' })).toEqual({ ok: true, value: '0' })
    expect(parseLedgerDecimal('')).toEqual({ ok: false, error: '必填' })
  })
})

describe('formatLedgerDecimal／ledgerSign／compareLedgerDecimal', () => {
  it('千分位、去掉尾端 0，⛔ 不經過浮點', () => {
    expect(formatLedgerDecimal('1234567890123.1234')).toBe('1,234,567,890,123.1234')
    expect(formatLedgerDecimal('1100.0000')).toBe('1,100')
    expect(formatLedgerDecimal('-0.5000')).toBe('-0.5')
    expect(formatLedgerDecimal('0')).toBe('0')
    expect(formatLedgerDecimal(null)).toBe('—')
  })

  it('正負號與大小比較', () => {
    expect(ledgerSign('0.0000')).toBe(0)
    expect(ledgerSign('-0')).toBe(0)
    expect(ledgerSign('-0.0001')).toBe(-1)
    expect(ledgerSign('200')).toBe(1)
    expect(compareLedgerDecimal('99999999999999.9999', '99999999999999.9998')).toBe(1)
    expect(compareLedgerDecimal('10.5', '10.50')).toBe(0)
    expect(compareLedgerDecimal('-2', '-10')).toBe(1)
    expect(compareLedgerDecimal('0.1', '1')).toBe(-1)
  })
})
