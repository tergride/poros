package dev.tergride.poros.mobile

import android.content.ContentResolver
import android.content.Intent
import android.net.Uri
import android.util.Base64
import org.json.JSONObject
import java.io.ByteArrayOutputStream

internal class MobileFiles {
    companion object {
        private const val LIMIT = 16 * 1024 * 1024

        fun intent(request: JSONObject): Intent {
            val save = request.getString("action") == "backup"
            return Intent(if (save) Intent.ACTION_CREATE_DOCUMENT else Intent.ACTION_OPEN_DOCUMENT).apply {
                addCategory(Intent.CATEGORY_OPENABLE)
                type = when {
                    save -> "application/json"
                    request.optString("kind") == "qr" -> "image/*"
                    else -> "*/*"
                }
                if (save) putExtra(Intent.EXTRA_TITLE, "Poros-backup.json")
            }
        }
    }

    // The runtime worker serializes requests from all screens, but each screen
    // can discard only the last preview it received.
    private var previewToken: String? = null

    fun discardPreview(): String {
        val token = previewToken ?: return "{}"
        previewToken = null
        return call(JSONObject().put("action", "discard").put("token", token))
    }

    private fun call(request: JSONObject): String {
        val raw = request.toString().toByteArray()
        return try { String(NativeCore.call(raw), Charsets.UTF_8) } finally { raw.fill(0) }
    }

    // Only the URI returned by Android is used. Neither file paths nor the
    // contents of a backup are passed to JavaScript.
    fun execute(resolver: ContentResolver, request: JSONObject, uri: Uri?): String {
        val action = request.getString("action")
        if (action == "open") {
            val data = checkNotNull(resolver.openInputStream(checkNotNull(uri))).use { input ->
                val out = ByteArrayOutputStream()
                val block = ByteArray(32768)
                while (true) {
                    val size = input.read(block)
                    if (size < 0) break
                    if (out.size() + size > LIMIT) return """{"error":"too_large"}"""
                    out.write(block, 0, size)
                }
                out.toByteArray()
            }
            val text = if (request.optString("kind") == "qr") Base64.encodeToString(data, Base64.NO_WRAP)
                else String(data, Charsets.UTF_8).removePrefix("\uFEFF")
            request.put("action", "preview").put("text", text)
        }
        val result = call(request)
        when (action) {
            "preview", "open", "resolveLink" -> {
                val token = JSONObject(result).optString("token")
                if (token.isNotEmpty()) previewToken = token
            }
            "discard", "confirm" -> if (previewToken == request.optString("token")) previewToken = null
        }
        if (action != "backup") return result
        val file = JSONObject(result)
        if (file.has("error")) return result
        val content = file.getString("text").toByteArray()
        if (content.size > LIMIT) return """{"error":"too_large"}"""
        checkNotNull(resolver.openOutputStream(checkNotNull(uri), "wt")).use { it.write(content) }
        return "{}"
    }
}
