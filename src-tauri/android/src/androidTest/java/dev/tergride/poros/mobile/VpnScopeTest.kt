package dev.tergride.poros.mobile

import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assume.assumeTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class VpnScopeTest {
    @Test
    fun defaultNetworkOfAnotherApp() {
        val scope = InstrumentationRegistry.getArguments().getString("scope")
        assumeTrue(scope == "device" || scope == "isolated")
        // The library's instrumentation APK has its own UID, separate from the VPN owner.
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val manager = context.getSystemService(ConnectivityManager::class.java)
        val network = checkNotNull(manager.activeNetwork)
        val capabilities = checkNotNull(manager.getNetworkCapabilities(network))
        assertEquals(scope == "device", capabilities.hasTransport(NetworkCapabilities.TRANSPORT_VPN))
        if (scope == "device") TunnelCheck.verify(context, true) { false }
    }
}
