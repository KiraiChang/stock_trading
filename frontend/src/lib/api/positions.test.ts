import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiFetch } from './client'
import { ledgerOps } from '../ledgerOps'
import {
  addPositionTransaction,
  getPosition,
  listPositionTransactions,
  listPositions,
} from './positions'

vi.mock('./client', () => ({
  apiFetch: vi.fn(),
}))
vi.mock('../ledgerOps', () => ({
  ledgerOps: { submit: vi.fn(async () => ({ kind: 'unsupported' })) },
}))

beforeEach(() => {
  vi.mocked(apiFetch).mockReset()
})

describe('positions api portfolio scope', () => {
  it('reads positions with portfolio_id query', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ positions: [] })

    await listPositions(7)
    await getPosition('2330', 7)
    await listPositionTransactions('2330', 7)

    expect(apiFetch).toHaveBeenNthCalledWith(1, '/positions?portfolio_id=7')
    expect(apiFetch).toHaveBeenNthCalledWith(2, '/positions/2330?portfolio_id=7')
    expect(apiFetch).toHaveBeenNthCalledWith(3, '/positions/2330/transactions?portfolio_id=7')
  })

  it('成交寫入經過 ledgerOps（T-098 7.2）：portfolio 與範圍分開、body 帶成交時間', async () => {
    await addPositionTransaction('2330', {
      portfolio_id: 7,
      event_type: 'BUY',
      shares: '100',
      price: '10',
      occurred_at: '2026-12-07T09:00:00+08:00',
      expected_version: 0,
    })

    expect(apiFetch).not.toHaveBeenCalled()
    expect(ledgerOps.submit).toHaveBeenCalledWith({
      portfolioID: 7, scope: 'trade:2330', path: '/positions/2330/transactions', label: '買進 2330 100 @ 10',
      body: { event_type: 'BUY', shares: '100', price: '10', occurred_at: '2026-12-07T09:00:00+08:00', expected_version: 0 },
    })
  })
})
