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
  getCashAccount, listCashEvents, listOpeningCandidates, listSettlementGaps, listSettlements,
  type CashAccount, type SettlementTrade, type TradeSettlement,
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
