package dev.tergride.poros.mobile

import android.content.Intent
import android.net.VpnService
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File

@RunWith(AndroidJUnit4::class)
class ServiceStartTest {
    @Test
    fun coldServiceWithNoActivity() {
        assumeTrue(InstrumentationRegistry.getArguments().getString("peer") == "local")
        val runner = InstrumentationRegistry.getInstrumentation()
        val context = runner.targetContext
        val session = PorosVpnService.session
        val marker = File(context.cacheDir, "vpn-test-mode")
        val fixture = File(context.cacheDir, "vpn-check.json")
        val handover = File(context.cacheDir, "vpn-handover")
        fun await(phase: VpnSession.Phase) {
            val end = SystemClock.elapsedRealtime() + 25000
            do {
                var current: VpnSession.Phase? = null
                runner.runOnMainSync { current = session.phase }
                if (phase == current) return
                check(current != VpnSession.Phase.FAILED)
                if (phase == VpnSession.Phase.RETRYING) check(current != VpnSession.Phase.ON)
                SystemClock.sleep(200)
            } while (SystemClock.elapsedRealtime() < end)
            fail("VPN phase timeout")
        }
        fun start() {
            runner.runOnMainSync {
                assertTrue(session.restore(true, true, true))
                context.startForegroundService(Intent(context, PorosVpnService::class.java))
            }
        }
        fun stop() {
            runner.runOnMainSync { PorosVpnService.stop() }
            await(VpnSession.Phase.OFF)
        }
        assertTrue(marker.createNewFile())
        try {
            assertNull(VpnService.prepare(context))
            val input = JSONObject(fixture.readText())
            val tcpOnly = input.optBoolean("tcpOnly")
            // The very same peer must fail without its ephemeral trust anchor.
            if (input.has("testCA")) {
                fixture.writeText(JSONObject(input.toString()).apply { remove("testCA") }.toString())
                start()
                await(VpnSession.Phase.RETRYING)
                assertTrue(runCatching { TunnelCheck.verify(context, false, tcpOnly) { false } }.isFailure)
                runner.runOnMainSync {
                    check(session.journal().none { it.phase == VpnSession.Phase.ON })
                }
                stop()
                fixture.writeText(input.toString())
            }
            start()
            await(VpnSession.Phase.ON)
            TunnelCheck.verify(context, false, tcpOnly) { false }
            val link = input.optString("local")
            if (link.isNotEmpty()) {
                val request = JSONObject().put("action", "preview").put("kind", "text").put("text", link)
                val preview = JSONObject(String(NativeCore.call(request.toString().toByteArray()), Charsets.UTF_8))
                check(preview.getInt("count") == 1 && preview.getInt("unsupported") == 0)
                check(!preview.toString().contains(link))
                val discard = JSONObject().put("action", "discard").put("token", preview.getString("token"))
                NativeCore.call(discard.toString().toByteArray())
            }
            if (InstrumentationRegistry.getArguments().getString("handover") == "external") {
                for (next in listOf("mobile", "wifi")) {
                    handover.writeText(next)
                    val deadline = SystemClock.elapsedRealtime() + 50000
                    while (handover.exists() && SystemClock.elapsedRealtime() < deadline) SystemClock.sleep(200)
                    check(!handover.exists())
                    await(VpnSession.Phase.ON)
                    TunnelCheck.verify(context, false, tcpOnly) { false }
                }
            }
        } finally {
            try {
                stop()
            } finally {
                marker.delete()
                handover.delete()
                fixture.delete()
            }
        }
    }
}
