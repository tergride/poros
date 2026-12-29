package dev.tergride.poros.mobile

import android.os.Handler
import android.os.Looper
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.contract.ActivityResultContract
import java.util.UUID

// The result belongs to one WebView request. Recreated windows cannot resume its IPC call.
internal class WindowDialogs(private val registry: ActivityResultRegistry) {
    private class Request(val cancel: () -> Unit) {
        lateinit var launcher: ActivityResultLauncher<*>
    }

    private val main = Handler(Looper.getMainLooper())
    private var active: Request? = null
    private var closed = false
    val busy: Boolean get() = active != null

    fun <I, O> launch(contract: ActivityResultContract<I, O>, input: I, cancel: () -> Unit, reply: (O) -> Unit) {
        check(!closed && !busy)
        val request = Request(cancel)
        val launcher = registry.register("poros.${UUID.randomUUID()}", contract) { result ->
            if (active !== request) return@register
            active = null
            // AndroidX removes the in-flight key after returning from the result callback.
            main.post { request.launcher.unregister() }
            reply(result)
        }
        request.launcher = launcher
        active = request
        try {
            launcher.launch(input)
        } catch (error: RuntimeException) {
            active = null
            launcher.unregister()
            throw error
        }
    }

    fun close() {
        closed = true
        val request = active ?: return
        active = null
        request.launcher.unregister()
        request.cancel()
    }
}
