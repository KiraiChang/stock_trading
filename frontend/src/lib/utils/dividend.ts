import type { Dividend, LaterAdjustment } from '../api/ledger'
import { formatLedgerDecimal as dec } from './decimal'
import { formatTaipei } from './ledgerTime'

// T-098 7.4：股利、撤銷超賣與 later_adjustments 的中文訊息（規格見 docs/plans/t098-portfolio-cash-ledger.md 7.4.1）。

type Details = Record<string, unknown>

const text = (v: unknown) => (v === undefined || v === null ? '?' : String(v))

// CANCEL_CAUSES_OVERSELL 的細節 → 指出是哪一筆賣出。
export function cancelOversellText(d: Details): string {
  const settlement = d.settlement_id !== undefined && d.settlement_id !== null ? `、待交割 #${text(d.settlement_id)}` : ''
  return `撤銷後，${formatTaipei(text(d.sell_occurred_at))} 那筆 ${text(d.symbol)} 賣出 ${dec(text(d.sell_shares))} 股` +
    `（成交 #${text(d.sell_event_id)}${settlement}）會超賣（當時只剩 ${dec(text(d.available_shares))} 股），這筆撤銷沒有執行`
}

// later_adjustments（回應當下重新計算）→ 提醒；沒有時是空字串。
export function laterAdjustmentsText(list?: LaterAdjustment[] | null): string {
  if (!list || list.length === 0) return ''
  const when = list.map((a) => `${formatTaipei(a.occurred_at)}（#${a.event_id}）`).join('、')
  return `這個標的在 ${when} 有 ADJUSTMENT，重放後股數仍是它的目標值，請確認是否要重做`
}

// 寫入成功的訊息接上 later_adjustments 的提醒。首次送出與「用原內容重送」共用（實作審查第 1 輪 P2：
// 回應遺失後重送成功，也要看得到提醒）；data 可以是任何寫入的回應，沒有 later_adjustments 就照原訊息。
export function withLaterAdjustments(message: string, data: unknown): string {
  const list = (data as { later_adjustments?: LaterAdjustment[] } | null | undefined)?.later_adjustments
  const hint = laterAdjustmentsText(Array.isArray(list) ? list : null)
  return hint ? `${message}；${hint}` : message
}

// INVALID 帶 details.rule 時的說明（股利調整的規則）；其他 INVALID 回 null。
export function invalidRuleText(d: Details): string | null {
  switch (d.rule) {
    case 'DIVIDEND_CORRECTION_ORDER':
      return `股利更正要排在原股利（${formatTaipei(text(d.dividend_effective_at))}、次序 ${text(d.dividend_effective_seq)}）之後：` +
        '生效時間晚於原股利，或同一時間但次序較大'
    case 'DIVIDEND_CORRECTION_CHAIN':
      return `股利更正要直接指向原股利（現金事件 #${text(d.dividend_cash_event_id)}），不能指向另一筆股利更正`
    case 'DIVIDEND_REF_REQUIRES_CORRECTION':
      return '只有差額更正可以指向股利'
    default:
      return null
  }
}

export function dividendStatusLabel(d: Pick<Dividend, 'status' | 'overdue' | 'cash_event'>): string {
  if (d.status === 'PENDING') return d.overdue ? '逾期未入帳' : '待入帳'
  if (d.status === 'RECEIVED') return d.cash_event?.scheduled ? `已入帳、待生效（${formatTaipei(d.cash_event.effective_at)}）` : '已入帳'
  return '已撤銷'
}

// 現金明細的標籤：DIVIDEND →「股利（代號）」，引用它的 CORRECTION →「股利更正（代號）」。key 是現金事件 ID。
export function dividendCashLabels(dividends: Dividend[]): Record<number, string> {
  const out: Record<number, string> = {}
  for (const d of dividends) {
    if (d.cash_event) out[d.cash_event.id] = `股利（${d.symbol}）`
    for (const a of d.adjustments ?? []) out[a.id] = `股利更正（${d.symbol}）`
  }
  return out
}
