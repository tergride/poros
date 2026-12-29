package dev.tergride.poros.mobile

import android.app.Activity
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import android.view.ViewGroup
import android.view.accessibility.AccessibilityEvent
import android.view.accessibility.AccessibilityNodeInfo
import android.webkit.WebView
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.runner.AndroidJUnitRunner
import androidx.test.runner.lifecycle.ActivityLifecycleMonitorRegistry
import androidx.test.runner.lifecycle.Stage
import java.io.File
import java.lang.ref.WeakReference
import java.util.concurrent.CompletableFuture
import java.util.concurrent.TimeUnit

// This runner targets only the synthetic version screen. The default tests observe it from outside.
internal class CheckWindowRunner : AndroidJUnitRunner(), WindowProbe {
    private var previousActivity: WeakReference<Activity>? = null
    private var previousWeb: WeakReference<WebView>? = null

    private fun state(previous: WeakReference<*>?, current: Any): String = when {
        previous == null -> "initial"
        previous.get() === current -> "reused"
        else -> "new"
    }

    override fun onStart() {
        check(Build.VERSION.SDK_INT >= 34 && Build.HARDWARE in setOf("ranchu", "goldfish"))
        check(targetContext.packageName == checkPackage && File(targetContext.cacheDir, "vpn-test-mode").isFile)
        check(InstrumentationRegistry.getArguments().getString("class") == CheckScreenTest::class.java.name)
        super.onStart()
    }

    private fun View.browser(): WebView? {
        if (this is WebView) return this
        if (this is ViewGroup) {
            for (i in 0 until childCount) getChildAt(i).browser()?.let { return it }
        }
        return null
    }

    private fun resumedActivity() = ActivityLifecycleMonitorRegistry.getInstance()
        .getActivitiesInStage(Stage.RESUMED).singleOrNull()

    private fun <T> query(action: (WebView?, CompletableFuture<T>) -> Unit): T {
        val result = CompletableFuture<T>()
        Handler(Looper.getMainLooper()).post {
            try {
                val web = resumedActivity()?.window?.decorView?.browser()?.takeIf { it.isAttachedToWindow }
                action(web, result)
            } catch (e: Exception) {
                result.completeExceptionally(e)
            }
        }
        return result.get(4, TimeUnit.SECONDS)
    }

    override fun prepareLaunch(fromIcon: Boolean): String {
        val icon = if (fromIcon) uiAutomation.findCheckIcon() else null
        val prior = query<String> { _, result ->
            val activity = previousActivity?.get()
            val old = when {
                previousActivity == null -> "none"
                activity == null -> "collected"
                activity.isDestroyed -> "destroyed"
                activity.isFinishing -> "finishing"
                else -> "alive"
            }
            val attached = if (previousWeb == null) "none" else previousWeb?.get()?.isAttachedToWindow?.toString() ?: "collected"
            result.complete("previous=$old attached=$attached")
        }
        if (icon != null) {
            check(icon.performAction(AccessibilityNodeInfo.AccessibilityAction.ACTION_CLICK.id)) { "Poros icon unavailable" }
        }
        return prior
    }

    // Never pass page contents or a dynamic script across the bridge.
    private fun versionsVisible(web: WebView, receive: (Boolean) -> Unit) {
        web.evaluateJavascript(
            """document.visibilityState === 'visible' &&
                   document.querySelectorAll('.versions dl dd').length === 2 &&
                   Array.from(document.querySelectorAll('.versions dl dd')).every(
                     e => e.getBoundingClientRect().height > 0 && /\d+\.\d+/.test(e.textContent))"""
        ) { ready -> receive(ready == "true") }
    }

    override fun awaitDom(deadline: Long) {
        check(waitForPage(deadline, false)) { "The version screen did not finish rendering" }
    }

    private fun waitForPage(deadline: Long, reload: Boolean): Boolean {
        while (SystemClock.elapsedRealtime() < deadline) {
            val ready = query<Boolean> { web, result ->
                when {
                    web == null || !web.isShown || !web.hasWindowFocus() || web.progress != 100 ->
                        result.complete(false)
                    reload -> web.evaluateJavascript(
                        "performance.getEntriesByType('navigation')[0]?.type === 'reload'"
                    ) { reply ->
                        if (reply == "true") versionsVisible(web) { result.complete(it) }
                        else result.complete(false)
                    }
                    else -> versionsVisible(web) { result.complete(it) }
                }
            }
            if (ready) return true
            SystemClock.sleep(100)
        }
        return false
    }

    override fun inspect(screen: VersionScreen, accessible: Boolean, resumed: Boolean): String {
        check(Build.VERSION.SDK_INT >= 34)
        val state = query<String> { view, result ->
            val activity = checkNotNull(resumedActivity()) { "Expected one resumed Poros Activity during inspection" }
            val web = checkNotNull(view) { "No attached Poros WebView during inspection" }
            if (resumed) {
                check(previousActivity?.get() === activity && previousWeb?.get() === web) {
                    "Android reassigned the last window ID to a different Activity or WebView"
                }
            }
            val lifetime = "activity=${state(previousActivity, activity)} web=${state(previousWeb, web)}"
            previousActivity = WeakReference(activity)
            previousWeb = WeakReference(web)
            val root = web.createAccessibilityNodeInfo()
            root.setQueryFromAppProcessEnabled(web, true)
            val inside = readVersionScreen(root)
            val summary = "window=${screen.window} outside=${screen.nodes} accessible=$accessible " +
                "inside=${inside?.nodes ?: 0} versions=${inside?.versions == true} " +
                "sameWindow=${inside != null && inside.window == screen.window} " +
                "shown=${web.isShown} focused=${web.hasWindowFocus()} progress=${web.progress} $lifetime " +
                "outsideStage=${screen.stage} insideStage=${inside?.stage ?: "none"}"
            versionsVisible(web) { ready -> result.complete("$summary dom=$ready") }
        }
        if (accessible || !state.endsWith("dom=true")) return state
        return "$state " + probeRecovery(screen.window)
    }

    private fun probeRecovery(window: Int): String {
        fun afterChange(): Boolean {
            SystemClock.sleep(1050)
            uiAutomation.clearCache()
            val next = readVersionScreen(uiAutomation.rootInActiveWindow)
            return next != null && next.window == window && next.versions
        }
        query<Unit> { web, result ->
            checkNotNull(web).sendAccessibilityEvent(AccessibilityEvent.TYPE_WINDOW_CONTENT_CHANGED)
            result.complete(Unit)
        }
        val notice = afterChange()
        val clicked = !notice && query<Boolean> { web, result ->
            checkNotNull(web).evaluateJavascript(
                """(() => {
                     const b = document.querySelector('.versions ~ button:enabled')
                     if (!b?.querySelector('svg.lucide-refresh-cw') || document.querySelector('.state')) return false
                     b.click()
                     return true
                   })()"""
            ) { response -> result.complete(response == "true") }
        }
        val retry = clicked && afterChange()
        val retryStatus = "notice=$notice clicked=$clicked retry=$retry"
        if (!clicked || retry) return retryStatus
        val focused = query<Boolean> { web, result ->
            checkNotNull(web).evaluateJavascript(
                """(() => {
                     const heading = document.querySelector('main h1')
                     if (!heading) return false
                     heading.tabIndex = -1
                     heading.focus({preventScroll: true})
                     return document.activeElement === heading
                   })()"""
            ) { response -> result.complete(response == "true") }
        }
        val heading = when {
            !focused -> "skipped"
            afterChange() -> "complete"
            else -> "missing"
        }
        val outcome = "$retryStatus heading=$heading"
        if (heading == "complete") return outcome
        query<Unit> { web, result ->
            checkNotNull(web).reload()
            result.complete(Unit)
        }
        val rendered = waitForPage(SystemClock.elapsedRealtime() + 4000, true)
        return "$outcome reload=" + when {
            !rendered -> "pending"
            afterChange() -> "complete"
            else -> "missing"
        }
    }
}
