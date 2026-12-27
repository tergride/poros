package dev.tergride.poros.mobile

import android.content.Context
import android.content.Intent
import android.util.AtomicFile
import java.io.File
import java.io.FileNotFoundException
import org.json.JSONArray
import org.json.JSONObject

// All I/O runs on the core worker. Package names never leave this Android profile.
internal class AppRouting(private val context: Context) {
    private val file = AtomicFile(File(context.noBackupFilesDir, "vpn-apps.json"))

    private fun visible(labels: Boolean): Map<String, String> {
        val intent = Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_LAUNCHER)
        val pm = context.packageManager
        return pm.queryIntentActivities(intent, 0).asSequence()
            .map { it.activityInfo.applicationInfo }
            .filter { it.enabled && it.uid != context.applicationInfo.uid }
            .distinctBy { it.packageName }
            .associate { it.packageName to if (labels) it.loadLabel(pm).toString().take(128) else "" }
    }

    fun parse(input: JSONObject): AppPolicy {
        val names = input.getJSONArray("packages")
        require(names.length() <= 4096)
        val packages = (0 until names.length()).map { names.get(it) as String }.toSet()
        require(packages.size == names.length())
        return AppPolicy(input.get("mode") as String, packages)
    }

    private fun read(): AppPolicy {
        // Let AtomicFile recover an interrupted write before deciding this is a new profile.
        val bytes = try {
            file.readFully()
        } catch (e: FileNotFoundException) {
            if (file.baseFile.exists() || !context.noBackupFilesDir.canRead()) throw e
            return AppPolicy.all
        }
        return parse(JSONObject(String(bytes, Charsets.UTF_8)))
    }

    private fun encode(policy: AppPolicy) = JSONObject().put("mode", policy.mode)
        .put("packages", JSONArray(policy.packages.toList()))

    fun list(): String {
        val saved = runCatching { read() }.getOrNull()
        val entries = JSONArray()
        val apps = visible(true)
        for ((id, name) in apps) entries.put(JSONObject().put("id", id).put("name", name))
        return encode(saved ?: AppPolicy.all).put("invalid", saved == null).put("apps", entries).toString()
    }

    fun checked(policy: AppPolicy): AppPolicy {
        if (policy.mode != "all") policy.validate(visible(false).keys)
        return policy
    }

    fun save(policy: AppPolicy) {
        val data = encode(policy).toString().toByteArray()
        val out = file.startWrite()
        try {
            out.write(data)
            file.finishWrite(out)
        } catch (e: Exception) {
            file.failWrite(out)
            throw e
        }
        check(read() == policy)
        saved = policy
    }

    fun load(): AppPolicy? {
        saved = runCatching { read() }.getOrNull()
        return saved
    }

    companion object {
        @Volatile var saved: AppPolicy? = null
            private set
    }
}
