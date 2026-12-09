import { describe, expect, it } from 'vitest'
import { formatTaipei, isDateInput, nowRFC3339, taipeiDate, taipeiInputToRFC3339, taipeiNowInput, taipeiToday } from './ledgerTime'

describe('ledgerTime（T-098 7.2）', () => {
  it('datetime-local 以台北時間解讀，轉成 +08:00 的 RFC3339；小數秒捨去', () => {
    expect(taipeiInputToRFC3339('2026-12-07T09:30')).toBe('2026-12-07T09:30:00+08:00')
    expect(taipeiInputToRFC3339('2026-12-07T09:30:15')).toBe('2026-12-07T09:30:15+08:00')
    expect(taipeiInputToRFC3339('2026-12-07T09:30:15.000')).toBe('2026-12-07T09:30:15+08:00')
    expect(taipeiInputToRFC3339('2026-02-30T09:30')).toBeNull()
    expect(taipeiInputToRFC3339('')).toBeNull()
  })

  it('現在、今天與顯示都用台北時間（跨日邊界）', () => {
    const t = new Date('2026-12-07T16:30:05.900Z') // 台北 12-08 00:30:05
    expect(taipeiNowInput(t)).toBe('2026-12-08T00:30:05')
    expect(taipeiToday(t)).toBe('2026-12-08')
    expect(taipeiDate('2026-12-07T15:59:59Z')).toBe('2026-12-07')
    expect(formatTaipei('2026-12-07T16:30:05Z')).toBe('2026-12-08 00:30:05')
    expect(nowRFC3339(t)).toBe('2026-12-07T16:30:05Z')
  })

  it('預計交割日只收 YYYY-MM-DD 的真實日期', () => {
    expect(isDateInput('2026-12-09')).toBe(true)
    expect(isDateInput('2026-12-32')).toBe(false)
    expect(isDateInput('2026/12/09')).toBe(false)
  })
})
