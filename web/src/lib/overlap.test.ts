import { describe, expect, it } from 'vitest'
import { remainder } from './overlap'

const taken = { start: 10, end: 20 }

describe('что останется от задетого отрезка', () => {
  it.each([
    ['накрытый удаляется', { start: 12, end: 18 }, []],
    ['совпадающий удаляется', { start: 10, end: 20 }, []],
    ['задетый справа теряет конец', { start: 5, end: 15 }, [{ start: 5, end: 10 }]],
    ['задетый слева теряет начало', { start: 15, end: 25 }, [{ start: 20, end: 25 }]],
    ['охватывающий делится', { start: 5, end: 25 }, [{ start: 5, end: 10 }, { start: 20, end: 25 }]],
    ['идущий продолжается после', { start: 15, end: null }, [{ start: 20, end: null }]],
    ['идущий охватывающий делится', { start: 5, end: null }, [{ start: 5, end: 10 }, { start: 20, end: null }]],
  ])('%s', (_, segment, parts) => {
    expect(remainder(segment, taken)).toEqual(parts)
  })

  it('новый идущий отрезок обрезает всё после своего начала', () => {
    expect(remainder({ start: 5, end: 15 }, { start: 10, end: null })).toEqual([{ start: 5, end: 10 }])
    expect(remainder({ start: 12, end: 15 }, { start: 10, end: null })).toEqual([])
  })
})
