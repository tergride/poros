import { defineStore } from 'pinia'
import { ref } from 'vue'

import type { IncomingPreset } from '@/composables/usePresetImport'
import type { Server, SettingsFields } from '@/platform/core-types'
import type { Profile } from '@/platform/profile-types'

/** A link for the add dialog; check tries it at once, to say why it is no subscription. */
export interface AddPrefill {
  url: string
  name: string
  check: boolean
}

/** A line over the main list or the settings: what an action did, or why it did not. */
export interface Notice {
  tone: 'info' | 'warn'
  text: string
  reason?: string
}

/**
 * Where a new profile goes: a group of the user's, or a new one of that name, made when the profile is saved.
 */
export interface ProfileTarget {
  groupId: string
  newGroup: string
}

/** A profile open in the editor: a server by its ID, or a new one with its target. */
export interface ProfileEdit {
  id: string
  profile: Profile | null
  target: ProfileTarget
}

/** The dialogs any screen can open, from the app menu, a button or a link: they live once, in the app shell. */
export const useUiStore = defineStore('ui', () => {
  const addSubscription = ref(false)
  const addPrefill = ref<AddPrefill | null>(null)
  const linkPreset = ref<IncomingPreset | null>(null)
  // The preset an import has just replaced: an editor that has it open shows the new one.
  const replacedPreset = ref<{ id: string } | null>(null)
  // The ID of a subscription a link brought again: the dialog offers to update it or to show it.
  const knownSubscription = ref('')
  // A group to open and bring into sight in the list of the mode.
  const focusGroup = ref('')
  // The ID of a subscription whose link was saved on another computer: the dialog takes the link again.
  const linkAgain = ref('')
  const logs = ref(false)
  // The address and the links of the local proxy, from the app menu, the portal or the settings.
  const proxy = ref(false)
  const notice = ref<Notice | null>(null)
  const updatingGroups = ref(new Set<string>())
  const subscriptionBatch = ref<{ current: number; total: number } | null>(null)
  // The dialog that moves to the other mode of the interface, opened from the chip of the title bar.
  const modeDialog = ref(false)
  // A link to one server the advanced mode offers to add.
  const linkServer = ref<{ link: string; server: Server; profile: Profile | null } | null>(null)
  // «New profile» and the profile editor of the advanced mode.
  const profilePicker = ref<ProfileTarget | null>(null)
  const profileEdit = ref<ProfileEdit | null>(null)
  // A profile the search picked: «Profiles» shows its group and selects it.
  const focusServer = ref('')
  // The label of a setting the search picked: its page of «Settings» brings it into sight.
  const focusSetting = ref('')
  // The settings the core is applying now, with the values they get: their controls show these until it answers.
  const applying = ref<Partial<SettingsFields>>({})
  return {
    addSubscription,
    addPrefill,
    linkPreset,
    replacedPreset,
    knownSubscription,
    focusGroup,
    linkAgain,
    logs,
    proxy,
    notice,
    updatingGroups,
    subscriptionBatch,
    modeDialog,
    linkServer,
    profilePicker,
    profileEdit,
    focusServer,
    focusSetting,
    applying,
  }
})
