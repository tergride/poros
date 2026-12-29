package dev.tergride.poros.mobile

import java.io.File
import java.util.concurrent.Executor
import java.util.concurrent.Executors

internal object NativeCore {
    external fun info(dir: String, keys: ProfileKeys): ByteArray
    external fun call(request: ByteArray): ByteArray
    external fun startVpn(service: PorosVpnService, remote: Boolean, fixture: String, approvedServer: String): Boolean
    external fun networkChanged(name: String, mtu: Int)
    external fun stopVpn()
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
        val files = MobileFiles()
        private var closed = false

        fun run(action: () -> String, reply: (String) -> Unit) {
            worker.execute {
                if (closed || !loaded || !clients.contains(this)) {
                    reply("""{"error":"closed"}""")
                    return@execute
                }
                val value = try {
                    action()
                } catch (_: Exception) {
                    """{"error":"file_failed"}"""
                } catch (_: LinkageError) {
                    """{"error":"library_missing"}"""
                }
                reply(value)
            }
        }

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

        fun close(beforeRelease: () -> Unit = {}) {
            worker.execute {
                if (closed) return@execute
                closed = true
                beforeRelease()
                if (clients.remove(this)) {
                    try {
                        if (clients.isEmpty()) release() else files.discardPreview()
                    } catch (_: LinkageError) {
                        loaded = false
                    }
                }
            }
        }
    }
}
