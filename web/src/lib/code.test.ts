import { expect, it } from 'vitest'
import { splitCode } from './code'

it('splits a work code from its title', () => {
  expect(splitCode('RJ01200000 雨の日の図書館')).toEqual({ code: 'RJ01200000', title: '雨の日の図書館' })
  expect(splitCode('[RJ345678] Title')).toEqual({ code: 'RJ345678', title: 'Title' })
  expect(splitCode('RJ345678')).toEqual({ code: '', title: 'RJ345678' })
  expect(splitCode('Holiday 2024')).toEqual({ code: '', title: 'Holiday 2024' })
})
