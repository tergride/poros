package dev.tergride.poros.mobile

import android.app.Activity
import android.content.Intent
import android.net.VpnService
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.view.View
import androidx.activity.result.ActivityResult
import androidx.appcompat.app.AppCompatActivity
import androidx.core.view.ViewCompat
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.lifecycle.DefaultLifecycleObserver
import androidx.lifecycle.LifecycleOwner
import app.tauri.annotation.ActivityCallback
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Channel
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean

@InvokeArg
internal class ActivityWatch {
    lateinit var resumed: Channel
}

@TauriPlugin
class CorePlugin(owner: Activity) : Plugin(owner) {
    private val app = owner.applicationContext
    private val main = Handler(Looper.getMainLooper())
    private val vpn = PorosVpnService.session
    private var permission: Invoke? = null
    private var resumed: Channel? = null
    private val dir = File(owner.applicationContext.noBackupFilesDir, "profile")
    private val pending = AtomicBoolean()
    private var current: LifecycleOwner? = null
    @Volatile private var client: CoreRuntime.Client? = null

    init {
        owner.runOnUiThread { attach(owner as AppCompatActivity) }
    }

    @Command
    fun watchActivity(invoke: Invoke) {
        val watch = invoke.parseArgs(ActivityWatch::class.java)
        main.post { resumed = watch.resumed }
        invoke.resolve()
    }

    override fun onResume(activity: AppCompatActivity) {
        if (activity === current) return
        attach(activity)
        resumed?.send(JSObject())
    }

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
                android.util.Log.i("PorosVPN", "Activity destroyed")
                session.close()
                if (owner === current) {
                    if (permission != null) {
                        permission = null
                        vpn.authorize(false)
                    }
                    current = null
                    client = null
                }
            }
        })
    }

    @Command
    fun vpnState(invoke: Invoke) {
        main.post {
            invoke.resolve(JSObject().apply {
                put("phase", vpn.phase.name)
                put("seconds", vpn.elapsed(SystemClock.elapsedRealtime()))
                put("available", PorosVpnService.profile(app).isFile)
                put("remote", PorosVpnService.isRemote(app))
            })
        }
    }

    @Command
    fun vpnStart(invoke: Invoke) {
        main.post {
            val activity = current as? AppCompatActivity
            if (activity == null || !activity.hasWindowFocus() || !PorosVpnService.profile(app).isFile || !vpn.request()) {
                invoke.reject("unavailable")
                return@post
            }
            try {
                val intent = VpnService.prepare(activity)
                if (intent == null) {
                    launchVpn()
                } else {
                    permission = invoke
                    startActivityForResult(invoke, intent, "vpnPermission")
                }
                // The system dialog can outlive an IPC request. Its result arrives via vpn.state.
                invoke.resolve()
            } catch (_: RuntimeException) {
                permission = null
                vpn.finish(true)
                invoke.reject("vpn_failed")
            }
        }
    }

    @ActivityCallback
    fun vpnPermission(invoke: Invoke, result: ActivityResult) {
        if (permission !== invoke) return
        permission = null
        if (result.resultCode == Activity.RESULT_OK && current != null) launchVpn()
        else vpn.authorize(false)
    }

    private fun launchVpn() {
        if (!vpn.authorize(true)) return
        try {
            app.startForegroundService(Intent(app, PorosVpnService::class.java))
        } catch (_: RuntimeException) {
            vpn.finish(true)
        }
    }

    @Command
    fun vpnStop(invoke: Invoke) {
        main.post {
            PorosVpnService.stop()
            invoke.resolve()
        }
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
