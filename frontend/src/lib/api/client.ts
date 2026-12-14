import { authLogout, getToken } from '../stores/auth'

const BASE_URL = (import.meta.env.VITE_API_URL as string) ?? ''

// ApiError 保留後端回應的 HTTP 狀態碼與 error 訊息，讓呼叫端可以依狀態碼
// 顯示不同提示（例如 503=模型未訓練、404=資料不足、502=上游服務沒開），
// 不是每種錯誤都顯示同一句話。後端已經把「安全、不外洩內部細節」的訊息
// 組好放在 error 欄位，這裡只是原樣往上傳遞，不做二次加工。
//
// T-098 7.2：帳務端點另帶穩定的 code、細節（details）與 write_outcome。writeOutcome 只有
// 'not_written' 一種值，表示後端保證這次與同鍵的原請求都沒有寫入；沒有它的錯誤一律當成結果未知。
// 既有只看 message／status 的呼叫端⛔ 不受影響。
export class ApiError extends Error {
  status: number
  code?: string
  details?: Record<string, unknown>
  writeOutcome?: 'not_written'

  constructor(status: number, message: string, extra: {
    code?: string; details?: Record<string, unknown>; writeOutcome?: 'not_written'
  } = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = extra.code
    this.details = extra.details
    this.writeOutcome = extra.writeOutcome
  }
}

export async function apiFetch<T>(path: string, opts?: RequestInit): Promise<T> {
  const token = getToken()
  const res = await fetch(`${BASE_URL}/api/v1${path}`, {
    headers: {
      'Content-Type': 'application/json',
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
    },
    ...opts,
  })

  if (res.status === 401) {
    authLogout()
    throw new ApiError(401, 'Unauthorized')
  }

  if (!res.ok) {
    let message = `API ${path} failed: ${res.status}`
    const extra: ConstructorParameters<typeof ApiError>[2] = {}
    try {
      const body = await res.json()
      if (body && typeof body.error === 'string' && body.error) message = body.error
      if (body && typeof body.code === 'string') extra.code = body.code
      if (body && body.details && typeof body.details === 'object') extra.details = body.details
      if (body && body.write_outcome === 'not_written') extra.writeOutcome = 'not_written'
    } catch {
      // 回應不是 JSON 或沒有 error 欄位，用預設訊息
    }
    throw new ApiError(res.status, message, extra)
  }
  return res.json() as Promise<T>
}
