package dev.tergride.poros.mobile

import android.content.Intent
import android.net.VpnService
import android.os.SystemClock
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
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
        fun await(phase: VpnSession.Phase) {
            val end = SystemClock.elapsedRealtime() + 25000
            do {
                var current: VpnSession.Phase? = null
                runner.runOnMainSync { current = session.phase }
                if (phase == current) return
                check(current != VpnSession.Phase.FAILED)
                SystemClock.sleep(200)
            } while (SystemClock.elapsedRealtime() < end)
            fail("VPN phase timeout")
        }
        assertTrue(marker.createNewFile())
        try {
            assertNull(VpnService.prepare(context))
            runner.runOnMainSync {
                assertTrue(session.restore(true, true, true))
                context.startForegroundService(Intent(context, PorosVpnService::class.java))
            }
            await(VpnSession.Phase.ON)
            TunnelCheck.verify(context, false) { false }
        } finally {
            runner.runOnMainSync { PorosVpnService.stop() }
            await(VpnSession.Phase.OFF)
            marker.delete()
            File(context.cacheDir, "vpn-check.json").delete()
        }
    }
}
