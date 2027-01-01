package org.aufner.multiposter.fakes

import kotlinx.coroutines.CoroutineDispatcher
import org.aufner.multiposter.domain.InstagramCheck
import org.aufner.multiposter.domain.photoNetworks
import org.aufner.multiposter.messenger.BlueskyAccount
import org.aufner.multiposter.messenger.BlueskyClient
import org.aufner.multiposter.messenger.DiscordAccount
import org.aufner.multiposter.messenger.DiscordClient
import org.aufner.multiposter.messenger.MastodonAccount
import org.aufner.multiposter.messenger.MastodonClient
import org.aufner.multiposter.messenger.PhotoAccount
import org.aufner.multiposter.messenger.PhotoClient
import org.aufner.multiposter.messenger.SocialAccounts
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.messenger.SocialException
import org.aufner.multiposter.messenger.WordPressAccount
import org.aufner.multiposter.messenger.WordPressClient
import java.io.File

class FakeSocialClient :
    BlueskyClient,
    MastodonClient,
    DiscordClient,
    PhotoClient,
    WordPressClient {
    var failure: SocialError? = null
    var check: InstagramCheck? = null
    var detail = ""
    val calls = mutableListOf<String>()
    var closes = 0
    var authorize = "https://example.org/oauth/authorize"
    var saved = true
    var title = "Sample"
    var choices = "[]"

    fun accounts(
        io: CoroutineDispatcher,
        root: File = File("unused"),
    ): SocialAccounts =
        SocialAccounts(
            BlueskyAccount(File(root, "blue"), { this }, io),
            MastodonAccount(File(root, "masto"), { this }, io),
            DiscordAccount(File(root, "hooks"), { this }, io),
            WordPressAccount(File(root, "wordpress"), { this }, io),
            photoNetworks.associateWith { PhotoAccount(it, File(root, it.name), { this }, io) },
        )

    private fun record(call: String) {
        calls += call
        failure?.let { throw SocialException(it, detail, check) }
    }

    override fun linked(): Boolean {
        record("linked")
        return saved
    }

    override fun groupsJSON(): String {
        record("groups")
        return if (!saved) "[]" else """[{"id":"1","title":"$title","kind":"group"}]"""
    }

    override fun sendPhoto(
        id: String,
        path: String,
        caption: String,
    ) = record("send")

    override fun close() {
        closes++
    }

    override fun signIn(
        identifier: String,
        password: String,
    ) = record("signIn")

    override fun beginSignIn(server: String): String {
        record("begin")
        return authorize
    }

    override fun finishSignIn(result: String) = record("finish")

    override fun captionLimit() = 42L

    override fun addWebhook(
        url: String,
        name: String,
    ) {
        record("add")
        title = name
        saved = true
    }

    override fun renameWebhook(
        id: String,
        name: String,
    ) {
        record("rename")
        title = name
    }

    override fun removeWebhook(id: String) {
        record("remove")
        saved = false
    }

    override fun link(
        address: String,
        user: String,
        secret: String,
    ) {
        record("blog")
        title = address
        saved = true
    }

    override fun beginBlogSignIn(address: String): String {
        record("begin")
        return authorize
    }

    override fun finishBlogSignIn(
        address: String,
        result: String,
    ) = link(address, "", result)

    override fun removeSite(id: String) {
        record("removeSite")
        saved = false
    }

    override fun choicesJSON(session: String): String {
        record("choices")
        return choices
    }

    override fun link(
        session: String,
        choice: String,
    ) {
        record("linkPhoto $choice".trim())
        saved = true
    }

    override fun instagramCookies(id: String): String {
        record("cookies $id")
        return "sessionid=123%3Asample; csrftoken=csrf; ds_user_id=123"
    }

    override fun refreshInstagram(
        id: String,
        session: String,
    ) = record("refresh $id")

    override fun remove(id: String) {
        record("removePhoto")
        saved = false
    }

    override fun logOut() = record("logout")
}
