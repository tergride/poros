import { defineStore } from 'pinia'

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

interface UiState {
  addSubscription: boolean
  addPrefill: AddPrefill | null
  linkPreset: IncomingPreset | null
  // The preset an import has just replaced: an editor that has it open shows the new one.
  replacedPreset: { id: string } | null
  // The ID of a subscription a link brought again: the dialog offers to update it or to show it.
  knownSubscription: string
  // A group to open and bring into sight in the list of the mode.
  focusGroup: string
  // The ID of a subscription whose link was saved on another computer: the dialog takes the link again.
  linkAgain: string
  logs: boolean
  // The address and the links of the local proxy, from the app menu, the portal or the settings.
  proxy: boolean
  notice: Notice | null
  updatingGroups: Set<string>
  subscriptionBatch: { current: number; total: number } | null
  // The dialog that moves to the other mode of the interface, opened from the chip of the title bar.
  modeDialog: boolean
  // A link to one server the advanced mode offers to add.
  linkServer: { link: string; server: Server; profile: Profile | null } | null
  // «New profile» and the profile editor of the advanced mode.
  profilePicker: ProfileTarget | null
  profileEdit: ProfileEdit | null
  // A profile the search picked: «Profiles» shows its group and selects it.
  focusServer: string
  // The label of a setting the search picked: its page of «Settings» brings it into sight.
  focusSetting: string
  // The settings the core is applying now, with the values they get: their controls show these until it answers.
  applying: Partial<SettingsFields>
}

/** The dialogs any screen can open, from the app menu, a button or a link: they live once, in the app shell. */
export const useUiStore = defineStore('ui', {
  state: (): UiState => ({
    addSubscription: false,
    addPrefill: null,
    linkPreset: null,
    replacedPreset: null,
    knownSubscription: '',
    focusGroup: '',
    linkAgain: '',
    logs: false,
    proxy: false,
    notice: null,
    updatingGroups: new Set<string>(),
    subscriptionBatch: null,
    modeDialog: false,
    linkServer: null,
    profilePicker: null,
    profileEdit: null,
    focusServer: '',
    focusSetting: '',
    applying: {},
  }),
})
