import { describe, expect, it } from 'vitest'
import type { Valuation } from '../api/ledger'
import { excludedText, navText, priceStatusLabel, valuationGapText } from './valuation'

// T-098 7.3：缺口與價格狀態的中文說明。

const market: Valuation['market'] = { settled_date: '2026-12-08', expected_date: '2026-12-09', after_close: true, calendar: 'confirmed' }

describe('valuationGapText', () => {
  it('每個缺口代碼都有中文說明、帶標的或編號', () => {
    expect(valuationGapText({ code: 'CASH_NOT_OPENED' }, { market })).toContain('還沒開帳')
    expect(valuationGapText({ code: 'PRICE_MISSING', symbol: '2330' }, { market })).toContain('2330 沒有可用的日 K')
    expect(valuationGapText({ code: 'PRICE_STALE', symbol: '2330', price_date: '2026-12-01' }, { market }))
      .toBe('2330 的日 K 過期：最新 2026-12-01，應有 2026-12-09')
    expect(valuationGapText({ code: 'PRICE_AWAITING_TODAY', symbol: '2330', price_date: '2026-12-08' }, { market }))
      .toContain('等待今日（2026-12-09）收盤日 K，暫列 2026-12-08 的價格')
    expect(valuationGapText({ code: 'CALENDAR_UNCONFIRMED', symbol: '2330' }, { market })).toContain('交易日判斷未確認')
    expect(valuationGapText({ code: 'SETTLEMENT_GAP', symbol: '2317', trade_event_id: 42, trade_occurred_at: '2026-12-09T02:00:00Z' }, { market }))
      .toContain('成交 #42（2317')
    expect(valuationGapText({ code: 'SETTLEMENT_OVERDUE', symbol: '2330', settlement_id: 7, expected_settle_date: '2026-12-05' }, { market }))
      .toBe('待交割 #7（2330）預計交割日 2026-12-05 已過、仍未確認交割')
    // T-098 7.4
    expect(valuationGapText({ code: 'DIVIDEND_OVERDUE', symbol: '2330', dividend_id: 5, ex_date: '2026-12-01',
      expected_pay_date: '2026-12-05' }, { market })).toContain('股利 #5（2330，除息 2026-12-01）預計發放日 2026-12-05 已過')
    const twice = valuationGapText({ code: 'DIVIDEND_RECEIVED_BEFORE_EX_PRICE', symbol: '2330', dividend_id: 5,
      ex_date: '2026-12-09', price_date: '2026-12-08' }, { market })
    expect(twice).toContain('股利 #5（2330，除息 2026-12-09）已入帳，但 2330 仍用 2026-12-08 的含息價')
    expect(twice).toContain('已知合計已扣掉這筆股利')
  })

  it('不含的項目與狀態', () => {
    expect(excludedText('cash')).toBe('現金')
    expect(excludedText('holding:2330')).toBe('2330 市值')
    expect(excludedText('settlement_gap:42')).toBe('成交 #42 的應收付')
    expect(excludedText('dividend:5')).toBe('股利 #5（已在含息價裡）')
    expect(priceStatusLabel.awaiting).toBe('等待今日收盤日 K')
  })

  it('淨值：只有完整時顯示數字', () => {
    expect(navText({ complete: true, nav: '9990' } as Valuation)).toBe('9,990')
    expect(navText({ complete: false, nav: null } as Valuation)).toBe('不完整')
  })
})
