import { onScopeDispose, type Ref, ref, watch, type WatchSource } from 'vue'
import { useI18n } from 'vue-i18n'

import { reasonOf, useFailure } from '@/composables/useReason'
import type { Preset, PresetPreview } from '@/platform/core-types'
import { MethodPresetsImport, MethodPresetsRead, MethodQRRead, ReasonInvalidLink } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

const presetPrefix = 'poros://route/'

/** A preset about to be imported: what the core read of it and the link or the text of the file it read. */
export interface IncomingPreset extends PresetPreview {
  link: string
}

/** The pictures the core reads QR codes from. */
export const pictureTypes = ['image/png', 'image/jpeg', 'image/gif']

/** What the file picker of an import offers: a picture of a QR code or a preset file. */
export const importAccept = [...pictureTypes, '.json', 'application/json'].join(',')

// The core takes a picture of up to 32 MB and a preset file of up to 1 MB.
const maxPicture = 32 << 20
const maxPresetFile = 1 << 20

/** The first link to a preset among texts, as a QR code holds them. */
export function presetLinkIn(texts: string[]): string | undefined {
  return texts.map((text) => text.trim()).find((text) => text.toLowerCase().startsWith(presetPrefix))
}

const isPresetFile = (file: File) => file.type === 'application/json' || file.name.toLowerCase().endsWith('.json')

/** The file to import among dropped or pasted ones: a picture or a preset file. */
export function importableIn(files: Iterable<File> | undefined | null): File | undefined {
  return [...(files ?? [])].find((file) => pictureTypes.includes(file.type) || isPresetFile(file))
}

async function base64Of(blob: Blob): Promise<string> {
  const bytes = new Uint8Array(await blob.arrayBuffer())
  let binary = ''
  for (let i = 0; i < bytes.length; i += 0x8000) binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000))
  return btoa(binary)
}

/** Only the current dialog and process may act on a preset reply. */
export function usePresetRequest(dialog: WatchSource) {
  const core = useCoreStore()
  const failure = useFailure()
  const { t } = useI18n()
  const busy = ref(false)
  const error = ref('')
  let revision = 0

  function clear(): void {
    revision++
    busy.value = false
    error.value = ''
  }
  watch([dialog, () => core.generation], clear, { flush: 'sync' })
  onScopeDispose(clear)

  function guard() {
    const active = core.requestGuard()
    const before = revision
    return () => before === revision && active()
  }

  async function run(action: (current: () => boolean) => Promise<void>, fromFile = false): Promise<void> {
    if (busy.value) return
    const id = ++revision
    const current = guard()
    if (!current()) return
    busy.value = true
    error.value = ''
    try {
      await action(current)
    } catch (failed) {
      if (!current()) return
      error.value = fromFile && reasonOf(failed) === ReasonInvalidLink ? t('settings.presets.notPresetFile') : failure(failed)
    } finally {
      if (id === revision) busy.value = false
    }
  }

  return { busy, error, guard, run }
}

/** A matching preset name waits for confirmation before import. */
export function usePresetImport(open: Readonly<Ref<boolean>>, added: (preset: Preset) => void) {
  const core = useCoreStore()
  const { t } = useI18n()
  const { busy, error, run } = usePresetRequest(open)
  const taken = ref<IncomingPreset | null>(null)

  async function readFile(file: File, current: () => boolean): Promise<string | null> {
    if (isPresetFile(file)) {
      if (file.size > maxPresetFile) throw new Error(t('settings.presets.notPresetFile'))
      return file.text()
    }
    if (!pictureTypes.includes(file.type)) throw new Error(t('settings.presets.wrongFile'))
    if (file.size > maxPicture) throw new Error(t('reason.bad_picture'))
    const image = await base64Of(file)
    if (!current()) return null
    const { texts } = await core.core().call(MethodQRRead, { image })
    const link = presetLinkIn(texts)
    if (!link) throw new Error(t('settings.presets.noCode'))
    return link
  }

  function add(input: File | string): void {
    if (!open.value || taken.value) return
    void run(async (current) => {
      const link = typeof input === 'string' ? input.trim() : await readFile(input, current)
      if (link === null || !current()) return
      const preview = await core.core().call(MethodPresetsRead, { link })
      if (!current()) return
      if (preview.same) {
        taken.value = { ...preview, link }
        return
      }
      const preset = await core.core().call(MethodPresetsImport, { link })
      if (current()) added(preset)
    }, typeof input !== 'string' && isPresetFile(input))
  }

  return { busy, error, taken, add }
}

/** Keeps a file dropped outside every drop zone from opening in the window in place of Poros. */
export function refuseStrayDrops(): () => void {
  const drag = (event: DragEvent) => {
    event.preventDefault()
    if (event.dataTransfer) event.dataTransfer.dropEffect = 'none'
  }
  const drop = (event: DragEvent) => event.preventDefault()
  window.addEventListener('dragover', drag)
  window.addEventListener('drop', drop)
  return () => {
    window.removeEventListener('dragover', drag)
    window.removeEventListener('drop', drop)
  }
}
