package dev.tergride.poros.mobile

import org.junit.Assert.*
import org.junit.Test

class VpnSessionTest {
    @Test
    fun approvalOnlySurvivesChangesWithinTheSameSession() {
        val session = VpnSession()
        val id = "0123456789abcdef"
        assertFalse(session.request("not-an-id"))
        assertTrue(session.request(id))
        assertFalse(session.authorize(false))
        assertEquals("", session.approvedServer)
        assertTrue(session.request(id))
        assertTrue(session.authorize(true))
        assertTrue(session.connected(1000))
        assertTrue(session.reconfigure())
        assertEquals(id, session.approvedServer)
        assertTrue(session.stop())
        assertEquals("", session.approvedServer)
        session.finish(false)
        assertTrue(session.restore(true, true, true))
        assertEquals("", session.approvedServer)
        session.finish(false)
        assertTrue(session.request(id))
        session.finish(true)
        assertEquals("", session.approvedServer)
    }

    @Test
    fun retryKeepsOneSessionAndStopsOnLossOrCancellation() {
        val session = VpnSession()
        session.request()
        session.authorize(true)
        session.connected(1000)
        assertEquals(listOf(1L, 2L, 4L, 8L, 16L, 30L, 30L), List(7) { session.retry()!! / 1000 })
        assertFalse(session.request())
        session.networkChanged(false)
        assertNull(session.retry())
        session.networkChanged(true)
        assertEquals(1000L, session.retry())
        assertTrue(session.connected(12000))
        assertEquals(12L, session.elapsed(13000))
        session.networkChanged(false)
        assertTrue(session.stop())
        session.networkChanged(true)
        assertNull(session.retry())
        assertFalse(session.connected(14000))
        assertEquals(VpnSession.Phase.STOPPING, session.phase)
    }

    @Test
    fun denyRetryCancelAndIgnoreLateResults() {
        val session = VpnSession()
        assertTrue(session.request())
        assertFalse(session.request())
        assertFalse(session.authorize(false))
        assertEquals(VpnSession.Phase.DENIED, session.phase)
        assertFalse(session.authorize(true))
        assertTrue(session.request())
        assertTrue(session.authorize(true))
        assertTrue(session.stop())
        assertFalse(session.connected(1000))
        assertFalse(session.request())
        session.finish(false)
        assertEquals(VpnSession.Phase.OFF, session.phase)
    }

    @Test
    fun aSingleClockOnlyRunsAfterSuccess() {
        val session = VpnSession()
        session.request()
        session.authorize(true)
        assertEquals(0L, session.elapsed(5000))
        assertTrue(session.connected(5000))
        assertFalse(session.connected(9000))
        assertFalse(session.request())
        assertEquals(5L, session.elapsed(10500))
        assertTrue(session.stop())
        assertFalse(session.stop())
        assertEquals(0L, session.elapsed(12000))
        session.finish(true)
        assertTrue(session.request())
    }
}
