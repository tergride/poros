import type { Problem } from '@/platform/profile-types'
import { ProblemSingBoxRefused, ProblemXrayRefused } from '@/platform/profile-types'

type Translate = (key: string, values?: Record<string, unknown>) => string
type Known = (key: string) => boolean

// sing-box and Xray say why in their own words, in English: their sentence names the core that refuses.
const refusals: string[] = [ProblemSingBoxRefused, ProblemXrayRefused]

/**
 * Why the cores would not run a profile, in words: its reason with the field it names by the label of the form. A
 * reason without words shows the core's English text.
 */
export function profileProblemText(problem: Problem, t: Translate, known: Known): string {
  const key = `profileEditor.problems.${problem.reason}`
  if (!problem.reason || !known(key)) return t('profileEditor.problem', { problem: problem.text })
  const label = `profileEditor.field.${problem.field ?? ''}`
  const field = problem.field && known(label) ? t(label) : (problem.field ?? '')
  const text = t(key, { field, value: problem.value ?? '' })
  return refusals.includes(problem.reason) ? text : t('profileEditor.problem', { problem: text })
}
