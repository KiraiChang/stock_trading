// 帳務十進位字串（T-098）：持股帳、現金帳與待交割的金額與股數一律是十進位字串（後端 NUMERIC(18,4)）。
// 這裡全部用字串處理，⛔ 不經過 Number()／parseFloat：浮點會把 1234567890.12340001 變成
// 1234567890.1234，讓本該拒絕的超精度輸入通過，顯示也可能多出或少掉位數。

export const LEDGER_SCALE = 4
// NUMERIC(18,4)：整數部分最多 14 位
const LEDGER_INT_DIGITS = 14

const DECIMAL_RE = /^([+-]?)(\d*)(?:\.(\d*))?$/

type Parts = { negative: boolean; int: string; frac: string }

// 拆成正負號、整數與小數（去掉整數的前導 0 與小數的尾端 0）；格式不對回 null。
function split(value: string): Parts | null {
  const m = DECIMAL_RE.exec(value.trim())
  if (!m || (m[2] === '' && (m[3] ?? '') === '')) return null
  const int = m[2].replace(/^0+/, '')
  const frac = (m[3] ?? '').replace(/0+$/, '')
  const negative = m[1] === '-' && (int !== '' || frac !== '')
  return { negative, int, frac }
}

export type LedgerDecimalResult = { ok: true; value: string } | { ok: false; error: string }

// parseLedgerDecimal 檢查使用者輸入的原始字串：只收十進位寫法（⛔ 不收科學記號與千分位）、
// 小數最多 4 位（尾端的 0 不算）、整數最多 14 位；預設⛔ 不收負數。回傳的 value 是原字串去掉前後空白。
export function parseLedgerDecimal(
  raw: string,
  opts: { allowNegative?: boolean; fallback?: string } = {},
): LedgerDecimalResult {
  const text = raw.trim()
  if (text === '') {
    return opts.fallback != null ? { ok: true, value: opts.fallback } : { ok: false, error: '必填' }
  }
  const p = split(text)
  if (!p) return { ok: false, error: '格式不是十進位數字' }
  if (p.negative && !opts.allowNegative) return { ok: false, error: '不能是負數' }
  if (p.frac.length > LEDGER_SCALE) return { ok: false, error: `小數最多 ${LEDGER_SCALE} 位` }
  if (p.int.length > LEDGER_INT_DIGITS) return { ok: false, error: `整數最多 ${LEDGER_INT_DIGITS} 位` }
  return { ok: true, value: text }
}

// formatLedgerDecimal 把十進位字串加上千分位、去掉小數尾端的 0；null／空字串顯示「—」。
export function formatLedgerDecimal(value?: string | null): string {
  if (value == null || value === '') return '—'
  const p = split(value)
  if (!p) return value
  const int = (p.int === '' ? '0' : p.int).replace(/\B(?=(\d{3})+(?!\d))/g, ',')
  return `${p.negative ? '-' : ''}${int}${p.frac ? `.${p.frac}` : ''}`
}

// ledgerSign 回傳十進位字串的正負號（-1／0／1）；格式不對當成 0。
export function ledgerSign(value?: string | null): -1 | 0 | 1 {
  if (value == null) return 0
  const p = split(value)
  if (!p || (p.int === '' && p.frac === '')) return 0
  return p.negative ? -1 : 1
}

// compareLedgerDecimal 比較兩個十進位字串的大小（a<b 回 -1、相等回 0、a>b 回 1）。
export function compareLedgerDecimal(a: string, b: string): -1 | 0 | 1 {
  const pa = split(a)
  const pb = split(b)
  if (!pa || !pb) throw new Error(`not a decimal: ${!pa ? a : b}`)
  const sa = ledgerSign(a)
  const sb = ledgerSign(b)
  if (sa !== sb) return sa < sb ? -1 : 1
  if (sa === 0) return 0
  let cmp: -1 | 0 | 1 = 0
  if (pa.int.length !== pb.int.length) {
    cmp = pa.int.length < pb.int.length ? -1 : 1
  } else {
    const width = Math.max(pa.frac.length, pb.frac.length)
    const da = pa.int + pa.frac.padEnd(width, '0')
    const db = pb.int + pb.frac.padEnd(width, '0')
    cmp = da === db ? 0 : da < db ? -1 : 1
  }
  return sa < 0 ? ((-cmp) as -1 | 0 | 1) : cmp
}
