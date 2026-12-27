package dev.tergride.poros.mobile

import android.app.Activity
import android.view.View
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import app.tauri.annotation.Command
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean

@TauriPlugin
class CorePlugin(owner: Activity) : Plugin(owner) {
    private val dir = File(owner.applicationContext.noBackupFilesDir, "profile")
    private val pending = AtomicBoolean()
    private var current: LifecycleOwner? = null
    @Volatile private var client: CoreRuntime.Client? = null

    init {
        owner.runOnUiThread { attach(owner as AppCompatActivity) }
    }

    override fun onResume(activity: AppCompatActivity) = attach(activity)

    // A replacement Activity can register a new plugin before the old one is destroyed.
    private fun attach(owner: AppCompatActivity) {
        if (owner === current) return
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
        val session = CoreRuntime.shared.Client(dir)
        current = owner
        client = session
        owner.lifecycle.addObserver(object : DefaultLifecycleObserver {
            override fun onDestroy(owner: LifecycleOwner) {
                session.close()
                if (owner === current) {
                    current = null
                    client = null
                }
            }
        })
    }

    @Command
    fun appInfo(invoke: Invoke) {
        val session = client
        if (session == null || !pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        session.info { result ->
            pending.set(false)
            try {
                invoke.resolve(JSObject(result))
            } catch (_: org.json.JSONException) {
                invoke.reject("invalid_response")
            }
        }
    }
}
