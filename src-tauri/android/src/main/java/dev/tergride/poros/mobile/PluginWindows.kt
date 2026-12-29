package dev.tergride.poros.mobile

import android.os.Handler
import android.os.Looper
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean

internal class PluginWindow(val owner: AppCompatActivity, dir: File) {
    val dialogs = WindowDialogs(owner.activityResultRegistry)
    val client = CoreRuntime.shared.Client(dir)
    val pending = AtomicBoolean()
    var scanner: QrCamera? = null

    fun close() {
        scanner?.cancel()
        dialogs.close()
        client.close()
    }
}

internal class PluginWindows(private val dir: File, private val restoreWebView: () -> Unit) {
    private val main = Handler(Looper.getMainLooper())
    private val observed = mutableSetOf<AppCompatActivity>()
    @Volatile var current: PluginWindow? = null
        private set

    // A replacement Activity can resume before the previous one is destroyed.
    fun attach(owner: AppCompatActivity): Boolean {
        if (owner === current?.owner || owner.isDestroyed) return false
        releaseWindow()
        current = PluginWindow(owner, dir)
        if (observed.add(owner)) observe(owner)
        return true
    }

    private fun releaseWindow() {
        val window = current
        current = null
        window?.close()
    }

    private fun View.findWebView(): WebView? {
        if (this is WebView) return this
        if (this is ViewGroup) {
            for (i in 0 until childCount) getChildAt(i).findWebView()?.let { return it }
        }
        return null
    }

    private fun observe(owner: AppCompatActivity) {
        val content = owner.requireViewById<View>(android.R.id.content)
        WindowCompat.getInsetsController(owner.window, content).apply {
            isAppearanceLightStatusBars = false
            isAppearanceLightNavigationBars = false
        }
        content.setBackgroundResource(R.color.poros_surface)
        ViewCompat.setOnApplyWindowInsetsListener(content) { view, insets ->
            val bars = insets.getInsets(WindowInsetsCompat.Type.systemBars() or WindowInsetsCompat.Type.displayCutout())
            view.setPadding(bars.left, bars.top, bars.right, bars.bottom)
            insets
        }
        ViewCompat.requestApplyInsets(content)
        owner.lifecycle.addObserver(object : DefaultLifecycleObserver {
            // Tauri may still own the previous window when the new Activity resumes.
            // Retry only while this Activity is visible and has no attached WebView.
            private var attempts = 0
            private val restore = object : Runnable {
                override fun run() {
                    if (owner !== current?.owner || owner.isFinishing || content.findWebView() != null) return
                    android.util.Log.i("PorosActivity", "Restoring missing WebView")
                    restoreWebView()
                    if (++attempts < 3) main.postDelayed(this, 1000)
                }
            }

            override fun onResume(owner: LifecycleOwner) {
                attempts = 0
                main.postDelayed(restore, 750)
            }

            override fun onPause(owner: LifecycleOwner) {
                if (owner === current?.owner) current?.scanner?.cancel()
                main.removeCallbacks(restore)
            }

            override fun onDestroy(owner: LifecycleOwner) {
                android.util.Log.i("PorosVPN", "Activity destroyed")
                main.removeCallbacks(restore)
                // Wry reads the webview ID after the lifecycle callback. Only
                // release this Activity's renderer after that handoff.
                content.findWebView()?.let { webView ->
                    main.post {
                        (webView.parent as? ViewGroup)?.removeView(webView)
                        webView.stopLoading()
                        webView.destroy()
                    }
                }
                observed.remove(owner)
                if (owner === current?.owner) releaseWindow()
            }
        })
    }
}
