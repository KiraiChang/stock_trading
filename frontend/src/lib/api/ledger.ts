import { apiFetch } from './client'
import type { DecimalString, Position, PositionTransaction } from './positions'

// T-098 7.2：現金帳、待交割、撤銷的讀取 API 與寫入路徑。寫入一律經過 lib/ledgerOps（凍結請求、冪等鍵、
// 跨分頁寫入鎖），⛔ 不在這裡直接發 POST。

export interface CashAccount {
  id: number
  portfolio_id: number
  currency: string
  projected_balance: DecimalString
  balance: DecimalString
  as_of: string
  scheduled_count: number
  version: number
  opening_effective_at: string
  created_at: string
  updated_at: string
}

export type CashEventType = 'OPENING' | 'DEPOSIT' | 'WITHDRAWAL' | 'CORRECTION' | 'SETTLEMENT' | 'DIVIDEND'

export interface CashEvent {
  id: number
  account_id: number
  portfolio_id: number
  currency: string
  event_type: CashEventType
  amount: DecimalString
  effective_at: string
  effective_seq: number
  recorded_at: string
  reason: string
  evidence: string
  settlement_id: number | null
  ref_event_id: number | null
  // T-098 7.4：DIVIDEND 指向的股利權利
  dividend_id?: number | null
  scheduled: boolean
}

export interface SettlementTrade {
  id: number
  symbol: string
  event_type: 'BUY' | 'SELL'
  occurred_at: string
  shares: DecimalString | null
  price: DecimalString | null
  fee: DecimalString
  tax: DecimalString
  note: string
  direction: 'PAY' | 'RECEIVE'
  amount: DecimalString
}

export type SettlementStatus = 'PENDING' | 'SETTLED' | 'CANCELLED'

export interface TradeSettlement {
  id: number
  portfolio_id: number
  trade_event_id: number
  currency: string
  direction: 'PAY' | 'RECEIVE'
  amount: DecimalString
  expected_settle_date: string
  status: SettlementStatus
  cash_event_id: number | null
  cancel_event_id: number | null
  version: number
  created_at: string
  updated_at: string
  cash_effective_at: string | null
  cash_effective: boolean
  trade?: SettlementTrade
}

export interface OpeningCandidates {
  initialized: boolean
  cutoff: string | null
  from: string | null
  trades: SettlementTrade[]
}

export interface TradePreview {
  initialized: boolean
  currency: string
  as_of: string
  settle_date: string | null
  deadline: string | null
  no_deadline: boolean
  balance: DecimalString
  scheduled_outflow: DecimalString
  scheduled_outflow_count: number
  pending_pay: DecimalString
  pending_pay_count: number
  this_payable: DecimalString
  scheduled_inflow: DecimalString
  scheduled_inflow_count: number
  pending_receive: DecimalString
  pending_receive_count: number
  this_receivable: DecimalString
  conservative: DecimalString
}

// T-098 7.4：同一標的、依重放順序排在這筆之後的 ADJUSTMENT（回應當下重新計算，只提醒）
export interface LaterAdjustment {
  event_id: number
  occurred_at: string
}

// 寫入的回應（2xx）
export interface TradeWriteResult {
  event: PositionTransaction
  position: Position
  settlement: TradeSettlement | null
  replayed: boolean
  later_adjustments?: LaterAdjustment[]
}
export interface CashWriteResult {
  account: CashAccount
  event: CashEvent
  settlement?: TradeSettlement
  replayed: boolean
  settlement_gaps?: number[]
}
export interface CreateSettlementResult {
  settlement: TradeSettlement
  replayed: boolean
}
export interface CancelTradeResult {
  position: Position
  settlement: TradeSettlement
  cancel_event_id: number
  replayed: boolean
  later_adjustments?: LaterAdjustment[]
}

// T-098 7.4：人工現金股利（兩段式：權利 → 入帳）。狀態在讀取時推導。
export type DividendStatus = 'PENDING' | 'RECEIVED' | 'CANCELLED'

export interface Dividend {
  id: number
  portfolio_id: number
  currency: string
  symbol: string
  ex_date: string
  expected_pay_date: string
  expected_amount: DecimalString
  gross_amount: DecimalString | null
  deduction_note: string
  reason: string
  evidence: string
  created_at: string
  status: DividendStatus
  overdue: boolean
  cash_event: CashEvent | null
  cancel: { id: number; reason: string; created_at: string } | null
  received_amount: DecimalString | null
  adjustment_total: DecimalString
  net_income: DecimalString | null
  adjustments: CashEvent[]
}

export interface DividendWriteResult {
  dividend: Dividend
  account: CashAccount | null
  replayed: boolean
}

export async function listDividends(portfolioID: number, status?: DividendStatus): Promise<Dividend[]> {
  const res = await apiFetch<{ dividends: Dividend[] }>(`/dividends?${pq(portfolioID)}${status ? `&status=${status}` : ''}`)
  return (res.dividends ?? []).map((d) => ({ ...d, adjustments: d.adjustments ?? [] }))
}

function pq(portfolioID: number): string {
  if (!Number.isInteger(portfolioID) || portfolioID <= 0) throw new Error('portfolio_id is required')
  return `portfolio_id=${encodeURIComponent(String(portfolioID))}`
}

export async function getCashAccount(portfolioID: number): Promise<{ initialized: boolean; account: CashAccount | null }> {
  return apiFetch(`/cash/account?${pq(portfolioID)}`)
}

export async function listCashEvents(portfolioID: number, limit = 50): Promise<CashEvent[]> {
  const res = await apiFetch<{ events: CashEvent[] }>(`/cash/events?${pq(portfolioID)}&limit=${limit}`)
  return res.events ?? []
}

export async function listSettlements(portfolioID: number, status?: SettlementStatus): Promise<TradeSettlement[]> {
  const res = await apiFetch<{ settlements: TradeSettlement[] }>(
    `/settlements?${pq(portfolioID)}${status ? `&status=${status}` : ''}`)
  return res.settlements ?? []
}

export async function listSettlementGaps(portfolioID: number): Promise<SettlementTrade[]> {
  const res = await apiFetch<{ trades: SettlementTrade[] }>(`/settlements/gaps?${pq(portfolioID)}`)
  return res.trades ?? []
}

export async function listOpeningCandidates(portfolioID: number, filter: { symbol?: string; from?: string } = {}): Promise<OpeningCandidates> {
  const params = [pq(portfolioID)]
  if (filter.symbol?.trim()) params.push(`symbol=${encodeURIComponent(filter.symbol.trim().toUpperCase())}`)
  if (filter.from?.trim()) params.push(`from=${encodeURIComponent(filter.from.trim())}`)
  const res = await apiFetch<OpeningCandidates>(`/settlements/opening-candidates?${params.join('&')}`)
  return { ...res, trades: res.trades ?? [] }
}

export async function previewTrade(portfolioID: number, input: {
  side: 'BUY' | 'SELL'; shares: DecimalString; price: DecimalString; fee?: DecimalString; tax?: DecimalString; settle_date?: string
}): Promise<TradePreview> {
  const params = [pq(portfolioID), `side=${input.side}`, `shares=${encodeURIComponent(input.shares)}`,
    `price=${encodeURIComponent(input.price)}`]
  if (input.fee) params.push(`fee=${encodeURIComponent(input.fee)}`)
  if (input.tax) params.push(`tax=${encodeURIComponent(input.tax)}`)
  if (input.settle_date) params.push(`settle_date=${encodeURIComponent(input.settle_date)}`)
  return apiFetch(`/cash/preview?${params.join('&')}`)
}

// T-098 7.3：估值（GET /valuation）。淨值＝已入帳現金＋持股市值＋待交割應收＋應收股利（7.4）−待交割應付；
// 有缺口時 nav 是 null。
export type PriceStatus = 'ok' | 'awaiting' | 'stale' | 'missing' | 'calendar_unconfirmed'
export type ValuationGapCode =
  | 'CASH_NOT_OPENED' | 'PRICE_MISSING' | 'PRICE_STALE' | 'PRICE_AWAITING_TODAY' | 'CALENDAR_UNCONFIRMED'
  | 'SETTLEMENT_GAP' | 'SETTLEMENT_OVERDUE' | 'FX_UNAVAILABLE'
  | 'DIVIDEND_OVERDUE' | 'DIVIDEND_RECEIVED_BEFORE_EX_PRICE'

export interface ValuationBounds {
  cash_event_id: number
  position_event_id: number
  settlement_id: number
  dividend_id: number
}

export interface ValuationHolding {
  symbol: string
  shares: DecimalString
  avg_cost: DecimalString
  price: DecimalString | null
  price_date: string | null
  price_status: PriceStatus
  market_value: DecimalString | null
  included: boolean
}

export interface ValuationSettlement {
  settlement_id: number
  trade_event_id: number
  symbol: string
  direction: 'PAY' | 'RECEIVE'
  amount: DecimalString
  trade_occurred_at: string
  expected_settle_date: string
  confirmed: boolean
  cash_effective_at: string | null
  overdue: boolean
}

export interface ValuationGap {
  code: ValuationGapCode
  symbol?: string
  price_date?: string | null
  settlement_id?: number
  trade_event_id?: number
  expected_settle_date?: string
  trade_occurred_at?: string
  dividend_id?: number
  ex_date?: string
  expected_pay_date?: string
}

// 有效、切點時還沒進現金的股利權利。included＝算進應收股利；in_price＝那一檔用含息價且算進淨值（股利已在股價裡）。
export interface ValuationDividend {
  dividend_id: number
  symbol: string
  ex_date: string
  expected_pay_date: string
  amount: DecimalString
  received: boolean
  cash_effective_at: string | null
  overdue: boolean
  included: boolean
  in_price: boolean
}

export interface Valuation {
  portfolio_id: number
  currency: string
  as_of: string
  bounds: ValuationBounds
  market: { settled_date: string | null; expected_date: string | null; after_close: boolean; calendar: 'confirmed' | 'unconfirmed' }
  opened: boolean
  opening_effective_at: string | null
  cash: DecimalString | null
  holdings_value: DecimalString
  receivable: DecimalString
  dividend_receivable: DecimalString
  payable: DecimalString
  holdings: ValuationHolding[]
  settlements: ValuationSettlement[]
  dividends: ValuationDividend[]
  complete: boolean
  nav: DecimalString | null
  known_total: DecimalString
  excluded: string[]
  gaps: ValuationGap[]
}

export async function getValuation(portfolioID: number): Promise<Valuation> {
  const v = await apiFetch<Valuation>(`/valuation?${pq(portfolioID)}`)
  return {
    ...v, holdings: v.holdings ?? [], settlements: v.settlements ?? [], dividends: v.dividends ?? [], gaps: v.gaps ?? [],
    excluded: v.excluded ?? [], dividend_receivable: v.dividend_receivable ?? '0',
  }
}

// 寫入端點的路徑（給 ledgerOps 用）
export const ledgerPaths = {
  openAccount: () => '/cash/account',
  cashEvent: () => '/cash/events',
  confirm: (settlementID: number) => `/settlements/${settlementID}/confirm`,
  createSettlement: (tradeID: number) => `/trades/${tradeID}/settlement`,
  cancel: (tradeID: number) => `/trades/${tradeID}/cancel`,
  trade: (symbol: string) => `/positions/${encodeURIComponent(symbol)}/transactions`,
  adjust: (symbol: string) => `/positions/${encodeURIComponent(symbol)}/adjustments`,
  dividend: () => '/dividends',
  dividendReceive: (id: number) => `/dividends/${id}/receive`,
  dividendCancel: (id: number) => `/dividends/${id}/cancel`,
}

// 錯誤 code 的中文提示（前端依 code 分支；訊息原文另外顯示）
export const ledgerCodeLabel: Record<string, string> = {
  INVALID: '輸入不正確',
  SETTLEMENT_REQUIRED: '現金帳已開帳：切點之後的成交要填預計交割日',
  VERSION_CONFLICT: '資料已被更新，請重新載入後確認',
  IDEMPOTENCY_CONFLICT: '這把冪等鍵已綁著不同內容，請到帳務頁核對',
  SETTLEMENT_NOT_PENDING: '這筆待交割已不是待交割狀態',
  SETTLEMENT_EXISTS: '這筆成交已有待交割紀錄',
  CASH_ACCOUNT_EXISTS: '現金帳已開帳',
  CASH_ACCOUNT_NOT_INITIALIZED: '現金帳未開帳',
  CASH_INSUFFICIENT: '資金不足',
  CASH_ORDER_AMBIGUOUS: '同一時間有多筆現金事件，請指定同時次序',
  OPERATION_EXPIRED: '這筆操作建立太久，請重新建立',
  LEDGER_BUSY: '帳務忙碌中，請用原內容重送',
  NOT_FOUND: '找不到這筆紀錄',
  DIVIDEND_EXISTS: '這個標的在同一除息日已有股利紀錄',
  DIVIDEND_NOT_PENDING: '這筆股利已入帳或已撤銷',
  CANCEL_CAUSES_OVERSELL: '撤銷會讓後面的賣出超賣',
}
