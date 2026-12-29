import { computed, onScopeDispose, ref, watch } from 'vue'

import { mobile, type Preview, type PreviewRequest } from './client'
import type { MobilePanel } from './useMobilePanel'

async function discard(token: string, action: 'discard' | 'discardShare' = 'discard') {
  try { await mobile({ action, token }) }
  catch { /* The owning Android screen may already be gone. */ }
}

export function useMobileImport({ panel, request }: MobilePanel, pendingShare: () => string | undefined) {
  const preview = ref<Preview>()
  const incoming = ref('')
  const shareCurrent = computed(() => incoming.value === pendingShare())
  const routing = ref(false)
  const text = ref('')
  const name = ref('')
  const password = ref('')

  function clear(next = '') {
    password.value = ''
    if (next !== 'server' && next !== 'subscription') text.value = name.value = ''
    if (next !== 'review') routing.value = false
    if (next !== 'review' && next !== 'linkType' && preview.value) {
      void discard(preview.value.token)
      preview.value = undefined
    }
  }

  watch(panel, (next, previous) => {
    if (previous === 'incoming' && next !== 'review' && next !== 'linkType') {
      void discard(incoming.value, 'discardShare')
    }
    clear(next)
  }, { flush: 'sync' })
  onScopeDispose(() => clear())

  async function review(input: PreviewRequest) {
    const result = await request(mobile<Preview>(input), preview => { void discard(preview.token) })
    if (!result) return
    const next = result.value
    preview.value = next
    return next.kind === 'link' || next.kind === 'subscriptionLink' ? 'linkType' : 'review'
  }

  async function confirm() {
    const selected = preview.value
    if (!selected || panel.value !== 'review') return
    const result = await request(mobile({ action: 'confirm', token: selected.token, routing: routing.value }))
    if (!result || preview.value !== selected) return
    preview.value = undefined
    return selected.count
  }

  async function paste() {
    const clip = await request(mobile<{ text: string }>({ action: 'paste' }))
    if (!clip) return
    if (!clip.value.text) return false
    text.value = clip.value.text
    return true
  }

  async function save() {
    return !!await request(mobile({ action: 'backup', password: password.value }))
  }

  return { preview, incoming, shareCurrent, routing, text, name, password, review, confirm, paste, save }
}
