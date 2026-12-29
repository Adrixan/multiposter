package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.InternalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.TargetKind
import java.io.File

interface SocialClient {
    fun linked(): Boolean

    fun groupsJSON(): String

    fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    )

    fun close()
}

interface ProfileClient : SocialClient {
    fun logOut()
}

interface BlueskyClient : ProfileClient {
    fun signIn(
        identifier: String,
        password: String,
    )
}

interface MastodonClient : ProfileClient {
    fun beginSignIn(server: String): String

    fun finishSignIn(result: String)

    fun captionLimit(): Long
}

interface DiscordClient : SocialClient {
    fun addWebhook(
        url: String,
        name: String,
    )

    fun renameWebhook(
        id: String,
        name: String,
    )

    fun removeWebhook(id: String)
}

/** The Go store creates its own private directory. Each call opens a fresh runner on that store. */
abstract class SocialAccount<C : SocialClient>(
    val network: Network,
    private val directory: File,
    private val clientFactory: (String) -> C,
    private val io: CoroutineDispatcher,
) {
    private val path = File(directory, "account.json").absolutePath
    private val mutex = Mutex()

    @OptIn(InternalCoroutinesApi::class)
    protected suspend fun <T> call(block: (C) -> T): T =
        mutex.withLock {
            withContext(io) {
                val client = clientFactory(path)
                val context = currentCoroutineContext()
                val handler =
                    context[Job]?.invokeOnCompletion(onCancelling = true) {
                        if (it is CancellationException) client.close()
                    }
                try {
                    context.ensureActive()
                    block(client)
                } finally {
                    handler?.dispose()
                    client.close()
                    context.ensureActive()
                }
            }
        }

    suspend fun linked(): Boolean = call { it.linked() }

    /** Deletes the local account files without opening them, the way out when the store is damaged. */
    suspend fun reset() =
        mutex.withLock {
            withContext(io) {
                if (!directory.deleteRecursively()) throw SocialException(SocialError.STORE)
            }
        }

    suspend fun targets(): List<ChatTarget> =
        call { client ->
            val groups = parseGroups(client.groupsJSON(), network)
            when (network) {
                Network.DISCORD -> groups
                Network.TELEGRAM, Network.WHATSAPP, Network.SIGNAL -> error("Unsupported account")
                else -> groups.map { it.copy(kind = TargetKind.PROFILE) }
            }
        }

    suspend fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    ) = call { it.sendPhoto(id, path, caption) }

    open suspend fun captionLimit(): Int? = null
}

abstract class ProfileAccount<C : ProfileClient>(
    network: Network,
    directory: File,
    factory: (String) -> C,
    io: CoroutineDispatcher,
) : SocialAccount<C>(network, directory, factory, io) {
    /** True when only the local copy could be removed. */
    suspend fun unlink(): Boolean =
        try {
            call { it.logOut() }
            false
        } catch (failure: SocialException) {
            if (failure.kind != SocialError.REMOTE_LOGOUT_FAILED) throw failure
            true
        }
}

class BlueskyAccount(
    directory: File,
    clientFactory: (String) -> BlueskyClient,
    io: CoroutineDispatcher = Dispatchers.IO,
) : ProfileAccount<BlueskyClient>(Network.BLUESKY, directory, clientFactory, io) {
    suspend fun signIn(
        identifier: String,
        password: String,
    ) = call { it.signIn(identifier.trim(), password) }
}

class MastodonAccount(
    directory: File,
    clientFactory: (String) -> MastodonClient,
    io: CoroutineDispatcher = Dispatchers.IO,
) : ProfileAccount<MastodonClient>(Network.MASTODON, directory, clientFactory, io) {
    suspend fun beginSignIn(server: String): String = call { it.beginSignIn(server.trim()) }

    suspend fun finishSignIn(result: String) = call { it.finishSignIn(result) }

    override suspend fun captionLimit(): Int = call { it.captionLimit().coerceAtMost(Int.MAX_VALUE.toLong()).toInt() }
}

class DiscordAccount(
    directory: File,
    clientFactory: (String) -> DiscordClient,
    io: CoroutineDispatcher = Dispatchers.IO,
) : SocialAccount<DiscordClient>(Network.DISCORD, directory, clientFactory, io) {
    suspend fun add(
        url: String,
        name: String,
    ) = call { it.addWebhook(url.trim(), name.trim()) }

    suspend fun rename(
        id: String,
        name: String,
    ) = call { it.renameWebhook(id, name.trim()) }

    suspend fun remove(id: String) = call { it.removeWebhook(id) }
}

interface WordPressClient : SocialClient {
    fun link(
        address: String,
        user: String,
        secret: String,
    )

    fun beginBlogSignIn(address: String): String

    fun finishBlogSignIn(
        address: String,
        result: String,
    )

    fun removeSite(id: String)
}

class WordPressAccount(
    directory: File,
    clientFactory: (String) -> WordPressClient,
    io: CoroutineDispatcher = Dispatchers.IO,
) : SocialAccount<WordPressClient>(Network.WORDPRESS, directory, clientFactory, io) {
    suspend fun link(
        address: String,
        user: String,
        secret: String,
    ) = call { it.link(address.trim(), user.trim(), secret.trim()) }

    suspend fun beginSignIn(address: String): String = call { it.beginBlogSignIn(address.trim()) }

    suspend fun finishSignIn(
        address: String,
        result: String,
    ) = call { it.finishBlogSignIn(address.trim(), result) }

    suspend fun remove(id: String) = call { it.removeSite(id) }
}

class SocialAccounts(
    val bluesky: BlueskyAccount,
    val mastodon: MastodonAccount,
    val discord: DiscordAccount,
    val wordpress: WordPressAccount,
    val photos: Map<Network, PhotoAccount>,
)
