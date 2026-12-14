import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import { ApiError } from '../lib/api/client'
import type { Portfolio } from '../lib/api/portfolios'

vi.mock('../lib/api/portfolios', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/api/portfolios')>()),
  listPortfolios: vi.fn(),
}))
vi.mock('../lib/api/ledger', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/api/ledger')>()),
  getCashAccount: vi.fn(),
  listCashEvents: vi.fn(),
  listSettlements: vi.fn(),
  listSettlementGaps: vi.fn(),
  listOpeningCandidates: vi.fn(),
  getValuation: vi.fn(),
  listDividends: vi.fn(),
}))
vi.mock('../lib/ledgerOps', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../lib/ledgerOps')>()),
  ledgerOps: {
    supported: vi.fn(() => true), list: vi.fn(() => []), findScope: vi.fn(() => null),
    submit: vi.fn(), resend: vi.fn(), discard: vi.fn(),
  },
}))

import Ledger from './Ledger.svelte'
import { listPortfolios } from '../lib/api/portfolios'
import {
  getCashAccount, getValuation, listCashEvents, listDividends, listOpeningCandidates, listSettlementGaps, listSettlements,
  type CashAccount, type CashEvent, type Dividend, type SettlementTrade, type TradeSettlement, type Valuation,
} from '../lib/api/ledger'
import { ledgerOps, opsChanged, type FrozenOp, type LedgerOutcome } from '../lib/ledgerOps'
import { selectedPortfolioID } from '../lib/stores/portfolio'

// T-098 7.2「帳務」頁：開帳、入出金、交割確認（含資金不足）、撤銷、缺口、期初待交割、SETTLEMENT_EXISTS 後重新載入、
// 未確認操作的重送與捨棄、環境不支援時只讀。

const portfolio = (id: number, canWrite = true): Portfolio => ({
  id, tenant_id: 1, name: `P${id}`, owner_type: 'USER', owner_id: 1, created_by_user_id: 1,
  is_default: false, can_write: canWrite, created_at: '', updated_at: '',
})

const acct: CashAccount = {
  id: 1, portfolio_id: 1, currency: 'TWD', projected_balance: '1000', balance: '1000', as_of: '2026-12-07T02:00:00Z',
  scheduled_count: 0, version: 3, opening_effective_at: '2026-12-01T01:00:00Z', created_at: '', updated_at: '',
}

const trade = (id: number, over: Partial<SettlementTrade> = {}): SettlementTrade => ({
  id, symbol: '2330', event_type: 'BUY', occurred_at: '2026-12-05T02:00:00Z', shares: '10', price: '100', fee: '10', tax: '0',
  note: '', direction: 'PAY', amount: '1010', ...over,
})

const settlement = (id: number, over: Partial<TradeSettlement> = {}): TradeSettlement => ({
  id, portfolio_id: 1, trade_event_id: 100 + id, currency: 'TWD', direction: 'PAY', amount: '1010',
  expected_settle_date: '2099-12-09T00:00:00Z', status: 'PENDING', cash_event_id: null, cancel_event_id: null, version: 1,
  created_at: '', updated_at: '', cash_effective_at: null, cash_effective: false, trade: trade(100 + id), ...over,
})

const valuation = (over: Partial<Valuation> = {}): Valuation => ({
  portfolio_id: 1, currency: 'TWD', as_of: '2026-12-09T06:00:00Z',
  bounds: { cash_event_id: 3, position_event_id: 2, settlement_id: 1, dividend_id: 0 },
  market: { settled_date: '2026-12-08', expected_date: '2026-12-09', after_close: true, calendar: 'confirmed' },
  opened: true, opening_effective_at: '2026-12-01T01:00:00Z', cash: '10000', holdings_value: '1000',
  receivable: '0', payable: '1010', dividend_receivable: '0', dividends: [],
  holdings: [{ symbol: '2330', shares: '10', avg_cost: '101', price: '100', price_date: '2026-12-09', price_status: 'ok',
    market_value: '1000', included: true }],
  settlements: [], complete: true, nav: '9990', known_total: '9990', excluded: [], gaps: [], ...over,
})

const op = (over: Partial<FrozenOp> = {}): FrozenOp => ({
  key: 'k1', portfolioID: 1, scope: 'cash-event', label: '入金 100', path: '/cash/events', body: '{}',
  createdAt: '2026-12-07T01:00:00Z', ...over,
})
const ok = (data: unknown, replayed = false): LedgerOutcome<unknown> => ({ kind: 'ok', data, replayed, op: op() })
const rejected = (err: ApiError): LedgerOutcome<unknown> => ({ kind: 'rejected', error: err, op: op() })

const flush = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 0))
}

function useAccount(initialized: boolean) {
  vi.mocked(getCashAccount).mockResolvedValue(initialized ? { initialized: true, account: acct } : { initialized: false, account: null })
  vi.mocked(listOpeningCandidates).mockResolvedValue({
    initialized, cutoff: initialized ? acct.opening_effective_at : null, from: null, trades: [],
  })
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(ledgerOps.supported).mockReturnValue(true)
  vi.mocked(ledgerOps.list).mockReturnValue([])
  vi.mocked(listPortfolios).mockResolvedValue([portfolio(1), portfolio(2, false)])
  vi.mocked(listCashEvents).mockResolvedValue([])
  vi.mocked(listSettlements).mockResolvedValue([])
  vi.mocked(listSettlementGaps).mockResolvedValue([])
  vi.mocked(getValuation).mockResolvedValue(valuation())
  vi.mocked(listDividends).mockResolvedValue([])
  selectedPortfolioID.set(1)
  useAccount(true)
})

async function mount() {
  const r = render(Ledger)
  await flush()
  return r
}

const submitted = (i = 0) => vi.mocked(ledgerOps.submit).mock.calls[i][0]

describe('帳務頁：現金帳', () => {
  it('未開帳 → 開帳表單；開帳送出期初金額與切點（台北時間）', async () => {
    useAccount(false)
    await mount()
    expect(screen.getByTestId('not-initialized')).toBeTruthy()
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ event: { amount: '10000' }, settlement_gaps: [] }))
    await fireEvent.input(screen.getByTestId('open-amount'), { target: { value: '10000' } })
    await fireEvent.input(screen.getByTestId('open-at'), { target: { value: '2026-12-01T09:00:00' } })
    await fireEvent.click(screen.getByTestId('open-account'))
    await flush()
    expect(submitted()).toMatchObject({
      portfolioID: 1, scope: 'open-account', path: '/cash/account',
      body: { amount: '10000', effective_at: '2026-12-01T09:00:00+08:00' },
    })
    expect(screen.getByTestId('ledger-notice').textContent).toContain('已開帳')
    expect(getCashAccount).toHaveBeenCalledTimes(2)
  })

  it('已開帳：顯示餘額；入金送出、重送標「沿用原紀錄」', async () => {
    await mount()
    expect(screen.getByTestId('cash-balance').textContent).toBe('1,000')
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ event: { amount: '500', effective_at: '2026-12-07T02:00:00Z' } }, true))
    await fireEvent.input(screen.getByTestId('cash-amount'), { target: { value: '500' } })
    await fireEvent.click(screen.getByTestId('save-cash'))
    await flush()
    expect(submitted()).toMatchObject({ scope: 'cash-event', body: { event_type: 'DEPOSIT', amount: '500', effective_seq: 0 } })
    expect(screen.getByTestId('ledger-notice').textContent).toContain('沿用原紀錄')
  })

  it('排隊中的送出被取消（superseded）→ 說明要重新確認、表單保留內容、重新載入', async () => {
    await mount()
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce({ kind: 'superseded' })
    await fireEvent.input(screen.getByTestId('cash-amount'), { target: { value: '500' } })
    await fireEvent.click(screen.getByTestId('save-cash'))
    await flush()
    expect(screen.getByTestId('ledger-error').textContent).toContain('這次沒有送出')
    expect((screen.getByTestId('cash-amount') as HTMLInputElement).value).toBe('500')
    expect(getCashAccount).toHaveBeenCalledTimes(2)
  })

  it('出金不足（not_written）→ 顯示差額與最早不足時點', async () => {
    await mount()
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(422, 'cash insufficient', {
      code: 'CASH_INSUFFICIENT', writeOutcome: 'not_written',
      details: { currency: 'TWD', shortfall: '4000', earliest_at: '2026-12-07T02:00:00Z' },
    })))
    await fireEvent.change(screen.getByTestId('cash-type'), { target: { value: 'WITHDRAWAL' } })
    await fireEvent.input(screen.getByTestId('cash-amount'), { target: { value: '5000' } })
    await fireEvent.click(screen.getByTestId('save-cash'))
    await flush()
    const text = screen.getByTestId('ledger-error').textContent ?? ''
    expect(text).toContain('資金不足')
    expect(text).toContain('差 4,000')
    expect(text).toContain('2026-12-07 10:00:00')
  })
})

describe('帳務頁：待交割', () => {
  it('交割確認帶預期版本與生效時間；資金不足顯示差額', async () => {
    vi.mocked(listSettlements).mockResolvedValue([settlement(7, { version: 2 })])
    await mount()
    await fireEvent.click(screen.getByTestId('open-confirm'))
    await fireEvent.input(screen.getByTestId('confirm-at'), { target: { value: '2026-12-09T09:00:00' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(422, 'x', {
      code: 'CASH_INSUFFICIENT', writeOutcome: 'not_written', details: { currency: 'TWD', shortfall: '10', earliest_at: '2026-12-09T01:00:00Z' },
    })))
    await fireEvent.click(screen.getByTestId('confirm-settlement'))
    await flush()
    expect(submitted()).toMatchObject({
      scope: 'confirm:7', path: '/settlements/7/confirm', body: { expected_version: 2, effective_at: '2026-12-09T09:00:00+08:00' },
    })
    expect(screen.getByTestId('ledger-error').textContent).toContain('差 10')
  })

  it('逾期未交割以台北日期標示；已確認待生效另外標示', async () => {
    vi.mocked(listSettlements).mockResolvedValue([
      settlement(1, { expected_settle_date: '2020-01-02T00:00:00Z' }),
      settlement(2, { status: 'SETTLED', cash_effective: false, cash_effective_at: '2099-01-01T01:00:00Z' }),
    ])
    await mount()
    const labels = screen.getAllByTestId('settlement-status').map((el) => el.textContent)
    expect(labels[0]).toBe('逾期未交割')
    expect(labels[1]).toContain('已確認、待生效')
  })

  it('撤銷成交要填理由，送出帶待交割版本', async () => {
    vi.mocked(listSettlements).mockResolvedValue([settlement(7, { version: 4 })])
    await mount()
    await fireEvent.click(screen.getByTestId('open-cancel'))
    await fireEvent.click(screen.getByTestId('cancel-trade'))
    expect(ledgerOps.submit).not.toHaveBeenCalled()
    expect(screen.getByTestId('ledger-error').textContent).toContain('撤銷要填理由')
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ cancel_event_id: 9 }))
    await fireEvent.input(screen.getByTestId('cancel-reason'), { target: { value: '錯登' } })
    await fireEvent.click(screen.getByTestId('cancel-trade'))
    await flush()
    expect(submitted()).toMatchObject({ scope: 'cancel:107', path: '/trades/107/cancel', body: { reason: '錯登', expected_settlement_version: 4 } })
  })
})

describe('帳務頁：缺口與期初待交割', () => {
  it('缺口補建；SETTLEMENT_EXISTS → 重新載入並指向已建立的那一筆', async () => {
    vi.mocked(listSettlementGaps).mockResolvedValue([trade(55)])
    await mount()
    await fireEvent.input(screen.getByTestId('gap-date'), { target: { value: '2026-12-09' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(409, 'exists', {
      code: 'SETTLEMENT_EXISTS', writeOutcome: 'not_written', details: { settlement_id: 77 },
    })))
    const loads = vi.mocked(listSettlements).mock.calls.length
    await fireEvent.click(screen.getByTestId('gap-create'))
    await flush()
    expect(submitted()).toMatchObject({ scope: 'settle:55', path: '/trades/55/settlement', body: { expected_settle_date: '2026-12-09' } })
    expect(screen.getByTestId('ledger-error').textContent).toContain('這筆成交已有待交割紀錄（待交割 #77）')
    expect(vi.mocked(listSettlements).mock.calls.length).toBe(loads + 1)
  })

  it('期初待交割：挑選原成交、填預計交割日登錄', async () => {
    vi.mocked(listOpeningCandidates).mockResolvedValue({ initialized: true, cutoff: acct.opening_effective_at, from: null, trades: [trade(40)] })
    await mount()
    await fireEvent.input(screen.getByTestId('candidate-date'), { target: { value: '2026-12-03' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({
      settlement: { id: 8, direction: 'PAY', amount: '1010', expected_settle_date: '2026-12-03T00:00:00Z' }, replayed: false,
    }))
    await fireEvent.click(screen.getByTestId('candidate-create'))
    await flush()
    expect(submitted()).toMatchObject({ scope: 'settle:40', body: { expected_settle_date: '2026-12-03' } })
    expect(screen.getByTestId('ledger-notice').textContent).toContain('待付 1,010，預計 2026-12-03')
  })

  it('預計交割日格式不對 ⛔ 不送出', async () => {
    vi.mocked(listSettlementGaps).mockResolvedValue([trade(55)])
    await mount()
    await fireEvent.input(screen.getByTestId('gap-date'), { target: { value: '12/09' } })
    await fireEvent.click(screen.getByTestId('gap-create'))
    expect(ledgerOps.submit).not.toHaveBeenCalled()
  })
})

describe('帳務頁：未確認的操作', () => {
  it('列出這個 portfolio 的未確認操作；重送用原鍵；衝突時要確認兩次才捨棄', async () => {
    vi.mocked(ledgerOps.list).mockReturnValue([op(), op({ key: 'k2', scope: 'trade:2330', label: '買進 2330' })])
    await mount()
    expect(screen.getAllByTestId('pending-op')).toHaveLength(2)
    vi.mocked(ledgerOps.resend).mockResolvedValueOnce({
      kind: 'unconfirmed', reason: 'conflict', error: new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }), op: op(),
    })
    await fireEvent.click(screen.getAllByTestId('resend-op')[0])
    await flush()
    expect(ledgerOps.resend).toHaveBeenCalledWith('k1', 1)
    expect(screen.getByTestId('ledger-error').textContent).toContain('冪等鍵衝突')
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValueOnce(true).mockReturnValueOnce(false)
    await fireEvent.click(screen.getByTestId('discard-op'))
    await flush()
    expect(ledgerOps.discard).not.toHaveBeenCalled()
    confirmSpy.mockReturnValueOnce(true).mockReturnValueOnce(true)
    vi.mocked(ledgerOps.discard).mockResolvedValueOnce(true)
    await fireEvent.click(screen.getByTestId('discard-op'))
    await flush()
    expect(ledgerOps.discard).toHaveBeenCalledWith('k1', 1)
    expect(screen.getByTestId('ledger-error').textContent).not.toContain('沒有捨棄')
    confirmSpy.mockRestore()
  })

  // 複審 P3：完成記號寫不進去 → ⛔ 不刪紀錄，說明沒有捨棄
  it('捨棄時無法更新瀏覽器儲存 → 說明沒有捨棄、紀錄仍列出', async () => {
    vi.mocked(ledgerOps.list).mockReturnValue([op()])
    await mount()
    vi.mocked(ledgerOps.resend).mockResolvedValueOnce({
      kind: 'unconfirmed', reason: 'conflict', error: new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }), op: op(),
    })
    await fireEvent.click(screen.getByTestId('resend-op'))
    await flush()
    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValue(true)
    vi.mocked(ledgerOps.discard).mockResolvedValueOnce(false)
    await fireEvent.click(screen.getByTestId('discard-op'))
    await flush()
    expect(screen.getByTestId('ledger-error').textContent).toContain('沒有捨棄')
    expect(screen.getAllByTestId('pending-op')).toHaveLength(1)
    confirmSpy.mockRestore()
  })

  it('有未確認的入出金時 ⛔ 不能建立新的入出金', async () => {
    vi.mocked(ledgerOps.list).mockReturnValue([op()])
    await mount()
    expect((screen.getByTestId('save-cash') as HTMLButtonElement).disabled).toBe(true)
    vi.mocked(ledgerOps.list).mockReturnValue([])
    opsChanged.update((n) => n + 1)
    await flush()
    expect((screen.getByTestId('save-cash') as HTMLButtonElement).disabled).toBe(false)
  })

  it('沒有 Web Locks → 只讀：顯示說明、寫入按鈕停用', async () => {
    vi.mocked(ledgerOps.supported).mockReturnValue(false)
    useAccount(false)
    await mount()
    expect(screen.getByTestId('ledger-unsupported').textContent).toContain('請改用 HTTPS')
    expect((screen.getByTestId('open-account') as HTMLButtonElement).disabled).toBe(true)
  })

  it('唯讀 Portfolio：寫入按鈕停用', async () => {
    selectedPortfolioID.set(2)
    await mount()
    expect((screen.getByTestId('save-cash') as HTMLButtonElement).disabled).toBe(true)
  })
})

describe('帳務頁：淨值卡（7.3）', () => {
  it('完整：顯示現金、市值、應收應付與淨值', async () => {
    await mount()
    expect(screen.getByTestId('valuation-nav').textContent).toBe('9,990')
    expect(screen.getByTestId('valuation-cash').textContent).toBe('10,000')
    expect(screen.getByTestId('valuation-payable').textContent).toBe('1,010')
    expect(screen.queryByTestId('valuation-gaps')).toBeNull()
    expect(screen.getByTestId('valuation-holding').getAttribute('data-status')).toBe('ok')
    expect(getValuation).toHaveBeenCalledWith(1)
  })

  it('不完整：淨值寫「不完整」、列出已知合計、不含的項目與每個缺口', async () => {
    vi.mocked(getValuation).mockResolvedValue(valuation({
      complete: false, nav: null, cash: null, opened: false, known_total: '-1010',
      holdings: [{ symbol: '2330', shares: '10', avg_cost: '101', price: '100', price_date: '2026-12-08',
        price_status: 'awaiting', market_value: '1000', included: false }],
      excluded: ['cash', 'holding:2330', 'settlement_gap:42'],
      gaps: [
        { code: 'CASH_NOT_OPENED' },
        { code: 'PRICE_AWAITING_TODAY', symbol: '2330', price_date: '2026-12-08' },
        { code: 'SETTLEMENT_GAP', symbol: '2317', trade_event_id: 42, trade_occurred_at: '2026-12-09T02:00:00Z' },
        { code: 'SETTLEMENT_OVERDUE', symbol: '2330', settlement_id: 7, expected_settle_date: '2026-12-05' },
      ],
    }))
    await mount()
    expect(screen.getByTestId('valuation-nav').textContent).toBe('不完整')
    expect(screen.getByTestId('valuation-cash').textContent).toBe('未開帳')
    expect(screen.getByTestId('valuation-known').textContent).toBe('-1,010')
    const box = screen.getByTestId('valuation-gaps').textContent ?? ''
    expect(box).toContain('不含 現金、2330 市值、成交 #42 的應收付')
    const gaps = screen.getAllByTestId('valuation-gap').map((el) => el.textContent ?? '')
    expect(gaps[0]).toContain('還沒開帳')
    expect(gaps[1]).toContain('等待今日（2026-12-09）收盤日 K')
    expect(gaps[2]).toContain('成交 #42')
    expect(gaps[3]).toContain('待交割 #7')
    expect(screen.getByTestId('valuation-holding').getAttribute('data-status')).toBe('awaiting')
  })

  it('估值失敗只影響淨值卡，其他區塊照常顯示', async () => {
    vi.mocked(getValuation).mockRejectedValue(new ApiError(500, 'internal server error'))
    await mount()
    expect(screen.getByTestId('valuation-error').textContent).toContain('internal server error')
    expect(screen.getByTestId('cash-balance').textContent).toBe('1,000')
    expect(screen.queryByTestId('ledger-load-error')).toBeNull()
  })

  it('寫入成功後淨值跟著重新載入', async () => {
    await mount()
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ event: { amount: '500', effective_at: '2026-12-07T02:00:00Z' } }))
    await fireEvent.input(screen.getByTestId('cash-amount'), { target: { value: '500' } })
    await fireEvent.click(screen.getByTestId('save-cash'))
    await flush()
    expect(getValuation).toHaveBeenCalledTimes(2)
  })
})

// T-098 7.4
const divCash = (id: number, over: Partial<CashEvent> = {}): CashEvent => ({
  id, account_id: 1, portfolio_id: 1, currency: 'TWD', event_type: 'DIVIDEND', amount: '980', effective_at: '2026-12-20T02:00:00Z',
  effective_seq: 1, recorded_at: '', reason: '入帳', evidence: '', settlement_id: null, ref_event_id: null, dividend_id: 5,
  scheduled: false, ...over,
})
const dividend = (over: Partial<Dividend> = {}): Dividend => ({
  id: 5, portfolio_id: 1, currency: 'TWD', symbol: '2330', ex_date: '2026-12-10', expected_pay_date: '2099-12-20',
  expected_amount: '1000', gross_amount: null, deduction_note: '', reason: '股利通知', evidence: '集保', created_at: '',
  status: 'PENDING', overdue: false, cash_event: null, cancel: null, received_amount: null, adjustment_total: '0',
  net_income: null, adjustments: [], ...over,
})

describe('帳務頁：股利（7.4）', () => {
  it('分兩步登錄：送出除息日、預計發放日、預估淨額與選填欄位', async () => {
    await mount()
    await fireEvent.click(screen.getByTestId('save-dividend'))
    expect(ledgerOps.submit).not.toHaveBeenCalled()
    expect(screen.getByTestId('ledger-error').textContent).toContain('股利要填標的')
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ dividend: dividend() }))
    await fireEvent.input(screen.getByTestId('dividend-symbol'), { target: { value: '2330' } })
    await fireEvent.input(screen.getByTestId('dividend-ex'), { target: { value: '2026-12-10' } })
    await fireEvent.input(screen.getByTestId('dividend-pay'), { target: { value: '2026-12-20' } })
    await fireEvent.input(screen.getByTestId('dividend-amount'), { target: { value: '1000' } })
    await fireEvent.input(screen.getByTestId('dividend-reason'), { target: { value: '股利通知' } })
    await fireEvent.input(screen.getByTestId('dividend-evidence'), { target: { value: '集保' } })
    await fireEvent.click(screen.getByTestId('save-dividend'))
    await flush()
    expect(submitted()).toMatchObject({
      scope: 'dividend', path: '/dividends',
      body: { symbol: '2330', ex_date: '2026-12-10', expected_pay_date: '2026-12-20', expected_amount: '1000', reason: '股利通知', evidence: '集保' },
    })
    expect(submitted().body).not.toHaveProperty('received')
    expect(screen.getByTestId('ledger-notice').textContent).toContain('已登錄股利 #5')
  })

  it('收到才登錄：送出 received（實收淨額、入帳時間、同時次序），⛔ 不送預計發放日與預估淨額', async () => {
    await mount()
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ dividend: dividend({ status: 'RECEIVED', cash_event: divCash(9) }) }))
    await fireEvent.input(screen.getByTestId('dividend-symbol'), { target: { value: '2330' } })
    await fireEvent.input(screen.getByTestId('dividend-ex'), { target: { value: '2026-12-10' } })
    await fireEvent.click(screen.getByTestId('dividend-received'))
    await fireEvent.input(screen.getByTestId('dividend-received-amount'), { target: { value: '980' } })
    await fireEvent.input(screen.getByTestId('dividend-received-at'), { target: { value: '2026-12-20T10:00:00' } })
    await fireEvent.input(screen.getByTestId('dividend-reason'), { target: { value: '入帳' } })
    await fireEvent.input(screen.getByTestId('dividend-evidence'), { target: { value: '存摺' } })
    await fireEvent.click(screen.getByTestId('save-dividend'))
    await flush()
    const body = submitted().body as Record<string, unknown>
    expect(body.received).toEqual({ amount: '980', effective_at: '2026-12-20T10:00:00+08:00', effective_seq: 0 })
    expect(body).not.toHaveProperty('expected_pay_date')
    expect(body).not.toHaveProperty('expected_amount')
  })

  it('清單：待入帳可確認入帳或撤銷；逾期標示；DIVIDEND_EXISTS 指向既有那一筆', async () => {
    vi.mocked(listDividends).mockResolvedValue([dividend(), dividend({ id: 6, symbol: '2317', overdue: true })])
    await mount()
    const status = screen.getAllByTestId('dividend-status').map((el) => el.textContent)
    expect(status).toEqual(['待入帳', '逾期未入帳'])
    await fireEvent.click(screen.getAllByTestId('open-dividend-receive')[0])
    await fireEvent.input(screen.getByTestId('dividend-receive-amount'), { target: { value: '980' } })
    await fireEvent.input(screen.getByTestId('dividend-receive-at'), { target: { value: '2026-12-20T10:00:00' } })
    await fireEvent.input(screen.getByTestId('dividend-receive-reason'), { target: { value: '入帳' } })
    await fireEvent.input(screen.getByTestId('dividend-receive-evidence'), { target: { value: '存摺' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ dividend: dividend({ status: 'RECEIVED', received_amount: '980', cash_event: divCash(9) }) }))
    await fireEvent.click(screen.getByTestId('dividend-receive'))
    await flush()
    expect(submitted()).toMatchObject({
      scope: 'dividend-receive:5', path: '/dividends/5/receive',
      body: { amount: '980', effective_at: '2026-12-20T10:00:00+08:00', effective_seq: 0, reason: '入帳', evidence: '存摺' },
    })
    await fireEvent.click(screen.getAllByTestId('open-dividend-cancel')[1])
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(409, 'exists', {
      code: 'DIVIDEND_NOT_PENDING', writeOutcome: 'not_written' })))
    await fireEvent.input(screen.getByTestId('dividend-cancel-reason'), { target: { value: '公司取消' } })
    await fireEvent.click(screen.getByTestId('dividend-cancel'))
    await flush()
    expect(submitted(1)).toMatchObject({ scope: 'dividend-cancel:6', path: '/dividends/6/cancel', body: { reason: '公司取消' } })
    expect(screen.getByTestId('ledger-error').textContent).toContain('這筆股利已入帳或已撤銷')
    expect(listDividends).toHaveBeenCalledTimes(3)
  })

  it('已入帳：股利更正送 CORRECTION＋ref_event_id；順序不對時說明原股利的時間與次序；現金明細標出股利與更正', async () => {
    const adj = divCash(11, { event_type: 'CORRECTION', amount: '-20', ref_event_id: 9, dividend_id: null })
    vi.mocked(listDividends).mockResolvedValue([dividend({ status: 'RECEIVED', cash_event: divCash(9), received_amount: '980',
      adjustments: [adj], adjustment_total: '-20', net_income: '960' })])
    vi.mocked(listCashEvents).mockResolvedValue([adj, divCash(9)])
    await mount()
    const labels = screen.getAllByTestId('cash-event-label').map((el) => el.textContent ?? '')
    expect(labels[0]).toContain('股利更正（2330） -20')
    expect(labels[1]).toContain('股利（2330） 980')
    expect(screen.getByTestId('dividend-row').textContent).toContain('收益 960')
    await fireEvent.click(screen.getByTestId('open-dividend-adjust'))
    await fireEvent.input(screen.getByTestId('dividend-adjust-amount'), { target: { value: '-15' } })
    await fireEvent.input(screen.getByTestId('dividend-adjust-at'), { target: { value: '2026-12-19T10:00:00' } })
    await fireEvent.input(screen.getByTestId('dividend-adjust-reason'), { target: { value: '健保費' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(400, 'order', {
      code: 'INVALID', writeOutcome: 'not_written',
      details: { rule: 'DIVIDEND_CORRECTION_ORDER', dividend_cash_event_id: 9, dividend_effective_at: '2026-12-20T02:00:00Z', dividend_effective_seq: 1 },
    })))
    await fireEvent.click(screen.getByTestId('dividend-adjust'))
    await flush()
    expect(submitted()).toMatchObject({
      scope: 'dividend-adjust:5', path: '/cash/events',
      body: { event_type: 'CORRECTION', amount: '-15', effective_at: '2026-12-19T10:00:00+08:00', ref_event_id: 9, reason: '健保費' },
    })
    expect(screen.getByTestId('ledger-error').textContent).toContain('股利更正要排在原股利（2026-12-20 10:00:00、次序 1）之後')
  })

  it('撤銷成交造成超賣：指出那筆賣出；成功時帶 later_adjustments 的提醒', async () => {
    vi.mocked(listSettlements).mockResolvedValue([settlement(7, { version: 4 })])
    await mount()
    await fireEvent.click(screen.getByTestId('open-cancel'))
    await fireEvent.input(screen.getByTestId('cancel-reason'), { target: { value: '錯登' } })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(rejected(new ApiError(422, 'oversell', {
      code: 'CANCEL_CAUSES_OVERSELL', writeOutcome: 'not_written',
      details: { symbol: '2330', sell_event_id: 12, sell_occurred_at: '2026-12-06T01:00:00Z', sell_shares: '10', available_shares: '0', settlement_id: 8 },
    })))
    await fireEvent.click(screen.getByTestId('cancel-trade'))
    await flush()
    expect(screen.getByTestId('ledger-error').textContent).toBe(
      '撤銷後，2026-12-06 09:00:00 那筆 2330 賣出 10 股（成交 #12、待交割 #8）會超賣（當時只剩 0 股），這筆撤銷沒有執行')
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce(ok({ cancel_event_id: 9,
      later_adjustments: [{ event_id: 30, occurred_at: '2026-12-10T05:30:00Z' }] }))
    await fireEvent.click(screen.getByTestId('cancel-trade'))
    await flush()
    expect(screen.getByTestId('ledger-notice').textContent).toContain('2026-12-10 13:30:00（#30） 有 ADJUSTMENT')
  })

  // 7.4 實作審查第 1 輪 P2：回應遺失後用原內容重送成功，提醒也要出現
  it('撤銷的回應遺失 → 用原內容重送成功，later_adjustments 的提醒照樣顯示', async () => {
    vi.mocked(listSettlements).mockResolvedValue([settlement(7, { version: 4 })])
    await mount()
    await fireEvent.click(screen.getByTestId('open-cancel'))
    await fireEvent.input(screen.getByTestId('cancel-reason'), { target: { value: '錯登' } })
    const cancelOp = op({ key: 'kc', scope: 'cancel:107', label: '撤銷 2330 買 10 @ 100', path: '/trades/107/cancel' })
    vi.mocked(ledgerOps.submit).mockResolvedValueOnce({ kind: 'unconfirmed', reason: 'network', error: new TypeError('Failed to fetch'), op: cancelOp })
    await fireEvent.click(screen.getByTestId('cancel-trade'))
    await flush()
    expect(screen.getByTestId('ledger-error').textContent).toContain('撤銷 2330 買 10 @ 100')
    expect(screen.queryByTestId('ledger-notice')).toBeNull()
    vi.mocked(ledgerOps.list).mockReturnValue([cancelOp])
    opsChanged.update((n) => n + 1)
    await flush()
    vi.mocked(ledgerOps.resend).mockResolvedValueOnce(ok({ cancel_event_id: 9,
      later_adjustments: [{ event_id: 30, occurred_at: '2026-12-10T05:30:00Z' }] }, true))
    await fireEvent.click(screen.getByTestId('resend-op'))
    await flush()
    expect(ledgerOps.resend).toHaveBeenCalledWith('kc', 1)
    expect(screen.getByTestId('ledger-notice').textContent).toBe(
      '「撤銷 2330 買 10 @ 100」已寫入；這個標的在 2026-12-10 13:30:00（#30） 有 ADJUSTMENT，重放後股數仍是它的目標值，請確認是否要重做（沿用原紀錄）')
  })

  it('持股頁留下的未確認成交在帳務頁重送：回應帶 later_adjustments 時提醒；沒有時照原訊息', async () => {
    const tradeOp = op({ key: 'kt', scope: 'trade:2330', label: '買進 2330 10 股', path: '/positions/2330/transactions' })
    vi.mocked(ledgerOps.list).mockReturnValue([tradeOp])
    await mount()
    vi.mocked(ledgerOps.resend).mockResolvedValueOnce(ok({ event: {}, settlement: null,
      later_adjustments: [{ event_id: 31, occurred_at: '2026-12-10T05:30:00Z' }] }))
    await fireEvent.click(screen.getByTestId('resend-op'))
    await flush()
    expect(screen.getByTestId('ledger-notice').textContent).toBe(
      '「買進 2330 10 股」已寫入；這個標的在 2026-12-10 13:30:00（#31） 有 ADJUSTMENT，重放後股數仍是它的目標值，請確認是否要重做')
    vi.mocked(ledgerOps.resend).mockResolvedValueOnce(ok({ event: {}, settlement: null, later_adjustments: [] }))
    await fireEvent.click(screen.getByTestId('resend-op'))
    await flush()
    expect(screen.getByTestId('ledger-notice').textContent).toBe('「買進 2330 10 股」已寫入')
  })

  it('淨值卡：應收股利、含息價未另計、股利缺口', async () => {
    vi.mocked(getValuation).mockResolvedValue(valuation({
      dividend_receivable: '300', complete: false, nav: null, known_total: '9990', excluded: ['dividend:4'],
      dividends: [
        { dividend_id: 5, symbol: '2317', ex_date: '2026-12-09', expected_pay_date: '2026-12-20', amount: '300', received: false,
          cash_effective_at: null, overdue: false, included: true, in_price: false },
        { dividend_id: 6, symbol: '2330', ex_date: '2026-12-10', expected_pay_date: '2026-12-20', amount: '50', received: false,
          cash_effective_at: null, overdue: false, included: false, in_price: true },
      ],
      gaps: [{ code: 'DIVIDEND_RECEIVED_BEFORE_EX_PRICE', symbol: '2330', dividend_id: 4, ex_date: '2026-12-09', price_date: '2026-12-08' }],
    }))
    await mount()
    expect(screen.getByTestId('valuation-dividend-receivable').textContent).toBe('300')
    const rows = screen.getAllByTestId('valuation-dividend')
    expect(rows.map((r) => r.getAttribute('data-included'))).toEqual(['true', 'false'])
    expect(rows[1].textContent).toContain('仍用含息價，股利已在市值裡、未另計應收')
    expect(screen.getByTestId('valuation-gaps').textContent).toContain('不含 股利 #4（已在含息價裡）')
    expect(screen.getByTestId('valuation-gap').getAttribute('data-code')).toBe('DIVIDEND_RECEIVED_BEFORE_EX_PRICE')
  })
})
