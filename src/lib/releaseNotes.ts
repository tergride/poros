import type { UpdateState } from '@/platform/core-types'

interface Release {
  version: string
  text: string
}

/** The bundled changelog is newest first. Only the downloaded release can come from outside this build. */
export function releaseHistory(changelog: string, { current, version, notes }: Pick<UpdateState, 'current' | 'version' | 'notes'>, locale: string): Release[] {
  const history: Release[] = []
  for (const section of changelog.split(/^## /m).slice(1)) {
    const number = /^(\d+\.\d+\.\d+(?:-(?:alpha|beta)\.[1-9]\d*)?)(?=\s|$)/.exec(section)?.[1]
    if (!number) continue
    const parts = section.split(/<!-- (\w+) -->/)
    const translation = (language: string) => {
      const index = parts.indexOf(language)
      return index < 0 ? '' : parts[index + 1]?.trim()
    }
    const text = translation(locale) || translation('en') || translation('ru')
    if (text) history.push({ version: number, text })
  }
  const releases = history.slice(Math.max(0, history.findIndex((entry) => entry.version === current)))
  if (notes) {
    const text = (locale === 'ru' ? notes.ru : notes.en).trim() || notes.en.trim() || notes.ru.trim()
    if (text && !releases.some((entry) => entry.version === version)) releases.unshift({ version, text })
  }
  return releases
}

// Only lists, bold text and inline code occur in the release notes. The feed is untrusted, so all content stays text.
function inline(text: string) {
  return text.split(/\*\*(.+?)\*\*/g).flatMap((span, i) =>
    span.split(/`([^`]+)`/g).map((value, j) => ({ text: value, bold: i % 2 === 1, code: j % 2 === 1 })),
  ).filter((part) => part.text)
}

export function noteBlocks(text: string) {
  return text.trim().split(/\r?\n\s*\r?\n/).map((block) => {
    const list = block.startsWith('- ')
    const lines = list ? block.slice(2).split(/\r?\n- /) : [block]
    return { list, lines: lines.map(inline) }
  })
}
