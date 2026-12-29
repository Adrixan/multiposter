package org.aufner.multiposter.ui

import android.net.TestUri
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.fakes.FakeMessenger
import org.aufner.multiposter.fakes.FakePhotoRepository
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder

@OptIn(ExperimentalCoroutinesApi::class)
class WordPressPostTest {
    @get:Rule
    val main = TestDispatcherRule()

    @get:Rule
    val folder = TemporaryFolder()

    @Test
    fun savedListSendsOnlyToSelectedBlogsAndRetriesOnlyTheFailedBlog() =
        runTest(main.dispatcher) {
            val direct = ChatTarget(Network.WORDPRESS, "site/example.org/blog", "Blog", TargetKind.PROFILE)
            val hosted = ChatTarget(Network.WORDPRESS, "com/123", "Photos", TargetKind.PROFILE)
            val other = ChatTarget(Network.WORDPRESS, "com/456", "Other", TargetKind.PROFILE)
            val blogs = FakeMessenger(Network.WORDPRESS, groups = listOf(direct, hosted, other))
            blogs.outcomes[hosted.id] = ArrayDeque(listOf(SendOutcome.Failed("offline"), SendOutcome.Sent))
            val store = SettingsStore(folder.root.resolve("settings.json"), backgroundScope)
            store.saveRecipientList("Blogs", setOf(direct.key, hosted.key))
            val uri = TestUri("content://media/images/1")
            val post = NewPost(uri, Photo(1, uri, "photo.jpg", 1))
            val vm = ComposeViewModel(post, listOf(blogs), FakePhotoRepository(), store)
            runCurrent()
            val state = vm.state.value
            val lists = state.settings.recipientLists
            val loaded = state.targets.mapTo(mutableSetOf()) { it.target.key }
            vm.setSelected(toggledListSelection(lists.single(), lists, loaded, emptySet()), true)
            vm.setCaption("Guten Morgen!")
            assertTrue(canStartSending(vm.state.value))
            vm.send()
            runCurrent()
            assertEquals(listOf(direct.id, hosted.id), blogs.sentTargets.sortedDescending())
            vm.retry(setOf(hosted.key))
            runCurrent()
            assertEquals(listOf(direct.id, hosted.id, hosted.id), blogs.sentTargets.sortedDescending())
            assertEquals(List(3) { "Guten Morgen!" }, blogs.sentCaptions)
        }
}
