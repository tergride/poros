import { describe, expect, it } from 'vitest'

import { createAppI18n } from '@/i18n'
import type { Problem } from '@/platform/profile-types'
import { ProblemMissing, ProblemSingBoxRefused, ProblemUnsupportedValue } from '@/platform/profile-types'

import { profileProblemText } from './profileProblem'

const words = (locale: 'en' | 'ru') => {
  const { t, te } = createAppI18n([locale]).global
  return (problem: Problem) => profileProblemText(problem, t, te)
}

describe('a problem of a profile in words', () => {
  it('names the field by its label', () => {
    const problem = { reason: ProblemMissing, field: 'openvpn.wrapKey', text: 'the key of the control channel protection is missing' }
    expect(words('ru')(problem)).toBe('Ядро не запустит профиль: не заполнено поле «Ключ защиты»')
    expect(words('en')(problem)).toBe('The core will not start the profile: “Protection key” is empty')
  })

  it('fills in the value', () => {
    const problem = { reason: ProblemUnsupportedValue, field: 'openvpn.compression', value: 'lzo', text: `OpenVPN's compression "lzo" is not supported` }
    expect(words('ru')(problem)).toBe('Ядро не запустит профиль: поле «compress» не принимает значение «lzo»')
  })

  it('leaves the words of sing-box as it says them', () => {
    const problem = { reason: ProblemSingBoxRefused, field: 'custom.json', value: 'json: unknown field "x"', text: 'sing-box cannot read the custom outbound: json: unknown field "x"' }
    expect(words('ru')(problem)).toBe('sing-box не примет профиль: json: unknown field "x"')
  })

  it("shows the core's text for a problem without words", () => {
    expect(words('ru')({ reason: '', text: 'the mixed port is missing' })).toBe('Ядро не запустит профиль: the mixed port is missing')
    expect(words('ru')({ reason: 'later', text: 'something new' })).toBe('Ядро не запустит профиль: something new')
  })
})
