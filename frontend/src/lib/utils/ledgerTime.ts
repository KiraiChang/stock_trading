// T-098 7.2：帳務表單的時間一律以台北時間（UTC+8，無日光節約）輸入與顯示，送出時轉成帶 +08:00 的 RFC3339；
// operation_created_at 用 UTC、精確到秒。⛔ 不依瀏覽器的時區解讀 datetime-local 的值。

const TAIPEI_OFFSET_MS = 8 * 3600 * 1000
const pad = (n: number) => String(n).padStart(2, '0')

function taipeiParts(d: Date) {
  const t = new Date(d.getTime() + TAIPEI_OFFSET_MS)
  return {
    date: `${t.getUTCFullYear()}-${pad(t.getUTCMonth() + 1)}-${pad(t.getUTCDate())}`,
    time: `${pad(t.getUTCHours())}:${pad(t.getUTCMinutes())}:${pad(t.getUTCSeconds())}`,
  }
}

// taipeiNowInput：datetime-local（step=1）的預設值「現在」，精確到秒。
export function taipeiNowInput(now: Date = new Date()): string {
  const p = taipeiParts(now)
  return `${p.date}T${p.time}`
}

// taipeiToday：台北日期 YYYY-MM-DD。
export function taipeiToday(now: Date = new Date()): string {
  return taipeiParts(now).date
}

// taipeiDate：某個時間點的台北日期。
export function taipeiDate(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? '' : taipeiParts(d).date
}

// formatTaipei：顯示用「YYYY-MM-DD HH:mm:ss」（台北）。
export function formatTaipei(iso?: string | null): string {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const p = taipeiParts(d)
  return `${p.date} ${p.time}`
}

// 瀏覽器（與 jsdom）可能把秒補成「:15.000」；小數秒捨去（操作時間精確到秒）
const INPUT_RE = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})(?::(\d{2})(?:\.\d{1,3})?)?$/

// taipeiInputToRFC3339：把 datetime-local 的值（台北時間）轉成 RFC3339；格式不對回 null。
export function taipeiInputToRFC3339(value: string): string | null {
  const m = INPUT_RE.exec(value.trim())
  if (!m) return null
  const [, y, mo, d, h, mi, s = '00'] = m
  const out = `${y}-${mo}-${d}T${h}:${mi}:${s}+08:00`
  const check = new Date(out)
  if (Number.isNaN(check.getTime()) || taipeiParts(check).date !== `${y}-${mo}-${d}`) return null
  return out
}

// isDateInput：YYYY-MM-DD。
export function isDateInput(value: string): boolean {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value.trim())
  if (!m) return false
  const d = new Date(`${value.trim()}T00:00:00Z`)
  return !Number.isNaN(d.getTime()) && d.toISOString().slice(0, 10) === value.trim()
}

// nowRFC3339：operation_created_at（UTC，精確到秒）。
export function nowRFC3339(now: Date = new Date()): string {
  return new Date(Math.floor(now.getTime() / 1000) * 1000).toISOString().replace('.000Z', 'Z')
}

// isBefore：a 是否早於 b（兩個 RFC3339／ISO 時間）。
export function isBefore(a: string, b: string): boolean {
  return new Date(a).getTime() < new Date(b).getTime()
}
