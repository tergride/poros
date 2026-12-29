import { ref, shallowReactive, watch, type Ref } from 'vue'

import type { CoreClient } from '@/platform'
import { MethodOTPCode, MethodOTPList, type OTPCode } from '@/platform/core-types'

export function createCoreOtp(client: () => CoreClient, generation: Ref<number>) {
  const otp = ref<OTPCode[]>([])
  const pending = shallowReactive(new Map<string, Promise<OTPCode>>())
  let refreshing = false
  watch(generation, () => {
    pending.clear()
    refreshing = false
  }, { flush: 'sync' })

  // The tray and the tab can ask for the same HOTP. Each separate RPC would advance the counter.
  function requestOtp(id: string): Promise<OTPCode> {
    const active = pending.get(id)
    if (active) return active
    const request = client().call(MethodOTPCode, { id }).finally(() => {
      if (pending.get(id) === request) pending.delete(id)
    })
    pending.set(id, request)
    return request
  }

  async function refreshOtp(now: number, current: () => boolean): Promise<void> {
    if (refreshing || !current() || !otp.value.some((c) => c.until > 0 && c.until <= now)) return
    const epoch = generation.value
    const previous = otp.value
    refreshing = true
    try {
      // A failed refresh is retried on the next tick.
      const codes = await client().call(MethodOTPList).catch(() => undefined)
      if (codes && current() && otp.value === previous) otp.value = codes
    } finally {
      if (generation.value === epoch) refreshing = false
    }
  }

  return { otp, requestOtp, refreshOtp, otpPending: (id: string) => pending.has(id) }
}
