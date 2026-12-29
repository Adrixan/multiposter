package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.InternalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File

interface SignalClient {
    fun linked(): Boolean

    fun linkURL(): String

    suspend fun waitLinked()

    fun groupsJSON(): String

    fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    )

    fun logOut()

    fun close()
}

class SignalAccount(
    private val directory: File,
    private val clientFactory: (String, String) -> SignalClient,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) {
    private val db = File(directory, "signal.db")
    private val mutex = Mutex()

    suspend fun linked(): Boolean = useClient { it.linked() }

    /** Keep one client and exclusive access to the database through the whole provisioning exchange. */
    suspend fun link(onCode: suspend (String) -> Unit) =
        useClient { client ->
            if (!client.linked()) {
                onCode(client.linkURL())
                currentCoroutineContext().ensureActive()
                client.waitLinked()
            }
        }

    suspend fun groupsJSON(): String = useClient { it.groupsJSON() }

    suspend fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    ) = useClient { it.sendPhoto(id, path, caption) }

    suspend fun unlink(): Boolean =
        try {
            useClient { it.logOut() }
            false
        } catch (failure: SignalException) {
            if (failure.kind != SignalError.REMOTE_LOGOUT_FAILED) throw failure
            true
        }

    /** Deletes the local account files without opening them, the way out when the store is damaged. */
    suspend fun reset() =
        mutex.withLock {
            withContext(io) {
                if (!directory.deleteRecursively()) throw SignalException(SignalError.STORE)
            }
        }

    @OptIn(InternalCoroutinesApi::class)
    private suspend fun <T> useClient(block: suspend (SignalClient) -> T): T =
        mutex.withLock {
            withContext(io) {
                val client = clientFactory(db.absolutePath, "Multiposter")
                // Close interrupts a blocking Go call. Never run it on the cancelling UI thread.
                // Both paths start the same job, and no new client opens until it has completed.
                // Swallow cleanup errors so a confirmed send never becomes retryable.
                val closing =
                    CoroutineScope(io).async(start = CoroutineStart.LAZY) {
                        runCatching { client.close() }
                    }
                val handler =
                    currentCoroutineContext()[Job]?.invokeOnCompletion(onCancelling = true) {
                        if (it is CancellationException) closing.start()
                    }
                try {
                    currentCoroutineContext().ensureActive()
                    block(client)
                } finally {
                    handler?.dispose()
                    withContext(NonCancellable) { closing.join() }
                    currentCoroutineContext().ensureActive()
                }
            }
        }
}
