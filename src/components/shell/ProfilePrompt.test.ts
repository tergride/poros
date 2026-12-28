import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'

import ProfilePrompt from './ProfilePrompt.vue'

async function setup(issue: platform.ProfileIssue) {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  const core = useCoreStore()
  await core.start()
  const access = vi.spyOn(core.core(), 'profileAccess').mockResolvedValue(undefined)
  const prompt = mount(ProfilePrompt, { props: { issue }, global: { plugins: [createAppI18n(['en'])] } })
  await flushPromises()
  return { prompt, access }
}

afterEach(() => vi.restoreAllMocks())

it('requires a choice and explicit confirmation before migrating to a plain profile', async () => {
  const { prompt, access } = await setup('profile_choice')
  try {
    expect(prompt.find('[data-testid="profile-password"]').exists()).toBe(false)
    expect(prompt.get('[data-testid="profile-submit"]').attributes('disabled')).toBeDefined()
    await prompt.get('[data-testid="profile-plain"]').trigger('click')
    expect(access).not.toHaveBeenCalled()
    await prompt.get('[data-testid="profile-submit"]').trigger('click')
    expect(access.mock.calls).toStrictEqual([[{ action: 'migrate', mode: 'plain' }]])
  } finally {
    prompt.unmount()
  }
})

it('requires matching passwords before migrating to a protected profile', async () => {
  const { prompt, access } = await setup('profile_choice')
  try {
    await prompt.get('[data-testid="profile-protected"]').trigger('click')
    const password = 'test profile password'
    await prompt.get('[data-testid="profile-password"]').setValue(password)
    await prompt.get('[data-testid="profile-repeat"]').setValue('different password')
    expect(prompt.get('[data-testid="profile-submit"]').attributes('disabled')).toBeDefined()
    await prompt.get('[data-testid="profile-submit"]').trigger('click')
    await prompt.get('[data-testid="profile-repeat"]').setValue(password)
    expect(access).not.toHaveBeenCalled()
    await prompt.get('[data-testid="profile-submit"]').trigger('click')
    expect(access.mock.calls).toStrictEqual([[{ action: 'migrate', mode: 'password', password }]])
  } finally {
    prompt.unmount()
  }
})

it.each(['profile_locked', 'profile_password'] as const)('only asks for the existing password on %s', async (issue) => {
  const { prompt, access } = await setup(issue)
  try {
    expect(prompt.findAll('input[type="password"]')).toHaveLength(1)
    expect(prompt.find('[data-testid="profile-repeat"]').exists()).toBe(false)
    expect(prompt.find('[data-testid="profile-plain"]').exists()).toBe(false)
    const password = 'existing profile password'
    await prompt.get('[data-testid="profile-password"]').setValue(password)
    expect(access).not.toHaveBeenCalled()
    await prompt.get('[data-testid="profile-submit"]').trigger('click')
    expect(access.mock.calls).toStrictEqual([[{ action: 'unlock', password }]])
  } finally {
    prompt.unmount()
  }
})

it('does not offer to reset or migrate an unavailable profile', async () => {
  const { prompt, access } = await setup('profile_unavailable')
  try {
    expect(prompt.find('[data-testid="reset-data"]').exists()).toBe(false)
    expect(prompt.find('[data-testid="profile-plain"]').exists()).toBe(false)
    expect(prompt.find('[data-testid="profile-protected"]').exists()).toBe(false)
    expect(access).not.toHaveBeenCalled()
  } finally {
    prompt.unmount()
  }
})
