import { appControls } from '@/platform'
import { MethodQRScan } from '@/platform/core-types'
import { useCoreStore } from '@/stores/core'

// Excluding the window from capture is shared by all views. Do not restore it during another scan.
let available = Promise.resolve()

export function useScanScreen() {
  const core = useCoreStore()

  async function capture(current: () => boolean): Promise<string[]> {
    if (!current()) return []
    await appControls.excludeFromCapture(true).catch(() => undefined)
    try {
      if (!current()) return []
      // The compositor takes the window out with its next frame.
      await new Promise((resolve) => setTimeout(resolve, 150))
      if (!current()) return []
      return (await core.core().call(MethodQRScan)).texts
    } finally {
      await appControls.excludeFromCapture(false).catch(() => undefined)
    }
  }

  return async (current: () => boolean): Promise<string[]> => {
    const result = available.then(() => capture(current))
    available = result.then(() => undefined, () => undefined)
    const texts = await result
    return current() ? texts : []
  }
}
