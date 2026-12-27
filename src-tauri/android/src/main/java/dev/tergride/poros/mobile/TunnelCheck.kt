package dev.tergride.poros.mobile

import android.content.Context
import android.net.ConnectivityManager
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

    // A configured interface alone does not prove that the local peer is
    // reachable. Bind every probe to the VPN, including the resolver lookup.
    fun verify(context: Context, remote: Boolean, canceled: () -> Boolean) {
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
