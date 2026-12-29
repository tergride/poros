package dev.tergride.poros.mobile

import android.app.UiAutomation
import android.graphics.Rect
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.view.accessibility.AccessibilityNodeInfo

// Only test instrumentation on an emulator may open the system launcher.
internal fun UiAutomation.findCheckIcon(): AccessibilityNodeInfo {
    fun input(command: String) {
        ParcelFileDescriptor.AutoCloseInputStream(executeShellCommand("input $command")).use { it.readBytes() }
    }

    val launchers = setOf("com.android.launcher3", "com.google.android.apps.nexuslauncher")
    clearCache()
    if (rootInActiveWindow?.packageName?.toString() !in launchers) input("keyevent KEYCODE_HOME")
    val end = SystemClock.elapsedRealtime() + 8_000
    var swiped = false
    var previous: Pair<Int, Rect?>? = null
    var stable = 0
    while (SystemClock.elapsedRealtime() < end) {
        SystemClock.sleep(250)
        clearCache()
        val root = rootInActiveWindow
        if (root == null || root.packageName?.toString() !in launchers || !root.isVisibleToUser) {
            previous = null
            continue
        }
        val icons = root.findAccessibilityNodeInfosByText("Poros").filter { node ->
            node.packageName == root.packageName && node.windowId == root.windowId &&
                node.isVisibleToUser && node.isEnabled && node.isClickable && node.text?.toString() == "Poros"
        }
        check(icons.size <= 1) { "Ambiguous Poros icon" }
        // Back can expose a moving drawer while the launcher is still handling the transition.
        val icon = icons.singleOrNull()
        val bounds = icon?.let { Rect().also(it::getBoundsInScreen) }
        val current = root.windowId to bounds
        stable = if (current == previous) stable + 1 else 1
        previous = current
        if (stable < 3) continue
        if (icon != null) {
            if (bounds?.isEmpty == false) return icon
            continue
        }
        if (!swiped) {
            val rect = Rect()
            root.getBoundsInScreen(rect)
            if (rect.isEmpty) continue
            val x = rect.centerX()
            input("swipe $x ${rect.bottom - rect.height() / 4} $x ${rect.top + rect.height() / 5} 350")
            swiped = true
        }
    }
    error("No visible Poros icon on the emulator launcher (drawer swipe=$swiped)")
}
