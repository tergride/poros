import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'

import { createAppI18n } from '@/i18n'
import en from '@/i18n/en.json'
import ru from '@/i18n/ru.json'

import { sentence, useFailure } from './useReason'

describe('a reason told on its own', () => {
  it('starts with a capital and ends with a stop, once', () => {
    expect(sentence('подписка не загрузилась')).toBe('Подписка не загрузилась.')
    expect(sentence('Это ссылка на один сервер.')).toBe('Это ссылка на один сервер.')
    expect(sentence('  the core stopped  ')).toBe('The core stopped.')
    expect(sentence('«x» — это не сайт')).toBe('«x» — это не сайт.')
    expect(sentence('')).toBe('')
  })
})

it.each([['en', en], ['ru', ru]] as const)('reports a local installer failure in %s without system details', (locale, words) => {
  const view = mount({
    setup() {
      const failure = useFailure()
      return () => failure({ code: -33004, message: 'system error while preparing updater.old' })
    },
  }, { global: { plugins: [createAppI18n([locale])] } })
  try {
    expect(view.text()).toBe(sentence(words.reason.updater_unavailable))
  } finally {
    view.unmount()
  }
})
