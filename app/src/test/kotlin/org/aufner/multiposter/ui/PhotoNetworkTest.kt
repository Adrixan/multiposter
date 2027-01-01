package org.aufner.multiposter.ui

import android.net.TestUri
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.InstagramCheck
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.domain.photoNetworks
import org.aufner.multiposter.fakes.FakeMessenger
import org.aufner.multiposter.fakes.FakePhotoRepository
import org.aufner.multiposter.fakes.FakeSocialClient
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class PhotoNetworkTest {
    @get:Rule val main = TestDispatcherRule()

    @get:Rule val folder = TemporaryFolder()

    @Test
    fun signInLinksRemovesAndForgetsARefusedSession() =
        runTest(main.dispatcher) {
            for (network in photoNetworks) {
                val fake = FakeSocialClient()
                val vm = SocialLinkViewModel(fake.accounts(main.dispatcher))
                vm.signedIn(network, "ignored")
                vm.begin(network)
                assertEquals(signInPage(network), vm.page)
                vm.signedIn(network, "sample")
                runCurrent()
                assertNull(vm.page)
                val target = vm.sites.single()
                assertEquals(network, target.network)
                assertEquals(TargetKind.PROFILE, target.kind)
                assertEquals(1, fake.calls.count { it == "linkPhoto" })
                vm.loadSites(network, removeId = target.id)
                runCurrent()
                assertTrue(vm.sites.isEmpty())
                fake.failure = SocialError.CHALLENGE
                vm.begin(network)
                vm.signedIn(network, "sample")
                runCurrent()
                assertEquals(SocialError.CHALLENGE, vm.error)
                vm.begin(network)
                assertEquals(signInPage(network), vm.page)
            }
        }

    @Test
    fun aLostConnectionNeedsNoSecondSignIn() =
        runTest(main.dispatcher) {
            val fake = FakeSocialClient()
            val vm = SocialLinkViewModel(fake.accounts(main.dispatcher))
            fake.failure = SocialError.NETWORK
            vm.begin(Network.X)
            vm.signedIn(Network.X, "sample")
            runCurrent()
            assertEquals(SocialError.NETWORK, vm.error)
            fake.failure = null
            vm.begin(Network.X)
            assertNull(vm.page)
            runCurrent()
            assertEquals(1, vm.sites.size)
            vm.begin(Network.X)
            assertEquals(signInPage(Network.X), vm.page)
        }

    @Test
    fun severalBoardsWaitForAChoiceAndASingleOneDoesNot() =
        runTest(main.dispatcher) {
            val fake = FakeSocialClient()
            val vm = SocialLinkViewModel(fake.accounts(main.dispatcher))
            fake.choices = """[{"id":"7","title":"Sea","kind":"group"}]"""
            vm.begin(Network.PINTEREST)
            vm.signedIn(Network.PINTEREST, "sample")
            runCurrent()
            assertTrue(vm.choices.isEmpty())
            assertEquals(listOf("linkPhoto 7"), fake.calls.filter { it.startsWith("linkPhoto") })
            fake.calls.clear()
            fake.choices =
                """[{"id":"7","title":"Sea","kind":"group"},{"id":"8","title":"Alps","kind":"group"},
                {"id":"9","title":"City","kind":"group"}]"""
            vm.begin(Network.PINTEREST)
            vm.signedIn(Network.PINTEREST, "sample")
            runCurrent()
            assertEquals(listOf("Alps", "City", "Sea"), vm.choices.map { it.title })
            assertTrue(fake.calls.none { it.startsWith("linkPhoto") })
            fake.failure = SocialError.NETWORK
            vm.choose(Network.PINTEREST, listOf("8", "7"))
            runCurrent()
            assertEquals(3, vm.choices.size)
            fake.failure = null
            fake.calls.clear()
            vm.choose(Network.PINTEREST, listOf("8", "7"))
            runCurrent()
            assertEquals(listOf("linkPhoto 8", "linkPhoto 7"), fake.calls.filter { it.startsWith("linkPhoto") })
            assertTrue(vm.choices.isEmpty())
        }

    @Test
    fun limitsBlockOneExtraCharacter() {
        assertEquals(27, xLength("Ä🙂 https://example.invalid/"))
        assertTrue(captionErrors("日".repeat(141), setOf(Network.X), 500).isNotEmpty())
        val limits =
            mapOf(Network.INSTAGRAM to 2200, Network.X to 280, Network.PINTEREST to 500, Network.THREADS to 500)
        assertEquals(photoNetworks, limits.keys)
        limits.forEach { (network, limit) ->
            assertTrue(captionErrors("a".repeat(limit), setOf(network), 500).isEmpty())
            assertEquals(limit, captionErrors("a".repeat(limit + 1), setOf(network), 500).single().limit)
        }
    }

    @Test
    fun listKeysAndManualRetriesAreScopedToOneProfile() =
        runTest(main.dispatcher) {
            val store = SettingsStore(folder.root.resolve("settings.json"), backgroundScope)
            val senders =
                photoNetworks.map { network ->
                    val target = ChatTarget(network, "42", "Sunrise", TargetKind.PROFILE)
                    FakeMessenger(network, groups = listOf(target, target.copy(id = "43"))).apply {
                        outcomes["42"] = ArrayDeque(listOf(SendOutcome.Failed("uncertain"), SendOutcome.Sent))
                    }
                }
            val keys = photoNetworks.map { ChatTarget(it, "42", "Sunrise").key }.toSet()
            store.saveRecipientList("Morning", keys)
            val uri = TestUri("content://media/images/2")
            val post = NewPost(uri, Photo(2, uri, "photo.jpg", 1))
            val vm = ComposeViewModel(post, senders, FakePhotoRepository(), store)
            runCurrent()
            val lists = vm.state.value.settings.recipientLists
            vm.setSelected(toggledListSelection(lists.single(), lists, keys, emptySet()), true)
            vm.setCaption("Guten Morgen!")
            vm.send()
            runCurrent()
            senders.forEach { assertEquals(listOf("42"), it.sentTargets) }
            keys.forEach { key ->
                vm.retry(setOf(key))
                runCurrent()
            }
            senders.forEach {
                assertEquals(listOf("42", "42"), it.sentTargets)
                assertEquals(List(2) { "Guten Morgen!" }, it.sentCaptions)
            }
        }

    @Test
    fun checkingASessionDoesNotPublishOrLoseTheUncertainResult() =
        runTest(main.dispatcher) {
            val store = SettingsStore(folder.root.resolve("settings.json"), backgroundScope)
            val target = ChatTarget(Network.INSTAGRAM, "42", "Sunrise", TargetKind.PROFILE)
            val check = InstagramCheck("https://www.instagram.com/challenge/private/")
            val sender = FakeMessenger(Network.INSTAGRAM, groups = listOf(target))
            sender.outcomes["42"] = ArrayDeque(listOf(SendOutcome.Failed("uncertain", true, check), SendOutcome.Sent))
            val uri = TestUri("content://media/images/2")
            val post = NewPost(uri, Photo(2, uri, "photo.jpg", 1))
            val vm = ComposeViewModel(post, listOf(sender), FakePhotoRepository(), store)
            runCurrent()
            val keys = setOf(target.key)
            vm.setSelected(keys, true)
            vm.setCaption("Test")
            vm.send()
            runCurrent()
            assertEquals(
                check,
                vm.state.value.targets
                    .single()
                    .instagramCheck,
            )
            vm.sessionUpdated(target.key, "updated")
            runCurrent()
            val row =
                vm.state.value.targets
                    .single()
            assertTrue(row.uncertain && !row.canHandOver && row.retryable)
            assertNull(row.instagramCheck)
            assertEquals(listOf("42"), sender.sentTargets)
            vm.retry(keys)
            runCurrent()
            assertEquals(listOf("42", "42"), sender.sentTargets)
        }
}
