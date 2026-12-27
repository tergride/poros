package dev.tergride.poros.mobile

import android.app.PendingIntent
import android.content.Intent
import android.os.Build
import android.os.SystemClock
import android.provider.Settings
import android.service.quicksettings.Tile
import android.service.quicksettings.TileService

class VpnTileService : TileService() {
    private val session = PorosVpnService.session
    private val refresh: () -> Unit = {
        // A disappearing System UI connection must not interrupt a VPN transition.
        try { update() } catch (_: RuntimeException) { }
    }

    override fun onStartListening() {
        super.onStartListening()
        session.onPhaseChanged = refresh
        refresh()
    }

    override fun onStopListening() {
        if (session.onPhaseChanged === refresh) session.onPhaseChanged = null
        super.onStopListening()
    }

    override fun onDestroy() {
        if (session.onPhaseChanged === refresh) session.onPhaseChanged = null
        super.onDestroy()
    }

    override fun onClick() {
        super.onClick()
        if (isLocked) unlockAndRun { if (!isLocked) applyClick() } else applyClick()
    }

    private fun applyClick() {
        when {
            PorosVpnService.alwaysOn() == true -> open(Intent(Settings.ACTION_VPN_SETTINGS))
            session.active -> PorosVpnService.stop()
            else -> {
                val launch = packageManager.getLaunchIntentForPackage(packageName) ?: return
                val id = session.requestTile(SystemClock.elapsedRealtime()) ?: return
                if (!open(launch)) session.claimTile(id, SystemClock.elapsedRealtime())
            }
        }
        refresh()
    }

    @Suppress("DEPRECATION")
    private fun open(intent: Intent): Boolean = try {
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        if (Build.VERSION.SDK_INT >= 34) {
            startActivityAndCollapse(PendingIntent.getActivity(this, 1, intent, PendingIntent.FLAG_IMMUTABLE))
        } else {
            startActivityAndCollapse(intent)
        }
        true
    } catch (_: RuntimeException) {
        false
    }

    private fun update() {
        val tile = qsTile ?: return
        val waiting = session.phase == VpnSession.Phase.PERMISSION || session.phase == VpnSession.Phase.STOPPING
        tile.state = when {
            waiting -> Tile.STATE_UNAVAILABLE
            session.active -> Tile.STATE_ACTIVE
            else -> Tile.STATE_INACTIVE
        }
        tile.subtitle = getString(
            if (PorosVpnService.alwaysOn() == true) R.string.tile_managed else when (session.phase) {
                VpnSession.Phase.ON -> R.string.vpn_connected
                VpnSession.Phase.OFFLINE -> R.string.vpn_offline
                VpnSession.Phase.RETRYING -> R.string.vpn_retrying
                VpnSession.Phase.STARTING -> R.string.vpn_starting
                VpnSession.Phase.PERMISSION -> R.string.tile_permission
                VpnSession.Phase.STOPPING -> R.string.tile_stopping
                else -> R.string.tile_connect
            }
        )
        tile.contentDescription = "${tile.label}, ${tile.subtitle}"
        tile.updateTile()
    }
}
