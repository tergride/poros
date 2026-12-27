package dev.tergride.poros.mobile

internal data class AppPolicy(val mode: String, val packages: Set<String>) {
    init {
        require(mode in setOf("all", "only", "except"))
        require((mode == "all") == packages.isEmpty())
        require(packages.size <= 4096 && packages.all { it.length in 1..255 && it.matches(packageName) })
    }

    fun validate(visible: Set<String>) {
        require(visible.containsAll(packages))
    }

    // Validate before touching the current tunnel. Persist only a working replacement.
    fun replaceWith(
        next: AppPolicy,
        validate: (AppPolicy) -> Unit,
        start: (AppPolicy) -> Unit,
        save: (AppPolicy) -> Unit,
    ): String {
        try {
            validate(next)
        } catch (_: Exception) {
            return "invalid_apps"
        }
        try {
            start(next)
            save(next)
            return ""
        } catch (_: Exception) {
            return try {
                start(this)
                "apps_failed"
            } catch (_: Exception) {
                "restore_failed"
            }
        }
    }

    fun apply(owner: String, allow: (String) -> Unit, exclude: (String) -> Unit) {
        require(owner !in packages)
        when (mode) {
            "only" -> {
                // Keep the tunnel monitor and user diagnostics on the VPN too.
                packages.forEach(allow)
                allow(owner)
            }
            "except" -> packages.forEach(exclude)
        }
    }

    companion object {
        private val packageName = Regex("[a-zA-Z][a-zA-Z0-9_]*(\\.[a-zA-Z][a-zA-Z0-9_]*)*")
        val all = AppPolicy("all", emptySet())
    }
}
