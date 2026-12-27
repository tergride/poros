package dev.tergride.poros.mobile

import java.util.UUID

// Only the main thread advances the session. A late worker result cannot
// resurrect a canceled connection or reset its clock on Activity recreation.
internal class VpnSession {
    enum class Phase { OFF, PERMISSION, STARTING, ON, OFFLINE, RETRYING, STOPPING, DENIED, FAILED }

    data class Event(val time: Long, val phase: Phase)

    private val events = ArrayDeque<Event>()
    fun journal() = events.toList()
    fun clearJournal() = events.clear()

    var onPhaseChanged: (() -> Unit)? = null
    private var tileRequest: String? = null
    private var tileDeadline = 0L

    // The launcher and the WebView can both read state before the visible screen is ready.
    fun requestTile(now: Long): String? {
        if (!canRequest) return null
        tileDeadline = now + 60_000
        return UUID.randomUUID().toString().also { tileRequest = it }
    }

    fun pendingTile(now: Long): String? = tileRequest?.takeIf { canRequest && now < tileDeadline }

    fun claimTile(id: String, now: Long): Boolean {
        if (id != pendingTile(now)) return false
        tileRequest = null
        return true
    }

    var phase = Phase.OFF
        private set(value) {
            if (value == field) return
            field = value
            if (events.size == 50) events.removeLast()
            events.addFirst(Event(System.currentTimeMillis(), value))
            tileRequest = null
            onPhaseChanged?.invoke()
        }
    var approvedServer = ""
        private set
    private var since: Long? = null
    private var retryDelay = 1000L

    val active: Boolean
        get() = phase == Phase.ON || phase == Phase.STARTING || phase == Phase.RETRYING || phase == Phase.OFFLINE

    private val canRequest: Boolean
        get() = phase == Phase.OFF || phase == Phase.DENIED || phase == Phase.FAILED

    fun request(approval: String = ""): Boolean {
        if (!canRequest) return false
        if (approval.isNotEmpty() && !approval.matches(Regex("[0-9a-f]{16}"))) return false
        approvedServer = approval
        phase = Phase.PERMISSION
        since = null
        retryDelay = 1000L
        return true
    }

    fun authorize(granted: Boolean): Boolean {
        if (phase != Phase.PERMISSION) return false
        if (!granted) approvedServer = ""
        phase = if (granted) Phase.STARTING else Phase.DENIED
        return granted
    }

    fun restore(systemStart: Boolean, prepared: Boolean, unlocked: Boolean): Boolean {
        return systemStart && prepared && unlocked && request() && authorize(true)
    }

    fun reconfigure(): Boolean {
        if (phase != Phase.ON && phase != Phase.OFFLINE && phase != Phase.RETRYING) return false
        phase = Phase.STARTING
        since = null
        retryDelay = 1000L
        return true
    }

    fun connected(now: Long): Boolean {
        if (!active || phase == Phase.ON) return false
        if (since == null) since = now
        retryDelay = 1000L
        phase = Phase.ON
        return true
    }

    fun elapsed(now: Long) = if (phase == Phase.ON) (now - (since ?: now)).coerceAtLeast(0) / 1000 else 0L

    fun networkChanged(online: Boolean) {
        if (!active) return
        retryDelay = 1000L
        if (!online) phase = Phase.OFFLINE
        else if (phase != Phase.STARTING) phase = Phase.RETRYING
    }

    fun retry(): Long? {
        if (!active || phase == Phase.OFFLINE) return null
        phase = Phase.RETRYING
        val delay = retryDelay
        retryDelay = (delay * 2).coerceAtMost(30000L)
        return delay
    }

    fun stop(): Boolean {
        if (!active) return false
        approvedServer = ""
        phase = Phase.STOPPING
        return true
    }

    fun finish(failed: Boolean) {
        approvedServer = ""
        phase = if (failed) Phase.FAILED else Phase.OFF
    }
}
