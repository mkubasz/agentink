package dev.agentink.shared.platform

import io.ktor.client.HttpClient
import io.ktor.client.HttpClientConfig
import io.ktor.client.engine.darwin.Darwin
import platform.Foundation.NSURLRequestReloadIgnoringLocalAndRemoteCacheData

internal actual fun createPlatformHttpClient(
    configure: HttpClientConfig<*>.() -> Unit,
): HttpClient = HttpClient(Darwin) {
    engine {
        configureSession {
            setURLCache(null)
            setRequestCachePolicy(NSURLRequestReloadIgnoringLocalAndRemoteCacheData)
            setHTTPCookieStorage(null)
            setHTTPShouldSetCookies(false)
            setURLCredentialStorage(null)
        }
    }
    configure()
}
