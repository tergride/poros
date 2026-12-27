package dev.tergride.poros.mobile

import android.app.Activity
import android.content.Intent
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import java.util.UUID

// Keep the incoming intent out of the launcher Activity, WebView and recents.
class ImportActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        try {
            if (savedInstanceState != null) return
            val launch = packageManager.getLaunchIntentForPackage(packageName) ?: return
            val id = SharedImport.offer(intent) ?: return
            try {
                startActivity(launch)
            } catch (_: RuntimeException) {
                SharedImport.take(id)
            }
        } finally {
            finish()
        }
    }
}

// Accessed only from the main thread. The consent shown for one request must
// never authorize another request, including a newer share from the same app.
internal object SharedImport {
    private const val LIMIT = 128 * 1024
    private const val TTL = 180_000L
    private class Pending(val id: String, val text: String, val expires: Long)
    private var pending: Pending? = null
    private val handler = Handler(Looper.getMainLooper())
    private val expire = Runnable { pending = null }

    fun offer(intent: Intent): String? {
        if (intent.flags and Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY != 0) return null
        val input = try {
            when (intent.action) {
                Intent.ACTION_SEND -> {
                    if (intent.type != "text/plain" || intent.data != null || intent.hasExtra(Intent.EXTRA_STREAM)) return null
                    intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()
                }
                Intent.ACTION_VIEW -> intent.dataString?.takeIf { it.startsWith("poros://addsub/") && it.length > "poros://addsub/".length }
                else -> null
            }
        } catch (_: RuntimeException) {
            null
        } ?: return null
        if (input.length > LIMIT || input.isBlank() || '\u0000' in input || input.toByteArray().size > LIMIT) return null
        val id = UUID.randomUUID().toString()
        pending = Pending(id, input.trim(), SystemClock.elapsedRealtime() + TTL)
        handler.removeCallbacks(expire)
        handler.postDelayed(expire, TTL)
        return id
    }

    fun id(): String? {
        val request = pending ?: return null
        if (SystemClock.elapsedRealtime() < request.expires) return request.id
        pending = null
        return null
    }

    fun take(token: String): String? {
        if (id() != token) return null
        val request = pending
        pending = null
        handler.removeCallbacks(expire)
        return request?.text
    }
}
