import { type Ref, computed, ref, watch } from 'vue'

// Both lists use fixed-height rows. Keep a margin on either side for wheel scrolling and Tab.
export function useVirtualRows<T>(root: Ref<HTMLElement | null>, rows: Ref<T[]>, height: number) {
  const virtual = computed(() => rows.value.length > 80)
  const first = ref(0)
  const size = ref(40)
  const start = computed(() => virtual.value ? Math.min(first.value, Math.max(0, rows.value.length - size.value)) : 0)
  const visible = computed(() => virtual.value ? rows.value.slice(start.value, start.value + size.value) : rows.value)
  const before = computed(() => start.value * height)
  const after = computed(() => (rows.value.length - start.value - visible.value.length) * height)

  watch([root, virtual], ([element, enabled], _, cleanup) => {
    const box = element?.closest<HTMLElement>('[data-row-viewport]')
    if (!box || !element || !enabled) return
    const update = () => {
      // The simple view shares one scroller across groups with variable-height headers.
      const bounds = box.getBoundingClientRect()
      const zoom = bounds.height / box.offsetHeight || 1
      const top = (bounds.top - element.getBoundingClientRect().top) / zoom
      first.value = Math.max(0, Math.floor(top / height) - 8)
      size.value = Math.ceil(box.clientHeight / height) + 17
    }
    const observer = new ResizeObserver(update)
    observer.observe(box)
    observer.observe(box.firstElementChild ?? box)
    box.addEventListener('scroll', update)
    update()
    cleanup(() => {
      observer.disconnect()
      box.removeEventListener('scroll', update)
    })
  }, { flush: 'post' })

  // The sticky table header stays above the first visible profile.
  function reveal(index: number): void {
    const element = root.value
    const box = element?.closest<HTMLElement>('[data-row-viewport]')
    if (!element || !box || index < 0) return
    const top = index * height
    const header = element.previousElementSibling?.clientHeight ?? 0
    if (top < box.scrollTop) box.scrollTop = top
    else if (top + height + header > box.scrollTop + box.clientHeight) box.scrollTop = top + height + header - box.clientHeight
  }

  return { visible, before, after, start, reveal }
}
