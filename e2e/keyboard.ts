import { type Locator, type Page, expect } from '@playwright/test'

export function recordFocus(): void {
  const w = window as unknown as { porosFocus: Element[] }
  w.porosFocus = []
  document.addEventListener('focusin', (event) => w.porosFocus.push(event.target as Element), true)
}

/** Presses Tab, or Shift+Tab, until the element has the focus; fails when it never gets it. */
export async function tabTo(page: Page, target: Locator, back = false): Promise<void> {
  await expect(target).toBeVisible()
  for (let i = 0; i < 100; i++) {
    if (await target.evaluate((el) => el === document.activeElement || el.contains(document.activeElement))) return
    await page.keyboard.press(back ? 'Shift+Tab' : 'Tab')
  }
  throw new Error(`Tab does not reach ${target.toString()}`)
}

/** Where the focus is, and whether it stays in the open dialog. Runs in the page. */
function focusState(): { where: string; inDialog: boolean | null } {
  const focused = document.activeElement
  const dialog = document.querySelector('[role="dialog"]')
  const where = !focused || focused === document.body ? 'body' : `<${focused.tagName.toLowerCase()}> «${(focused.textContent || focused.getAttribute('aria-label') || '').trim().slice(0, 40)}»`
  return { where, inDialog: dialog ? !!focused && focused !== document.body && dialog.contains(focused) : null }
}

/**
 * What a click reaches and Tab does not, on the screen or in its open dialog: controls, links, fields and whatever has
 * a pointer for a cursor. A control counts as reached when it, a box around it or a control inside it had the focus,
 * or, in a group the arrows move through (radios, tabs), when another of the group had it. Runs in the page.
 */
function unreached(): string[] {
  const reached = (window as unknown as { porosFocus: Element[] }).porosFocus
  const scope = document.querySelector('[role="dialog"]') ?? document.body
  const roles = ['button', 'link', 'switch', 'checkbox', 'radio', 'tab', 'combobox', 'menuitem', 'option', 'textbox', 'slider']
  const native = 'a[href], button, input:not([type="hidden"]), select, textarea, [contenteditable="true"]'
  const groups = '[role="radiogroup"], [role="tablist"], [role="toolbar"], [role="group"], [role="listbox"], [role="menu"], [role="grid"]'
  const shown = (el: Element) => {
    const box = el.getBoundingClientRect()
    return box.width > 1 && box.height > 1 && el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true }) && !el.closest('[inert], [aria-hidden="true"]')
  }
  const interactive = (el: Element) => {
    if (el.matches(':disabled, [aria-disabled="true"]')) return false
    if (el.matches(native) || roles.includes(el.getAttribute('role') ?? '')) return true
    if (el.matches('[tabindex]') && el.getAttribute('tabindex') !== '-1' && el.getAttribute('role') !== 'dialog') return true
    // Something clicked without being a control: the topmost box with the pointer, as the cursor is inherited.
    return getComputedStyle(el).cursor === 'pointer' && !!el.parentElement && getComputedStyle(el.parentElement).cursor !== 'pointer'
  }
  const ok = (el: Element) => {
    if (reached.some((r) => r === el || r.contains(el) || el.contains(r))) return true
    const group = el.closest(groups)
    return !!group && reached.some((r) => group.contains(r))
  }
  return [...scope.querySelectorAll('*')]
    .filter((el) => shown(el) && interactive(el) && !ok(el))
    .map((el) => {
      const id = el.getAttribute('data-testid')
      const text = (el.textContent || el.getAttribute('aria-label') || '').replace(/\s+/g, ' ').trim().slice(0, 50)
      return `<${el.tagName.toLowerCase()}${id ? ` ${id}` : ''}> «${text}»`
    })
}

/**
 * The focus after a key: a number for the element, where it is, whether it is in the open dialog and whether it shows
 * the focus with an outline, a ring or a style of its own (a field shows its caret). Runs in the page.
 */
function focusStep(): { id: string; where: string; inDialog: boolean | null; shown: boolean } {
  const w = window as unknown as { porosWalk?: WeakMap<Element, number>; porosNext?: number; porosFocus: Element[] }
  w.porosWalk ??= new WeakMap()
  const focused = document.activeElement
  const dialog = document.querySelector('[role="dialog"]')
  const inDialog = dialog ? !!focused && focused !== document.body && dialog.contains(focused) : null
  if (!focused || focused === document.body) return { id: 'body', where: 'body', inDialog, shown: true }
  // Tab in a dialog with one button keeps it focused without firing focusin.
  w.porosFocus.push(focused)
  if (!w.porosWalk.has(focused)) w.porosWalk.set(focused, (w.porosNext = (w.porosNext ?? 0) + 1))
  const id = focused.getAttribute('data-testid')
  const label = (focused.textContent || focused.getAttribute('aria-label') || '').replace(/\s+/g, ' ').trim().slice(0, 40)
  const where = `<${focused.tagName.toLowerCase()}${id ? ` ${id}` : ''}> «${label}»`
  const style = getComputedStyle(focused)
  const outline = style.outlineStyle !== 'none' && parseFloat(style.outlineWidth) > 0 && !/^rgba\(.*,\s*0\)$|transparent/.test(style.outlineColor)
  const field = focused.matches('input:not([type="checkbox"]):not([type="radio"]), textarea, [contenteditable="true"]')
  // A border of its own on the focus, as the lists of choices have, is declared by a class, or by the box around it.
  const declared =
    /(^|\s)focus(-visible)?:/.test(focused.getAttribute('class') ?? '') ||
    /focus-within:|has-\[:focus/.test(focused.parentElement?.getAttribute('class') ?? '')
  return { id: String(w.porosWalk.get(focused)), where, inDialog, shown: field || outline || declared || style.boxShadow !== 'none' }
}

/**
 * Tabs once around the screen, or around its open dialog: what Tab did not reach and where the focus did not show; in a
 * dialog, where the focus left it, going forward or back.
 */
export async function keyboardProblems(page: Page, name: string): Promise<string[]> {
  const inDialog = (await page.evaluate(focusState)).inDialog !== null
  await page.evaluate(() => ((window as unknown as { porosFocus: Element[] }).porosFocus = []))
  const lost: string[] = []
  let first = ''
  let last = ''
  for (let i = 0; i < 200; i++) {
    await page.keyboard.press('Tab')
    const state = await page.evaluate(focusStep)
    if (inDialog && !state.inDialog) lost.push(`${name}: Tab took the focus out of the dialog to ${state.where}`)
    if (state.id === 'body') continue
    if (state.id === first) break
    if (state.id === last) {
      lost.push(`${name}: Tab stays on ${state.where}`)
      break
    }
    if (!state.shown) lost.push(`${name}: the focus does not show on ${state.where}`)
    first ||= state.id
    last = state.id
  }
  if (inDialog) {
    for (let i = 0; i < 3; i++) {
      await page.keyboard.press('Shift+Tab')
      const state = await page.evaluate(focusState)
      if (!state.inDialog) lost.push(`${name}: Shift+Tab took the focus out of the dialog to ${state.where}`)
    }
  }
  const missed = (await page.evaluate(unreached)).map((what) => `${name}: Tab does not reach ${what}`)
  return [...lost, ...missed]
}

export async function tabAround(page: Page, name: string): Promise<void> {
  expect(await keyboardProblems(page, name)).toEqual([])
}

/** An open dialog: the focus is inside it, Tab goes around it, Escape closes it. */
export async function dialogByKeyboard(page: Page, dialog: Locator, name: string): Promise<void> {
  await expect(dialog).toBeVisible()
  expect((await page.evaluate(focusState)).inDialog, `${name} takes the focus when it opens`).toBe(true)
  await tabAround(page, name)
  await page.keyboard.press('Escape')
  await expect(dialog, `${name} closes with Escape`).toBeHidden()
}
