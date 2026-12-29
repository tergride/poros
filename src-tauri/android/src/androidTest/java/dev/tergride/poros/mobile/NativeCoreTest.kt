package dev.tergride.poros.mobile

import android.app.Activity
import android.content.ContextWrapper
import android.content.Intent
import android.net.Uri
import android.util.AtomicFile
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.app.ActivityOptionsCompat
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.nio.file.Files
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.UUID
import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class NativeCoreTest {
    @Test
    fun windowDialogsDiscardLateResultsAndReleaseFailedLaunches() {
        InstrumentationRegistry.getInstrumentation().runOnMainSync {
            val registry = object : ActivityResultRegistry() {
                var code = 0
                var fail = false

                override fun <I, O> onLaunch(
                    requestCode: Int, contract: ActivityResultContract<I, O>, input: I, options: ActivityOptionsCompat?,
                ) {
                    if (fail) error("launch failed")
                    code = requestCode
                }
            }
            val vpn = VpnSession()
            val old = WindowDialogs(registry)
            val open = ActivityResultContracts.StartActivityForResult()
            val camera = ActivityResultContracts.RequestPermission()
            var canceled = 0
            assertTrue(vpn.request())
            old.launch(open, Intent(), { canceled++; vpn.authorize(false) }) { error("stale VPN result") }
            val previous = registry.code
            assertTrue(runCatching { old.launch(camera, "camera", {}) {} }.isFailure)
            assertEquals(previous, registry.code)
            old.close()
            old.close()
            assertEquals(1, canceled)
            assertEquals(VpnSession.Phase.DENIED, vpn.phase)
            assertTrue(runCatching { old.launch(open, Intent(), {}) {} }.isFailure)

            val current = WindowDialogs(registry)
            var selected = false
            current.launch(open, Intent(), { error("unexpected cancellation") }) { selected = true }
            val file = registry.code
            registry.dispatchResult(previous, Activity.RESULT_OK, Intent())
            assertTrue(current.busy && !selected)
            registry.dispatchResult(file, Activity.RESULT_OK, Intent())
            assertTrue(!current.busy && selected)

            registry.fail = true
            assertTrue(runCatching { current.launch(camera, "camera", {}) {} }.isFailure)
            assertTrue(!current.busy)
            registry.fail = false
            var granted = false
            current.launch(camera, "camera", { error("already answered") }) { granted = it }
            registry.dispatchResult(registry.code, true)
            assertTrue(granted && !current.busy)
            current.close()
        }
    }

    @Test
    fun receivedTextStaysBoundToOnePendingRequest() {
        InstrumentationRegistry.getInstrumentation().runOnMainSync {
            fun share(text: String) = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, text)
            val first = checkNotNull(SharedImport.offer(share("socks5://host:123")))
            for (bad in listOf(
                share("  "), share("x\u0000y"), share("я".repeat(66000)),
                share("link").setType("text/html"),
                share("link").putExtra(Intent.EXTRA_STREAM, Uri.parse("content://other/file")),
                share("link").addFlags(Intent.FLAG_ACTIVITY_LAUNCHED_FROM_HISTORY),
                Intent(Intent.ACTION_VIEW, Uri.parse("poros://addsub.evil/example")),
                Intent(Intent.ACTION_VIEW, Uri.parse("poros://route/invalid")),
                Intent(Intent.ACTION_VIEW, Uri.parse("poros://addsub/")),
            )) assertNull(SharedImport.offer(bad))
            assertEquals(first, SharedImport.id())
            val link = "poros://addsub/https://example.invalid/test"
            val second = checkNotNull(SharedImport.offer(Intent(Intent.ACTION_VIEW, Uri.parse(link))))
            assertNull(SharedImport.take(first))
            assertEquals(link, SharedImport.take(second))
            assertNull(SharedImport.take(second))
            assertNull(SharedImport.id())
        }
    }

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

    private fun assertPreviewFields(expected: JSONObject, actual: JSONObject) {
        assertEquals(expected.length(), actual.length())
        for (key in expected.keys()) {
            val value = actual.get(key)
            val matches = when (val sample = expected.get(key)) {
                is JSONObject -> {
                    assertPreviewFields(sample, actual.getJSONObject(key))
                    true
                }
                is JSONArray -> value is JSONArray && value.toString() == sample.toString()
                else -> value == sample
            }
            assertTrue("Unexpected preview field: $key", matches)
        }
    }

    private fun openProfile(dir: File): CoreRuntime.Client {
        val client = CoreRuntime.shared.Client(dir)
        val ready = ArrayBlockingQueue<String>(1)
        client.info { ready.offer(it) }
        assertTrue(JSONObject(checkNotNull(ready.poll(15, TimeUnit.SECONDS))).has("singBox"))
        return client
    }

    @Test
    fun previewCleanupIsScopedToItsClient() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val dir = Files.createTempDirectory(context.cacheDir.toPath(), "preview").toFile()
        fun request(client: CoreRuntime.Client, action: String, data: JSONObject = JSONObject()): JSONObject {
            val answer = ArrayBlockingQueue<String>(1)
            client.run({
                client.files.execute(context.contentResolver, data.put("action", action), null)
            }) { answer.offer(it) }
            return JSONObject(checkNotNull(answer.poll(15, TimeUnit.SECONDS)))
        }
        fun preview(client: CoreRuntime.Client): String {
            val link = "vless://${UUID.randomUUID()}@edge.example:443?security=tls#Test"
            return request(client, "preview", JSONObject().put("kind", "text").put("text", link)).getString("token")
        }

        val current = openProfile(dir)
        try {
            fun confirm(token: String) = request(current, "confirm", JSONObject().put("token", token))
            val previous = openProfile(dir)
            val closed = try { preview(previous) } finally { previous.close() }
            assertEquals("preview_expired", confirm(closed).getString("error"))

            val late = openProfile(dir)
            val (stale, selected) = try { preview(late) to preview(current) } finally { late.close() }
            assertEquals("preview_expired", confirm(stale).getString("error"))
            assertTrue(!confirm(selected).has("error"))
            assertEquals("preview_expired", confirm(selected).getString("error"))
            assertEquals(1, request(current, "library").getJSONArray("servers").length())
        } finally {
            current.close()
        }
    }

    @Test
    fun importRequiresConfirmationAndSurvivesReopening() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val samples = InstrumentationRegistry.getInstrumentation().context.assets
            .open("mobile-previews.json").bufferedReader().use { JSONObject(it.readText()) }
        fun checkPreview(kind: String, preview: JSONObject): String {
            val token = preview.get("token")
            check(token is String && token.isNotBlank())
            val sample = samples.getJSONObject(kind)
            sample.put("token", token)
            if (kind == "backup") {
                val created = preview.getJSONObject("backup").get("created")
                check(created is Long && created > 0L)
                sample.getJSONObject("backup").put("created", created)
            }
            assertPreviewFields(sample, preview)
            return token
        }
        fun profile() = Files.createTempDirectory(context.cacheDir.toPath(), "mobile").toFile()
        fun call(action: String, data: JSONObject = JSONObject()): JSONObject {
            val request = data.put("action", action).toString().toByteArray()
            return JSONObject(String(NativeCore.call(request), Charsets.UTF_8))
        }
        val first = openProfile(profile())
        val id = UUID.randomUUID()
        val password = UUID.randomUUID().toString()
        val link = "vless://$id@edge.example:443?security=tls#Москва"
        val file = try {
            val preview = call("preview", JSONObject().put("kind", "text").put("text", link))
            val token = checkPreview("text", preview)
            assertTrue(!preview.toString().contains(id.toString()))
            assertEquals(0, call("library").getJSONArray("servers").length())
            call("confirm", JSONObject().put("token", token))
            val lib = call("library")
            assertTrue(!lib.toString().contains(id.toString()))
            assertEquals("Москва", lib.getJSONArray("servers").getJSONObject(0).getString("name"))
            call("backup", JSONObject().put("password", password)).getString("text")
        } finally {
            first.close()
        }
        assertTrue(!file.contains(id.toString()))
        val destination = profile()
        val target = openProfile(destination)
        try {
            assertEquals(0, call("library").getJSONArray("servers").length())
            val restore = JSONObject().put("kind", "backup").put("text", file)
            assertEquals("backup_password_wrong", call("preview", restore.put("password", "wrong")).getString("error"))
            assertEquals(0, call("library").getJSONArray("servers").length())
            val token = checkPreview("backup", call("preview", restore.put("password", password)))
            assertEquals(0, call("library").getJSONArray("servers").length())
            call("confirm", JSONObject().put("token", token))
        } finally {
            target.close()
        }
        val again = openProfile(destination)
        try {
            val servers = call("library").getJSONArray("servers")
            assertEquals(1, servers.length())
            assertEquals("Москва", servers.getJSONObject(0).getString("name"))
            assertTrue(!servers.toString().contains(id.toString()))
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
