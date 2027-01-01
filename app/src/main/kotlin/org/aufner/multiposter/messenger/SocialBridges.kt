package org.aufner.multiposter.messenger

import kotlinx.coroutines.CancellationException
import org.aufner.multiposter.domain.InstagramCheck
import org.aufner.multiposter.domain.photoNetworks
import org.aufner.multiposter.gocore.bridge.Bridge
import java.io.File

fun socialAccounts(root: File): SocialAccounts =
    SocialAccounts(
        BlueskyAccount(File(root, "bluesky"), ::newBluesky),
        MastodonAccount(File(root, "mastodon"), ::newMastodon),
        DiscordAccount(File(root, "discord"), ::newDiscord),
        WordPressAccount(File(root, "wordpress"), ::newWordPress),
        photoNetworks.associateWith { network ->
            val service = network.name.lowercase()
            PhotoAccount(network, File(root, service), { newPhotoClient(it, service) })
        },
    )

private inline fun <T> guarded(
    verification: () -> InstagramCheck? = { null },
    block: () -> T,
): T =
    runCatching(block).getOrElse { failure ->
        // gomobile exposes only Exception. Keep only its reason and error code at this boundary.
        if (failure !is Exception || failure is CancellationException) throw failure
        val message = failure.message.orEmpty()
        throw SocialException(socialError(Bridge.socialFailure(message)), Bridge.socialDetail(message), verification())
    }

private open class GoSocialClient(
    private val check: () -> Boolean,
    private val groups: () -> String,
    private val send: (String, String, String) -> Unit,
    private val cancel: () -> Unit,
) : SocialClient {
    override fun linked(): Boolean = guarded { check() }

    override fun groupsJSON(): String = guarded { groups() }

    override fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    ) = guarded(::verification) { send(id, path, caption) }

    protected open fun verification(): InstagramCheck? = null

    override fun close() = cancel()
}

private fun newBluesky(path: String): BlueskyClient {
    val api = guarded { Bridge.newBluesky(path) }
    return object : GoSocialClient(api::linked, api::groupsJSON, api::sendPhoto, api::close), BlueskyClient {
        override fun signIn(
            identifier: String,
            password: String,
        ) = guarded { api.signIn(identifier, password) }

        override fun logOut() = guarded { api.logOut() }
    }
}

private fun newMastodon(path: String): MastodonClient {
    val api = guarded { Bridge.newMastodon(path) }
    return object : GoSocialClient(api::linked, api::groupsJSON, api::sendPhoto, api::close), MastodonClient {
        override fun beginSignIn(server: String): String = guarded { api.beginSignIn(server) }

        override fun finishSignIn(result: String) = guarded { api.finishSignIn(result) }

        override fun captionLimit(): Long = guarded { api.captionLimit() }

        override fun logOut() = guarded { api.logOut() }
    }
}

private fun newDiscord(path: String): DiscordClient {
    val api = guarded { Bridge.newDiscord(path) }
    return object : GoSocialClient(api::linked, api::groupsJSON, api::sendPhoto, api::close), DiscordClient {
        override fun addWebhook(
            url: String,
            name: String,
        ) {
            guarded { api.addWebhook(url, name) }
        }

        override fun renameWebhook(
            id: String,
            name: String,
        ) = guarded { api.renameWebhook(id, name) }

        override fun removeWebhook(id: String) = guarded { api.removeWebhook(id) }
    }
}

private fun newWordPress(path: String): WordPressClient {
    val api = guarded { Bridge.newWordPress(path) }
    return object : GoSocialClient(api::linked, api::groupsJSON, api::sendPhoto, api::close), WordPressClient {
        override fun link(
            address: String,
            user: String,
            secret: String,
        ) = guarded { api.link(address, user, secret) }

        override fun beginBlogSignIn(address: String): String = guarded { api.beginSignIn(address) }

        override fun finishBlogSignIn(
            address: String,
            result: String,
        ) = guarded { api.finishSignIn(address, result) }

        override fun removeSite(id: String) = guarded { api.removeSite(id) }
    }
}

private fun newPhotoClient(
    path: String,
    service: String,
): PhotoClient {
    val api = guarded { Bridge.newPhotoNetwork(path, service) }
    return object : GoSocialClient(api::linked, api::groupsJSON, api::sendPhoto, api::close), PhotoClient {
        override fun instagramCookies(id: String): String = guarded { api.instagramCookies(id) }

        override fun refreshInstagram(
            id: String,
            session: String,
        ) = guarded { api.refreshInstagram(id, session) }

        override fun verification(): InstagramCheck? {
            if (service != "instagram") return null
            val page = guarded { api.verificationPage() }
            return page.takeIf { it.isNotBlank() }?.let(::InstagramCheck)
        }

        override fun choicesJSON(session: String): String = guarded { api.choicesJSON(session) }

        override fun link(
            session: String,
            choice: String,
        ) = guarded { api.link(session, choice) }

        override fun remove(id: String) = guarded { api.remove(id) }
    }
}
