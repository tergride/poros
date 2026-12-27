package dev.tergride.poros.mobile

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.nio.file.Files
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NativeCoreTest {
    @Test
    fun coldStartAndReopenWithoutWebView() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = Files.createTempDirectory(context.cacheDir.toPath(), "profile").toFile()
        fun read(client: CoreRuntime.Client) {
            val result = ArrayBlockingQueue<String>(1)
            client.info { result.offer(it) }
            val info = JSONObject(checkNotNull(result.poll(15, TimeUnit.SECONDS)))
            assertTrue(info.getString("singBox").let { it.isNotBlank() && it != "unknown" })
            assertTrue(info.getString("xray").isNotEmpty())
            assertEquals(dir.absolutePath, info.getString("dataDir"))
        }
        val host = CoreRuntime.shared
        val first = host.Client(dir)
        val second = host.Client(dir)
        try {
            read(first)
            read(second)
            first.close()
            read(second)
        } finally {
            first.close()
            second.close()
        }
        val reopened = host.Client(dir)
        try {
            read(reopened)
            assertEquals(1, dir.listFiles()?.count { it.name.startsWith("key-") })
        } finally {
            reopened.close()
        }
    }
}
