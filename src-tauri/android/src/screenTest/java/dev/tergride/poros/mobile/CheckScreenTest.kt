package dev.tergride.poros.mobile

import android.os.Build
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.fail
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

internal interface WindowProbe {
    fun awaitDom(deadline: Long)
    fun inspect(screen: VersionScreen?, accessible: Boolean): String
}

@RunWith(AndroidJUnit4::class)
class CheckScreenTest {
    private val target = checkPackage

    @Test
    fun versionsExposedOnRepeatedLaunch() {
        val arguments = InstrumentationRegistry.getArguments()
        val count = arguments.getString("reopens")?.toIntOrNull() ?: -1
        assumeTrue(count in 0..25)
        val runner = InstrumentationRegistry.getInstrumentation()
        val marker = File(runner.targetContext.cacheDir, "versions-ready")
        val probe = runner as? WindowProbe
        val afterDom = arguments.getString("afterDom") == "true"
        val launcher = arguments.getString("launcher") == "true"
        require(!launcher || probe != null)
        val launch = if (launcher) "launcher" else "component"
        val intent = if (launcher) "-a android.intent.action.MAIN -c android.intent.category.LAUNCHER " else ""
        val start = "am start -W ${intent}-n $target/.MainActivity"
        val report = File(runner.targetContext.cacheDir, "versions-window")
        // Hold one accessibility connection across Activity replacement, like a screen reader.
        val automation = runner.uiAutomation
        val windows = mutableSetOf<Int>()
        fun shell(command: String) = ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(command))
            .bufferedReader().use { it.readText() }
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
                check(shell(start).contains("Status: ok"))
                val end = SystemClock.elapsedRealtime() + 30_000
                if (afterDom) requireNotNull(probe).awaitDom(end)
                var first: VersionScreen? = null
                var last: VersionScreen? = null
                val observed = linkedSetOf<String>()
                while (true) {
                    if (Build.VERSION.SDK_INT >= 34) automation.clearCache()
                    val screen = readVersionScreen(automation.rootInActiveWindow)
                    if (screen != null) {
                        last = screen
                        if (first == null && screen.window !in windows) first = screen
                        if (screen.window !in windows && observed.size < 12) observed.add(screen.summary())
                        if (screen.versions && windows.add(screen.window)) break
                    }
                    if (SystemClock.elapsedRealtime() >= end) break
                    SystemClock.sleep(350)
                }
                val accessible = windows.size == step + 1
                val failure = "Missing versions in a new window at step $step " +
                    "(previous=$windows, observed=$observed, last=$last)"
                if (probe != null) {
                    val mode = if (afterDom) "dom" else "immediate"
                    val stage = first?.takeIf { it.window == last?.window }?.stage ?: "none"
                    report.writeText(probe.inspect(last, accessible) + " mode=$mode first=$stage launch=$launch")
                } else if (!accessible) fail(failure)
                // The caller records the rendered frame while this Activity stays in front.
                marker.writeText(step.toString())
                val deadline = SystemClock.elapsedRealtime() + 40_000
                while (marker.exists() && SystemClock.elapsedRealtime() < deadline) SystemClock.sleep(150)
                check(!marker.exists())
                if (!accessible) fail(failure)
            }
        } finally {
            marker.delete()
            if (probe != null) report.delete()
        }
    }
}
