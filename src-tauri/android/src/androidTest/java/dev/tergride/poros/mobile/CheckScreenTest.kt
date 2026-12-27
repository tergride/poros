package dev.tergride.poros.mobile

import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.view.accessibility.AccessibilityNodeInfo
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.fail
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

@RunWith(AndroidJUnit4::class)
class CheckScreenTest {
    private val target = "dev.tergride.poros.check"

    @Test
    fun versionsExposedOnRepeatedLaunch() {
        val count = InstrumentationRegistry.getArguments().getString("reopens")?.toIntOrNull() ?: 0
        assumeTrue(count in 1..25)
        val runner = InstrumentationRegistry.getInstrumentation()
        val marker = File(runner.targetContext.cacheDir, "versions-ready")
        // Hold one accessibility connection across Activity replacement, like a screen reader.
        val automation = runner.uiAutomation
        fun shell(command: String) = ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(command))
            .bufferedReader().use { it.readText() }
        try {
            for (step in 0..count) {
                if (step > 0) {
                    shell("input keyevent KEYCODE_BACK")
                    SystemClock.sleep(2000)
                    check(automation.rootInActiveWindow?.packageName != target) { "Previous window still open" }
                }
                check(shell("am start -W -n $target/.MainActivity").contains("Status: ok"))
                val end = SystemClock.elapsedRealtime() + 30_000
                var nodes = 0
                while (true) {
                    if (Build.VERSION.SDK_INT >= 34) automation.clearCache()
                    val root = automation.rootInActiveWindow
                    if (root != null && root.packageName == target) {
                        val labels = mutableSetOf<String>()
                        nodes = 0
                        fun collect(node: AccessibilityNodeInfo) {
                            if (++nodes > 250 || !node.refresh()) return
                            if (node.isVisibleToUser) node.text?.let { labels.add(it.toString()) }
                            for (i in 0 until node.childCount) node.getChild(i)?.let { collect(it) }
                        }
                        collect(root)
                        if (labels.containsAll(listOf("sing-box", "Xray")) && "unknown" !in labels &&
                            labels.count { it.contains(Regex("\\d+\\.\\d+")) } >= 2) break
                    }
                    if (SystemClock.elapsedRealtime() >= end) fail("Missing engine labels on step $step ($nodes nodes)")
                    SystemClock.sleep(350)
                }
                // The caller records the rendered frame while this Activity stays in front.
                marker.writeText(step.toString())
                val deadline = SystemClock.elapsedRealtime() + 40_000
                while (marker.exists() && SystemClock.elapsedRealtime() < deadline) SystemClock.sleep(150)
                check(!marker.exists())
            }
        } finally {
            marker.delete()
        }
    }
}
