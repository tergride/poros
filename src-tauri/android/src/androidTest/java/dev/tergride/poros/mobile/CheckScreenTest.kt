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
        val count = InstrumentationRegistry.getArguments().getString("reopens")?.toIntOrNull() ?: -1
        assumeTrue(count in 0..25)
        val runner = InstrumentationRegistry.getInstrumentation()
        val marker = File(runner.targetContext.cacheDir, "versions-ready")
        // Hold one accessibility connection across Activity replacement, like a screen reader.
        val automation = runner.uiAutomation
        fun shell(command: String) = ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(command))
            .bufferedReader().use { it.readText() }
        val versions = listOf("sing-box", "Xray").map { Regex("""$it\s+[vV]?\d+\.\d+""") }
        try {
            for (step in 0..count) {
                if (step > 0) {
                    shell("input keyevent KEYCODE_BACK")
                    val deadline = SystemClock.elapsedRealtime() + 10_000
                    while (true) {
                        if (Build.VERSION.SDK_INT >= 34) automation.clearCache()
                        val owner = automation.rootInActiveWindow?.packageName?.toString()
                        if (!owner.isNullOrBlank() && owner != target) break
                        if (SystemClock.elapsedRealtime() >= deadline) fail("Previous window still open")
                        SystemClock.sleep(200)
                    }
                }
                check(shell("am start -W -n $target/.MainActivity").contains("Status: ok"))
                val end = SystemClock.elapsedRealtime() + 30_000
                var nodes = 0
                var webChildren = -1
                var focused: Boolean? = null
                val structure = mutableListOf<String>()
                while (true) {
                    if (Build.VERSION.SDK_INT >= 34) automation.clearCache()
                    val root = automation.rootInActiveWindow
                    if (root != null && root.packageName == target) {
                        val labels = mutableListOf<String>()
                        nodes = 0
                        structure.clear()
                        fun collect(node: AccessibilityNodeInfo) {
                            if (++nodes > 250) return
                            val refreshed = node.refresh()
                            // Report empty virtual subtrees without recording page content.
                            if (structure.size < 24) {
                                val type = node.className?.toString()?.substringAfterLast('.')
                                structure.add(if (refreshed) "$type:${node.childCount}" else "$type:stale")
                            }
                            if (!refreshed) return
                            if (node.isVisibleToUser) {
                                (node.text ?: node.contentDescription)?.let { labels.add(it.toString()) }
                                if (node.className?.toString() == "android.webkit.WebView") {
                                    webChildren = node.childCount
                                    // Exercise screen-reader navigation into a newly attached renderer.
                                    if (focused == null && webChildren == 0) {
                                        focused = node.performAction(AccessibilityNodeInfo.ACTION_ACCESSIBILITY_FOCUS)
                                    }
                                }
                            }
                            for (i in 0 until node.childCount) node.getChild(i)?.let { collect(it) }
                        }
                        collect(root)
                        val text = labels.joinToString(" ")
                        if (versions.all { it.containsMatchIn(text) }) break
                    }
                    if (SystemClock.elapsedRealtime() >= end) {
                        fail("Missing versions at step $step (nodes=$nodes, webChildren=$webChildren, focus=$focused) $structure")
                    }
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
