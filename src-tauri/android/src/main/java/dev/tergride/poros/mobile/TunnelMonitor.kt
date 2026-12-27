package dev.tergride.poros.mobile

import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Handler
import android.os.Looper
import java.net.InetAddress
import java.util.concurrent.Executors
import java.util.concurrent.Future

// Observe physical links separately from the VPN. The system chooses the
// default route for protected sockets, including after Wi-Fi handover.
internal class TunnelMonitor(
    private val manager: ConnectivityManager,
    private val session: VpnSession,
    private val remote: Boolean,
    private val networkChanged: (String, Int) -> Unit,
    private val verify: (() -> Boolean) -> Unit,
    private val refresh: () -> Unit,
) : ConnectivityManager.NetworkCallback() {
    private data class Link(val name: String?, val mtu: Int, val dns: List<InetAddress>, val addresses: List<InetAddress>)

    private val links = mutableMapOf<Network, Link>()
    private val handler = Handler(Looper.getMainLooper())
    private val worker = Executors.newSingleThreadExecutor()
    private var job: Future<*>? = null
    private var registered = false
    @Volatile private var generation = 0L

    fun start() {
        val request = NetworkRequest.Builder()
            .addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        manager.registerNetworkCallback(request, this, handler)
        registered = true
        // Android sends no initial onLost when started without a network.
        handler.postDelayed({ if (registered && links.isEmpty()) changed() }, 1000)
    }

    override fun onLinkPropertiesChanged(network: Network, properties: LinkProperties) {
        if (!registered) return
        val link = Link(properties.interfaceName, properties.mtu, properties.dnsServers, properties.linkAddresses.map { it.address })
        if (links[network] == link) return
        links.remove(network)
        links[network] = link
        changed()
    }

    override fun onLost(network: Network) {
        if (registered && links.remove(network) != null) changed()
    }

    private fun changed() {
        invalidate()
        val link = links.values.lastOrNull { !it.name.isNullOrEmpty() }
        networkChanged(link?.name.orEmpty(), link?.mtu ?: 0)
        session.networkChanged(links.isNotEmpty())
        refresh()
        if (links.isNotEmpty()) schedule(300)
    }

    private fun schedule(delay: Long) {
        val token = generation
        handler.postDelayed({
            if (token != generation) return@postDelayed
            job = worker.submit {
                val ok = try {
                    verify { token != generation }
                    true
                } catch (_: Exception) {
                    false
                }
                handler.post {
                    if (token != generation) return@post
                    val next = if (ok) {
                        session.connected(android.os.SystemClock.elapsedRealtime())
                        if (remote) 60000L else 5000L
                    } else {
                        session.retry() ?: return@post
                    }
                    refresh()
                    schedule(next)
                }
            }
        }, delay)
    }

    private fun invalidate() {
        generation++
        handler.removeCallbacksAndMessages(null)
        job?.cancel(true)
        job = null
    }

    fun close() {
        if (registered) manager.unregisterNetworkCallback(this)
        registered = false
        invalidate()
        worker.shutdownNow()
        links.clear()
    }
}
