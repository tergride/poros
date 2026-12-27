package dev.tergride.poros.mobile

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.io.File
import java.nio.file.Files
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import org.json.JSONObject
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class SubscriptionTest {
    @Test
    fun reviewImportAndRefresh() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val source = File(context.cacheDir, "subscription-check")
        assumeTrue(InstrumentationRegistry.getArguments().getString("subscription") == "check")
        check(source.isFile)
        val link = try { source.readText().trim() } finally { check(source.delete()) }
        val dir = Files.createTempDirectory(context.cacheDir.toPath(), "subscription").toFile()
        val client = CoreRuntime.shared.Client(dir)
        fun call(action: String, data: JSONObject = JSONObject()): JSONObject {
            val payload = data.put("action", action).toString().toByteArray()
            val response = JSONObject(String(NativeCore.call(payload), Charsets.UTF_8))
            check(!response.has("error") && !response.toString().contains(link))
            return response
        }
        try {
            val ready = ArrayBlockingQueue<String>(1)
            client.info { ready.offer(it) }
            check(JSONObject(checkNotNull(ready.poll(15, TimeUnit.SECONDS))).has("singBox"))
            val preview = call("preview", JSONObject().put("kind", "subscription").put("text", link))
            check(preview.getInt("count") > 0 && call("library").getJSONArray("groups").length() == 0)
            call("confirm", JSONObject().put("token", preview.getString("token")))
            val id = call("library").getJSONArray("groups").getJSONObject(0).getString("id")
            val update = call("preview", JSONObject().put("kind", "update").put("id", id))
            call("confirm", JSONObject().put("token", update.getString("token")))
            val result = call("library")
            check(result.getJSONArray("groups").length() == 1)
            check(result.getJSONArray("servers").length() == update.getInt("count"))
        } finally {
            client.close()
        }
    }
}
