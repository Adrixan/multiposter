package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import org.aufner.multiposter.gocore.bridge.Bridge

private inline fun <T> guarded(block: () -> T): T =
    runCatching(block).getOrElse { failure ->
        // gomobile exposes only Exception. Discard its message and cause at this boundary.
        if (failure !is Exception || failure is CancellationException) throw failure
        throw SignalException(signalError(Bridge.signalFailure(failure.message.orEmpty())))
    }

/** Thin adapter over `gocore/bridge/signal.go`. */
internal val signalClientFactory: (String, String) -> SignalClient = { path, deviceName ->
    val api = guarded { Bridge.newSignal(path, deviceName) }
    object : SignalClient {
        override fun linked(): Boolean = guarded { api.linked() }

        override fun linkURL(): String = guarded { api.linkURL() }

        override suspend fun waitLinked() = guarded { api.waitLinked() }

        override fun groupsJSON(): String = guarded { api.groupsJSON() }

        override fun sendPhoto(
            id: String,
            path: String,
            caption: String,
        ) = guarded { api.sendPhoto(id, path, caption) }

        override fun logOut() = guarded { api.logOut() }

        override fun close() = guarded { api.close() }
    }
}
