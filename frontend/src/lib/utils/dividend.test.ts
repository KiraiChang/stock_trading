import { describe, expect, it } from 'vitest'
import type { CashEvent, Dividend } from '../api/ledger'
import { cancelOversellText, dividendCashLabels, dividendStatusLabel, invalidRuleText, laterAdjustmentsText, withLaterAdjustments } from './dividend'

// T-098 7.4：撤銷超賣、later_adjustments、股利更正規則與股利狀態的中文。

const cashEvent = (id: number, over: Partial<CashEvent> = {}): CashEvent => ({
  id, account_id: 1, portfolio_id: 1, currency: 'TWD', event_type: 'DIVIDEND', amount: '980', effective_at: '2026-12-20T02:00:00Z',
  effective_seq: 0, recorded_at: '', reason: '', evidence: '', settlement_id: null, ref_event_id: null, scheduled: false, ...over,
})

const dividend = (over: Partial<Dividend> = {}): Dividend => ({
  id: 5, portfolio_id: 1, currency: 'TWD', symbol: '2330', ex_date: '2026-12-10', expected_pay_date: '2026-12-20',
  expected_amount: '1000', gross_amount: null, deduction_note: '', reason: '', evidence: '', created_at: '',
  status: 'PENDING', overdue: false, cash_event: null, cancel: null, received_amount: null, adjustment_total: '0',
  net_income: null, adjustments: [], ...over,
})

describe('撤銷超賣與 later_adjustments', () => {
  it('CANCEL_CAUSES_OVERSELL 指出哪一筆賣出（有、沒有待交割）', () => {
    const d = { symbol: '2330', sell_event_id: 12, sell_occurred_at: '2026-12-03T01:00:00Z', sell_shares: '1000',
      available_shares: '400', settlement_id: 8 }
    expect(cancelOversellText(d)).toBe('撤銷後，2026-12-03 09:00:00 那筆 2330 賣出 1,000 股（成交 #12、待交割 #8）會超賣' +
      '（當時只剩 400 股），這筆撤銷沒有執行')
    const { settlement_id: _, ...noSettlement } = d
    expect(cancelOversellText(noSettlement)).toContain('（成交 #12）會超賣')
  })

  it('later_adjustments：有才提醒', () => {
    expect(laterAdjustmentsText([])).toBe('')
    expect(laterAdjustmentsText(undefined)).toBe('')
    expect(laterAdjustmentsText([{ event_id: 30, occurred_at: '2026-12-10T05:30:00Z' }]))
      .toBe('這個標的在 2026-12-10 13:30:00（#30） 有 ADJUSTMENT，重放後股數仍是它的目標值，請確認是否要重做')
  })

  it('withLaterAdjustments：任何寫入的回應都能用；沒有或格式不對時照原訊息', () => {
    const list = [{ event_id: 30, occurred_at: '2026-12-10T05:30:00Z' }]
    expect(withLaterAdjustments('已撤銷', { later_adjustments: list })).toBe(`已撤銷；${laterAdjustmentsText(list)}`)
    expect(withLaterAdjustments('已撤銷', { later_adjustments: [] })).toBe('已撤銷')
    expect(withLaterAdjustments('已寫入', { event: { amount: '1' } })).toBe('已寫入')
    expect(withLaterAdjustments('已寫入', null)).toBe('已寫入')
    expect(withLaterAdjustments('已寫入', { later_adjustments: 'x' })).toBe('已寫入')
  })
})

describe('股利', () => {
  it('股利更正的規則', () => {
    expect(invalidRuleText({ rule: 'DIVIDEND_CORRECTION_ORDER', dividend_effective_at: '2026-12-20T02:00:00Z', dividend_effective_seq: 1 }))
      .toContain('股利更正要排在原股利（2026-12-20 10:00:00、次序 1）之後')
    expect(invalidRuleText({ rule: 'DIVIDEND_CORRECTION_CHAIN', dividend_cash_event_id: 9 })).toContain('現金事件 #9')
    expect(invalidRuleText({ rule: 'DIVIDEND_REF_REQUIRES_CORRECTION' })).toBe('只有差額更正可以指向股利')
    expect(invalidRuleText({})).toBeNull()
  })

  it('狀態', () => {
    expect(dividendStatusLabel(dividend())).toBe('待入帳')
    expect(dividendStatusLabel(dividend({ overdue: true }))).toBe('逾期未入帳')
    expect(dividendStatusLabel(dividend({ status: 'RECEIVED', cash_event: cashEvent(9) }))).toBe('已入帳')
    expect(dividendStatusLabel(dividend({ status: 'RECEIVED', cash_event: cashEvent(9, { scheduled: true }) })))
      .toBe('已入帳、待生效（2026-12-20 10:00:00）')
    expect(dividendStatusLabel(dividend({ status: 'CANCELLED' }))).toBe('已撤銷')
  })

  it('現金明細的股利與股利更正標籤', () => {
    const labels = dividendCashLabels([dividend({ status: 'RECEIVED', cash_event: cashEvent(9),
      adjustments: [cashEvent(11, { event_type: 'CORRECTION', amount: '-20', ref_event_id: 9 })] })])
    expect(labels).toEqual({ 9: '股利（2330）', 11: '股利更正（2330）' })
  })
})
