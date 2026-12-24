package dev.agentink.shared

import kotlinx.cinterop.ExperimentalForeignApi
import kotlinx.cinterop.IntVar
import kotlinx.cinterop.addressOf
import kotlinx.cinterop.alloc
import kotlinx.cinterop.convert
import kotlinx.cinterop.memScoped
import kotlinx.cinterop.ptr
import kotlinx.cinterop.reinterpret
import kotlinx.cinterop.sizeOf
import kotlinx.cinterop.usePinned
import kotlinx.cinterop.value
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import platform.Foundation.NSMutableURLRequest
import platform.Foundation.NSURL
import platform.Foundation.NSURLCache
import platform.Foundation.NSURLRequest
import platform.Foundation.NSURLSession
import platform.Foundation.dataTaskWithRequest
import platform.Foundation.setValue
import platform.posix.AF_INET
import platform.posix.INADDR_LOOPBACK
import platform.posix.SOCK_STREAM
import platform.posix.SOL_SOCKET
import platform.posix.SO_REUSEADDR
import platform.posix.accept
import platform.posix.bind
import platform.posix.close
import platform.posix.getsockname
import platform.posix.listen
import platform.posix.read
import platform.posix.setsockopt
import platform.posix.sockaddr
import platform.posix.sockaddr_in
import platform.posix.socket
import platform.posix.socklen_tVar
import platform.posix.write
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull
import kotlin.test.assertTrue

@OptIn(ExperimentalForeignApi::class)
class PrivateRequestsTest {
    private val statusJson = """{"version":"test","render":"off","webdav":"off","projects":1,"open_questions":0}"""

    private fun statusRequest(url: String, token: String): NSURLRequest =
        NSMutableURLRequest(NSURL(string = url)).apply {
            setValue("Bearer $token", "Authorization")
        }

    private fun cachedResponse(request: NSURLRequest) =
        NSURLCache.sharedURLCache.cachedResponseForRequest(request)

    @Test
    fun darwinClientDoesNotCacheBearerTokenOrResponsesOnDisk() = runBlocking {
        val server = LoopbackStatusServer(statusJson)
        val serverJob = launch(Dispatchers.Default) {
            server.serveRequests(expectedCount = 2)
        }
        try {
            val privateUrl = "http://127.0.0.1:${server.port}/v1/status"
            val client = HubClient(HubConfig(baseUrl = "http://127.0.0.1:${server.port}", bearerToken = "private-token"))
            val status = client.fetchStatus()
            client.close()
            assertEquals("test", status.version)

            val ordinaryUrl = "http://127.0.0.1:${server.port}/v1/status?ordinary=1"
            val ordinaryReq = statusRequest(ordinaryUrl, "ordinary-token")
            NSURLSession.sharedSession.dataTaskWithRequest(ordinaryReq).resume()

            var ordinaryCached = false
            repeat(50) {
                if (cachedResponse(ordinaryReq) != null) {
                    ordinaryCached = true
                    return@repeat
                }
                delay(50)
            }
            assertTrue(ordinaryCached, "Expected default NSURLSession to populate NSURLCache as control")
            NSURLCache.sharedURLCache.removeCachedResponseForRequest(ordinaryReq)

            assertNull(
                cachedResponse(statusRequest(privateUrl, "private-token")),
                "HubClient must never persist responses or bearer tokens in NSURLCache",
            )
        } finally {
            server.close()
            serverJob.cancel()
        }
    }
}

@OptIn(ExperimentalForeignApi::class)
private class LoopbackStatusServer(private val jsonBody: String) {
    private val serverFd: Int
    val port: Int

    init {
        serverFd = socket(AF_INET, SOCK_STREAM, 0)
        require(serverFd >= 0) { "socket() failed" }
        memScoped {
            val opt = alloc<IntVar>()
            opt.value = 1
            setsockopt(serverFd, SOL_SOCKET, SO_REUSEADDR, opt.ptr, sizeOf<IntVar>().convert())

            val addr = alloc<sockaddr_in>()
            addr.sin_family = AF_INET.convert()
            addr.sin_port = 0u
            addr.sin_addr.s_addr = htonl(INADDR_LOOPBACK)
            require(bind(serverFd, addr.ptr.reinterpret<sockaddr>(), sizeOf<sockaddr_in>().convert()) == 0) {
                "bind() failed"
            }
            require(listen(serverFd, 4) == 0) { "listen() failed" }

            val bound = alloc<sockaddr_in>()
            val len = alloc<socklen_tVar>()
            len.value = sizeOf<sockaddr_in>().convert()
            require(getsockname(serverFd, bound.ptr.reinterpret<sockaddr>(), len.ptr) == 0) {
                "getsockname() failed"
            }
            port = ntohs(bound.sin_port).toInt()
        }
    }

    fun serveRequests(expectedCount: Int) {
        val responseBytes = buildString {
            append("HTTP/1.1 200 OK\r\n")
            append("Content-Type: application/json\r\n")
            append("Cache-Control: public, max-age=3600\r\n")
            append("Content-Length: ${jsonBody.encodeToByteArray().size}\r\n")
            append("Connection: close\r\n")
            append("\r\n")
            append(jsonBody)
        }.encodeToByteArray()

        repeat(expectedCount) {
            val clientFd = accept(serverFd, null, null)
            if (clientFd < 0) return
            try {
                val buf = ByteArray(4096)
                buf.usePinned { pinned ->
                    read(clientFd, pinned.addressOf(0), buf.size.convert())
                }
                responseBytes.usePinned { pinned ->
                    var offset = 0
                    while (offset < responseBytes.size) {
                        val written = write(
                            clientFd,
                            pinned.addressOf(offset),
                            (responseBytes.size - offset).convert(),
                        ).toInt()
                        if (written <= 0) break
                        offset += written
                    }
                }
            } finally {
                close(clientFd)
            }
        }
    }

    fun close() {
        close(serverFd)
    }

    private fun htonl(value: UInt): UInt =
        ((value and 0x000000FFu) shl 24) or
            ((value and 0x0000FF00u) shl 8) or
            ((value and 0x00FF0000u) shr 8) or
            ((value and 0xFF000000u) shr 24)

    private fun ntohs(value: UShort): UShort {
        val v = value.toInt()
        return (((v and 0x00FF) shl 8) or ((v and 0xFF00) ushr 8)).toUShort()
    }
}
