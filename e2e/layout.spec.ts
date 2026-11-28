import { readFileSync } from 'node:fs'

import { type Page, expect, test } from '@playwright/test'

import type en from '../src/i18n/en.json'

// Every screen of both modes in both languages at the smallest, the default and a large window, and with the large text
// of the settings in the first two, against the core in memory: no warning or error in the console (vue-i18n warns of
// a missing message), nothing wider or higher than the window, no control or menu past its edge, no
// text cut off where the screen does not end it with «…», no phrase pressed into a column of single words, and no
// Russian text in English. The screens a long name stretches are checked once more with the long names a subscription
// and its user give. Screenshots of the smallest window go to test-results/shots.

// Each language and size goes through the wizard on its own page, so they run side by side.
test.describe.configure({ mode: 'parallel' })

// Both languages have the keys of en.json: src/i18n/messages.test.ts checks it.
const strings = (lang: string) =>
  JSON.parse(readFileSync(new URL(`../src/i18n/${lang}.json`, import.meta.url), 'utf8')) as typeof en

const languages = [
  { lang: 'ru', locale: 'ru-RU' },
  { lang: 'en', locale: 'en-US' },
]
// The smallest window the shell allows, the one it opens with, and a large screen; the large text of the settings in
// the first two.
const sizes = [
  { width: 900, height: 600, large: false },
  { width: 1180, height: 760, large: false },
  { width: 1920, height: 1080, large: false },
  { width: 900, height: 600, large: true },
  { width: 1180, height: 760, large: true },
]

// The sections of the advanced mode with the tabs in their routes (src/router.ts); the settings pages of each mode are
// taken from its navigation.
const advancedScreens = [
  '/adv/profiles',
  '/adv/connections',
  '/adv/routing/rules',
  '/adv/routing/rules/hardened',
  '/adv/routing/endpoints',
  '/adv/routing/warp',
  '/adv/routing/common',
  '/adv/logs',
  '/adv/stats/now',
  '/adv/stats/traffic',
  '/adv/tools/otp',
  '/adv/tools/misc',
]

/** What a screen shows wrong at this size. Runs in the page, so it carries everything it needs. */
function layoutProblems(): string[] {
  const problems: string[] = []
  const describe = (el: Element) => {
    const id = el.getAttribute('data-testid')
    const text = (el.textContent ?? '').replace(/\s+/g, ' ').trim().slice(0, 50)
    return `<${el.tagName.toLowerCase()}${id ? ` ${id}` : ''}> «${text}»`
  }

  const root = document.scrollingElement ?? document.documentElement
  if (root.scrollWidth > root.clientWidth) problems.push(`the page is ${root.scrollWidth}px wide in ${root.clientWidth}px`)
  if (root.scrollHeight > root.clientHeight) problems.push(`the page is ${root.scrollHeight}px high in ${root.clientHeight}px`)

  // A table of data scrolls sideways when its columns do not fit: its box is there for that.
  for (const el of document.body.querySelectorAll('*')) {
    const style = getComputedStyle(el)
    if ((style.overflowX !== 'auto' && style.overflowX !== 'scroll') || el.querySelector(':scope > table')) continue
    if (el.clientWidth > 0 && el.scrollWidth > el.clientWidth + 1) {
      problems.push(`scrolls sideways, ${el.scrollWidth}px in ${el.clientWidth}px: ${describe(el)}`)
    }
  }

  // Text cut by a box that hides its overflow, unless the box ends it with «…» or fades it out on purpose.
  const range = document.createRange()
  const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT)
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const parent = node.parentElement
    if (!node.textContent?.trim() || !parent || ['TEXTAREA', 'OPTION', 'SCRIPT', 'STYLE'].includes(parent.tagName)) continue
    if (!parent.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) continue
    range.selectNodeContents(node)
    const text = range.getBoundingClientRect()
    if (text.width === 0 || text.height === 0) continue
    // A phrase pressed into a narrow column by its neighbours reads a word or two per line.
    const lines = new Set([...range.getClientRects()].map((line) => Math.round(line.top))).size
    if (lines >= 3 && node.textContent.trim().split(/\s+/).length / lines <= 2.5) {
      problems.push(`text pressed into ${Math.round(text.width)}px, ${lines} lines: ${describe(parent)}`)
    }
    let sideways = true
    let downwards = true
    for (let el: Element | null = parent; el && el !== document.body && (sideways || downwards); el = el.parentElement) {
      const style = getComputedStyle(el)
      const box = el.getBoundingClientRect()
      // The rectangles are in the pixels of the window, the sizes of a box in its own: they differ under the zoom of
      // the large text.
      const scale = el instanceof HTMLElement && el.offsetWidth > 0 ? box.width / el.offsetWidth : 1
      const left = box.left + el.clientLeft * scale
      const top = box.top + el.clientTop * scale
      const width = el.clientWidth * scale
      const height = el.clientHeight * scale
      const clips = (overflow: string) => overflow === 'hidden' || overflow === 'clip'
      const faded = style.maskImage !== 'none' && style.maskImage !== ''
      // A box of a pixel or two hides text for screen readers only.
      const tiny = el.clientWidth <= 2 || el.clientHeight <= 2
      if (sideways && style.overflowX !== 'visible') {
        sideways = false
        const cut = text.right > left + width + 1 || text.left < left - 1
        const seen = text.left < left + width && text.right > left
        if (clips(style.overflowX) && cut && seen && !tiny && !faded && style.textOverflow !== 'ellipsis') {
          problems.push(`text cut at the side: ${describe(parent)} in ${describe(el)}`)
        }
      }
      if (downwards && style.overflowY !== 'visible') {
        downwards = false
        // A few pixels are the room of the font above and below its letters.
        const cut = text.bottom > top + height + 4
        const seen = text.top < top + height
        const clamped = style.getPropertyValue('-webkit-line-clamp') !== 'none'
        if (clips(style.overflowY) && cut && seen && !tiny && !faded && !clamped) {
          problems.push(`text cut at the bottom: ${describe(parent)} in ${describe(el)}`)
        }
      }
    }
  }

  // A control, a dialog or a menu past the edge of the window, which no scrolling box brings into view.
  for (const el of document.body.querySelectorAll('button, a, input, [role="dialog"], [role="menu"], [role="listbox"]')) {
    const box = el.getBoundingClientRect()
    if (box.width === 0 || box.height === 0 || !el.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true })) continue
    if (box.right <= innerWidth + 1 && box.bottom <= innerHeight + 1 && box.left >= -1 && box.top >= -1) continue
    let scrolled = false
    for (let up = el.parentElement; up && !scrolled; up = up.parentElement) {
      const style = getComputedStyle(up)
      scrolled = ['auto', 'scroll'].includes(style.overflowX) || ['auto', 'scroll'].includes(style.overflowY)
    }
    if (!scrolled) problems.push(`past the edge of the window: ${describe(el)}`)
  }
  return problems
}

test('the layout check finds cut text and sideways scrolling, and lets «…» and hidden text be', async ({ page }) => {
  await page.setContent(`
    <body style="margin:0;font:14px sans-serif">
      <div style="width:60px;overflow:hidden;white-space:nowrap"><span>cut at the side of its box</span></div>
      <div style="width:60px;overflow:hidden;white-space:nowrap;text-overflow:ellipsis">ends with an ellipsis</div>
      <div style="width:120px;height:18px;overflow:hidden">a second line under the first one is cut</div>
      <div style="width:60px;overflow:auto"><div style="width:200px">wide</div></div>
      <span style="position:absolute;width:1px;height:1px;overflow:hidden;white-space:nowrap">for screen readers</span>
      <div style="display:none;width:10px;overflow:hidden;white-space:nowrap">not shown</div>
      <div style="display:flex;width:300px"><span>a hint of a few short words</span><b style="flex:none;width:260px"></b></div>
      <button style="position:fixed;left:-500px;top:0">past the edge</button>
      <div style="position:fixed;left:-500px;top:40px;width:100px;height:20px;overflow:auto"><button>scrolls into view</button></div>
    </body>`)
  const found = await page.evaluate(layoutProblems)
  expect(found).toEqual([
    expect.stringMatching(/^scrolls sideways, 200px in 60px/),
    expect.stringMatching(/^text cut at the side: <span> «cut at the side/),
    expect.stringMatching(/^text cut at the bottom: <div> «a second line/),
    expect.stringMatching(/^text pressed into \d+px, \d lines: <span> «a hint of a few/),
    expect.stringMatching(/^past the edge of the window: <button> «past the edge»/),
  ])
})

/**
 * A backup of the page's own data with the long names providers and users give: of a subscription with its quota
 * running out, of its servers, of the chosen preset and of a code of OTP. Restored on the open backup page of the
 * simple mode, the long server is chosen.
 */
async function restoreLongNames(page: Page): Promise<void> {
  type Backup = {
    groups: { name: string; upload: number; download: number; total: number; expire: number }[]
    servers: { server: { id: string; name: string; country: string; host: string; latency: number }; profile: { name: string; server: string } }[]
    presets: unknown[]
    otp: unknown[]
    settings: { server: string; preset: string }
  }
  const saving = page.waitForEvent('download')
  await page.getByTestId('backup-create').click()
  const file = JSON.parse(readFileSync(await (await saving).path(), 'utf8')) as Backup
  const group = file.groups[0]!
  Object.assign(group, {
    name: 'A very long name of the subscription of a VPN provider with servers all over the world',
    upload: 3_100_000_000,
    download: 94_600_000_000,
    total: 100_000_000_000,
    expire: Date.now() + 2 * 24 * 3600 * 1000,
  })
  const long = [
    ['United States · Los Angeles · Premium 10 Gbit/s · Netflix · YouTube · ChatGPT', 'US', 'us-la-premium-10g.edge.provider-with-long-domain.example.com'],
    ['Russia — Moscow, a spare server to get around blocks (TCP only, no UDP)', 'RU', 'msk.example.com'],
  ] as const
  long.forEach(([name, country, host], i) => {
    const pair = file.servers[i]!
    Object.assign(pair.server, { name, country, host, latency: 168 })
    Object.assign(pair.profile, { name, server: host })
  })
  const rule = (kind: string, value: string, action: string) => ({ name: '', conditions: [{ kind, values: [value] }], invert: false, off: false, action })
  file.presets = [
    {
      id: 'long',
      builtin: false,
      basedOn: 'all',
      name: 'My own rules for work, games, video and everything else on this computer',
      advanced: false,
      rules: [rule('suffix', 'a-very-long-subdomain-name.of-a-service-with-a-long-domain.example.com', 'proxy'), rule('processName', 'steam.exe', 'direct')],
      dns: '',
      directDns: '',
      default: '',
      inherited: [
        { name: 'Route DNS', action: 'dns', first: true },
        { name: 'Local networks', action: 'direct', first: false },
      ],
    },
  ]
  file.otp = [
    {
      id: 'long',
      name: 'Corporate VPN with a very long name of the service',
      account: 'ivan.petrov.very.long.account.name@corporation-with-long-domain.example.com',
      secret: 'JBSWY3DPEHPK3PXP',
      kind: 'totp',
      algorithm: 'SHA1',
      digits: 6,
      period: 30,
      counter: 0,
    },
  ]
  file.settings.server = file.servers[0]!.server.id
  file.settings.preset = 'long'
  const buffer = Buffer.from(JSON.stringify(file))
  await page.getByTestId('backup-file').setInputFiles({ name: 'poros-backup.json', mimeType: 'application/json', buffer })
  await page.getByTestId('restore-confirm').click()
  await expect(page.getByTestId('backup-restored')).toBeVisible()
}

for (const { lang, locale } of languages) {
  const s = strings(lang)
  for (const size of sizes) {
    const where = `${lang}-${size.width}${size.large ? '-large' : ''}`
    const viewport = { width: size.width, height: size.height }

    test.describe(`${lang}, ${size.width}×${size.height}${size.large ? ', large text' : ''}`, () => {
      test.use({ locale, viewport })

      let problems: string[] = []

      test.beforeEach(({ page }) => {
        problems = []
        page.on('console', (message) => {
          if (message.type() === 'error' || message.type() === 'warning') problems.push(`console ${message.type()}: ${message.text()}`)
        })
        page.on('pageerror', (error) => problems.push(`page error: ${error.message}`))
      })

      test.afterEach(() => {
        expect(problems, 'the problems of the screens').toEqual([])
      })

      /** Checks the screen as it is now; names it in the problems and in its screenshot. */
      async function check(page: Page, name: string): Promise<void> {
        await page.evaluate(async () => {
          await document.fonts.ready
          await new Promise((resolve) => setTimeout(resolve, 100))
          await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)))
        })
        expect(await page.evaluate(() => document.documentElement.lang)).toBe(lang)
        const found = await page.evaluate(layoutProblems)
        if (lang === 'en') {
          const russian = await page.evaluate(() => document.body.innerText.match(/[^\n]*[\u0400-\u04ff][^\n]*/g) ?? [])
          found.push(...russian.map((line) => `Russian text in English: ${line.slice(0, 80)}`))
        }
        problems.push(...found.map((problem) => `${name}: ${problem}`))
        if (size.width === 900 || found.length > 0) {
          await page.screenshot({ path: `test-results/shots/layout-${where}-${name}.png`, animations: 'disabled' })
        }
      }

      /** Opens a screen through the router of the page, as a link in the window would. */
      async function visit(page: Page, path: string, checked = true): Promise<void> {
        const reached = await page.evaluate(async (to) => {
          type Router = { push(to: string): Promise<unknown>; currentRoute: { value: { path: string } } }
          const app = (document.querySelector('#app') as { __vue_app__?: { config: { globalProperties: { $router: Router } } } } | null)
            ?.__vue_app__
          const router = app!.config.globalProperties.$router
          await router.push(to)
          return router.currentRoute.value.path
        }, path)
        expect(reached, `${path} is a screen of this mode`).toBe(path)
        if (checked) await check(page, path.slice(1).replaceAll('/', '-'))
      }

      async function throughWizard(page: Page, checked: boolean): Promise<void> {
        const step = async (name: string) => (checked ? check(page, name) : undefined)
        const next = page.getByRole('button', { name: s.common.next, exact: true })
        await page.goto('/')
        await expect(page.getByTestId('wizard-mode-simple')).toBeVisible()
        await step('wizard-1')
        await next.click()
        const link = page.getByLabel(s.wizard.subscription.label, { exact: true })
        await expect(link).toBeVisible()
        await step('wizard-2')
        await link.fill('https://sub.example.com/u/8f3a2c')
        await link.press('Enter')
        await expect(page.getByTestId('link-found')).toBeVisible()
        await step('wizard-2-found')
        await next.click()
        await expect(page.getByTestId('wizard-links')).toBeVisible()
        await step('wizard-3')
        await next.click()
        await expect(page.getByRole('radiogroup', { name: s.wizard.steps.routing })).toBeVisible()
        await step('wizard-4')
        await page.getByRole('button', { name: s.common.done, exact: true }).click()
        await expect(page.getByTestId('portal')).toBeVisible()
      }

      /** The large text of «Appearance», which the settings of both modes share. */
      async function largeText(page: Page): Promise<void> {
        await visit(page, '/settings/look', false)
        await page.getByRole('combobox', { name: s.settings.look.textSize, exact: true }).click()
        await page.getByRole('option', { name: s.settings.look.large, exact: true }).click()
        await expect(page.locator('html')).toHaveClass(/text-large/)
      }

      const pagesIn = (page: Page, prefix: string) =>
        page.evaluate(
          (start) => [...new Set([...document.querySelectorAll('a[href]')].map((a) => a.getAttribute('href')!.slice(1)))].filter((h) => h.startsWith(start)),
          prefix,
        )

      test('the simple mode', async ({ page }) => {
        test.setTimeout(60_000)
        await throughWizard(page, !size.large)
        if (size.large) {
          await largeText(page)
          for (const step of [1, 2, 3, 4]) await visit(page, `/wizard/${step}`)
          await visit(page, '/main', false)
        }
        await check(page, 'main')

        await visit(page, '/settings/conn')
        const settings = await pagesIn(page, '/settings/')
        expect(settings).toContain('/settings/presets')
        for (const path of settings) await visit(page, path)

        // The editor of a preset: a copy of the first one, not saved.
        await visit(page, '/settings/presets')
        await page.getByTestId('preset-copy').first().click()
        await page.getByTestId('new-preset-create').click()
        await expect(page.getByTestId('preset-name')).toBeVisible()
        await check(page, 'preset')

        // The question of an import under a taken name, with a long one.
        const named = JSON.stringify({ kind: 'poros-preset', v: 1, name: 'A long name of a preset with rules for many sites and programs', default: 'direct' })
        const send = () =>
          page.evaluate(
            (detail) => window.dispatchEvent(new CustomEvent('poros-links', { detail })),
            [`poros://route/${Buffer.from(named).toString('base64url')}`],
          )
        await send()
        await page.getByTestId('link-preset-add').click()
        await expect(page.getByTestId('link-preset-add')).toBeHidden()
        await send()
        await expect(page.getByTestId('same-preset-replace')).toBeVisible()
        await check(page, 'same-preset')
      })

      test('the advanced mode', async ({ page }) => {
        test.setTimeout(60_000)
        await throughWizard(page, false)
        if (size.large) {
          await largeText(page)
          await visit(page, '/main', false)
        }
        await page.getByRole('button', { name: s.menu.open, exact: true }).click()
        await page.getByTestId('segment-advanced').click()
        await expect(page.getByTestId('profiles-table')).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(page.getByTestId('segment-advanced')).toBeHidden()

        for (const path of advancedScreens) await visit(page, path)
        // A preset of the user in «Routing», simple and then advanced: the most buttons over the editor, and a rule of
        // its own in the list.
        await visit(page, '/adv/routing/rules/all', false)
        await page.getByTestId('preset-copy').click()
        await page.getByTestId('new-preset-create').click()
        await page.getByTestId('rule-new-value').fill('example.com')
        await page.getByTestId('rule-new-value').press('Enter')
        await expect(page.getByTestId('rule-value')).toHaveValue('example.com')
        await check(page, 'adv-routing-mine')
        await page.getByTestId('preset-to-advanced').click()
        await page.getByTestId('to-advanced-confirm').click()
        await expect(page.getByTestId('preset-advanced')).toBeVisible()
        await check(page, 'adv-routing-mine-advanced')
        await page.getByTestId('preset-save').click()
        await expect(page.getByTestId('savebar')).toBeHidden()
        await visit(page, '/adv/settings/conn')
        const settings = await pagesIn(page, '/adv/settings/')
        expect(settings).toContain('/adv/settings/hotkeys')
        for (const path of settings) await visit(page, path)
      })

      test('long names', async ({ page }) => {
        test.setTimeout(60_000)
        await throughWizard(page, false)
        if (size.large) await largeText(page)
        await visit(page, '/settings/backup', false)
        await restoreLongNames(page)
        await visit(page, '/main', false)
        await expect(page.getByTestId('portal-server')).toContainText('Los Angeles')
        await check(page, 'long-main')

        // System alone connects without rights.
        await page.getByTestId('start').click()
        const modes = page.getByRole('dialog', { name: s.modes.title, exact: true })
        await modes.getByRole('checkbox').first().click()
        await modes.getByRole('checkbox').nth(1).click()
        await page.getByTestId('modes-connect').click()
        await expect(page.getByTestId('stop')).toBeVisible()
        await check(page, 'long-main-connected')

        await page.getByRole('button', { name: s.menu.open, exact: true }).click()
        await page.getByTestId('segment-advanced').click()
        await expect(page.getByTestId('profiles-table')).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(page.getByTestId('segment-advanced')).toBeHidden()
        await check(page, 'long-adv-profiles')
        // The longest menu of the window, over the row of a profile.
        await page.getByTestId('profile-row').first().click({ button: 'right' })
        await expect(page.getByRole('menu')).toBeVisible()
        await check(page, 'long-adv-profile-menu')
        await page.keyboard.press('Escape')
        await expect(page.getByRole('menu')).toBeHidden()
        for (const path of ['/adv/connections', '/adv/stats/now', '/adv/stats/traffic', '/adv/tools/otp']) await visit(page, path)
      })
    })
  }
}
