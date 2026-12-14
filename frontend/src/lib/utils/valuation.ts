import type { PriceStatus, Valuation, ValuationGap } from '../api/ledger'
import { formatLedgerDecimal } from './decimal'
import { formatTaipei } from './ledgerTime'

// T-098 7.3：估值的缺口與價格狀態的中文說明（規格見 docs/plans/t098-portfolio-cash-ledger.md 7.3.1；股利見 7.4.1）。

export const priceStatusLabel: Record<PriceStatus, string> = {
  ok: '最新',
  awaiting: '等待今日收盤日 K',
  stale: '過期',
  missing: '沒有日 K',
  calendar_unconfirmed: '交易日未確認',
}

export function valuationGapText(gap: ValuationGap, v: Pick<Valuation, 'market'>): string {
  const sym = gap.symbol ?? ''
  const expected = v.market.expected_date ?? '未知'
  switch (gap.code) {
    case 'CASH_NOT_OPENED':
      return '現金帳在這個切點還沒開帳，已入帳現金未知'
    case 'PRICE_MISSING':
      return `${sym} 沒有可用的日 K（缺價不當成 0）`
    case 'PRICE_STALE':
      return `${sym} 的日 K 過期：最新 ${gap.price_date ?? '—'}，應有 ${expected}`
    case 'PRICE_AWAITING_TODAY':
      return `${sym} 等待今日（${expected}）收盤日 K，暫列 ${gap.price_date ?? '—'} 的價格、不算進淨值`
    case 'CALENDAR_UNCONFIRMED':
      return `${sym} 的交易日判斷未確認，無法判定應有的行情日`
    case 'SETTLEMENT_GAP':
      return `成交 #${gap.trade_event_id ?? '?'}（${sym}，${formatTaipei(gap.trade_occurred_at ?? '')}）缺待交割紀錄，請到下方「缺口」補建或撤銷`
    case 'SETTLEMENT_OVERDUE':
      return `待交割 #${gap.settlement_id ?? '?'}（${sym}）預計交割日 ${gap.expected_settle_date ?? '—'} 已過、仍未確認交割`
    case 'FX_UNAVAILABLE':
      return '缺匯率'
    case 'DIVIDEND_OVERDUE':
      return `股利 #${gap.dividend_id ?? '?'}（${sym}，除息 ${gap.ex_date ?? '—'}）預計發放日 ${gap.expected_pay_date ?? '—'} 已過、` +
        '仍未確認入帳（預估淨額已算進合計），請到下方「股利」確認入帳或撤銷'
    case 'DIVIDEND_RECEIVED_BEFORE_EX_PRICE':
      return `股利 #${gap.dividend_id ?? '?'}（${sym}，除息 ${gap.ex_date ?? '—'}）已入帳，但 ${sym} 仍用 ${gap.price_date ?? '—'} ` +
        '的含息價，股利會算兩次；已知合計已扣掉這筆股利，除息日收盤日 K 入庫後恢復'
    default:
      return String((gap as { code: string }).code)
  }
}

// 已知合計沒有包含的項目（excluded）的中文。
export function excludedText(item: string): string {
  if (item === 'cash') return '現金'
  if (item.startsWith('holding:')) return `${item.slice('holding:'.length)} 市值`
  if (item.startsWith('settlement_gap:')) return `成交 #${item.slice('settlement_gap:'.length)} 的應收付`
  if (item.startsWith('dividend:')) return `股利 #${item.slice('dividend:'.length)}（已在含息價裡）`
  return item
}

export function navText(v: Valuation): string {
  return v.complete && v.nav !== null ? formatLedgerDecimal(v.nav) : '不完整'
}
