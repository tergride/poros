package dev.tergride.poros.mobile

import android.Manifest
import android.app.Activity
import android.content.pm.PackageManager
import android.content.Intent
import android.content.ClipboardManager
import android.net.VpnService
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.provider.Settings
import android.view.View
import android.view.ViewGroup
import android.webkit.WebView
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
import app.tauri.annotation.Permission
import app.tauri.annotation.PermissionCallback
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Channel
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.io.File
import java.util.concurrent.atomic.AtomicBoolean
import org.json.JSONArray
import org.json.JSONObject

@InvokeArg
internal class MobileRequest {
    lateinit var payload: String
}

@InvokeArg
internal class VpnRequest {
    var approvedServer: String = ""
}

@InvokeArg
internal class ActivityWatch {
    lateinit var resumed: Channel
}

@TauriPlugin(permissions = [Permission(alias = "camera", strings = [Manifest.permission.CAMERA])])
class CorePlugin(owner: Activity) : Plugin(owner) {
    private val app = owner.applicationContext
    private val main = Handler(Looper.getMainLooper())
    private val vpn = PorosVpnService.session
    private var permission: Invoke? = null
    private var document: Pair<Invoke, JSONObject>? = null
    private var cameraRequest: Pair<Invoke, String>? = null
    private var scanner: QrCamera? = null
    private val canImport: Boolean
        get() = vpn.phase in setOf(VpnSession.Phase.OFF, VpnSession.Phase.DENIED, VpnSession.Phase.FAILED)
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

    private fun View.findWebView(): WebView? {
        if (this is WebView) return this
        if (this is ViewGroup) {
            for (i in 0 until childCount) getChildAt(i).findWebView()?.let { return it }
        }
        return null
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
            // Tauri may still own the previous window when the new Activity resumes.
            // Retry only while this Activity is visible and has no attached WebView.
            private var attempts = 0
            private val restore = object : Runnable {
                override fun run() {
                    if (owner !== current || owner.isFinishing || content.findWebView() != null) return
                    android.util.Log.i("PorosActivity", "Restoring missing WebView")
                    resumed?.send(JSObject())
                    if (++attempts < 3) main.postDelayed(this, 1000)
                }
            }

            override fun onResume(owner: LifecycleOwner) {
                attempts = 0
                main.postDelayed(restore, 750)
            }

            override fun onPause(owner: LifecycleOwner) {
                if (owner === current) scanner?.cancel()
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
                session.close()
                if (owner === current) {
                    scanner?.cancel()
                    cameraRequest?.first?.reject("closed")
                    cameraRequest = null
                    document?.first?.reject("closed")
                    document = null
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
                put("checkMode", PorosVpnService.checkMode(app))
                put("pendingImport", SharedImport.id())
                if ((current as? Activity)?.hasWindowFocus() == true) {
                    put("pendingTile", vpn.pendingTile(SystemClock.elapsedRealtime()))
                }
                put("rx", PorosVpnService.received())
                put("tx", PorosVpnService.sent())
                put("alwaysOn", PorosVpnService.alwaysOn() ?: JSONObject.NULL)
                put("lockdown", PorosVpnService.lockdown() ?: JSONObject.NULL)
                val policy = PorosVpnService.policy()
                put("mode", policy?.mode ?: "unknown")
                put("count", policy?.packages?.size ?: 0)
                put("policyError", PorosVpnService.policyError)
            })
        }
    }

    @Command
    fun vpnDiagnose(invoke: Invoke) {
        main.post {
            val session = client
            if (session == null || vpn.phase != VpnSession.Phase.ON || !pending.compareAndSet(false, true)) {
                invoke.reject("unavailable")
                return@post
            }
            session.run({ TunnelCheck.diagnose(app) }) { result ->
                pending.set(false)
                val data = JSObject(result)
                if (data.has("ip")) invoke.resolve(data) else invoke.reject("failed")
            }
        }
    }

    @Command
    fun vpnStart(invoke: Invoke) {
        val request = invoke.parseArgs(VpnRequest::class.java)
        main.post {
            val activity = current as? AppCompatActivity
            if (activity == null || !activity.hasWindowFocus() || pending.get() ||
                (PorosVpnService.checkMode(app) && !PorosVpnService.profile(app).isFile) ||
                !vpn.request(request.approvedServer)) {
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
            if (PorosVpnService.alwaysOn() == true) {
                invoke.resolve(JSObject().apply { put("error", "always_on") })
                return@post
            }
            PorosVpnService.stop()
            invoke.resolve()
        }
    }

    @Command
    fun mobileCall(invoke: Invoke) {
        val request = JSONObject(invoke.parseArgs(MobileRequest::class.java).payload)
        main.post {
            val action = request.optString("action")
            val owner = current as? AppCompatActivity
            if (action == "claimTile") {
                val claimed = owner?.hasWindowFocus() == true &&
                    vpn.claimTile(request.optString("token"), SystemClock.elapsedRealtime())
                invoke.resolve(JSObject().apply { put("claimed", claimed && SharedImport.id() == null) })
                return@post
            }
            if (action == "discardShare") {
                SharedImport.take(request.optString("token"))
                invoke.resolve()
                return@post
            }
            if (owner == null || document != null || cameraRequest != null || pending.get()) {
                invoke.reject("busy")
                return@post
            }
            if (action == "reviewShare" || action == "camera") {
                if (!owner.hasWindowFocus()) {
                    invoke.reject("unavailable")
                    return@post
                }
                if (!canImport) {
                    invoke.resolve(JSObject().apply { put("error", "disconnect_first") })
                    return@post
                }
                if (action == "camera") {
                    cameraRequest = invoke to request.optString("title").take(100)
                    if (owner.checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
                        cameraPermission(invoke)
                    } else {
                        try {
                            requestPermissionForAlias("camera", invoke, "cameraPermission")
                        } catch (_: RuntimeException) {
                            cameraRequest = null
                            invoke.resolve(JSObject().apply { put("error", "camera_failed") })
                        }
                    }
                    return@post
                }
                val value = SharedImport.take(request.optString("token"))
                if (value == null) {
                    invoke.resolve(JSObject().apply { put("error", "share_expired") })
                    return@post
                }
                runRequest(invoke, JSONObject().put("action", "preview").put("kind", "text").put("text", value), null)
                return@post
            }
            if (action == "journal" || action == "clearJournal") {
                if (action == "clearJournal") vpn.clearJournal()
                val entries = JSONArray()
                for (event in vpn.journal()) {
                    entries.put(JSONObject().put("time", event.time).put("phase", event.phase.name))
                }
                invoke.resolve(JSObject().apply { put("entries", entries) })
                return@post
            }
            if (action == "vpnSettings") {
                try {
                    owner.startActivity(Intent(Settings.ACTION_VPN_SETTINGS))
                    invoke.resolve()
                } catch (_: RuntimeException) {
                    invoke.resolve(JSObject().apply { put("error", "settings_failed") })
                }
                return@post
            }
            if (action == "applications" || action == "applyApps") {
                applications(invoke, request)
                return@post
            }
            if (action == "paste") {
                val text = if (owner.hasWindowFocus()) owner.getSystemService(ClipboardManager::class.java)
                    .primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text else null
                invoke.resolve(JSObject().apply { put("text", text?.toString().orEmpty()) })
                return@post
            }
            if (action == "backup" || action == "open") {
                try {
                    document = invoke to request
                    startActivityForResult(invoke, MobileFiles.intent(request), "fileResult")
                } catch (_: Exception) {
                    document = null
                    invoke.reject("file_failed")
                }
                return@post
            }
            runRequest(invoke, request, null)
        }
    }

    @PermissionCallback
    fun cameraPermission(invoke: Invoke) {
        val (original, title) = cameraRequest ?: return
        if (original !== invoke) return
        cameraRequest = null
        val owner = current as? AppCompatActivity
        val core = client
        val failure = when {
            owner == null || owner.isFinishing || core == null -> "canceled"
            owner.checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED -> "camera_permission"
            !canImport -> "disconnect_first"
            !pending.compareAndSet(false, true) -> "busy"
            else -> null
        }
        if (failure != null) {
            invoke.resolve(JSObject().apply { put("error", failure) })
            return
        }
        scanner = QrCamera(checkNotNull(owner), checkNotNull(core)) { result ->
            scanner = null
            pending.set(false)
            invoke.resolve(JSObject(result))
        }
        scanner?.show(title)
    }

    private fun applications(invoke: Invoke, request: JSONObject) {
        val core = client
        if (core == null || !pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        fun finish(error: String) {
            pending.set(false)
            invoke.resolve(JSObject().apply { if (error.isNotEmpty()) put("error", error) })
        }
        val apps = AppRouting(app)
        if (request.optString("action") == "applications") {
            core.run({ apps.list() }) { result ->
                pending.set(false)
                invoke.resolve(JSObject(result))
            }
            return
        }
        val policy = try {
            apps.parse(request)
        } catch (_: Exception) {
            finish("invalid_apps")
            return
        }
        if (vpn.phase in setOf(VpnSession.Phase.OFF, VpnSession.Phase.DENIED, VpnSession.Phase.FAILED)) {
            core.run({
                try {
                    apps.save(apps.checked(policy))
                    PorosVpnService.savedPolicy()
                    ""
                } catch (_: Exception) { "invalid_apps" }
            }) { error -> finish(if (error.isEmpty()) "" else "invalid_apps") }
        } else {
            PorosVpnService.change(policy, request.opt("reconnect") == true, request.opt("blockConfirmed") == true, ::finish)
        }
    }

    @ActivityCallback
    fun fileResult(invoke: Invoke, result: ActivityResult) {
        val (original, request) = document ?: return
        if (original !== invoke) return
        document = null
        val uri = result.data?.data
        if (result.resultCode != Activity.RESULT_OK || uri == null || uri.scheme != "content") {
            invoke.resolve(JSObject().apply { put("error", "canceled") })
            return
        }
        runRequest(invoke, request, uri)
    }

    private fun runRequest(invoke: Invoke, request: JSONObject, uri: android.net.Uri?) {
        val action = request.optString("action")
        if (action !in setOf("library", "preset", "discard") && !canImport) {
            invoke.resolve(JSObject().apply { put("error", "disconnect_first") })
            return
        }
        val session = client
        if (session == null || !pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        session.run({
            if (action == "library") AppRouting(app).load()
            session.files.execute(app.contentResolver, request, uri)
        }) { result ->
            pending.set(false)
            try {
                invoke.resolve(JSObject(result))
            } catch (_: org.json.JSONException) {
                invoke.reject("invalid_response")
            }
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
