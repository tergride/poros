package dev.tergride.poros.mobile

import org.junit.Assert.*
import org.junit.Test

class AppPolicyTest {
    @Test
    fun modesUseOneListAndKeepDiagnosticsOnVpn() {
        val allow = mutableListOf<String>()
        val exclude = mutableListOf<String>()
        fun apply(policy: AppPolicy) = policy.apply("me", { allow.add(it) }, { exclude.add(it) })
        apply(AppPolicy.all)
        assertTrue(allow.isEmpty() && exclude.isEmpty())
        apply(AppPolicy("only", setOf("app.a", "app.b")))
        assertEquals(listOf("app.a", "app.b", "me"), allow)
        assertTrue(exclude.isEmpty())
        allow.clear()
        apply(AppPolicy("except", setOf("app.a")))
        assertEquals(listOf("app.a"), exclude)
        assertTrue(allow.isEmpty())
    }

    @Test
    fun missingOrCorruptSelectionCannotTurnIntoAllApps() {
        for (mode in listOf("only", "except")) {
            assertThrows(IllegalArgumentException::class.java) { AppPolicy(mode, emptySet()) }
            assertThrows(IllegalArgumentException::class.java) { AppPolicy(mode, setOf("app.a", "app.b")).validate(setOf("app.a")) }
            assertThrows(IllegalArgumentException::class.java) { AppPolicy(mode, setOf("app.a")).validate(emptySet()) }
            assertThrows(IllegalArgumentException::class.java) { AppPolicy(mode, setOf("me")).apply("me", {}, {}) }
        }
        assertThrows(IllegalArgumentException::class.java) { AppPolicy("unknown", emptySet()) }
        assertThrows(IllegalArgumentException::class.java) { AppPolicy("all", setOf("app.a")) }
        assertThrows(IllegalArgumentException::class.java) { AppPolicy("only", setOf("bad/name")) }
    }

    @Test
    fun replacementValidatesFirstAndReportsWhenThePreviousTunnelCannotReturn() {
        val previous = AppPolicy("only", setOf("app.a"))
        val next = AppPolicy("except", setOf("app.b"))
        val attempts = mutableListOf<AppPolicy>()
        val saved = mutableListOf<AppPolicy>()
        fun start(policy: AppPolicy) { attempts.add(policy) }
        fun save(policy: AppPolicy) { saved.add(policy) }
        assertEquals("invalid_apps", previous.replaceWith(next, { it.validate(emptySet()) }, ::start, ::save))
        assertTrue(attempts.isEmpty())
        assertEquals("apps_failed", previous.replaceWith(next, {}, ::start) { error("write failed") })
        assertEquals(listOf(next, previous), attempts)
        attempts.clear()
        assertEquals("restore_failed", previous.replaceWith(next, {}, { start(it); error("no VPN") }, ::save))
        assertEquals(listOf(next, previous), attempts)
        assertTrue(saved.isEmpty())
        assertEquals("", previous.replaceWith(next, {}, ::start, ::save))
        assertEquals(listOf(next), saved)
    }

    @Test
    fun restoreNeedsSystemApprovalAndUnlockedProfile() {
        val s = VpnSession()
        assertFalse(s.restore(false, true, true))
        assertFalse(s.restore(true, false, true))
        assertFalse(s.restore(true, true, false))
        assertTrue(s.restore(true, true, true))
        assertFalse(s.restore(true, true, true))
        assertTrue(s.connected(1000))
        assertTrue(s.reconfigure())
        assertFalse(s.reconfigure())
        assertTrue(s.connected(10000))
        assertEquals(1L, s.elapsed(11000))
        s.stop()
        assertFalse(s.reconfigure())
    }
}
