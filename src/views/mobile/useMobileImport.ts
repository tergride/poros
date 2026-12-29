import { computed, onScopeDispose, type Ref, ref, watch } from 'vue'

import { mobile, type Preview, type PreviewRequest } from './client'

async function discard(token: string, action: 'discard' | 'discardShare' = 'discard') {
  try { await mobile({ action, token }) }
  catch { /* The owning Android screen may already be gone. */ }
}

export function useMobileImport(panel: Readonly<Ref<string>>, pendingShare: () => string | undefined) {
  const preview = ref<Preview>()
  const incoming = ref('')
  const shareCurrent = computed(() => incoming.value === pendingShare())
  const routing = ref(false)
  const text = ref('')
  const name = ref('')
  const password = ref('')
  let revision = 0

  function clear(next = '') {
    revision++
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

  async function review(request: PreviewRequest) {
    const current = revision
    const result = await mobile<Preview>(request)
    if (current !== revision) {
      void discard(result.token)
      return
    }
    preview.value = result
    return result.kind === 'link' || result.kind === 'subscriptionLink' ? 'linkType' : 'review'
  }

  async function confirm() {
    const selected = preview.value
    if (!selected || panel.value !== 'review') return
    await mobile({ action: 'confirm', token: selected.token, routing: routing.value })
    if (preview.value !== selected) return
    preview.value = undefined
    return selected.count
  }

  async function paste() {
    const current = revision
    const clip = await mobile<{ text: string }>({ action: 'paste' })
    if (current !== revision) return
    if (!clip.text) return false
    text.value = clip.text
    return true
  }

  async function save() {
    const current = revision
    await mobile({ action: 'backup', password: password.value })
    return current === revision
  }

  return { preview, incoming, shareCurrent, routing, text, name, password, review, confirm, paste, save }
}
