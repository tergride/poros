package dev.tergride.poros.mobile

import java.io.File
import java.util.concurrent.Executor
import org.junit.Assert.assertEquals
import org.junit.Test

class CoreRuntimeTest {
    private val worker = Executor { it.run() }
    private val dir = File("profile")

    @Test
    fun lastClientClosesCoreAndReopeningReusesLibrary() {
        var loads = 0
        var closes = 0
        val runtime = CoreRuntime(worker, { loads++ }, { "info" }, { closes++ })
        val first = runtime.Client(dir)
        val second = runtime.Client(dir)
        val replies = mutableListOf<String>()
        first.info { replies.add(it) }
        second.info { replies.add(it) }
        first.close()
        first.info { replies.add(it) }
        assertEquals(0, closes)
        second.close()
        second.close()
        assertEquals(1, closes)
        val reopened = runtime.Client(dir)
        reopened.info { replies.add(it) }
        reopened.close()
        assertEquals(1, loads)
        assertEquals(2, closes)
        assertEquals(listOf("info", "info", """{"error":"closed"}""", "info"), replies)
    }

    @Test
    fun missingLibraryIsRetryableAndDoesNotCallNativeCode() {
        var attempts = 0
        val runtime = CoreRuntime(worker, {
            if (++attempts == 1) throw UnsatisfiedLinkError("missing")
        }, { "info" }, {})
        val client = runtime.Client(dir)
        val replies = mutableListOf<String>()
        client.info { replies.add(it) }
        client.info { replies.add(it) }
        client.close()
        assertEquals(listOf("""{"error":"library_missing"}""", "info"), replies)
    }
}
