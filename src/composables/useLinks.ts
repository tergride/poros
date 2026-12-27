import { onScopeDispose, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'

import { reasonOf } from '@/composables/useReason'
import { onLinks } from '@/platform'
import { LinkPreset, LinkServer, MethodLinksParse, MethodPresetsRead, ReasonInvalidLink } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'

/**
 * `poros://` links from the command line and from later starts. Each one opens a dialog and adds nothing on its
 * own. They wait for the core and for the end of the first setup, then come one at a time: the next one waits until
 * the dialog of the one before has opened and closed again.
 */
export function useLinks(): void {
  const core = useCoreStore()
  const ui = useUiStore()
  const route = useRoute()
  const { t } = useI18n()
  const queue = ref<string[]>([])
  // A pending read blocks the queue only for the core that started it.
  const opening = ref<number>()

  async function open(link: string): Promise<void> {
    const generation = core.generation
    opening.value = generation
    const current = () => opening.value === generation && core.generation === generation && core.ready
    try {
      const info = await core.core().call(MethodLinksParse, { link })
      if (!current()) return
      if (info.kind === LinkPreset && info.preset) {
        const preset = await core.core().call(MethodPresetsRead, { link })
        if (current()) ui.linkPreset = { ...preset, link }
        return
      }
      // The advanced mode offers to add the server; the simple mode adds none by hand: the add dialog tries the link
      // and says so.
      if (info.kind === LinkServer && info.server && core.settings?.uiMode === 'advanced') {
        ui.linkServer = { link, server: info.server, profile: info.profile ?? null }
        return
      }
      if (info.kind === LinkServer) {
        ui.addPrefill = { url: link, name: '', check: true }
        ui.addSubscription = true
        return
      }
      if (info.groupId) {
        if (core.groups.some((g) => g.id === info.groupId)) ui.knownSubscription = info.groupId
        else ui.notice = { tone: 'warn', text: t('links.removed') }
        return
      }
      ui.addPrefill = { url: info.url, name: info.name, check: false }
      ui.addSubscription = true
    } catch (error) {
      if (!current()) return
      // A poros:// link Poros cannot read is no subscription to try; any other link the add dialog tries and says
      // what is wrong with it, a link to one server included.
      if (/^(poros|throne):/i.test(link) && reasonOf(error) === ReasonInvalidLink) {
        ui.notice = { tone: 'warn', text: t('links.unknown') }
        return
      }
      ui.addPrefill = { url: link, name: '', check: true }
      ui.addSubscription = true
    } finally {
      if (opening.value === generation) opening.value = undefined
    }
  }

  watch(
    () => [
      queue.value.length, core.loaded && core.ready, route.path, ui.addSubscription,
      ui.linkPreset, ui.linkServer, ui.knownSubscription, opening.value === core.generation,
    ] as const,
    ([waiting, loaded, path, adding, preset, server, known, busyOpening]) => {
      const busy = !loaded || path === '/' || adding || preset || server || known || busyOpening
      if (!waiting || busy) return
      const link = queue.value.shift()
      if (!link) return
      void open(link)
    },
  )

  const stop = onLinks((links) => queue.value.push(...links))
  onScopeDispose(() => {
    opening.value = undefined
    stop()
  })
}
