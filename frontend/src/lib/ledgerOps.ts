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
// * 排隊中的送出（實作審查第 1 輪 P2）：每個範圍一個完成記號，一筆結束（成功、確定未寫入、使用者捨棄）就在鎖內
//   換新值，先換記號再刪紀錄；記號寫不進去就保留紀錄（重送拿原結果）。新操作在等鎖之前先記下記號，拿到鎖後
//   記號變了，就回 superseded、⛔ 不產生鍵也不送出，要使用者看過最新資料再按一次。

export const LEDGER_OP_PREFIX = 'trading_ledger_op:'
export const LEDGER_DONE_PREFIX = 'trading_ledger_done:'
// 完成記號保留 24 小時：排隊中被換新的記號一定是新的，清掉舊的⛔ 不影響比對
export const LEDGER_DONE_TTL_MS = 24 * 60 * 60 * 1000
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
  | { kind: 'superseded' }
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
export const doneKey = (portfolioID: number, scope: string) => `${LEDGER_DONE_PREFIX}${portfolioID}:${scope}`
export const SUPERSEDED_MESSAGE = '同一張表單剛在其他分頁或稍早的送出完成了一筆，這次沒有送出；請看過最新資料，確認仍要送出再按一次'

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

  // 回傳是否刪掉了。刪不掉時下次載入仍是未確認，用原鍵重送會拿到原結果。
  function remove(key: string): boolean {
    let ok = true
    try {
      deps.storage().removeItem(LEDGER_OP_PREFIX + key)
    } catch {
      ok = false
    }
    bump()
    return ok
  }

  // 讀範圍的完成記號；沒有記號是 ''。讀不到儲存空間時丟出（呼叫端當成 storage_failed）。
  function readDone(portfolioID: number, scope: string): string {
    return deps.storage().getItem(doneKey(portfolioID, scope)) ?? ''
  }

  // finish：一筆結束。先換範圍的完成記號、再刪紀錄；記號寫不進去就保留紀錄（⛔ 不刪），
  // 排隊中的新操作會看到未確認的這筆而⛔ 不送出，重送則拿到原結果。回傳是否已刪除紀錄（記號換了、
  // 紀錄卻刪不掉時也回 false：紀錄仍在清單上，畫面要照實說沒有結束）。
  function finish(op: FrozenOp): boolean {
    const nowMs = deps.now().getTime()
    // 記號只要跟前一個值不同：時間加亂數即可（⛔ 不耗用冪等鍵的 randomUUID）
    const token = `${nowMs}:${Math.random().toString(36).slice(2)}${Math.random().toString(36).slice(2)}`
    try {
      const storage = deps.storage()
      storage.setItem(doneKey(op.portfolioID, op.scope), token)
      pruneDone(storage, op.portfolioID, nowMs)
    } catch {
      return false
    }
    return remove(op.key)
  }

  function pruneDone(storage: Storage, portfolioID: number, nowMs: number) {
    const prefix = `${LEDGER_DONE_PREFIX}${portfolioID}:`
    const stale: string[] = []
    for (let i = 0; i < storage.length; i++) {
      const k = storage.key(i)
      if (!k || !k.startsWith(prefix)) continue
      const at = Number((storage.getItem(k) ?? '').split(':')[0])
      if (!Number.isFinite(at) || nowMs - at > LEDGER_DONE_TTL_MS) stale.push(k)
    }
    for (const k of stale) storage.removeItem(k)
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
      finish(op)
      const replayed = !!(data && typeof data === 'object' && (data as { replayed?: unknown }).replayed === true)
      return { kind: 'ok', data, replayed, op }
    } catch (error) {
      if (error instanceof ApiError && error.writeOutcome === 'not_written') {
        finish(op)
        return { kind: 'rejected', error, op }
      }
      return { kind: 'unconfirmed', reason: classify(error), error, op }
    }
  }

  // submit：建立一筆新操作（範圍裡已有未確認的就⛔ 不建立，回那一筆；等鎖期間範圍有一筆結束了就⛔ 不送出，
  // 回 superseded）。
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
    let doneBefore: string
    try {
      doneBefore = readDone(input.portfolioID, input.scope)
    } catch (error) {
      return { kind: 'storage_failed', error }
    }
    return locks.request(lockName(input.portfolioID), async () => {
      const existing = findScope(input.portfolioID, input.scope)
      if (existing) return { kind: 'pending_exists', op: existing } as LedgerOutcome<T>
      let doneNow: string
      try {
        doneNow = readDone(input.portfolioID, input.scope)
      } catch (error) {
        return { kind: 'storage_failed', error } as LedgerOutcome<T>
      }
      if (doneNow !== doneBefore) return { kind: 'superseded' } as LedgerOutcome<T>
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
  // 完成記號寫不進去時⛔ 不刪紀錄、回 false（跟成功與確定未寫入同一套處置）：刪了的話，排隊中的舊送出
  // 看不到這筆、記號也沒變，就會產生新鍵送出（複審 P3）。紀錄已不在時回 true（沒有東西要捨棄）。
  async function discard(key: string, portfolioID: number): Promise<boolean> {
    const drop = () => {
      const op = read(key)
      if (!op) {
        remove(key)
        return true
      }
      return finish(op)
    }
    const locks = deps.locks()
    if (!locks) return drop()
    return locks.request(lockName(portfolioID), async () => drop())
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
