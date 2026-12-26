import { describe, expect, it } from 'vitest'
import { coverGradient, coverInitial, coverSeed } from './cover'

describe('占位封面', () => {
  it('同一 seed 产生相同渐变（确定性）', () => {
    const a = coverGradient(coverSeed('r1', '再想想'))
    const b = coverGradient(coverSeed('r1', '再想想'))
    expect(a).toBe(b)
    expect(a).toMatch(/^linear-gradient\(135deg, hsl\(\d+ 58% 46%\), hsl\(\d+ 45% 22%\)\)$/)
  })

  it('不同 release 产生不同渐变', () => {
    expect(coverGradient(coverSeed('r1', '再想想'))).not.toBe(coverGradient(coverSeed('r2', '待确认专辑')))
  })

  it('取标题首字符，空标题回退音符', () => {
    expect(coverInitial('再想想')).toBe('再')
    expect(coverInitial('  Abbey Road ')).toBe('A')
    expect(coverInitial('')).toBe('♪')
    expect(coverInitial('   ')).toBe('♪')
  })
})
