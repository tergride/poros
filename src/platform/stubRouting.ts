import type { Preset, PresetCopy } from './core-types'
import {
  ActionBlock,
  ActionDirect,
  ActionProxy,
  EventPresetsChanged,
  MethodPresetsCheck,
  MethodPresetsExport,
  MethodPresetsGet,
  MethodPresetsFile,
  MethodPresetsImport,
  MethodPresetsList,
  MethodPresetsRead,
  MethodPresetsReadLists,
  MethodPresetsRemove,
  MethodPresetsReplace,
  MethodPresetsSave,
  MethodPresetsWriteLists,
  ReasonInvalidValue,
  ReasonNotFound,
  ReasonPresetNameTaken,
  ReasonAdvancedOnly,
  ReasonUnknownPreset,
  ReasonInvalidBackup,
} from './core-types'
import { builtins, foundation, standardPreset } from './stubExamples'
import { checkRules, readLists, writeLists } from './stubPresets'
import { decodeLink, encodeLink, presetJSON } from './stubProfiles'
import { failed, type StubEmit, type StubMethods } from './stubRpc'

interface RoutingHost {
  readonly selected: string
  nextId(): string
  select(preset: string, announce: () => void): void
  edited(id: string): void
}

function checkedCopy(draft: PresetCopy): PresetCopy {
  if (draft.builtin) throw failed(ReasonInvalidValue, 'a built-in preset does not change')
  const name = draft.name.trim()
  if (!name) throw failed(ReasonInvalidValue, 'the preset needs a name')
  if (!['', ActionProxy, ActionDirect, ActionBlock].includes(draft.default)) {
    throw failed(ReasonInvalidValue, `the default must be proxy, direct or block, not "${draft.default}"`)
  }
  if (!draft.advanced && draft.directDns.trim()) throw failed(ReasonAdvancedOnly, 'a simple preset has no direct DNS')
  const base = foundation(draft.basedOn)
  if (!base) throw failed(ReasonUnknownPreset, `there is no built-in preset "${draft.basedOn}"`)
  const rules = checkRules({ advanced: draft.advanced, rules: draft.rules })
  return {
    ...draft,
    name,
    rules,
    dns: draft.dns.trim(),
    directDns: draft.directDns.trim(),
    inherited: base.inherited,
  }
}

export function restoredCopies(records: PresetCopy[]): PresetCopy[] {
  const names = new Set<string>()
  return records.map((record) => {
    const copy = checkedCopy(record)
    const name = copy.name.toLowerCase()
    if (names.has(name) || builtins.some((base) => base.id === copy.id)) {
      throw failed(ReasonInvalidBackup, 'conflicting preset name or ID')
    }
    names.add(name)
    return copy
  })
}

export function createStubRouting(host: RoutingHost, emit: StubEmit) {
  let copies: PresetCopy[] = []
  const presetList = (): Preset[] => [
    ...builtins.map(({ inherited: _, ...preset }) => preset),
    ...copies.map((c) => ({ id: c.id, name: c.name, builtin: false, basedOn: c.basedOn, advanced: c.advanced, rules: c.rules.length })),
  ]
  const announce = () => emit(EventPresetsChanged, presetList())
  // As in the core: a name of another preset, built-in or not, is taken, whatever its case.
  const nameTaken = (name: string, id: string): boolean =>
    builtins.some((b) => b.name.toLowerCase() === name.toLowerCase()) ||
    copies.some((c) => c.id !== id && c.name.trim().toLowerCase() === name.toLowerCase())
  const sameName = (a: string, b: string): boolean => a.trim().toLowerCase() === b.trim().toLowerCase()
  const freeName = (name: string): string => {
    let free = name.trim()
    for (let n = 2; free && nameTaken(free, ''); n++) free = `${name.trim()} ${n}`
    return free
  }
  const storeCopy = (copy: PresetCopy): Preset => {
    const { name, id } = copy
    if (nameTaken(name, id)) throw failed(ReasonPresetNameTaken, `there is a preset named "${name}" already`)
    const old = copies.find((c) => c.id === id)
    if (id && !old) throw failed(ReasonNotFound, `there is no preset "${id}"`)
    if (old?.advanced && !copy.advanced) throw failed(ReasonInvalidValue, 'an advanced preset does not become simple')
    copy.id ||= host.nextId()
    copies = id ? copies.map((c) => (c.id === id ? copy : c)) : [...copies, copy]
    host.edited(copy.id)
    announce()
    return presetList().find((p) => p.id === copy.id)!
  }
  const copyOf = (id: string): PresetCopy => {
    const base = builtins.find((b) => b.id === id)
    if (base) {
      return {
        id,
        builtin: true,
        basedOn: '',
        name: base.name,
        advanced: false,
        rules: [],
        dns: '',
        directDns: '',
        default: ActionProxy,
        inherited: structuredClone(base.inherited),
      }
    }
    const copy = copies.find((c) => c.id === id)
    if (!copy) throw failed(ReasonNotFound, `there is no preset "${id}"`)
    return structuredClone({ ...copy, default: copy.default || ActionProxy })
  }

  const methods = {
    [MethodPresetsList]: () => presetList(),
    [MethodPresetsGet]: ({ id }) => copyOf(id),
    [MethodPresetsSave]: (draft) => storeCopy(checkedCopy(draft)),
    [MethodPresetsRemove]: ({ id }) => {
      const copy = copies.find((c) => c.id === id)
      if (!copy) throw failed(ReasonNotFound, `there is no preset "${id}"`)
      copies = copies.filter((c) => c.id !== id)
      const selected = host.selected === id ? copy.basedOn || standardPreset : host.selected
      host.select(selected, () => {
        host.edited(id)
        announce()
      })
      return null
    },
    [MethodPresetsExport]: ({ id }) => {
      const copy = copyOf(id)
      if (copy.builtin) throw failed(ReasonInvalidValue, 'a built-in preset is in every Poros already')
      return { link: encodeLink(copy) }
    },
    [MethodPresetsFile]: ({ id }) => {
      const copy = copyOf(id)
      if (copy.builtin) throw failed(ReasonInvalidValue, 'a built-in preset is in every Poros already')
      return { name: `${copy.name.replace(/[<>:"/\\|?*]/g, '_')}.json`, text: `${JSON.stringify(presetJSON(copy), null, 2)}\n` }
    },
    [MethodPresetsImport]: ({ link }) => {
      const copy = decodeLink(link)
      return storeCopy(checkedCopy({ ...copy, name: freeName(copy.name) }))
    },
    [MethodPresetsRead]: ({ link }) => {
      const copy = decodeLink(link)
      const name = copy.name.trim()
      const same = copies.find((c) => sameName(c.name, name))
      return { preset: { ...copy, name }, newName: freeName(name), ...(same && { same: copyOf(same.id) }) }
    },
    [MethodPresetsReplace]: ({ id, link }) => {
      const copy = checkedCopy(decodeLink(link))
      const old = copies.find((c) => c.id === id)
      if (!old || !sameName(old.name, copy.name)) throw failed(ReasonNotFound, `there is no preset "${id}" named "${copy.name}"`)
      return storeCopy({ ...copy, id, advanced: copy.advanced || old.advanced })
    },
    [MethodPresetsCheck]: (rules) => ({ advanced: rules.advanced, endpoint: rules.endpoint, rules: checkRules(rules) }),
    [MethodPresetsWriteLists]: (rules) => writeLists(rules),
    [MethodPresetsReadLists]: (input) => readLists(input),
  } satisfies Partial<StubMethods>

  return {
    methods,
    announce,
    get copies() { return copies },
    replace(records: PresetCopy[]) { copies = records },
    has(id: string) { return builtins.some((base) => base.id === id) || copies.some((c) => c.id === id) },
  }
}
