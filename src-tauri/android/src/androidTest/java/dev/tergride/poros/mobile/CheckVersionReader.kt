package dev.tergride.poros.mobile

import android.accessibilityservice.AccessibilityService
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.view.accessibility.AccessibilityEvent
import java.io.File

// An independent observer in the instrumentation APK. It only reports node
// counts and the version check for the test window in a disposable emulator.
class CheckVersionReader : AccessibilityService() {
    private val handler = Handler(Looper.getMainLooper())
    private var remaining = 0
    private val sample = Runnable { inspect() }

    override fun onServiceConnected() {
        if (Build.HARDWARE !in setOf("ranchu", "goldfish") || !File(cacheDir, "reader-enabled").isFile) {
            disableSelf()
            return
        }
        publish("ready")
    }

    override fun onAccessibilityEvent(event: AccessibilityEvent) {
        if (event.packageName != checkPackage) return
        remaining = 60
        handler.removeCallbacks(sample)
        inspect()
    }

    private fun inspect() {
        if (!File(cacheDir, "reader-enabled").isFile) return
        val screen = readVersionScreen(rootInActiveWindow)
        if (screen != null) publish("window=${screen.window} nodes=${screen.nodes} versions=${screen.versions}")
        if (screen?.versions != true && --remaining > 0) handler.postDelayed(sample, 250)
    }

    private fun publish(result: String) {
        val temp = File(cacheDir, "reader-result.tmp")
        temp.writeText(result)
        check(temp.renameTo(File(cacheDir, "reader-result")))
    }

    override fun onInterrupt() = handler.removeCallbacks(sample)

    override fun onDestroy() {
        handler.removeCallbacks(sample)
        super.onDestroy()
    }
}
