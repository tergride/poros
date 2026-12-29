import { invoke } from '@tauri-apps/api/core'
import { listen } from '@tauri-apps/api/event'
import { getCurrentWindow } from '@tauri-apps/api/window'

import type { TrayItem } from '@/lib/trayMenu'

import { type CoreClient, createTauriCore } from './core'
import type { CleanupItem, UpdateChoice } from './core-types'
import { createStubCore } from './stubCore'

export type { CoreClient, CoreError, CoreEvent, CoreMethod, CoreStatus, ProfileAccess, ProfileIssue, ProtectionMode } from './core'
export {
  CodeElevationCancelled, CodeNotRunning, CodeStartFailed, CodeTimeout, CodeUpdateFailed,
  StatusDataDamaged, StatusKeyUnavailable, StatusNotAnswering, isCoreError, isProfileIssue,
} from './core'

const inTauri = typeof window !== 'undefined' && '__TAURI_INTERNALS__' in window

let corePromise: Promise<CoreClient> | undefined

/** The one client of the core for the whole interface: the real core in Tauri, the in-memory one elsewhere. */
export function useCore(): Promise<CoreClient> {
  corePromise ??= (inTauri ? createTauriCore() : Promise.resolve(createStubCore())).catch((error: unknown) => {
    corePromise = undefined
    throw error
  })
  return corePromise
}

/** The window's own buttons. Close hides to the tray when the settings say so: the shell decides. */
export const windowControls = {
  minimize: (): Promise<void> => (inTauri ? getCurrentWindow().minimize() : Promise.resolve()),
  toggleMaximize: (): Promise<void> => (inTauri ? getCurrentWindow().toggleMaximize() : Promise.resolve()),
  close: (): Promise<void> => (inTauri ? getCurrentWindow().close() : Promise.resolve()),
}

/** Who opens `poros://` links: this copy, another copy (its program) or nobody. */
export interface UrlScheme {
  owner: 'this' | 'other' | 'none'
  program: string
}

// Outside Tauri the links live in memory, like the stub core's data.
let stubScheme: UrlScheme = { owner: 'none', program: '' }

/** What Windows holds for `poros://`; Poros writes it only when the user asks, never at launch. */
export const urlScheme = {
  get: (): Promise<UrlScheme> => (inTauri ? invoke<UrlScheme>('url_scheme_get') : Promise.resolve({ ...stubScheme })),
  set: (on: boolean): Promise<UrlScheme> => {
    if (inTauri) return invoke<UrlScheme>('url_scheme_set', { on })
    stubScheme = { owner: on ? 'this' : 'none', program: '' }
    return Promise.resolve({ ...stubScheme })
  },
}

/**
 * The traces of the shell outside the folder, in the shape of the core's: the start with Windows and `poros://` links.
 * Outside Tauri only the links in memory are one.
 */
export const shellCleanup = {
  scan: (): Promise<CleanupItem[]> =>
    inTauri
      ? invoke<CleanupItem[]>('cleanup_scan')
      : Promise.resolve(stubScheme.owner === 'this' ? [{ kind: 'urlScheme', count: 1 }] : []),
  /** Removes them after the core turned the start with Windows off; the answer is what stays. */
  run: (): Promise<CleanupItem[]> => {
    if (inTauri) return invoke<CleanupItem[]>('cleanup_run')
    stubScheme = { owner: 'none', program: '' }
    return Promise.resolve([])
  },
}

/** The program as a whole: show or hide its window, quit, install the downloaded update. */
export const appControls = {
  dataConflict: (): Promise<{ current: string; previous: string } | null> =>
    inTauri ? invoke('app_data_conflict') : Promise.resolve(null),
  show: (): Promise<void> => (inTauri ? invoke('app_show') : Promise.resolve()),
  hide: (): Promise<void> => (inTauri ? invoke('app_hide') : Promise.resolve()),
  exit: (): Promise<void> => (inTauri ? invoke('app_exit') : Promise.resolve()),
  update: (generation: number, version: UpdateChoice['version']): Promise<void> =>
    inTauri ? invoke('app_update', { generation, version }) : Promise.resolve(),
  /** Writes a line to the log of the shell and the interface, next to the core's; nothing waits for it. */
  log: (text: string): void => {
    if (inTauri) void invoke('app_log', { text }).catch(() => undefined)
  },
  /** Opens the folder of the logs in Explorer. */
  openLogs: (): Promise<void> => (inTauri ? invoke('app_open_logs') : Promise.resolve()),
  /** Opens the data folder in Explorer. */
  openData: (): Promise<void> => (inTauri ? invoke('app_open_data') : Promise.resolve()),
  /**
   * Opens a web page in the browser of the system; the shell takes an http or https address only. Outside Tauri the
   * address is kept in window.porosOpenedUrls, for tests to read.
   */
  openUrl: (url: string): Promise<void> => {
    if (inTauri) return invoke('app_open_url', { url })
    const opened = ((window as { porosOpenedUrls?: string[] }).porosOpenedUrls ??= [])
    opened.push(url)
    return Promise.resolve()
  },
  /** Puts text on the clipboard through the shell, which works while the window is hidden, as for the tray. */
  copy: (text: string): Promise<void> => (inTauri ? invoke('app_copy', { text }) : navigator.clipboard.writeText(text)),
  /** Keeps the window out of snapshots of the screen, while the core reads the QR codes on it, or lets it back in. */
  excludeFromCapture: (on: boolean): Promise<void> => (inTauri ? invoke('app_capture_exclude', { on }) : Promise.resolve()),
  /**
   * Asks where to save a file the interface made, as a backup, and writes it: the path, or null when the user cancels.
   * Outside Tauri the browser downloads it.
   */
  saveFile: async (name: string, kind: string, text: string): Promise<string | null> => {
    if (inTauri) return invoke<string | null>('app_save_file', { name, kind, text })
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([text], { type: 'application/json' }))
    link.download = name
    link.click()
    URL.revokeObjectURL(link.href)
    return name
  },
}

// The window can go away while Tauri is still registering the listener.
function onShellEvent<T>(name: string, handler: (value: T) => void, ready?: () => void): () => void {
  let closed = false
  let remove: (() => void) | undefined
  void listen<T>(name, ({ payload }) => {
    if (!closed) handler(payload)
  }).then((stop) => {
    if (closed) {
      stop()
      return
    }
    remove = stop
    ready?.()
  }).catch(() => appControls.log(`could not listen for ${name}`))
  return () => {
    closed = true
    remove?.()
    remove = undefined
  }
}

function onBrowserEvent<T>(name: string, handler: (value: T) => void): () => void {
  const receive = (event: Event) => handler((event as CustomEvent<T>).detail)
  window.addEventListener(name, receive)
  return () => window.removeEventListener(name, receive)
}

/** The shortcuts of Windows: their actions as they are pressed, and the ones another program holds. */
export const hotkeys = {
  /** The shell shows the window itself; the other actions come here. */
  onAction: (handler: (action: string) => void): (() => void) =>
    inTauri ? onShellEvent('hotkey', handler) : onBrowserEvent('poros-hotkey', handler),
  failed: (): Promise<string[]> => (inTauri ? invoke<string[]>('hotkeys_failed') : Promise.resolve([])),
  onFailed: async (handler: (actions: string[]) => void): Promise<() => void> =>
    inTauri ? await listen<string[]>('hotkeys-failed', ({ payload }) => handler(payload)) : () => undefined,
}

/** A menu at the pointer, as the tray's; outside Tauri there is none. */
export async function popupMenu(items: TrayItem[]): Promise<void> {
  if (!inTauri) return
  const { popupTrayMenu } = await import('./tray')
  await popupTrayMenu(items)
}

export function onTrayMenu(handler: () => void): () => void {
  return inTauri ? onShellEvent('tray-menu', handler) : () => undefined
}

export async function setTrayTooltip(tooltip: string): Promise<void> {
  if (!inTauri) return
  const { setTooltip } = await import('./tray')
  await setTooltip(tooltip)
}

/**
 * Calls `handler` with the `poros://` links of the command line and of every later start.
 */
export function onLinks(handler: (links: string[]) => void): () => void {
  if (!inTauri) return onBrowserEvent('poros-links', handler)

  let closed = false
  const take = () => {
    void invoke<string[]>('take_links').then((links) => {
      if (!closed && links.length) handler(links)
    }).catch(() => appControls.log('could not read incoming links'))
  }
  const stop = onShellEvent('app-links', take, take)
  return () => {
    closed = true
    stop()
  }
}
