import { describe, expect, it, vi } from 'vitest'

vi.mock('./stores/auth', () => ({ getToken: vi.fn(() => ''), authLogout: vi.fn() }))

import { ApiError } from './api/client'
import { createLedgerOps, doneKey, LEDGER_DONE_PREFIX, LEDGER_OP_PREFIX, type LedgerOpsDeps } from './ledgerOps'

// T-098 7.2：凍結操作與重送規則（計畫書「前端的重送規則」與驗證策略的前端案例）。
// 兩個 createLedgerOps 共用同一份 storage 與鎖，模擬同一個瀏覽器的兩個分頁。

class MemoryStorage implements Storage {
  map = new Map<string, string>()
  failWrites = false
  // failWritesMatching：只讓符合的鍵寫不進去（模擬完成記號寫入失敗）
  failWritesMatching: ((k: string) => boolean) | null = null
  // failRemovesMatching：只讓符合的鍵刪不掉（模擬 removeItem 失敗）
  failRemovesMatching: ((k: string) => boolean) | null = null
  get length() { return this.map.size }
  clear() { this.map.clear() }
  getItem(k: string) { return this.map.has(k) ? this.map.get(k)! : null }
  key(i: number) { return [...this.map.keys()][i] ?? null }
  removeItem(k: string) {
    if (this.failRemovesMatching?.(k)) throw new DOMException('denied', 'SecurityError')
    this.map.delete(k)
  }
  setItem(k: string, v: string) {
    if (this.failWrites || this.failWritesMatching?.(k)) throw new DOMException('quota', 'QuotaExceededError')
    this.map.set(k, v)
  }
}

// 獨占鎖：同名的請求依序排隊（Web Locks 的行為）
function fakeLocks() {
  const tails = new Map<string, Promise<unknown>>()
  return {
    request<T>(name: string, cb: () => Promise<T>): Promise<T> {
      const prev = tails.get(name) ?? Promise.resolve()
      const run = prev.then(cb, cb)
      tails.set(name, run.catch(() => undefined))
      return run
    },
  }
}

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

const tick = () => new Promise((r) => setTimeout(r, 0))

const opCount = (storage: Storage) => {
  let n = 0
  for (let i = 0; i < storage.length; i++) if (storage.key(i)?.startsWith(LEDGER_OP_PREFIX)) n++
  return n
}

function browser(opts: { locks?: boolean; uuid?: boolean; timeoutMs?: number; now?: () => Date } = {}) {
  const storage = new MemoryStorage()
  const locks = fakeLocks()
  let n = 0
  const send = vi.fn<(path: string, body: string, signal: AbortSignal) => Promise<unknown>>()
  const tab = () => createLedgerOps({
    storage: () => storage,
    locks: () => (opts.locks === false ? null : locks),
    randomUUID: () => (opts.uuid === false ? null : () => `key-${++n}`),
    now: opts.now ?? (() => new Date('2026-12-07T01:02:03.456Z')),
    send,
    timeoutMs: opts.timeoutMs ?? 30_000,
  } satisfies LedgerOpsDeps)
  return { storage, send, tab, keysMade: () => n }
}

const deposit = { portfolioID: 1, scope: 'cash-event', label: '入金 100', path: '/cash/events', body: { event_type: 'DEPOSIT', amount: '100' } }
const trade = { portfolioID: 1, scope: 'trade:2330', label: '買進 2330', path: '/positions/2330/transactions', body: { event_type: 'BUY', shares: '1' } }

const notWritten = (code: string, status = 422) => new ApiError(status, code, { code, writeOutcome: 'not_written' })
const sentBody = (send: ReturnType<typeof browser>['send'], i: number) => JSON.parse(send.mock.calls[i][1])

describe('ledgerOps 結束與保留', () => {
  it('2xx 結束這筆、標示重送；body 帶鍵與 operation_created_at（UTC 到秒）', async () => {
    const b = browser()
    b.send.mockResolvedValueOnce({ replayed: false })
    const out = await b.tab().submit(deposit)
    expect(out.kind).toBe('ok')
    expect(sentBody(b.send, 0)).toEqual({
      event_type: 'DEPOSIT', amount: '100', portfolio_id: 1, idempotency_key: 'key-1', operation_created_at: '2026-12-07T01:02:03Z',
    })
    expect(opCount(b.storage)).toBe(0)
  })

  it('not_written 結束這筆；下一次送出即使內容相同也用新鍵', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(notWritten('CASH_INSUFFICIENT')).mockResolvedValueOnce({ replayed: false })
    const tab = b.tab()
    expect((await tab.submit(deposit)).kind).toBe('rejected')
    expect(opCount(b.storage)).toBe(0)
    expect((await tab.submit(deposit)).kind).toBe('ok')
    expect(sentBody(b.send, 0).idempotency_key).toBe('key-1')
    expect(sentBody(b.send, 1).idempotency_key).toBe('key-2')
  })

  it('OPERATION_EXPIRED 與時鐘超前的 INVALID 帶 not_written → 結束', async () => {
    for (const err of [notWritten('OPERATION_EXPIRED', 409), notWritten('INVALID', 400)]) {
      const b = browser()
      b.send.mockRejectedValueOnce(err)
      expect((await b.tab().submit(deposit)).kind).toBe('rejected')
      expect(opCount(b.storage)).toBe(0)
    }
  })

  it.each([
    ['401', new ApiError(401, 'Unauthorized'), 'auth'],
    ['403', new ApiError(403, 'forbidden'), 'forbidden'],
    ['IDEMPOTENCY_CONFLICT', new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }), 'conflict'],
    ['LEDGER_BUSY', new ApiError(503, 'busy', { code: 'LEDGER_BUSY' }), 'busy'],
    ['5xx', new ApiError(500, 'internal server error'), 'server'],
    ['連線失敗', new TypeError('Failed to fetch'), 'network'],
    ['沒有標示的 4xx（路由 404）', new ApiError(404, 'not found'), 'other'],
    ['有 code 沒有標示的 409', new ApiError(409, 'x', { code: 'VERSION_CONFLICT' }), 'other'],
  ])('%s → 保持未確認、保留原鍵；重送的內容逐位元組相同', async (_name, err, reason) => {
    const b = browser()
    b.send.mockRejectedValueOnce(err).mockResolvedValueOnce({ replayed: true })
    const tab = b.tab()
    const first = await tab.submit(deposit)
    expect(first).toMatchObject({ kind: 'unconfirmed', reason })
    expect(tab.list(1)).toHaveLength(1)
    // 範圍鎖定：同範圍⛔ 不能建立新操作
    expect((await tab.submit({ ...deposit, body: { ...deposit.body, amount: '200' } })).kind).toBe('pending_exists')
    expect(b.send).toHaveBeenCalledTimes(1)
    const again = await tab.resend('key-1', 1)
    expect(again).toMatchObject({ kind: 'ok', replayed: true })
    expect(b.send.mock.calls[1][1]).toBe(b.send.mock.calls[0][1])
    expect(b.keysMade()).toBe(1)
    expect(tab.list(1)).toHaveLength(0)
  })

  it('逾時（30 秒）→ 未確認、保留紀錄、釋放鎖；排隊的寫入接著進行', async () => {
    vi.useFakeTimers()
    try {
      const b = browser()
      b.send.mockImplementationOnce(() => new Promise(() => {})).mockResolvedValueOnce({ replayed: false })
      const tab = b.tab()
      const hanging = tab.submit(deposit)
      const queued = b.tab().submit(trade)
      await vi.advanceTimersByTimeAsync(29_999)
      expect(b.send).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1)
      expect(await hanging).toMatchObject({ kind: 'unconfirmed', reason: 'timeout' })
      expect(await queued).toMatchObject({ kind: 'ok' })
      expect(b.send.mock.calls[0][2].aborted).toBe(true)
      expect(tab.list(1).map((op) => op.scope)).toEqual(['cash-event'])
    } finally {
      vi.useRealTimers()
    }
  })

  it('localStorage 寫不進去 → ⛔ 不送出', async () => {
    const b = browser()
    b.storage.failWrites = true
    expect((await b.tab().submit(deposit)).kind).toBe('storage_failed')
    expect(b.send).not.toHaveBeenCalled()
  })

  it('沒有 Web Locks 或 randomUUID → 停用寫入、⛔ 不送出', async () => {
    for (const opt of [{ locks: false }, { uuid: false }]) {
      const b = browser(opt)
      const tab = b.tab()
      expect(tab.supported()).toBe(false)
      expect((await tab.submit(deposit)).kind).toBe('unsupported')
      expect(b.send).not.toHaveBeenCalled()
    }
  })

  it('IDEMPOTENCY_CONFLICT 只有明確捨棄才刪', async () => {
    const b = browser()
    b.send.mockRejectedValue(new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }))
    const tab = b.tab()
    await tab.submit(deposit)
    await tab.resend('key-1', 1)
    expect(tab.list(1)).toHaveLength(1)
    expect(await tab.discard('key-1', 1)).toBe(true)
    expect(tab.list(1)).toHaveLength(0)
  })
})

describe('ledgerOps 回應遺失與重新整理', () => {
  it('伺服器已提交、回應遺失 → 鎖定；重送拿到原紀錄後才能做新操作', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new TypeError('network')).mockResolvedValueOnce({ replayed: true }).mockResolvedValueOnce({ replayed: false })
    const tab = b.tab()
    expect((await tab.submit(trade)).kind).toBe('unconfirmed')
    // 使用者想改內容：⛔ 不能建立新操作
    expect((await tab.submit({ ...trade, body: { ...trade.body, note: '改了' } })).kind).toBe('pending_exists')
    expect(await tab.resend('key-1', 1)).toMatchObject({ kind: 'ok', replayed: true })
    expect((await tab.submit({ ...trade, body: { ...trade.body, note: '改了' } })).kind).toBe('ok')
    expect(sentBody(b.send, 2).idempotency_key).toBe('key-2')
  })

  it('請求尚未回應時重新整理 → 新頁面看到同一筆、用原鍵重送', async () => {
    const b = browser()
    b.send.mockImplementationOnce(() => new Promise(() => {}))
    void b.tab().submit(deposit) // 舊頁面的請求一直沒有回應
    await tick()
    const reloaded = createLedgerOps({
      storage: () => b.storage, locks: () => fakeLocks(), randomUUID: () => () => 'fresh',
      now: () => new Date(), send: b.send, timeoutMs: 30_000,
    })
    const pending = reloaded.list(1)
    expect(pending.map((op) => op.key)).toEqual(['key-1'])
    b.send.mockResolvedValueOnce({ replayed: true })
    expect(await reloaded.resend('key-1', 1)).toMatchObject({ kind: 'ok', replayed: true })
    expect(b.send.mock.calls[1][1]).toBe(b.send.mock.calls[0][1])
  })

  it('重送收到 401 → 仍鎖定、鍵⛔ 不變；重新登入後重送拿到原紀錄', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new TypeError('network'))
      .mockRejectedValueOnce(new ApiError(401, 'Unauthorized'))
      .mockRejectedValueOnce(new ApiError(403, 'forbidden'))
      .mockResolvedValueOnce({ replayed: true })
    const tab = b.tab()
    await tab.submit(deposit)
    expect(await tab.resend('key-1', 1)).toMatchObject({ kind: 'unconfirmed', reason: 'auth' })
    expect(await tab.resend('key-1', 1)).toMatchObject({ kind: 'unconfirmed', reason: 'forbidden' })
    expect(await tab.resend('key-1', 1)).toMatchObject({ kind: 'ok', replayed: true })
    const bodies = b.send.mock.calls.map((c) => c[1])
    expect(new Set(bodies).size).toBe(1)
  })
})

describe('ledgerOps 跨分頁', () => {
  it('兩頁同時首次送出：只有一頁建立操作、另一頁看到那一筆；⛔ 沒有第二把鍵', async () => {
    const b = browser()
    const first = deferred<unknown>()
    b.send.mockImplementationOnce(() => first.promise)
    const a = b.tab().submit(deposit)
    const c = b.tab().submit({ ...deposit, body: { ...deposit.body, amount: '999' } })
    await tick()
    first.reject(new TypeError('network'))
    expect((await a).kind).toBe('unconfirmed')
    const second = await c
    expect(second).toMatchObject({ kind: 'pending_exists', op: { key: 'key-1' } })
    expect(b.keysMade()).toBe(1)
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  it('兩頁同時重送同一筆：只送一次，另一頁重讀後取消', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new TypeError('network'))
    await b.tab().submit(deposit)
    const slow = deferred<unknown>()
    b.send.mockImplementationOnce(() => slow.promise)
    const a = b.tab().resend('key-1', 1)
    const c = b.tab().resend('key-1', 1)
    await tick()
    slow.resolve({ replayed: true })
    expect(await a).toMatchObject({ kind: 'ok' })
    expect(await c).toEqual({ kind: 'gone' })
    expect(b.send).toHaveBeenCalledTimes(2)
  })

  it.each([['B 先、入金後'], ['入金先、B 後']])('A 被拒絕、B 已排隊、其間補入金（%s）：B 取消、出金⛔ 沒有發生，排隊的入金要重新確認', async (order) => {
    const b = browser()
    const withdrawal = { ...deposit, scope: 'cash-event', body: { event_type: 'WITHDRAWAL', amount: '500' } }
    b.send.mockRejectedValueOnce(new TypeError('network'))
    await b.tab().submit(withdrawal) // 兩頁都看得到的未確認出金 key-1
    const gate = deferred<unknown>()
    b.send.mockImplementationOnce(() => gate.promise) // A 的重送
    const tabA = b.tab()
    const tabB = b.tab()
    const a = tabA.resend('key-1', 1)
    const depositScope = deposit // 同一張入出金表單：A 結束後才拿得到鎖、看不到未確認的出金
    const [first, second] = order === 'B 先、入金後'
      ? [() => tabB.resend('key-1', 1), () => tabB.submit(depositScope)]
      : [() => tabB.submit(depositScope), () => tabB.resend('key-1', 1)]
    const p1 = first()
    const p2 = second()
    await tick()
    b.send.mockResolvedValue({ replayed: false }) // 之後的入金
    gate.reject(notWritten('CASH_INSUFFICIENT'))
    expect((await a).kind).toBe('rejected')
    const results = await Promise.all([p1, p2])
    const bResend = order === 'B 先、入金後' ? results[0] : results[1]
    const dep = order === 'B 先、入金後' ? results[1] : results[0]
    expect(bResend).toEqual({ kind: 'gone' })
    // 實作審查第 1 輪 P2：入金在等鎖期間同範圍結束了一筆 → ⛔ 不送出，使用者再按一次才建立
    expect(dep).toEqual({ kind: 'superseded' })
    expect((await tabB.submit(depositScope)).kind).toBe('ok')
    const sentTypes = b.send.mock.calls.map((c) => JSON.parse(c[1]).event_type)
    expect(sentTypes).toEqual(['WITHDRAWAL', 'WITHDRAWAL', 'DEPOSIT'])
  })

  it('兩筆獨立操作各自保存；完成一筆後另一筆仍可重送', async () => {
    const b = browser()
    b.send.mockRejectedValue(new TypeError('network'))
    const tab = b.tab()
    await tab.submit(deposit)
    await tab.submit(trade)
    expect(tab.list(1).map((op) => op.scope)).toEqual(['cash-event', 'trade:2330'])
    b.send.mockResolvedValueOnce({ replayed: true })
    await tab.resend('key-1', 1)
    expect(tab.list(1).map((op) => op.key)).toEqual(['key-2'])
    expect(b.storage.getItem(LEDGER_OP_PREFIX + 'key-2')).not.toBeNull()
  })

  // 實作審查第 1 輪 P2：A 成功刪掉紀錄後，B 排隊中的首次送出⛔ 不能拿新鍵再送一次（入金不帶預期版本）
  it('兩頁同時首次送出、A 成功：B 排隊的舊送出取消、⛔ 沒有第二把鍵；B 再按一次才建立新操作', async () => {
    const b = browser()
    const first = deferred<unknown>()
    b.send.mockImplementationOnce(() => first.promise)
    const tabB = b.tab()
    const a = b.tab().submit(deposit)
    const c = tabB.submit(deposit)
    await tick()
    first.resolve({ replayed: false })
    expect((await a).kind).toBe('ok')
    expect(await c).toEqual({ kind: 'superseded' })
    expect(b.keysMade()).toBe(1)
    expect(b.send).toHaveBeenCalledTimes(1)
    b.send.mockResolvedValueOnce({ replayed: false })
    expect((await tabB.submit(deposit)).kind).toBe('ok')
    expect(sentBody(b.send, 1).idempotency_key).toBe('key-2')
  })

  it('A 確定未寫入（not_written）時，B 排隊的送出同樣取消', async () => {
    const b = browser()
    const first = deferred<unknown>()
    b.send.mockImplementationOnce(() => first.promise)
    const a = b.tab().submit(deposit)
    const c = b.tab().submit(deposit)
    await tick()
    first.reject(notWritten('CASH_INSUFFICIENT'))
    expect((await a).kind).toBe('rejected')
    expect(await c).toEqual({ kind: 'superseded' })
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  it('不同範圍不受影響：A 的入金成功後，排隊的成交照常送出', async () => {
    const b = browser()
    const first = deferred<unknown>()
    b.send.mockImplementationOnce(() => first.promise).mockResolvedValueOnce({ replayed: false })
    const a = b.tab().submit(deposit)
    const c = b.tab().submit(trade)
    await tick()
    first.resolve({ replayed: false })
    expect((await a).kind).toBe('ok')
    expect((await c).kind).toBe('ok')
    expect(b.send).toHaveBeenCalledTimes(2)
  })

  it('使用者捨棄也算結束：排隊的送出取消', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }))
    const tabA = b.tab()
    await tabA.submit(deposit)
    const d = tabA.discard('key-1', 1)
    const c = b.tab().submit(deposit)
    await d
    expect(await c).toEqual({ kind: 'superseded' })
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  it('完成記號寫不進去 → 保留紀錄（⛔ 不刪）；排隊的送出看到未確認的那一筆、⛔ 不送出', async () => {
    const b = browser()
    b.storage.failWritesMatching = (k) => k.startsWith(LEDGER_DONE_PREFIX)
    const first = deferred<unknown>()
    b.send.mockImplementationOnce(() => first.promise)
    const a = b.tab().submit(deposit)
    const c = b.tab().submit(deposit)
    await tick()
    first.resolve({ replayed: false })
    expect((await a).kind).toBe('ok')
    expect(await c).toMatchObject({ kind: 'pending_exists', op: { key: 'key-1' } })
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  // 複審 P3：捨棄時記號寫不進去，跟成功與確定未寫入一樣保留紀錄；排隊的送出⛔ 不能拿新鍵送出
  it('捨棄時完成記號寫不進去 → 回 false、保留紀錄；排隊的送出看到未確認的那一筆、⛔ 不送出', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }))
    const tabA = b.tab()
    await tabA.submit(deposit)
    b.storage.failWritesMatching = (k) => k.startsWith(LEDGER_DONE_PREFIX)
    const d = tabA.discard('key-1', 1)
    const c = b.tab().submit(deposit)
    expect(await d).toBe(false)
    expect(await c).toMatchObject({ kind: 'pending_exists', op: { key: 'key-1' } })
    expect(tabA.list(1).map((op) => op.key)).toEqual(['key-1'])
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  // 複審（v0.22）的提示問題：記號換了、紀錄卻刪不掉 → 捨棄回 false，畫面照實說沒有捨棄
  it('捨棄時記號寫入成功、紀錄刪不掉 → 回 false、紀錄仍在；排隊的送出取消', async () => {
    const b = browser()
    b.send.mockRejectedValueOnce(new ApiError(409, 'conflict', { code: 'IDEMPOTENCY_CONFLICT' }))
    const tabA = b.tab()
    await tabA.submit(deposit)
    b.storage.failRemovesMatching = (k) => k.startsWith(LEDGER_OP_PREFIX)
    const d = tabA.discard('key-1', 1)
    const c = b.tab().submit(deposit)
    expect(await d).toBe(false)
    expect(await c).toMatchObject({ kind: 'pending_exists', op: { key: 'key-1' } })
    expect(tabA.list(1).map((op) => op.key)).toEqual(['key-1'])
    expect(b.send).toHaveBeenCalledTimes(1)
  })

  it('完成記號超過 24 小時就清掉，新的保留', async () => {
    let now = new Date('2026-12-07T01:00:00Z')
    const b = browser({ now: () => now })
    b.send.mockResolvedValue({ replayed: false })
    const tab = b.tab()
    await tab.submit(deposit)
    expect(b.storage.getItem(doneKey(1, 'cash-event'))).not.toBeNull()
    now = new Date('2026-12-08T02:00:00Z')
    await tab.submit(trade)
    expect(b.storage.getItem(doneKey(1, 'cash-event'))).toBeNull()
    expect(b.storage.getItem(doneKey(1, 'trade:2330'))).not.toBeNull()
  })
})
