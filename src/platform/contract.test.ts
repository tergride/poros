import { expect, expectTypeOf, it } from 'vitest'

import type { CoreEvent, CoreMethod } from './core'
import * as generated from './core-types'

type Contract = typeof generated
type Names<Prefix extends string> = Contract[Extract<keyof Contract, `${Prefix}${string}`>]

const shellOnly = [
  generated.MethodAppElevation,
  generated.MethodAppHandOver,
  generated.MethodBrowserLogin,
  generated.MethodBrowserResult,
  generated.MethodUpdatesInstall,
  generated.MethodUpdatesCancelInstall,
] as const

it('matches the methods and events available to the window', () => {
  // vue-tsc checks the client keys. The stub implements every CoreMethod.
  expectTypeOf<CoreMethod>().toEqualTypeOf<Exclude<Names<'Method'>, (typeof shellOnly)[number]>>()
  expectTypeOf<CoreEvent>().toEqualTypeOf<Names<'Event'>>()

  // check_window_method reserves the entire browser login prefix, including any new methods.
  const blocked = Object.entries(generated).flatMap(([name, method]) => {
    if (!name.startsWith('Method') || typeof method !== 'string') return []
    return method.startsWith('vpn.browser') || ['app.elevation', 'app.handOver', 'updates.install', 'updates.cancelInstall'].includes(method) ? [method] : []
  })
  expect(blocked.sort()).toEqual([...shellOnly].sort())
})
