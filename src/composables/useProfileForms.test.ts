import { createPinia, setActivePinia } from 'pinia'
import { expect, it, vi } from 'vitest'
import { effectScope, nextTick } from 'vue'

import * as platform from '@/platform'
import type { ServerForms } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { pending } from '@/test/pending'

import { useProfileForms } from './useProfileForms'

it('shares a pending schema request only with the same core and ignores the earlier response', async () => {
  setActivePinia(createPinia())
  const scope = effectScope()
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  try {
    await core.start()
    const old = pending<ServerForms>()
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(old.promise)
    const editor = useProfileForms()
    const picker = scope.run(() => useProfileForms(() => true))!
    const first = editor.load()
    const shared = picker.load()
    expect(call).toHaveBeenCalledOnce()
    core.generation++
    await nextTick()
    expect(call).toHaveBeenCalledTimes(2)
    const schema = await picker.load()
    old.resolve({ forms: [], new: [] })
    await Promise.all([first, shared])
    expect(editor.forms.value).toBe(schema)
    expect(await editor.load()).toBe(schema)
    expect(call).toHaveBeenCalledTimes(2)
  } finally {
    scope.stop()
    vi.restoreAllMocks()
  }
})
