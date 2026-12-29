package dev.tergride.poros.mobile

import android.view.accessibility.AccessibilityNodeInfo

internal const val checkPackage = "dev.tergride.poros.check"
private val engineVersions = listOf("sing-box", "Xray").map { Regex("""$it\s+[vV]?\d+\.\d+""") }

// Keep page contents local to each observer. Only structural data may be recorded.
internal data class VersionScreen(
    val window: Int,
    val nodes: Int,
    val versions: Boolean,
    val stage: String,
    val visible: Int,
    val labeled: Int,
    val missing: Int,
    val structure: List<String>,
) {
    fun summary() = "window=$window nodes=$nodes versions=$versions stage=$stage " +
        "visible=$visible labeled=$labeled missing=$missing"
}

internal fun readVersionScreen(root: AccessibilityNodeInfo?): VersionScreen? {
    if (root == null || root.packageName != checkPackage || root.windowId < 0) return null
    val labels = mutableListOf<String>()
    val structure = mutableListOf<String>()
    var nodes = 0
    var visible = 0
    var missing = 0
    fun visit(node: AccessibilityNodeInfo) {
        if (nodes >= 250 || node.packageName != checkPackage || node.windowId != root.windowId) return
        nodes++
        val children = node.childCount
        if (structure.size < 24) {
            val type = node.className?.toString()?.substringAfterLast('.')
            structure.add("$type:$children")
        }
        if (node.isVisibleToUser) {
            visible++
            val label = node.text?.takeIf { it.isNotBlank() } ?: node.contentDescription
            if (!label.isNullOrBlank()) labels.add(label.toString())
        }
        for (i in 0 until children) {
            if (nodes >= 250) break
            val child = node.getChild(i)
            if (child == null) missing++ else visit(child)
        }
    }
    visit(root)
    val text = labels.joinToString(" ")
    val found = engineVersions.count { it.containsMatchIn(text) }
    val complete = found == engineVersions.size
    val stage = when {
        complete -> "complete"
        found > 0 -> "partial"
        "sing-box" in text || "Xray" in text -> "names"
        "Core is responding" in text || "Ядро отвечает" in text -> "ready"
        "Opening the core" in text || "Открываем ядро" in text -> "opening"
        labels.isEmpty() -> "empty"
        labels.all { it == "Poros" } -> "title"
        else -> "other"
    }
    return VersionScreen(root.windowId, nodes, complete, stage, visible, labels.size, missing, structure)
}
