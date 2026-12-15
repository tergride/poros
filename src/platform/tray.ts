import { Menu, type MenuOptions } from '@tauri-apps/api/menu'
import { TrayIcon } from '@tauri-apps/api/tray'

import type { TrayItem } from '@/lib/trayMenu'

type MenuEntry = NonNullable<MenuOptions['items']>[number]

function entry(item: TrayItem): MenuEntry {
  switch (item.kind) {
    case 'separator':
      return { item: 'Separator' }
    case 'submenu':
      return { text: item.text, items: item.items.map(entry) }
    case 'check':
      return { text: item.text, checked: item.checked, action: item.action }
    case 'item':
      return { text: item.text, enabled: item.enabled ?? true, action: item.action }
  }
}

let popup: Menu | undefined

/** Keep the menu alive for its selection event, even when the window is hidden. */
export async function popupTrayMenu(items: TrayItem[]): Promise<void> {
  const menu = await Menu.new({ items: items.map(entry) })
  const previous = popup
  popup = menu
  await previous?.close()
  await menu.popup()
}

let icon: Promise<TrayIcon | null> | undefined

export async function setTooltip(tooltip: string): Promise<void> {
  icon ??= TrayIcon.getById('main')
  const tray = await icon
  await tray?.setTooltip(tooltip)
}
