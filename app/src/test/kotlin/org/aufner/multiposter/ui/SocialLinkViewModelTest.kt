package org.aufner.multiposter.ui

import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.fakes.FakeSocialClient
import org.aufner.multiposter.messenger.GoSocialMessenger
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.nio.file.Files

@OptIn(ExperimentalCoroutinesApi::class)
class SocialLinkViewModelTest {
    @get:Rule val main = TestDispatcherRule()
    private val fake = FakeSocialClient()
    private val accounts = fake.accounts(main.dispatcher)

    @Test
    fun wordPressSignsInOnTheBlogOrWithATypedPassword() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            fake.saved = false
            vm.loadSites()
            advanceUntilIdle()
            assertTrue(vm.sites.isEmpty())
            vm.address = "blog.example"
            vm.begin(Network.WORDPRESS)
            advanceUntilIdle()
            assertEquals(fake.authorize, vm.page)
            val result = "multiposter://wordpress?user_login=a&password=b"
            vm.signedIn(Network.WORDPRESS, result)
            vm.signedIn(Network.WORDPRESS, result)
            advanceUntilIdle()
            assertEquals(1, fake.calls.count { it == "blog" })
            assertNull(vm.page)
            assertEquals("blog.example", vm.sites.single().title)
            assertTrue(vm.address.isEmpty())
            vm.loadSites(removeId = vm.sites.single().id)
            advanceUntilIdle()
            assertTrue(vm.sites.isEmpty())
            vm.address = "typed.example"
            vm.name = "author"
            vm.secret = "password"
            fake.failure = SocialError.BAD_LOGIN
            vm.linkSite()
            advanceUntilIdle()
            assertEquals(SocialError.BAD_LOGIN, vm.error)
            assertTrue(vm.sites.isEmpty())
            fake.failure = null
            vm.linkSite()
            advanceUntilIdle()
            assertEquals("typed.example", vm.sites.single().title)
            assertTrue(vm.secret.isEmpty() && vm.name.isEmpty())
            vm.leave()
            assertTrue(vm.sites.isEmpty())
        }

    @Test
    fun blueskyIgnoresDoubleTapAndClearsPassword() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            vm.name = "example"
            vm.secret = "sample"
            vm.signIn()
            vm.signIn()
            assertTrue(vm.busy)
            advanceUntilIdle()
            assertTrue(vm.done)
            assertTrue(vm.secret.isEmpty())
            assertEquals(listOf("signIn"), fake.calls)
            vm.leave()
            assertFalse(vm.done)
        }

    @Test
    fun allBridgeFailuresAreVisibleAndReleaseTheForm() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            for (error in SocialError.entries.filterNot { it == SocialError.NO_BROWSER }) {
                fake.failure = error
                vm.secret = "sample"
                vm.signIn()
                advanceUntilIdle()
                assertEquals(error, vm.error)
                assertFalse(vm.busy)
                assertFalse(vm.done)
                vm.leave()
                assertTrue(vm.secret.isEmpty())
            }
        }

    @Test
    fun mastodonOpensThePageOnceAndFinishesWithItsResult() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            vm.name = "example.org"
            vm.begin(Network.MASTODON)
            vm.begin(Network.MASTODON)
            advanceUntilIdle()
            assertEquals(fake.authorize, vm.page)
            vm.signedIn(Network.MASTODON, "multiposter://mastodon?code=a&state=b")
            advanceUntilIdle()
            assertEquals(listOf("begin", "finish"), fake.calls)
            assertTrue(vm.done)
            assertNull(vm.page)
        }

    @Test
    fun mastodonRefusesUnsafeUrlsAndShowsWhyTheSignInFailed() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            for (url in listOf("http://example.org", "https://a@example.org", "file:///test", "https:invalid", "%")) {
                fake.authorize = url
                vm.begin(Network.MASTODON)
                advanceUntilIdle()
                assertNull(vm.page)
                assertEquals(SocialError.SERVER_UNSUPPORTED, vm.error)
            }
            fake.authorize = "https://example.org/oauth/authorize"
            vm.begin(Network.MASTODON)
            advanceUntilIdle()
            vm.closePage(SocialError.NO_BROWSER)
            assertNull(vm.page)
            assertEquals(SocialError.NO_BROWSER, vm.error)
            vm.begin(Network.MASTODON)
            advanceUntilIdle()
            fake.failure = SocialError.CODE_INVALID
            vm.signedIn(Network.MASTODON, "multiposter://mastodon?error=access_denied")
            advanceUntilIdle()
            assertEquals(SocialError.CODE_INVALID, vm.error)
            assertFalse(vm.done || vm.busy)
        }

    @Test
    fun discordRefreshesAfterChangesAndClearsTheLink() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            fake.saved = false
            vm.load()
            advanceUntilIdle()
            assertTrue(vm.hooks.isEmpty())
            vm.secret = "sample"
            vm.name = "test"
            fake.failure = SocialError.WEBHOOK_GONE
            vm.add()
            advanceUntilIdle()
            assertEquals(SocialError.WEBHOOK_GONE, vm.error)
            fake.failure = null
            vm.add()
            vm.add()
            advanceUntilIdle()
            assertTrue(vm.secret.isEmpty())
            assertEquals("test", vm.hooks.single().title)
            vm.edit("1", "renamed")
            advanceUntilIdle()
            assertEquals("renamed", vm.hooks.single().title)
            vm.edit("1", null)
            vm.edit("1", null)
            advanceUntilIdle()
            assertTrue(vm.hooks.isEmpty())
            assertEquals(2, fake.calls.count { it == "add" })
            assertEquals(1, fake.calls.count { it == "remove" })
        }

    @Test
    fun leavingReleasesTheFormWhileTheCancelledCallWindsDown() =
        runTest(main.dispatcher) {
            val vm = SocialLinkViewModel(accounts)
            vm.name = "example"
            vm.secret = "sample"
            vm.signIn()
            vm.leave()
            assertFalse(vm.busy)
            vm.name = "other"
            vm.secret = "sample"
            vm.signIn()
            assertTrue(vm.busy)
            advanceUntilIdle()
            assertFalse(vm.busy)
            assertTrue(vm.done)
            assertEquals(1, fake.calls.count { it == "signIn" })
        }

    @Test
    fun resetDeletesOnlyTheDamagedStore() =
        runTest(main.dispatcher) {
            val root = Files.createTempDirectory("social-reset").toFile()
            val real = fake.accounts(main.dispatcher, root)
            val damaged = root.resolve("hooks/account.json")
            val healthy = root.resolve("blue/account.json")
            for (file in listOf(damaged, healthy)) {
                file.parentFile?.mkdirs()
                file.writeText("x")
            }
            val messengers = listOf(GoSocialMessenger(real.discord) { "failed" })
            val vm =
                SettingsViewModel(
                    SettingsStore(root.resolve("settings.json"), backgroundScope),
                    messengers,
                    { real.discord.reset() },
                ) { error("unexpected sign-out") }
            vm.reset(Network.DISCORD)
            advanceUntilIdle()
            assertTrue(damaged.exists())
            fake.failure = SocialError.NETWORK
            vm.refreshLinkStates()
            advanceUntilIdle()
            assertTrue(
                vm.state.value.damaged
                    .isEmpty(),
            )
            fake.failure = SocialError.STORE
            vm.refreshLinkStates()
            advanceUntilIdle()
            assertEquals(setOf(Network.DISCORD), vm.state.value.damaged)
            vm.reset(Network.DISCORD)
            advanceUntilIdle()
            assertFalse(damaged.exists())
            assertTrue(healthy.exists())
            assertTrue(
                vm.state.value.errors
                    .isEmpty(),
            )
            assertTrue(
                vm.state.value.damaged
                    .isEmpty(),
            )
            assertEquals(false, vm.state.value.linkStates[Network.DISCORD])
        }

    @Test
    fun settingsDistinguishBrokenStorageFromUnlinkedAndLocalLogout() =
        runTest(main.dispatcher) {
            val path = Files.createTempDirectory("social-test").resolve("settings.json")
            val messengers =
                listOf(accounts.bluesky, accounts.mastodon, accounts.discord).map {
                    GoSocialMessenger(it) { "failed" }
                }
            val vm =
                SettingsViewModel(SettingsStore(path.toFile(), backgroundScope), messengers, {}) {
                    accounts.bluesky.unlink()
                }
            fake.failure = SocialError.STORE
            vm.refreshLinkStates()
            advanceUntilIdle()
            assertTrue(
                vm.state.value.linkStates.values
                    .all { it == null },
            )
            assertEquals(3, vm.state.value.errors.size)
            assertTrue(
                vm.state.value.errors.values
                    .all { it == SocialError.STORE.messageRes },
            )
            fake.failure = null
            vm.refreshLinkStates()
            advanceUntilIdle()
            assertTrue(
                vm.state.value.linkStates.values
                    .all { it == true },
            )
            assertTrue(
                vm.state.value.errors
                    .isEmpty(),
            )
            fake.failure = SocialError.REMOTE_LOGOUT_FAILED
            vm.unlink(Network.BLUESKY)
            vm.unlink(Network.BLUESKY)
            vm.unlink(Network.DISCORD)
            advanceUntilIdle()
            assertEquals(1, fake.calls.count { it == "logout" })
            assertEquals(setOf(Network.BLUESKY), vm.state.value.localOnlyNetworks)
            assertEquals(false, vm.state.value.linkStates[Network.BLUESKY])
        }
}
