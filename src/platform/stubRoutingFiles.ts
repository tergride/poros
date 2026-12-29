import { ReasonInvalidLink, ReasonInvalidValue } from './core-types'
import { failed } from './stubRpc'

const maxRoutingFile = 1 << 20
const encoder = new TextEncoder()

export function checkRoutingInput(text: string): void {
  if (encoder.encode(text).length > maxRoutingFile) throw failed(ReasonInvalidLink, 'the file exceeds 1024 KB')
}

export function compactRoutingJSON(value: object): string {
  const text = JSON.stringify(value)
  if (encoder.encode(text).length > maxRoutingFile) throw failed(ReasonInvalidValue, 'the file exceeds 1024 KB')
  return text
}

function fileName(name: string): string {
  // eslint-disable-next-line no-control-regex
  return name.replace(/[<>:"/\\|?*\x00-\x1f]/g, '_').trim().replace(/[. ]+$/, '') || 'preset'
}

export function routingFile(name: string, value: object) {
  const nameOnDisk = fileName(name) + '.json'
  const pretty = JSON.stringify(value, null, 2)
  if (encoder.encode(pretty).length < maxRoutingFile) return { name: nameOnDisk, text: pretty + '\n' }
  const compact = compactRoutingJSON(value)
  return { name: nameOnDisk, text: encoder.encode(compact).length < maxRoutingFile ? compact + '\n' : compact }
}
