package org.aufner.multiposter.messenger

import android.system.Os
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.InternalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.Json
import java.io.File
import java.io.IOException
import java.nio.file.AtomicMoveNotSupportedException
import java.nio.file.Files
import java.nio.file.StandardCopyOption

enum class TelegramSignInResult { NEEDS_PASSWORD, DONE }

class TelegramAccount(
    private val directory: File,
    private val clientFactory: (Long, String, String) -> TelegramClient,
    private val myOrgFactory: () -> MyOrgClient,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    private val builtInApp: TelegramCredentials? = null,
) {
    private val mutex = Mutex()
    private val myOrgSession = MyOrgSession(myOrgFactory, io)
    private val credentialStore = TelegramCredentialStore(directory)
    private val clientSession =
        TelegramClientSession(
            credentialStore = credentialStore,
            sessionFile = File(directory, "session.json"),
            clientFactory = clientFactory,
            builtInApp = builtInApp,
            io = io,
        )

    init {
        builtInApp?.let { validateTelegramCredentials(it.apiId, it.apiHash) }
    }

    suspend fun hasApp(): Boolean =
        withContext(io) {
            builtInApp != null || credentialStore.read() != null
        }

    suspend fun requestMyOrgCode(phone: String) {
        mutex.withLock {
            withContext(io) {
                credentialStore.ensurePrivateDirectory()
                myOrgSession.requestCode(phone)
            }
        }
    }

    fun cancelLinking() {
        clientSession.dropCurrent()
        myOrgSession.closeAsync()
    }

    suspend fun loginMyOrg(code: String) {
        mutex.withLock {
            withContext(io) { myOrgSession.login(code) }
        }
    }

    suspend fun fetchMyOrgApp() {
        mutex.withLock {
            withContext(io) {
                val credentials = myOrgSession.fetchApp()
                validateTelegramCredentials(credentials.apiId, credentials.apiHash)
                credentialStore.write(credentials)
                myOrgSession.closeSync()
            }
        }
    }

    suspend fun saveManualApp(
        apiId: Long,
        apiHash: String,
    ) {
        validateTelegramCredentials(apiId, apiHash)
        mutex.withLock {
            withContext(io) {
                credentialStore.write(TelegramCredentials(apiId, apiHash))
            }
        }
    }

    suspend fun requestLoginCode(phone: String) {
        mutex.withLock {
            clientSession.withClient(resetToBuiltIn = true) { it.requestCode(phone) }
        }
    }

    suspend fun signIn(code: String): TelegramSignInResult =
        mutex.withLock {
            clientSession.withClient {
                if (it.signIn(code)) TelegramSignInResult.NEEDS_PASSWORD else TelegramSignInResult.DONE
            }
        }

    suspend fun checkPassword(password: String) {
        mutex.withLock {
            clientSession.withClient { it.checkPassword(password) }
        }
    }

    suspend fun authorized(): Boolean = mutex.withLock { clientSession.withClient { it.authorized() } }

    suspend fun groupsJSON(): String = mutex.withLock { clientSession.withClient { it.groupsJSON() } }

    suspend fun sendPhoto(
        groupId: String,
        jpegPath: String,
        caption: String,
    ) {
        mutex.withLock {
            clientSession.withClient { it.sendPhoto(groupId, jpegPath, caption) }
        }
    }

    suspend fun unlink() {
        mutex.withLock {
            clientSession.unlink()
        }
    }
}

private class TelegramClientSession(
    private val credentialStore: TelegramCredentialStore,
    private val sessionFile: File,
    private val clientFactory: (Long, String, String) -> TelegramClient,
    private val builtInApp: TelegramCredentials?,
    private val io: CoroutineDispatcher,
) {
    @Volatile
    private var client: TelegramClient? = null

    @OptIn(InternalCoroutinesApi::class)
    suspend fun <T> withClient(
        resetToBuiltIn: Boolean = false,
        block: (TelegramClient) -> T,
    ): T {
        val activeClient = resolveClient(resetToBuiltIn)
        val job = currentCoroutineContext()[Job]
        val cancellationHandler =
            job?.invokeOnCompletion(onCancelling = true, invokeImmediately = true) { cause ->
                if (cause is CancellationException) dropClient(activeClient)
            }
        return try {
            withContext(io) {
                val result = block(activeClient)
                currentCoroutineContext().ensureActive()
                result
            }
        } catch (cancelled: CancellationException) {
            dropClient(activeClient)
            throw cancelled
        } catch (failure: MessengerException) {
            currentCoroutineContext().ensureActive()
            throw failure
        } finally {
            cancellationHandler?.dispose()
        }
    }

    private suspend fun resolveClient(resetToBuiltIn: Boolean): TelegramClient =
        withContext(io) {
            credentialStore.ensurePrivateDirectory()
            if (resetToBuiltIn && builtInApp != null) {
                dropCurrent()
                credentialStore.delete()
            }
            val credentials =
                credentialStore.read()
                    ?: builtInApp
                    ?: throw MessengerException(MessengerError.NOT_AUTHORIZED)
            client ?: clientFactory(credentials.apiId, credentials.apiHash, sessionFile.absolutePath)
                .also { client = it }
        }

    suspend fun unlink() {
        val existing =
            withContext(io) {
                client
                    ?: (credentialStore.read() ?: builtInApp)?.let { credentials ->
                        clientFactory(credentials.apiId, credentials.apiHash, sessionFile.absolutePath)
                            .also { client = it }
                    }
            } ?: return
        try {
            withContext(io) { existing.logOut() }
        } finally {
            dropClient(existing)
        }
    }

    fun dropCurrent() {
        client?.let(::dropClient)
    }

    private fun dropClient(existing: TelegramClient) {
        val shouldClose =
            synchronized(this) {
                if (client === existing) {
                    client = null
                    true
                } else {
                    false
                }
            }
        if (shouldClose) {
            existing.close()
        }
    }
}

private class TelegramCredentialStore(
    private val directory: File,
) {
    private val credentialsFile = File(directory, "app.json")

    fun read(): TelegramCredentials? {
        if (!credentialsFile.isFile) return null
        return try {
            Json
                .decodeFromString<StoredTelegramCredentials>(credentialsFile.readText())
                .also { validateTelegramCredentials(it.apiId, it.apiHash) }
                .let { TelegramCredentials(it.apiId, it.apiHash) }
        } catch (_: SerializationException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        } catch (_: IOException) {
            null
        }
    }

    fun write(credentials: TelegramCredentials) {
        ensurePrivateDirectory()
        val tempFile = File(directory, "app.json.tmp")
        try {
            tempFile.writeText(
                Json.encodeToString(
                    StoredTelegramCredentials.serializer(),
                    StoredTelegramCredentials(credentials.apiId, credentials.apiHash),
                ),
            )
            Os.chmod(tempFile.absolutePath, OWNER_READ_WRITE)
            try {
                Files.move(
                    tempFile.toPath(),
                    credentialsFile.toPath(),
                    StandardCopyOption.ATOMIC_MOVE,
                    StandardCopyOption.REPLACE_EXISTING,
                )
            } catch (_: AtomicMoveNotSupportedException) {
                if (!tempFile.renameTo(credentialsFile)) throw IOException("Unable to save Telegram credentials.")
            }
            Os.chmod(credentialsFile.absolutePath, OWNER_READ_WRITE)
        } finally {
            tempFile.delete()
        }
    }

    fun delete() {
        Files.deleteIfExists(credentialsFile.toPath())
    }

    fun ensurePrivateDirectory() {
        directory.mkdirs()
        Os.chmod(directory.absolutePath, OWNER_READ_WRITE_EXECUTE)
    }

    @Serializable
    private data class StoredTelegramCredentials(
        @SerialName("api_id")
        val apiId: Long,
        @SerialName("api_hash")
        val apiHash: String,
    )

    private companion object {
        const val OWNER_READ_WRITE = 0x180
        const val OWNER_READ_WRITE_EXECUTE = 0x1C0
    }
}

private class MyOrgSession(
    private val myOrgFactory: () -> MyOrgClient,
    io: CoroutineDispatcher,
) {
    private val cleanupScope = CoroutineScope(io + SupervisorJob())

    @Volatile
    private var client: MyOrgClient? = null

    fun requestCode(phone: String) {
        closeSync()
        val myOrg = myOrgFactory().also { synchronized(this) { client = it } }
        myOrg.requestCode(phone)
    }

    fun login(code: String) {
        val myOrg =
            synchronized(this) { client }
                ?: throw MessengerException(MessengerError.MYORG_SIGNED_OUT)
        try {
            myOrg.login(code)
        } catch (failure: MessengerException) {
            if (failure.kind == MessengerError.MYORG_SIGNED_OUT) {
                drop(myOrg)
            }
            throw failure
        }
    }

    fun fetchApp(): TelegramCredentials {
        val myOrg =
            synchronized(this) { client }
                ?: throw MessengerException(MessengerError.MYORG_SIGNED_OUT)
        return try {
            myOrg.fetchApp()
        } catch (failure: MessengerException) {
            if (failure.kind == MessengerError.MYORG_SIGNED_OUT) {
                drop(myOrg)
            }
            throw failure
        }
    }

    fun closeSync() {
        val existing = synchronized(this) { client.also { client = null } }
        existing?.close()
    }

    fun closeAsync() {
        val existing = synchronized(this) { client.also { client = null } }
        if (existing != null) {
            cleanupScope.launch { existing.close() }
        }
    }

    private fun drop(existing: MyOrgClient) {
        val shouldClose =
            synchronized(this) {
                if (client === existing) {
                    client = null
                    true
                } else {
                    false
                }
            }
        if (shouldClose) {
            existing.close()
        }
    }
}

internal fun validateTelegramCredentials(
    apiId: Long,
    apiHash: String,
) {
    require(apiId > 0) { "Invalid Telegram API credentials." }
    require(Regex("[0-9a-f]{32}").matches(apiHash)) { "Invalid Telegram API credentials." }
}
