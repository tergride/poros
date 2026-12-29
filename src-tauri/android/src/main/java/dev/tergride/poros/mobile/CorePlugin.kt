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
import androidx.activity.result.ActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.appcompat.app.AppCompatActivity
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Channel
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.io.File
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

@TauriPlugin
class CorePlugin(owner: Activity) : Plugin(owner) {
    private val app = owner.applicationContext
    private val main = Handler(Looper.getMainLooper())
    private val vpn = PorosVpnService.session
    private val canImport: Boolean
        get() = vpn.phase in setOf(VpnSession.Phase.OFF, VpnSession.Phase.DENIED, VpnSession.Phase.FAILED)
    private var resumed: Channel? = null
    private val windows = PluginWindows(File(app.noBackupFilesDir, "profile")) { resumed?.send(JSObject()) }

    init {
        owner.runOnUiThread { windows.attach(owner as AppCompatActivity) }
    }

    @Command
    fun watchActivity(invoke: Invoke) {
        val watch = invoke.parseArgs(ActivityWatch::class.java)
        main.post { resumed = watch.resumed }
        invoke.resolve()
    }

    override fun onResume(activity: AppCompatActivity) {
        if (windows.attach(activity)) resumed?.send(JSObject())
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
                if (windows.current?.owner?.hasWindowFocus() == true) {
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
            val window = windows.current
            if (window == null || vpn.phase != VpnSession.Phase.ON || !window.pending.compareAndSet(false, true)) {
                invoke.reject("unavailable")
                return@post
            }
            window.client.run({ TunnelCheck.diagnose(app) }) { result ->
                window.pending.set(false)
                val data = JSObject(result)
                if (data.has("ip")) invoke.resolve(data) else invoke.reject("failed")
            }
        }
    }

    @Command
    fun vpnStart(invoke: Invoke) {
        val request = invoke.parseArgs(VpnRequest::class.java)
        main.post {
            val window = windows.current
            if (window == null || !window.owner.hasWindowFocus() || window.pending.get() || window.dialogs.busy ||
                (PorosVpnService.checkMode(app) && !PorosVpnService.profile(app).isFile) ||
                !vpn.request(request.approvedServer)) {
                invoke.reject("unavailable")
                return@post
            }
            val activity = window.owner
            try {
                val intent = VpnService.prepare(activity)
                if (intent == null) {
                    launchVpn()
                } else {
                    window.dialogs.launch(ActivityResultContracts.StartActivityForResult(), intent,
                        { vpn.authorize(false) }) { result ->
                        if (result.resultCode == Activity.RESULT_OK && !activity.isFinishing && !activity.isDestroyed) {
                            launchVpn()
                        } else {
                            vpn.authorize(false)
                        }
                    }
                }
                // The system dialog can outlive an IPC request. Its result arrives via vpn.state.
                invoke.resolve()
            } catch (_: RuntimeException) {
                vpn.finish(true)
                invoke.reject("vpn_failed")
            }
        }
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
            val window = windows.current
            val owner = window?.owner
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
            if (window == null || window.dialogs.busy || window.pending.get()) {
                invoke.reject("busy")
                return@post
            }
            if (action == "reviewShare" || action == "camera") {
                if (!window.owner.hasWindowFocus()) {
                    invoke.reject("unavailable")
                    return@post
                }
                if (!canImport) {
                    invoke.resolve(JSObject().apply { put("error", "disconnect_first") })
                    return@post
                }
                if (action == "camera") {
                    val title = request.optString("title").take(100)
                    if (window.owner.checkSelfPermission(Manifest.permission.CAMERA) == PackageManager.PERMISSION_GRANTED) {
                        showScanner(window, invoke, title)
                    } else {
                        try {
                            window.dialogs.launch(ActivityResultContracts.RequestPermission(), Manifest.permission.CAMERA,
                                { invoke.reject("closed") }) { granted ->
                                if (granted) showScanner(window, invoke, title)
                                else invoke.resolve(JSObject().apply { put("error", "camera_permission") })
                            }
                        } catch (_: RuntimeException) {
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
                runRequest(window, invoke, JSONObject().put("action", "preview").put("kind", "text").put("text", value), null)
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
                    window.owner.startActivity(Intent(Settings.ACTION_VPN_SETTINGS))
                    invoke.resolve()
                } catch (_: RuntimeException) {
                    invoke.resolve(JSObject().apply { put("error", "settings_failed") })
                }
                return@post
            }
            if (action == "applications" || action == "applyApps") {
                applications(window, invoke, request)
                return@post
            }
            if (action == "paste") {
                val text = if (window.owner.hasWindowFocus()) window.owner.getSystemService(ClipboardManager::class.java)
                    .primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.text else null
                invoke.resolve(JSObject().apply { put("text", text?.toString().orEmpty()) })
                return@post
            }
            if (action == "backup" || action == "open") {
                try {
                    window.dialogs.launch(ActivityResultContracts.StartActivityForResult(), MobileFiles.intent(request),
                        { invoke.reject("closed") }) { result ->
                        fileResult(window, invoke, request, result)
                    }
                } catch (_: Exception) {
                    invoke.reject("file_failed")
                }
                return@post
            }
            runRequest(window, invoke, request, null)
        }
    }

    private fun showScanner(window: PluginWindow, invoke: Invoke, title: String) {
        val owner = window.owner
        val failure = when {
            owner.isFinishing || owner.isDestroyed -> "canceled"
            owner.checkSelfPermission(Manifest.permission.CAMERA) != PackageManager.PERMISSION_GRANTED -> "camera_permission"
            !canImport -> "disconnect_first"
            !window.pending.compareAndSet(false, true) -> "busy"
            else -> null
        }
        if (failure != null) {
            invoke.resolve(JSObject().apply { put("error", failure) })
            return
        }
        window.scanner = QrCamera(owner, window.client) { result ->
            window.scanner = null
            window.pending.set(false)
            invoke.resolve(JSObject(result))
        }
        window.scanner?.show(title)
    }

    private fun applications(window: PluginWindow, invoke: Invoke, request: JSONObject) {
        val core = window.client
        if (!window.pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        fun finish(error: String) {
            window.pending.set(false)
            invoke.resolve(JSObject().apply { if (error.isNotEmpty()) put("error", error) })
        }
        val apps = AppRouting(app)
        if (request.optString("action") == "applications") {
            core.run({ apps.list() }) { result ->
                window.pending.set(false)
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

    private fun fileResult(window: PluginWindow, invoke: Invoke, request: JSONObject, result: ActivityResult) {
        val uri = result.data?.data
        if (window.owner.isFinishing || window.owner.isDestroyed || result.resultCode != Activity.RESULT_OK ||
            uri == null || uri.scheme != "content") {
            invoke.resolve(JSObject().apply { put("error", "canceled") })
            return
        }
        runRequest(window, invoke, request, uri)
    }

    private fun runRequest(window: PluginWindow, invoke: Invoke, request: JSONObject, uri: android.net.Uri?) {
        val action = request.optString("action")
        if (action !in setOf("library", "preset", "discard") && !canImport) {
            invoke.resolve(JSObject().apply { put("error", "disconnect_first") })
            return
        }
        val session = window.client
        if (!window.pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        session.run({
            if (action == "library") AppRouting(app).load()
            session.files.execute(app.contentResolver, request, uri)
        }) { result ->
            window.pending.set(false)
            try {
                invoke.resolve(JSObject(result))
            } catch (_: org.json.JSONException) {
                invoke.reject("invalid_response")
            }
        }
    }

    @Command
    fun appInfo(invoke: Invoke) {
        val window = windows.current
        if (window == null || !window.pending.compareAndSet(false, true)) {
            invoke.reject("busy")
            return
        }
        window.client.info { result ->
            window.pending.set(false)
            try {
                invoke.resolve(JSObject(result))
            } catch (_: org.json.JSONException) {
                invoke.reject("invalid_response")
            }
        }
    }
}
