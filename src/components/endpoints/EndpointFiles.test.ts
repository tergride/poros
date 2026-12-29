import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'

import { createAppI18n } from '@/i18n'
import * as platform from '@/platform'
import { MethodEndpointsExport, type Endpoint, type EndpointFile } from '@/platform/core-types'
import { createStubCore } from '@/platform/stubCore'
import { useCoreStore } from '@/stores/core'
import { useUiStore } from '@/stores/ui'
import { pending } from '@/test/pending'

import EndpointExportDialog from './EndpointExportDialog.vue'
import EndpointImportDialog from './EndpointImportDialog.vue'

const endpoint: Endpoint = { id: 'one', name: 'Lab', type: 'openvpn', on: false, rules: 0, need: [] }
const file: EndpointFile = { name: 'example.json', text: 'synthetic data' }
const pick = '[data-testid="endpoint-import-file"]'
const save = '[data-testid="export-save"]'
const global = () => ({
  plugins: [createAppI18n(['en'])],
  stubs: { Dialog: { template: '<div><slot /><slot name="footer" /></div>' } },
})

beforeEach(async () => {
  setActivePinia(createPinia())
  vi.spyOn(platform, 'useCore').mockResolvedValue(createStubCore())
  vi.spyOn(platform.appControls, 'saveFile').mockResolvedValue(null)
  await useCoreStore().start()
})

afterEach(() => {
  useCoreStore().$dispose()
  vi.restoreAllMocks()
})

it.each(['close', 'restart', 'unmount'])('does not import a file read after %s', async (action) => {
  const data = pending<string>()
  const selected = new File([], 'input.json')
  vi.spyOn(selected, 'text').mockReturnValue(data.promise)
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockResolvedValue(endpoint)
  const dialog = mount(EndpointImportDialog, { props: { open: true }, global: global() })
  const input = dialog.get(pick)
  Object.defineProperty(input.element, 'files', { value: [selected] })
  await input.trigger('change')
  if (action === 'restart') core.generation++
  if (action === 'close') await dialog.setProps({ open: false })
  if (action === 'unmount') dialog.unmount()
  data.resolve('previous input')
  await flushPromises()
  expect(call).not.toHaveBeenCalled()
  expect(dialog.emitted('added')).toBeUndefined()
  if (action !== 'unmount') dialog.unmount()
})

it('allows a new import and ignores a late failure from the previous dialog', async () => {
  const first = pending<Endpoint>()
  const call = vi.spyOn(useCoreStore().core(), 'call').mockReturnValueOnce(first.promise).mockResolvedValueOnce(endpoint)
  const dialog = mount(EndpointImportDialog, { props: { open: true }, global: global() })
  const input = dialog.get(pick)
  Object.defineProperty(input.element, 'files', { value: [new File(['test'], 'input.json')] })
  await input.trigger('change')
  await flushPromises()
  await dialog.setProps({ open: false })
  await dialog.setProps({ open: true })
  await input.trigger('change')
  await flushPromises()
  first.reject(new Error('old error'))
  await flushPromises()
  expect(call).toHaveBeenCalledTimes(2)
  expect(dialog.emitted('added')).toEqual([[endpoint]])
  expect(dialog.find('[data-testid="endpoint-import-error"]').exists()).toBe(false)
  dialog.unmount()
})

it.each(['close', 'restart', 'endpoint', 'without', 'unmount'])('does not open a save dialog with stale sign-in data after %s', async (action) => {
  const data = pending<EndpointFile>()
  const core = useCoreStore()
  const call = vi.spyOn(core.core(), 'call').mockReturnValueOnce(data.promise)
  const dialog = mount(EndpointExportDialog, { props: { open: true, endpoint }, global: global() })
  await dialog.get('[data-testid="export-with"]').trigger('click')
  await dialog.get(save).trigger('click')
  expect(call).toHaveBeenCalledExactlyOnceWith(MethodEndpointsExport, { id: endpoint.id, signIn: true })
  if (action === 'restart') core.generation++
  if (action === 'endpoint') await dialog.setProps({ endpoint: { ...endpoint, id: 'two' } })
  if (action === 'without') await dialog.get('[data-testid="export-without"]').trigger('click')
  if (action === 'close') await dialog.setProps({ open: false })
  if (action === 'unmount') dialog.unmount()
  data.resolve(file)
  await flushPromises()
  expect(platform.appControls.saveFile).not.toHaveBeenCalled()
  if (action === 'restart' || action === 'endpoint') {
    expect(dialog.find('[data-testid="export-warning"]').exists()).toBe(false)
    expect(dialog.get(save).attributes('disabled')).toBeUndefined()
  }
  if (action !== 'unmount') dialog.unmount()
})

it('does not close a new export dialog after the native picker finishes', async () => {
  const result = pending<string | null>()
  vi.mocked(platform.appControls.saveFile).mockReturnValueOnce(result.promise)
  vi.spyOn(useCoreStore().core(), 'call').mockResolvedValue(file)
  const dialog = mount(EndpointExportDialog, { props: { open: true, endpoint }, global: global() })
  const notice = useUiStore().notice
  await dialog.get(save).trigger('click')
  await flushPromises()
  expect(platform.appControls.saveFile).toHaveBeenCalledOnce()
  await dialog.setProps({ open: false })
  await dialog.setProps({ open: true })
  result.resolve('example.json')
  await flushPromises()
  expect(dialog.emitted('update:open')).toBeUndefined()
  expect(useUiStore().notice).toBe(notice)
  dialog.unmount()
})
