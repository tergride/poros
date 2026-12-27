package dev.tergride.poros.mobile

import android.content.Context
import android.net.ConnectivityManager
import android.net.InetAddresses
import android.net.Network
import android.net.NetworkCapabilities
import android.os.SystemClock
import java.io.DataInputStream
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URL
import java.util.UUID
import javax.net.ssl.HttpsURLConnection
import org.json.JSONObject

internal object TunnelCheck {
    private const val TIMEOUT = 3000

    private fun awaitVpn(context: Context, canceled: () -> Boolean): Network {
        val manager = context.getSystemService(ConnectivityManager::class.java)
        val deadline = SystemClock.elapsedRealtime() + TIMEOUT
        while (!canceled() && SystemClock.elapsedRealtime() < deadline) {
            val network = manager.activeNetwork
            if (network != null && manager.getNetworkCapabilities(network)
                    ?.hasTransport(NetworkCapabilities.TRANSPORT_VPN) == true) return network
            SystemClock.sleep(50)
        }
        error("VPN unavailable")
    }

    fun diagnose(context: Context): String {
        val vpn = awaitVpn(context) { false }
        val started = SystemClock.elapsedRealtime()
        val url = URL("https://ipinfo.io/json")
        check(vpn.getAllByName(url.host).isNotEmpty())
        val request = vpn.openConnection(url) as HttpsURLConnection
        try {
            request.connectTimeout = 5000
            request.readTimeout = 5000
            request.instanceFollowRedirects = false
            request.useCaches = false
            check(request.responseCode == 200)
            val data = ByteArray(65537)
            var size = 0
            request.inputStream.use {
                while (size < data.size) {
                    val n = it.read(data, size, data.size - size)
                    if (n < 0) break
                    size += n
                }
            }
            check(size < data.size)
            val ip = JSONObject(String(data, 0, size, Charsets.UTF_8)).getString("ip")
            check(InetAddresses.isNumericAddress(ip))
            return JSONObject().put("ip", ip).put("ms", SystemClock.elapsedRealtime() - started).toString()
        } finally {
            request.disconnect()
        }
    }

    // A configured interface alone does not prove that the local peer is
    // reachable. Bind every probe to the VPN, including the resolver lookup.
    fun verify(context: Context, remote: Boolean, tcpOnly: Boolean = false, canceled: () -> Boolean) {
        val vpn = awaitVpn(context, canceled)
        if (remote) {
            val request = vpn.openConnection(URL("https://example.com/")) as HttpsURLConnection
            try {
                request.connectTimeout = 8000
                request.readTimeout = 8000
                request.requestMethod = "HEAD"
                request.useCaches = false
                request.instanceFollowRedirects = false
                request.setRequestProperty("Connection", "close")
                check(!canceled() && request.responseCode == 200)
            } finally {
                request.disconnect()
            }
            return
        }
        val payload = UUID.randomUUID().toString().toByteArray()
        for (address in listOf("192.0.2.1", "2001:db8::1")) {
            val peer = InetSocketAddress(InetAddress.getByName(address), 7070)
            check(!canceled())
            vpn.socketFactory.createSocket().use { socket ->
                socket.soTimeout = TIMEOUT
                socket.connect(peer, TIMEOUT)
                socket.getOutputStream().write(payload)
                val reply = ByteArray(payload.size)
                DataInputStream(socket.getInputStream()).readFully(reply)
                check(payload.contentEquals(reply))
            }
            if (tcpOnly) continue
            check(!canceled())
            DatagramSocket().use { socket ->
                vpn.bindSocket(socket)
                socket.soTimeout = TIMEOUT
                socket.connect(peer)
                socket.send(DatagramPacket(payload, payload.size))
                val reply = DatagramPacket(ByteArray(payload.size + 1), payload.size + 1)
                socket.receive(reply)
                check(payload.contentEquals(reply.data.copyOf(reply.length)))
            }
        }
        check(!canceled())
        val answers = vpn.getAllByName("${UUID.randomUUID()}.poros.test")
        check(answers.any { it.hostAddress == "192.0.2.1" })
    }
}
