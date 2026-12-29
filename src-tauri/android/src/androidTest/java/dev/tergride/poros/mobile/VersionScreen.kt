package dev.tergride.poros.mobile

import android.view.accessibility.AccessibilityNodeInfo

internal const val checkPackage = "dev.tergride.poros.check"
private val engineVersions = listOf("sing-box", "Xray").map { Regex("""$it\s+[vV]?\d+\.\d+""") }

// Keep page contents local. Only structural data may be recorded on a failed check.
internal data class VersionScreen(
    val window: Int,
    val nodes: Int,
    val versions: Boolean,
    val structure: List<String>,
)

internal fun readVersionScreen(root: AccessibilityNodeInfo?): VersionScreen? {
    if (root == null || root.packageName != checkPackage || root.windowId < 0) return null
    val labels = mutableListOf<String>()
    val structure = mutableListOf<String>()
    var nodes = 0
    fun visit(node: AccessibilityNodeInfo) {
        if (nodes >= 250 || node.packageName != checkPackage || node.windowId != root.windowId) return
        nodes++
        val children = node.childCount
        if (structure.size < 24) {
            val type = node.className?.toString()?.substringAfterLast('.')
            structure.add("$type:$children")
        }
        if (node.isVisibleToUser) {
            (node.text?.takeIf { it.isNotBlank() } ?: node.contentDescription)?.let { labels.add(it.toString()) }
        }
        for (i in 0 until children) {
            if (nodes >= 250) break
            node.getChild(i)?.let { visit(it) }
        }
    }
    visit(root)
    val text = labels.joinToString(" ")
    return VersionScreen(root.windowId, nodes, engineVersions.all { it.containsMatchIn(text) }, structure)
}
