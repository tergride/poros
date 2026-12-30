// eslint-disable-next-line @typescript-eslint/no-unused-expressions -- WKWebView calls this expression for each screenshot.
async (phase, step) => {
  const { document, location, __TAURI_INTERNALS__: tauri } = globalThis
  const simple = phase === 'simple'
  const call = async (method, params = null) => {
    const { generation } = await tauri.invoke('core_status')
    return tauri.invoke('core_call', { generation, method, params })
  }
  const byId = (id) => document.querySelector('[data-testid="' + id + '"]')
  const visible = (el) => {
    if (!el || el.getBoundingClientRect().width <= 0 || el.getBoundingClientRect().height <= 0) return false
    const style = globalThis.getComputedStyle(el)
    return style.visibility === 'visible' && style.opacity !== '0'
  }
  const check = (ok) => {
    if (!ok) throw new Error('Failed UI assertion in ' + step)
  }
  const until = async (condition) => {
    for (let i = 0; i < 200; i++) {
      if (condition()) return
      await new Promise((resolve) => globalThis.setTimeout(resolve, 50))
    }
    throw new Error('Timed out in ' + step)
  }
  const click = (el) => {
    check(visible(el) && !el.disabled && el.getAttribute('aria-disabled') !== 'true')
    el.scrollIntoView({ block: 'nearest' })
    const rect = el.getBoundingClientRect()
    check(el.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2)))
    el.click()
  }
  const checked = (el, value) => visible(el) && el.getAttribute('aria-checked') === String(value)
  const mode = (name) => byId('wizard-mode-' + name)?.querySelector('[role="radio"]')
  const footer = (current) => {
    const active = document.querySelector('nav [aria-current="step"]')
    const steps = active.parentElement.querySelectorAll(':scope > div')
    check(steps.length === 2 && steps[current - 1] === active)
    const section = active.closest('section')
    check(section.querySelector('h1')?.innerText.trim())
    return section.lastElementChild.querySelectorAll('button')
  }

  if (step === 'open' && phase !== 'restored') {
    await until(() => checked(mode('simple'), true) && checked(mode('advanced'), false))
    check(footer(1).length === 2)
    // Keep the runner's public IP out of snapshots and skip the external IP service.
    const settings = await call('settings.set', { checkIp: false })
    check(!settings.checkIp && !settings.onboardingDone && !settings.autostart)
    if (!simple) click(mode('advanced'))
    await until(() => checked(mode('advanced'), !simple))
    return 'mode'
  }
  if (step === 'mode') {
    click(footer(1)[1])
    await until(() => checked(byId('wizard-autoConnect'), true))
    check(footer(2).length === 3 && checked(byId('wizard-autostart'), false) && !byId('wizard-links'))
    if (!simple) click(byId('wizard-autoConnect'))
    await until(() => checked(byId('wizard-autoConnect'), simple))
    return 'launch'
  }
  if (step === 'launch' || (step === 'open' && phase === 'restored')) {
    if (step === 'launch') {
      click(footer(2)[1])
      await until(() => checked(mode('advanced'), !simple))
      click(footer(1)[1])
      await until(() => checked(byId('wizard-autoConnect'), simple))
      click(footer(2)[2])
    }
    await until(() => visible(byId(simple ? 'portal' : 'new-group')))
    check(location.hash === (simple ? '#/main' : '#/adv/profiles'))
    check(!byId('wizard-mode-simple') && !byId('profile-row') && !byId('connbar-ip') && !byId('portal-ip'))
    check(visible(byId('start')) && byId('start').disabled)
    check(checked(byId('segment-proxy'), true) && checked(byId('segment-system'), false) && checked(byId('segment-tun'), false))
    check(byId(simple ? 'portal-state' : 'connbar-state')?.innerText.trim())
    const saved = await call('settings.get')
    check(!saved.tun && !saved.systemProxy)
    check(saved.onboardingDone && saved.uiMode === (simple ? 'simple' : 'advanced'))
    check(!saved.autostart && saved.autoConnect === simple && saved.checkIp === false)
    return simple ? 'portal' : 'profiles'
  }
  if (step === 'profiles') {
    click(byId('rail-settings'))
    const link = () => document.querySelector('a[href$="/adv/settings/start"]')
    await until(() => visible(link()))
    click(link())
    await until(() => checked(byId('restore-connection'), false))
    check(checked(byId('autostart'), false) && byId('start-minimized')?.disabled)
    check(!byId('run-as-admin') && !byId('url-scheme') && !byId('url-scheme-action'))
    return 'settings'
  }
  check(step === (simple ? 'portal' : 'settings'))
  await tauri.invoke('app_log', { text: 'UI checks completed' })
  return 'done'
}
