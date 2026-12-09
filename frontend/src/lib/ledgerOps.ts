import { writable } from 'svelte/store'
import { apiFetch, ApiError } from './api/client'
import { nowRFC3339 } from './utils/ledgerTime'

// T-098 7.2：帳務寫入的凍結操作與重送（規格見 docs/plans/t098-portfolio-cash-ledger.md「前端的重送規則」）。
//
// * 一筆操作一把鍵：建立時用 crypto.randomUUID() 產生一次，重送⛔ 不重新產生。
// * 逐筆保存：凍結的完整請求（body 的原始位元組，含 operation_created_at）以鍵為索引各存一筆在 localStorage，
//   先存後送；寫不進去就⛔ 不送出。
// * 跨分頁寫入鎖：每個 portfolio 一把 Web Locks 獨占鎖，從存入（或重讀）持有到回應處理完；
//   新操作先看範圍裡有沒有未確認的操作，有就⛔ 不建立；重送先重讀紀錄，已不在就取消。
// * 只有 2xx 或帶 write_outcome=not_written 的錯誤會結束一筆；其他（401、403、IDEMPOTENCY_CONFLICT、
//   LEDGER_BUSY、5xx、連線失敗、逾時、沒有標示的 4xx）一律保持未確認、保留原鍵。
// * 每個請求 30 秒逾時：中止、當成未確認、保留紀錄，再釋放鎖。

export const LEDGER_OP_PREFIX = 'trading_ledger_op:'
export const LEDGER_REQUEST_TIMEOUT_MS = 30_000
export const UNSUPPORTED_MESSAGE = '這個環境無法安全地防止重複送出，請改用 HTTPS'

export interface FrozenOp {
  key: string
  portfolioID: number
  // 範圍：表單種類＋對象，例如 cash-event、open-account、trade:2330、confirm:12、cancel:34
  scope: string
  label: string
  path: string
  body: string
  createdAt: string
}

export type UnconfirmedReason = 'conflict' | 'busy' | 'auth' | 'forbidden' | 'timeout' | 'network' | 'server' | 'other'

export type LedgerOutcome<T> =
  | { kind: 'ok'; data: T; replayed: boolean; op: FrozenOp }
  | { kind: 'rejected'; error: ApiError; op: FrozenOp }
  | { kind: 'unconfirmed'; reason: UnconfirmedReason; error: unknown; op: FrozenOp }
  | { kind: 'pending_exists'; op: FrozenOp }
  | { kind: 'gone' }
  | { kind: 'storage_failed'; error: unknown }
  | { kind: 'unsupported' }

interface LockManagerLike {
  request<T>(name: string, cb: () => Promise<T>): Promise<T>
}

export interface LedgerOpsDeps {
  storage: () => Storage
  locks: () => LockManagerLike | null
  randomUUID: () => (() => string) | null
  now: () => Date
  send: (path: string, body: string, signal: AbortSignal) => Promise<unknown>
  timeoutMs: number
}

export const defaultDeps: LedgerOpsDeps = {
  storage: () => localStorage,
  locks: () => {
    const l = (globalThis.navigator as Navigator | undefined)?.locks
    // Web Locks 的 request 回傳 callback 的結果（callback 回 Promise 時等它完成）
    return l ? { request: <T>(name: string, cb: () => Promise<T>) => l.request(name, { mode: 'exclusive' }, cb) as Promise<T> } : null
  },
  randomUUID: () => {
    const c = globalThis.crypto as Crypto | undefined
    return c && typeof c.randomUUID === 'function' ? () => c.randomUUID() : null
  },
  now: () => new Date(),
  send: (path, body, signal) => apiFetch(path, { method: 'POST', body, signal }),
  timeoutMs: LEDGER_REQUEST_TIMEOUT_MS,
}

// opsChanged：本頁或別的分頁改了凍結紀錄就遞增，畫面據此重讀（只同步畫面、⛔ 不用來防競爭）。
export const opsChanged = writable(0)
const bump = () => opsChanged.update((n) => n + 1)
if (typeof window !== 'undefined') {
  window.addEventListener('storage', (e) => {
    if (e.key === null || e.key.startsWith(LEDGER_OP_PREFIX)) bump()
  })
}

export const lockName = (portfolioID: number) => `trading-ledger-write:${portfolioID}`

function classify(err: unknown): UnconfirmedReason {
  if (err instanceof ApiError) {
    if (err.code === 'IDEMPOTENCY_CONFLICT') return 'conflict'
    if (err.code === 'LEDGER_BUSY') return 'busy'
    if (err.status === 401) return 'auth'
    if (err.status === 403) return 'forbidden'
    if (err.status >= 500) return 'server'
    return 'other'
  }
  if (err instanceof TimeoutError) return 'timeout'
  return 'network'
}

class TimeoutError extends Error {
  constructor() {
    super('request timed out')
    this.name = 'TimeoutError'
  }
}

export function createLedgerOps(deps: LedgerOpsDeps = defaultDeps) {
  function supported(): boolean {
    return deps.locks() !== null && deps.randomUUID() !== null
  }

  function read(key: string): FrozenOp | null {
    try {
      const raw = deps.storage().getItem(LEDGER_OP_PREFIX + key)
      if (!raw) return null
      const op = JSON.parse(raw) as FrozenOp
      return op && op.key === key ? op : null
    } catch {
      return null
    }
  }

  function list(portfolioID?: number): FrozenOp[] {
    const out: FrozenOp[] = []
    let storage: Storage
    try {
      storage = deps.storage()
    } catch {
      return out
    }
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i)
      if (!k || !k.startsWith(LEDGER_OP_PREFIX)) continue
      const op = read(k.slice(LEDGER_OP_PREFIX.length))
      if (op && (portfolioID === undefined || op.portfolioID === portfolioID)) out.push(op)
    }
    return out.sort((a, b) => a.createdAt.localeCompare(b.createdAt))
  }

  function findScope(portfolioID: number, scope: string): FrozenOp | null {
    return list(portfolioID).find((op) => op.scope === scope) ?? null
  }

  function remove(key: string) {
    try {
      deps.storage().removeItem(LEDGER_OP_PREFIX + key)
    } catch {
      // 刪不掉時下次載入仍是未確認，用原鍵重送會拿到原結果
    }
    bump()
  }

  async function sendWithTimeout(op: FrozenOp): Promise<unknown> {
    const ctrl = new AbortController()
    let timer: ReturnType<typeof setTimeout> | undefined
    const timeout = new Promise<never>((_, reject) => {
      timer = setTimeout(() => {
        ctrl.abort()
        reject(new TimeoutError())
      }, deps.timeoutMs)
    })
    try {
      return await Promise.race([deps.send(op.path, op.body, ctrl.signal), timeout])
    } finally {
      clearTimeout(timer)
    }
  }

  async function settle<T>(op: FrozenOp): Promise<LedgerOutcome<T>> {
    try {
      const data = (await sendWithTimeout(op)) as T
      remove(op.key)
      const replayed = !!(data && typeof data === 'object' && (data as { replayed?: unknown }).replayed === true)
      return { kind: 'ok', data, replayed, op }
    } catch (error) {
      if (error instanceof ApiError && error.writeOutcome === 'not_written') {
        remove(op.key)
        return { kind: 'rejected', error, op }
      }
      return { kind: 'unconfirmed', reason: classify(error), error, op }
    }
  }

  // submit：建立一筆新操作（範圍裡已有未確認的就⛔ 不建立，回那一筆）。
  async function submit<T>(input: {
    portfolioID: number
    scope: string
    label: string
    path: string
    body: Record<string, unknown>
  }): Promise<LedgerOutcome<T>> {
    const locks = deps.locks()
    const uuid = deps.randomUUID()
    if (!locks || !uuid) return { kind: 'unsupported' }
    return locks.request(lockName(input.portfolioID), async () => {
      const existing = findScope(input.portfolioID, input.scope)
      if (existing) return { kind: 'pending_exists', op: existing } as LedgerOutcome<T>
      const key = uuid()
      const createdAt = nowRFC3339(deps.now())
      const body = JSON.stringify({
        ...input.body, portfolio_id: input.portfolioID, idempotency_key: key, operation_created_at: createdAt,
      })
      const op: FrozenOp = {
        key, portfolioID: input.portfolioID, scope: input.scope, label: input.label, path: input.path, body, createdAt,
      }
      try {
        deps.storage().setItem(LEDGER_OP_PREFIX + key, JSON.stringify(op))
      } catch (error) {
        return { kind: 'storage_failed', error } as LedgerOutcome<T>
      }
      bump()
      return settle<T>(op)
    })
  }

  // resend：用原內容與原鍵重送（拿到鎖後先重讀；已不在就取消）。
  async function resend<T>(key: string, portfolioID: number): Promise<LedgerOutcome<T>> {
    const locks = deps.locks()
    if (!locks || !deps.randomUUID()) return { kind: 'unsupported' }
    return locks.request(lockName(portfolioID), async () => {
      const op = read(key)
      if (!op) {
        bump()
        return { kind: 'gone' } as LedgerOutcome<T>
      }
      return settle<T>(op)
    })
  }

  // discard：使用者明確核對完畢後捨棄（IDEMPOTENCY_CONFLICT 等）。也在鎖內做，⛔ 不跟在途的重送交錯。
  async function discard(key: string, portfolioID: number): Promise<void> {
    const locks = deps.locks()
    if (!locks) {
      remove(key)
      return
    }
    await locks.request(lockName(portfolioID), async () => remove(key))
  }

  return { supported, list, read, findScope, submit, resend, discard }
}

export type LedgerOps = ReturnType<typeof createLedgerOps>

export const ledgerOps = createLedgerOps()

// describeOutcome：把結果轉成畫面上的一句話（成功另由呼叫端組）。
export function describeUnconfirmed(reason: UnconfirmedReason, error: unknown): string {
  const msg = error instanceof Error ? error.message : String(error)
  switch (reason) {
    case 'conflict': return `冪等鍵衝突：這把鍵已綁著不同內容，請到帳務頁核對（${msg}）`
    case 'busy': return '帳務忙碌中，結果未確認；請用原內容重送'
    case 'auth': return '登入已過期，結果未確認；重新登入後回到這裡用原內容重送'
    case 'forbidden': return '沒有權限核對這筆請求的結果，請由有寫入權限的人用原內容重送'
    case 'timeout': return '請求逾時，結果未確認；請用原內容重送'
    case 'network': return '連線失敗，結果未確認；請用原內容重送'
    case 'server': return '伺服器錯誤，結果未確認；請用原內容重送'
    default: return `結果未確認（${msg}）；請用原內容重送`
  }
}
