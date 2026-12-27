package dev.tergride.poros.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.TrafficStats
import android.net.VpnService
import android.os.Handler
import android.os.Looper
import java.io.File
import org.json.JSONObject

class PorosVpnService : VpnService() {
    companion object {
        private const val CHANNEL = "poros_vpn"
        private const val NOTIFICATION = 1
        private const val STOP = "dev.tergride.poros.STOP"
        private var running: PorosVpnService? = null
        internal val session = VpnSession()
        private fun remoteProfile(context: Context) = File(context.cacheDir, "vpn-remote.json")
        internal fun profile(context: Context) = remoteProfile(context).takeIf { it.isFile }
            ?: File(context.cacheDir, "vpn-check.json")
        internal fun isRemote(context: Context) = running?.remote ?: remoteProfile(context).isFile
        internal fun checkMode(context: Context) = File(context.cacheDir, "vpn-test-mode").isFile
        internal fun lockdown() = running?.isLockdownEnabled == true
        internal fun received() = running?.let { (TrafficStats.getUidRxBytes(it.applicationInfo.uid) - it.rx).coerceAtLeast(0) } ?: 0L
        internal fun sent() = running?.let { (TrafficStats.getUidTxBytes(it.applicationInfo.uid) - it.tx).coerceAtLeast(0) } ?: 0L

        internal fun stop() {
            if (session.stop()) running?.shutdown(false)
        }
    }

    private val main = Handler(Looper.getMainLooper())
    private var client: CoreRuntime.Client? = null
    @Volatile private var closing = false
    private var started = false
    private var remote = false
    private var test = false
    private var rx = 0L
    private var tx = 0L
    private var monitor: TunnelMonitor? = null
    private var notified: VpnSession.Phase? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == STOP) {
            stop()
            if (running == null) stopSelf()
            return START_NOT_STICKY
        }
        if (running != null) return START_NOT_STICKY
        running = this
        try {
            val file = profile(this)
            test = checkMode(this)
            rx = TrafficStats.getUidRxBytes(applicationInfo.uid)
            tx = TrafficStats.getUidTxBytes(applicationInfo.uid)
            remote = !test || file == remoteProfile(this)
            val notifications = getSystemService(NotificationManager::class.java)
            notifications.createNotificationChannel(
                NotificationChannel(CHANNEL, getString(R.string.vpn_channel), NotificationManager.IMPORTANCE_LOW)
            )
            startForeground(NOTIFICATION, notification())
            if (session.phase != VpnSession.Phase.STARTING) {
                shutdown(false)
                return START_NOT_STICKY
            }
            val core = CoreRuntime.shared.Client(File(noBackupFilesDir, "profile"))
            client = core
            core.info { info ->
                val ready = try {
                    check(!closing && JSONObject(info).has("singBox"))
                    val data = if (!test) "" else try {
                        check(file.length() in 1L..65536L)
                        file.readText()
                    } finally {
                        if (remote) check(file.delete())
                    }
                    started = NativeCore.startVpn(this, remote, data)
                    check(started && !closing)
                    true
                } catch (error: Exception) {
                    if (!closing) android.util.Log.w("PorosVPN", "Check failed: native=$started, ${error.javaClass.simpleName}")
                    false
                } catch (_: LinkageError) {
                    false
                }
                main.post {
                    if (closing) return@post
                    if (!ready) {
                        shutdown(true)
                        return@post
                    }
                    try {
                        monitor = TunnelMonitor(getSystemService(ConnectivityManager::class.java), session, remote,
                            { canceled -> TunnelCheck.verify(this, remote, canceled) },
                            {
                                if (notified != session.phase) {
                                    notified = session.phase
                                    notifications.notify(NOTIFICATION, notification())
                                }
                            })
                        monitor?.start()
                    } catch (_: RuntimeException) {
                        shutdown(true)
                    }
                }
            }
        } catch (error: RuntimeException) {
            android.util.Log.w("PorosVPN", "Service failed: ${error.javaClass.simpleName}")
            shutdown(true)
        }
        return START_NOT_STICKY
    }

    // Only fixtures are restricted to Poros. detachFd transfers ownership to Go
    // even if the native stack later fails to start.
    fun establishTunnel(v4: String, prefix4: Int, v6: String, prefix6: Int, mtu: Int): Int {
        if (closing) return -1
        return Builder()
            .setSession(getString(R.string.vpn_channel))
            .setMtu(mtu)
            .addAddress(v4, prefix4)
            .addAddress(v6, prefix6)
            .addRoute("0.0.0.0", 0)
            .addRoute("::", 0)
            .addDnsServer(if (remote) "1.1.1.1" else "192.0.2.53")
            .apply { if (test) addAllowedApplication(packageName) }
            .establish()?.use { it.detachFd() } ?: -1
    }

    private fun notification(): Notification {
        val text = when (session.phase) {
            VpnSession.Phase.ON -> if (test) R.string.vpn_on else R.string.vpn_connected
            VpnSession.Phase.OFFLINE -> R.string.vpn_offline
            VpnSession.Phase.RETRYING -> R.string.vpn_retrying
            else -> R.string.vpn_starting
        }
        val flags = PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT
        val stop = PendingIntent.getService(this, 0, Intent(this, javaClass).setAction(STOP), flags)
        val open = packageManager.getLaunchIntentForPackage(packageName)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(R.drawable.ic_vpn)
            .setContentTitle(getString(R.string.vpn_channel))
            .setContentText(getString(text))
            .setContentIntent(open?.let { PendingIntent.getActivity(this, 0, it, flags) })
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .apply {
                if (android.os.Build.VERSION.SDK_INT >= 31) {
                    setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
                }
            }
            .addAction(Notification.Action.Builder(null, getString(R.string.vpn_stop), stop).build())
            .build()
    }

    private fun shutdown(failed: Boolean) {
        if (closing) return
        closing = true
        session.stop()
        monitor?.close()
        monitor = null
        val core = client
        if (core == null) {
            finishShutdown(failed)
            return
        }
        core.close {
            try {
                if (started) NativeCore.stopVpn()
            } finally {
                main.post { finishShutdown(failed) }
            }
        }
    }

    private fun finishShutdown(failed: Boolean) {
        running = null
        session.finish(failed)
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onRevoke() {
        main.post { shutdown(false) }
    }

    override fun onDestroy() {
        if (running === this) shutdown(false)
        super.onDestroy()
    }
}
