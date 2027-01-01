package org.aufner.multiposter.messenger

import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import java.io.File

interface PhotoClient : SocialClient {
    /** The destinations of a fresh sign-in, or an empty list if there is nothing to choose. */
    fun choicesJSON(session: String): String

    fun link(
        session: String,
        choice: String,
    )

    fun instagramCookies(id: String): String

    fun refreshInstagram(
        id: String,
        session: String,
    )

    fun remove(id: String)
}

class PhotoAccount(
    network: Network,
    directory: File,
    clientFactory: (String) -> PhotoClient,
    io: CoroutineDispatcher = Dispatchers.IO,
) : SocialAccount<PhotoClient>(network, directory, clientFactory, io) {
    suspend fun choices(session: String): List<ChatTarget> = call { parseGroups(it.choicesJSON(session), network) }

    suspend fun link(
        session: String,
        choice: String,
    ) = call { it.link(session, choice) }

    internal suspend fun instagramCookies(id: String): String = call { it.instagramCookies(id) }

    internal suspend fun refreshInstagram(
        id: String,
        session: String,
    ) = call { it.refreshInstagram(id, session) }

    suspend fun remove(id: String) = call { it.remove(id) }
}
