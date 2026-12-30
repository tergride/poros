import { describe, expect, it } from 'vitest'

import { noteBlocks, releaseHistory } from './releaseNotes'

const changelog = `# Changelog

## 0.3.0
<!-- ru -->
Третья
<!-- en -->
Third

## 0.2.0
<!-- en -->
Second
<!-- ru -->
Вторая

## 0.1.0
<!-- ru -->
Первая
<!-- en -->
First`

describe('release notes', () => {
  it('distinguishes a beta from the final release and keeps earlier alphas', () => {
    const notes = changelog.replace('0.2.0', '0.3.0-beta.2').replace('0.1.0', '0.3.0-alpha.1')
    const update = { current: '0.3.0-beta.2', version: '0.3.0', notes: { en: 'Final', ru: 'Выпуск' } }
    expect(releaseHistory(notes, update, 'en').map((entry) => entry.version))
      .toEqual(['0.3.0', '0.3.0-beta.2', '0.3.0-alpha.1'])
  })

  it('shows the downloaded release once, followed by the installed version and older entries in the selected language', () => {
    const update = { current: '0.2.0', version: '0.3.0', notes: { ru: 'Обновление', en: 'Update' } }
    expect(releaseHistory(changelog.replaceAll('\n', '\r\n'), update, 'ru')).toEqual([
      { version: '0.3.0', text: 'Обновление' },
      { version: '0.2.0', text: 'Вторая' },
      { version: '0.1.0', text: 'Первая' },
    ])
    expect(releaseHistory(changelog, update, 'en').map((release) => release.text)).toEqual(['Update', 'Second', 'First'])
  })

  it('keeps the bundled history available in local builds and with an older feed without notes', () => {
    expect(releaseHistory(changelog, { current: '', version: '' }, 'en')).toHaveLength(3)
    expect(releaseHistory(changelog, { current: '0.1.0', version: '0.1.1' }, 'ru')).toEqual([{ version: '0.1.0', text: 'Первая' }])
  })

  it('keeps paragraphs, list items and inline code within bold text, leaving HTML as text', () => {
    const blocks = noteBlocks('Intro\r\n\r\n- **A `key`**\r\n- <img src=x>\r\n\r\nEnd')
    expect(blocks.map((block) => block.list)).toEqual([false, true, false])
    expect(blocks[1]?.lines).toEqual([
      [{ text: 'A ', bold: true, code: false }, { text: 'key', bold: true, code: true }],
      [{ text: '<img src=x>', bold: false, code: false }],
    ])
  })
})
