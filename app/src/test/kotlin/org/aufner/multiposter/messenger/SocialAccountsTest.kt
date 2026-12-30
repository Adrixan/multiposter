package org.aufner.multiposter.messenger

import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.R
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.fakes.FakeSocialClient
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.File

class SocialAccountsTest {
    @get:Rule val main = TestDispatcherRule()
    private val fake = FakeSocialClient()
    private val accounts = fake.accounts(main.dispatcher)

    @Test
    fun mapsTheBridgeTokensAndWarnsAfterAnUncertainSend() =
        runTest(main.dispatcher) {
            val expected =
                mapOf(
                    "challenge" to SocialError.CHALLENGE,
                    "upload_failed" to SocialError.UPLOAD_FAILED,
                    "destination_conflict" to SocialError.DESTINATION_CONFLICT,
                    "bad_input" to SocialError.BAD_INPUT,
                    "bad_login" to SocialError.BAD_LOGIN,
                    "two_factor" to SocialError.TWO_FACTOR,
                    "signed_out" to SocialError.SIGNED_OUT,
                    "code_invalid" to SocialError.CODE_INVALID,
                    "server_unsupported" to SocialError.SERVER_UNSUPPORTED,
                    "webhook_gone" to SocialError.WEBHOOK_GONE,
                    "caption_too_long" to SocialError.CAPTION_TOO_LONG,
                    "image_rejected" to SocialError.IMAGE_REJECTED,
                    "rate_limited" to SocialError.RATE_LIMITED,
                    "network" to SocialError.NETWORK,
                    "timeout" to SocialError.TIMEOUT,
                    "rejected" to SocialError.REJECTED,
                    "store" to SocialError.STORE,
                    "remote_logout_failed" to SocialError.REMOTE_LOGOUT_FAILED,
                    "" to SocialError.UNKNOWN,
                    "prefix_timeout" to SocialError.UNKNOWN,
                )
            for ((token, error) in expected) {
                assertEquals(error, socialError(token))
                fake.failure = socialError(token)
                for (account in listOf(accounts.bluesky, accounts.mastodon, accounts.discord, accounts.wordpress)) {
                    val messenger = GoSocialMessenger(account) { it.toString() }
                    val thrown = runCatching { messenger.isLinked() }.exceptionOrNull()
                    assertEquals(error, (thrown as SocialException).kind)
                    val target = ChatTarget(account.network, "1", "sample")
                    val result = messenger.sendPhoto(target, File("photo"), "text")
                    val uncertain = token == "network" || token == "timeout"
                    val res = if (uncertain) R.string.social_uncertain else error.messageRes
                    assertEquals(SendOutcome.Failed(res.toString(), uncertain || error == SocialError.UNKNOWN), result)
                }
            }
            assertEquals(fake.calls.size, fake.closes)
        }

    @Test
    fun aRefusedPhotoNamesTheErrorCodeAndIsNotUnclear() =
        runTest(main.dispatcher) {
            fake.failure = SocialError.REJECTED
            fake.detail = "publish 404"
            val account = accounts.photos.getValue(Network.X)
            val messenger = GoSocialMessenger(account) { if (it == R.string.photo_refused) "refused" else "code" }
            val result = messenger.sendPhoto(ChatTarget(Network.X, "1", "sample"), File("photo"), "text")
            assertEquals(SendOutcome.Failed("refused\ncode publish 404", uncertain = false), result)
        }

    @Test
    fun profilesAndGroupsPreserveKeysAndAreSendable() =
        runTest(main.dispatcher) {
            for (account in listOf(accounts.bluesky, accounts.mastodon, accounts.discord, accounts.wordpress)) {
                val messenger = GoSocialMessenger(account) { "failed" }
                assertTrue(messenger.isLinked())
                val row = messenger.listGroups().single()
                assertEquals(account.network.name + ":1", row.key)
                assertEquals(if (account.network == Network.DISCORD) TargetKind.GROUP else TargetKind.PROFILE, row.kind)
                assertEquals(SendOutcome.Sent, messenger.sendPhoto(row, File("unused"), "text"))
            }
            assertEquals(42, accounts.mastodon.captionLimit())
            assertFalse(accounts.bluesky.unlink())
            fake.failure = SocialError.REMOTE_LOGOUT_FAILED
            assertTrue(accounts.bluesky.unlink())
            assertTrue(accounts.mastodon.unlink())
            fake.failure = SocialError.STORE
            assertTrue(runCatching { accounts.mastodon.unlink() }.isFailure)
        }
}
