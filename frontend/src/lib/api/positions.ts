import { apiFetch } from './client'
import { ledgerPaths, type TradeWriteResult } from './ledger'
import { ledgerOps, type LedgerOutcome } from '../ledgerOps'

// 持股帳的股數與金額是十進位字串（T-098：後端 NUMERIC(18,4)＋decimal，小數最多 4 位）；
// 顯示前才轉成 number，送出時送字串、⛔ 不經過浮點運算。持倉分析（TradePlan）照舊是 number。
export type DecimalString = string

export interface Position {
  portfolio_id: number
  symbol: string
  shares: DecimalString
  avg_cost: DecimalString
  realized_pnl: DecimalString
  version: number
  last_event_id?: number
  updated_at?: string
}

export type PositionEventType = 'OPENING_BALANCE' | 'BUY' | 'SELL' | 'ADJUSTMENT' | 'TRADE_CANCELLED'

export interface PositionTransaction {
  id: number
  portfolio_id: number
  symbol: string
  event_type: PositionEventType
  occurred_at: string
  shares: DecimalString | null
  price: DecimalString | null
  fee: DecimalString
  tax: DecimalString
  target_shares: DecimalString | null
  target_avg_cost: DecimalString | null
  note: string
  // TRADE_CANCELLED 指向被撤銷的原成交；被撤銷的原成交帶 cancelled_by_event_id（T-098）
  cancels_event_id?: number | null
  cancelled_by_event_id?: number | null
  // 撤銷這筆成交的時間與理由（T-098 7.2）
  cancelled_at?: string | null
  cancel_reason?: string | null
  created_at: string
}

export type PositionState = 'FLAT' | 'LONG'
export type PositionAction =
  | 'ENTER' | 'ENTER_SMALL' | 'WAIT' | 'AVOID'
  | 'HOLD' | 'ADD' | 'REDUCE' | 'TAKE_PROFIT' | 'EXIT_STOP'

export interface PositionActionCondition {
  state?: string
  invalidation_price?: number | null
  recovery_price?: number | null
  reason_codes?: string[]
}

export interface PositionAnalysisEvidence {
  sr_decision_action?: string
  take_profit_source?: string
  decision_context?: {
    mode?: 'FLAT_ENTRY' | 'LONG_POSITION' | string
    has_position?: boolean
    position_state?: PositionState | string
    shares?: number | null
    avg_cost?: number | null
    current_price?: number | null
    sr_zone_analysis_id?: number | null
    // T-089：計畫的來源（新紀錄才有）。timeframe 是 SR 快照的 timeframe，market_data_at 是 SR 快照的 analyzed_at
    timeframe?: string
    market_data_at?: string
  }
  entry_decision?: {
    applicable?: boolean
    state?: PositionAction | 'NOT_APPLICABLE' | string
    label?: string
    target_shares?: number | null
    entry_price?: number | null
    stop_loss_price?: number | null
    take_profit_price?: number | null
    market_rr?: number | null
    reason_codes?: string[]
  }
  position_decision?: {
    applicable?: boolean
    state?: PositionAction | 'CONDITIONAL_HOLD' | 'NOT_APPLICABLE' | string
    label?: string
    target_shares?: number | null
    adjustment_shares?: number | null
    defense_price?: number | null
    structural_stop?: number | null
    position_rr?: number | null
    position_rr_source?: 'POSITION_AVG_COST' | 'UNAVAILABLE' | string
    reason_codes?: string[]
  }
  position_action_condition?: PositionActionCondition
  risk_sizing?: {
    risk_budget?: number | null
    per_share_risk?: number | null
    max_shares?: number | null
    excess_shares?: number | null
  }
  stops?: {
    defense_price?: number | null
    structural_stop?: number | null
  }
  rr?: {
    market_rr?: number | null
    position_rr?: number | null
  }
  pnl_impact?: {
    realized_delta?: number | null
    unrealized_before?: number | null
    unrealized_after?: number | null
  }
  [key: string]: unknown
}

export interface PositionAnalysis {
  id: number
  portfolio_id: number
  symbol: string
  position_state: PositionState
  position_version: number
  shares: number
  avg_cost: number
  realized_pnl: number
  analyzed_at: string
  current_price: number
  sr_zone_analysis_id: number | null
  action: PositionAction
  action_label: string
  target_shares: number
  adjustment_shares: number
  adjustment_side: 'BUY' | 'SELL' | 'NONE'
  adjustment_amount: number
  entry_price: number | null
  stop_loss_price: number | null
  take_profit_price: number | null
  risk_amount: number | null
  expected_reward_amount: number | null
  risk_reward_ratio: number | null
  unrealized_pnl: number
  unrealized_pnl_pct: number
  config: Record<string, number>
  reason: string[]
  evidence: PositionAnalysisEvidence
  trigger_conditions: string[]
  invalidation_conditions: string[]
  rule_version: string
  created_at: string
}

function portfolioQuery(portfolioID: number): string {
  if (!Number.isInteger(portfolioID) || portfolioID <= 0) {
    throw new Error('portfolio_id is required')
  }
  return `portfolio_id=${encodeURIComponent(String(portfolioID))}`
}

export async function listPositions(portfolioID: number): Promise<Position[]> {
  const response = await apiFetch<{ positions: Position[] }>(`/positions?${portfolioQuery(portfolioID)}`)
  return response.positions ?? []
}

export async function getPosition(symbol: string, portfolioID: number): Promise<Position> {
  const response = await apiFetch<{ position: Position }>(
    `/positions/${encodeURIComponent(symbol)}?${portfolioQuery(portfolioID)}`
  )
  return response.position
}

export async function listPositionTransactions(symbol: string, portfolioID: number): Promise<PositionTransaction[]> {
  const response = await apiFetch<{ transactions: PositionTransaction[] }>(
    `/positions/${encodeURIComponent(symbol)}/transactions?${portfolioQuery(portfolioID)}`
  )
  return response.transactions ?? []
}

// 成交與 ADJUSTMENT 的寫入（T-098 7.2）：一律經過 ledgerOps（凍結請求、冪等鍵、跨分頁寫入鎖），
// 回傳寫入結果的分類（已寫入／確定未寫入／未確認…），⛔ 不再直接丟錯。occurred_at 必填（⛔ 不再由後端補「現在」）。
export async function addPositionTransaction(symbol: string, input: {
  portfolio_id: number
  event_type: 'BUY' | 'SELL'
  shares: DecimalString
  price: DecimalString
  fee?: DecimalString
  tax?: DecimalString
  occurred_at: string
  expected_settle_date?: string
  expected_version: number
  note?: string
}): Promise<LedgerOutcome<TradeWriteResult>> {
  const { portfolio_id, ...body } = input
  return ledgerOps.submit<TradeWriteResult>({
    portfolioID: portfolio_id, scope: `trade:${symbol}`, path: ledgerPaths.trade(symbol), body,
    label: `${input.event_type === 'BUY' ? '買進' : '賣出'} ${symbol} ${input.shares} @ ${input.price}`,
  })
}

export async function adjustPosition(symbol: string, input: {
  portfolio_id: number
  target_shares: DecimalString
  target_avg_cost: DecimalString
  expected_version: number
  reason: string
  occurred_at: string
}): Promise<LedgerOutcome<TradeWriteResult>> {
  const { portfolio_id, ...body } = input
  return ledgerOps.submit<TradeWriteResult>({
    portfolioID: portfolio_id, scope: `adjust:${symbol}`, path: ledgerPaths.adjust(symbol), body,
    label: `ADJUSTMENT ${symbol} → ${input.target_shares} 股 @ ${input.target_avg_cost}`,
  })
}
