package dev.tergride.poros.mobile

import android.content.ContextWrapper
import android.util.AtomicFile
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.nio.file.Files
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.UUID
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NativeCoreTest {
    @Test
    fun localAppSelectionSurvivesReopeningAndRejectsUnreadableData() {
        val target = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = Files.createTempDirectory(target.cacheDir.toPath(), "selection").toFile()
        val context = object : ContextWrapper(target) {
            override fun getNoBackupFilesDir() = dir
        }
        val routing = AppRouting(context)
        assertEquals(AppPolicy.all, routing.load())
        val selected = AppPolicy("only", setOf("app.maps"))
        routing.save(selected)
        assertEquals(selected, AppRouting(context).load())
        val file = AtomicFile(dir.resolve("vpn-apps.json"))
        val out = file.startWrite()
        out.write(0)
        file.failWrite(out)
        assertEquals(selected, routing.load())
        file.baseFile.writeText("""{"mode":"only","packages":[]}""")
        assertEquals(null, routing.load())
        assertTrue(JSONObject(routing.list()).getBoolean("invalid"))
    }

    @Test
    fun importRequiresConfirmationAndSurvivesReopening() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = Files.createTempDirectory(context.cacheDir.toPath(), "mobile").toFile()
        val core = CoreRuntime.shared
        fun open(): CoreRuntime.Client {
            val client = core.Client(dir)
            val ready = ArrayBlockingQueue<String>(1)
            client.info { ready.offer(it) }
            assertTrue(JSONObject(checkNotNull(ready.poll(15, TimeUnit.SECONDS))).has("singBox"))
            return client
        }
        fun call(action: String, data: JSONObject = JSONObject()): JSONObject {
            val request = data.put("action", action).toString().toByteArray()
            return JSONObject(String(NativeCore.call(request), Charsets.UTF_8))
        }
        val first = open()
        val id = UUID.randomUUID()
        val password = UUID.randomUUID().toString()
        val link = "vless://$id@edge.example:443?security=tls#Москва"
        try {
            val preview = call("preview", JSONObject().put("kind", "text").put("text", link))
            assertEquals(1, preview.getInt("count"))
            assertTrue(!preview.toString().contains(id.toString()))
            assertEquals(0, call("library").getJSONArray("servers").length())
            call("confirm", JSONObject().put("token", preview.getString("token")))
            val lib = call("library")
            assertTrue(!lib.toString().contains(id.toString()))
            assertEquals("Москва", lib.getJSONArray("servers").getJSONObject(0).getString("name"))
            val file = call("backup", JSONObject().put("password", password)).getString("text")
            assertTrue(!file.contains(id.toString()))
            val restore = JSONObject().put("kind", "backup").put("text", file)
            assertEquals("backup_password_wrong", call("preview", restore.put("password", "wrong")).getString("error"))
            val token = call("preview", restore.put("password", password)).getString("token")
            call("confirm", JSONObject().put("token", token))
        } finally {
            first.close()
        }
        val again = open()
        try {
            assertEquals(1, call("library").getJSONArray("servers").length())
        } finally {
            again.close()
        }
    }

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
