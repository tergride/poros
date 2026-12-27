package dev.tergride.poros.mobile

import java.io.File
import java.util.concurrent.Executor
import java.util.concurrent.Executors

internal object NativeCore {
    external fun info(dir: String, keys: ProfileKeys): ByteArray
    external fun close(): Boolean
}

// The worker serializes all native calls. No Activity or WebView is required.
internal class CoreRuntime(
    private val worker: Executor,
    private val load: () -> Unit,
    private val read: (File) -> String,
    private val release: () -> Unit,
) {
    companion object {
        val shared = CoreRuntime(
            Executors.newSingleThreadExecutor(),
            { System.loadLibrary("poros_core") },
            { dir -> String(NativeCore.info(dir.absolutePath, ProfileKeys(dir)), Charsets.UTF_8) },
            { NativeCore.close() },
        )
    }

    private val clients = mutableSetOf<Client>()
    private var loaded = false

    inner class Client(private val dir: File) {
        private var closed = false

        fun info(reply: (String) -> Unit) {
            worker.execute {
                if (closed) {
                    reply("""{"error":"closed"}""")
                    return@execute
                }
                val result = try {
                    if (!loaded) {
                        load()
                        loaded = true
                    }
                    clients.add(this)
                    read(dir)
                } catch (_: LinkageError) {
                    """{"error":"library_missing"}"""
                } catch (_: Exception) {
                    """{"error":"open_failed"}"""
                }
                reply(result)
            }
        }

        fun close() {
            worker.execute {
                closed = true
                if (clients.remove(this) && clients.isEmpty()) {
                    try {
                        release()
                    } catch (_: LinkageError) {
                        loaded = false
                    }
                }
            }
        }
    }
}
