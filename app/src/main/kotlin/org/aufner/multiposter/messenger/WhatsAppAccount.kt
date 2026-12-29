package org.aufner.multiposter.messenger

import android.system.Os
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.InternalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.File

enum class WhatsAppUnlinkResult { DONE, LOCAL_ONLY }

class WhatsAppAccount(
    private val directory: File,
    private val clientFactory: (String, String) -> WhatsAppClient,
    private val io: CoroutineDispatcher = Dispatchers.IO,
) {
    private val mutex = Mutex()
    private val dbFile = File(directory, "wa.db")

    /** Guards [client] and [closing], which change together: a detached client is always one that is closing. */
    private val clientLock = Any()
    private var client: WhatsAppClient? = null
    private var closing: Job? = null

    /** Closing waits for the socket (seconds on a bad network), so it never runs on the caller's thread. */
    private val closeScope = CoroutineScope(SupervisorJob() + io)

    suspend fun linked(): Boolean = withClient { it.linked() }

    /**
     * Returns the code to type in WhatsApp. Fails with [MessengerError.WHATSAPP_ALREADY_LINKED] when an earlier
     * attempt left a working link.
     */
    suspend fun pairCode(phone: String): String {
        val digits = internationalDigits(phone) ?: throw MessengerException(MessengerError.BAD_PHONE)
        return withClient(cancellable = true) { it.pairCode(digits) }
    }

    /** Returns a new code after [awaitPaired] failed with [MessengerError.WHATSAPP_REFRESH]. */
    suspend fun refreshPairCode(): String = withClient(cancellable = true) { it.refreshPairCode() }

    @OptIn(InternalCoroutinesApi::class)
    suspend fun awaitPaired() {
        withClient(cancellable = true) { it.waitPaired() }
    }

    suspend fun groupsJSON(): String = withClient { it.groupsJSON() }

    suspend fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) {
        withClient(cancellable = true) { it.sendPhoto(groupId, jpegPath, caption) }
    }

    fun cancelPairing() {
        synchronized(clientLock) { client }?.let(::dropClient)
    }

    suspend fun unlink(): WhatsAppUnlinkResult =
        mutex.withLock {
            val existing = client()
            try {
                withContext(io) { existing.logOut() }
                WhatsAppUnlinkResult.DONE
            } catch (exception: MessengerException) {
                if (exception.kind == MessengerError.REMOTE_LOGOUT_FAILED) {
                    WhatsAppUnlinkResult.LOCAL_ONLY
                } else {
                    throw exception
                }
            } finally {
                dropClient(existing)
                withContext(NonCancellable) { snapshot().second?.join() }
            }
        }

    @OptIn(InternalCoroutinesApi::class)
    private suspend fun <T> withClient(
        cancellable: Boolean = false,
        block: (WhatsAppClient) -> T,
    ): T =
        mutex.withLock {
            val activeClient = client()
            val job = if (cancellable) currentCoroutineContext()[Job] else null
            val cancellationHandler =
                job?.invokeOnCompletion(onCancelling = true, invokeImmediately = true) { cause ->
                    if (cause is CancellationException) dropClient(activeClient)
                }
            try {
                withContext(io) {
                    val result = block(activeClient)
                    currentCoroutineContext().ensureActive()
                    result
                }
            } catch (cancelled: CancellationException) {
                if (cancellable) dropClient(activeClient)
                throw cancelled
            } catch (failure: MessengerException) {
                if (cancellable && !currentCoroutineContext().isActive) {
                    throw CancellationException("Messenger operation cancelled.")
                }
                throw failure
            } finally {
                cancellationHandler?.dispose()
            }
        }

    private suspend fun client(): WhatsAppClient =
        withContext(io) {
            directory.mkdirs()
            Os.chmod(directory.absolutePath, OWNER_READ_WRITE_EXECUTE)
            // Two clients on one store would disturb each other. The mutex allows one creator at a time.
            while (true) {
                val (existing, closing) = snapshot()
                if (existing != null) return@withContext existing
                closing?.join() ?: break
            }
            clientFactory(dbFile.absolutePath, DEVICE_NAME).also { created ->
                synchronized(clientLock) { client = created }
            }
        }

    /** The current client and the close job that still runs, read together. */
    private fun snapshot(): Pair<WhatsAppClient?, Job?> =
        synchronized(clientLock) { client to closing?.takeUnless { it.isCompleted } }

    private fun dropClient(existing: WhatsAppClient) {
        synchronized(clientLock) {
            if (client === existing) {
                client = null
                closing = closeScope.launch { closeQuietly(existing) }
            }
        }
    }

    /** The client is gone for us either way, and an error here must not end the app. */
    private fun closeQuietly(existing: WhatsAppClient) {
        try {
            existing.close()
        } catch (_: Exception) {
            return
        }
    }

    private companion object {
        const val DEVICE_NAME = "Multiposter"
        const val OWNER_READ_WRITE_EXECUTE = 0x1C0
    }
}

private const val MIN_PHONE_DIGITS = 8
private const val MAX_PHONE_DIGITS = 15

/**
 * Digits with country code, or null when [phone] is not an international number. Accepts "+43 660 ...",
 * "0043 660 ...", "43 660 ..." and "+43 (0)660 ...".
 */
internal fun internationalDigits(phone: String): String? {
    val compact = phone.filterNot { it.isWhitespace() || it == '-' }.replace("(0)", "")
    val number = compact.removePrefix("+").removePrefix("00").filterNot { it in "()" }
    val valid =
        number.length in MIN_PHONE_DIGITS..MAX_PHONE_DIGITS && number.all { it in '0'..'9' } && !number.startsWith('0')
    return number.takeIf { valid }
}
