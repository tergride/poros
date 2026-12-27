import { flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { type EffectScope, effectScope, ref } from 'vue'

import {
  BackupProfiles,
  BackupSettings,
  type Group,
  MethodBackupCreate,
  MethodBackupSensitiveParts,
  type OTPCode,
  ReasonBackupChanged,
} from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

import { useBackupExport } from './useBackupExport'

describe('backup sensitivity', () => {
  let scope: EffectScope
  beforeEach(() => {
    setActivePinia(createPinia())
    scope = effectScope()
  })
  afterEach(() => {
    scope.stop()
    vi.restoreAllMocks()
  })

  it('keeps the warning while waiting, after a failed read and after a stale reply', async () => {
    const core = useCoreStore()
    await core.start()
    core.status = { state: 'starting', elevated: false }
    let reply!: (parts: string[]) => void
    const pending = new Promise<string[]>((resolve) => (reply = resolve))
    const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(pending).mockResolvedValueOnce([BackupProfiles])
    const selected = ref<string[]>([BackupProfiles])
    const { secret } = scope.run(() => useBackupExport(() => selected.value))!
    expect(call).not.toHaveBeenCalled()
    core.status = { state: 'ready', elevated: false }
    await flushPromises()
    expect(secret.value).toBe(true)
    core.generation++
    await flushPromises()
    reply([])
    await flushPromises()
    expect(secret.value).toBe(true)
    selected.value = [BackupSettings]
    expect(secret.value).toBe(false)
    call.mockRejectedValueOnce(new Error('unavailable'))
    core.settings = { ...core.settings! }
    await flushPromises()
    expect(secret.value).toBe(true)
    expect(call).toHaveBeenCalledTimes(3)
  })

  it('ignores changing counters and OTP values and stops reading when the page closes', async () => {
    const core = useCoreStore()
    await core.start()
    core.groups = [{ id: 'group', servers: 1 } as Group]
    core.otp = [{ id: 'code' } as OTPCode]
    const call = vi.spyOn(core.core(), 'call').mockResolvedValue([])
    scope.run(() => useBackupExport(() => [BackupProfiles]))
    core.groups = [{ ...core.groups[0]!, upload: 10, download: 30 }]
    core.otp = [{ ...core.otp[0]!, code: '123456', until: 30 }]
    await flushPromises()
    expect(call).toHaveBeenCalledOnce()
    core.groups = [{ ...core.groups[0]!, servers: 2 }]
    await flushPromises()
    core.otp = []
    await flushPromises()
    core.endpoints = [{ id: 'endpoint', type: 'wireguard', name: 'Test', on: false, rules: 0, need: [] }]
    await flushPromises()
    scope.stop()
    core.endpoints = []
    await flushPromises()
    expect(call).toHaveBeenCalledTimes(4)
  })

  it('refreshes the warning after a change and waits for a new export with or without a password', async () => {
    const core = useCoreStore()
    await core.start()
    const parts = [BackupSettings]
    const changed = { code: 1, message: 'changed', data: { reason: ReasonBackupChanged } }
    const call = vi.spyOn(core.core(), 'call').mockResolvedValueOnce([]).mockRejectedValueOnce(changed)
      .mockResolvedValueOnce(parts).mockResolvedValue({ name: 'backup.json', text: '{}' })
    const { secret, create } = scope.run(() => useBackupExport(() => parts))!
    await flushPromises()
    expect(secret.value).toBe(false)
    await expect(create()).rejects.toBe(changed)
    await flushPromises()
    expect(call.mock.calls).toEqual([
      [MethodBackupSensitiveParts],
      [MethodBackupCreate, { parts, requireNoSecrets: true }],
      [MethodBackupSensitiveParts],
    ])
    expect(secret.value).toBe(true)
    await create('passphrase')
    expect(call).toHaveBeenLastCalledWith(MethodBackupCreate, { parts, password: 'passphrase' })
    await create()
    expect(call).toHaveBeenLastCalledWith(MethodBackupCreate, { parts })
  })
})
