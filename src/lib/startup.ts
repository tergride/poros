import { appControls } from '@/platform'

/** Measure the page independently of the shell. Only durations go to the log. */
export function observeStartup(): void {
  if (!('__TAURI_INTERNALS__' in window) || document.hidden) return
  const interval = 100
  const start = performance.now()
  let last = start
  let delay = 0
  let at = 0
  let input: number | undefined
  const onPress = (event: MouseEvent) => {
    input = Math.max(input ?? 0, performance.now() - event.timeStamp)
  }
  document.addEventListener('mousedown', onPress, true)
  const timer = window.setInterval(() => {
    const now = performance.now()
    const late = now - last - interval
    if (late > delay) {
      delay = late
      at = last - start
    }
    last = now
    if (now - start < 15_000 && !document.hidden) return
    window.clearInterval(timer)
    document.removeEventListener('mousedown', onPress, true)
    appControls.log(
      `startup: longest page timer delay ${Math.round(delay)} ms at +${Math.round(at)} ms` +
        (input === undefined ? '' : `, mouse delay ${Math.round(input)} ms`),
    )
  }, interval)
}
