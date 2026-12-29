package org.aufner.multiposter.ui

import android.net.TestUri
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.runTest
import org.aufner.multiposter.TestDispatcherRule
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoFolder
import org.aufner.multiposter.fakes.FakePhotoRepository
import org.aufner.multiposter.settings.SettingsStore
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import java.io.IOException
import java.nio.file.Files
import java.time.Clock
import java.time.LocalDateTime
import java.time.ZoneId

@OptIn(ExperimentalCoroutinesApi::class)
class GalleryViewModelTest {
    @get:Rule
    val mainDispatcher = TestDispatcherRule()

    @Test
    fun refreshLoadsAllPhotosAndClearsLoadingState() =
        runTest(mainDispatcher.dispatcher) {
            val allPhotos = listOf(photo(1), photo(2))
            val folders = listOf(folder(10L, "Kamera", 2, 1))
            val repository =
                FakePhotoRepository().apply {
                    photos = allPhotos
                    this.folders = folders
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertFalse(vm.state.value.isRefreshing)
            assertFalse(vm.state.value.hasError)
            assertEquals(allPhotos, vm.state.value.photos)
            assertEquals(folders, vm.state.value.folders)
            assertNull(vm.state.value.selectedFolderId)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun selectFolderStoresChoiceAndLoadsOnlyThatFolder() =
        runTest(mainDispatcher.dispatcher) {
            val cameraPhoto = photo(1)
            val downloadsPhoto = photo(2)
            val folders =
                listOf(
                    folder(10L, "Kamera", 1, 1),
                    folder(20L, "Downloads", 1, 2),
                )
            val repository =
                FakePhotoRepository().apply {
                    photos = listOf(cameraPhoto, downloadsPhoto)
                    photosByFolder = mapOf(10L to listOf(cameraPhoto), 20L to listOf(downloadsPhoto))
                    this.folders = folders
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.selectFolder(20L)
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertEquals(20L, vm.state.value.selectedFolderId)
            assertEquals(listOf(downloadsPhoto), vm.state.value.photos)
            assertEquals(20L, store.current().galleryFolderId)
            assertEquals(1L, vm.state.value.scrollToTopSequence)

            val restartedVm = GalleryViewModel(repository, store)
            restartedVm.refresh()
            advanceUntilIdle()

            assertEquals(20L, restartedVm.state.value.selectedFolderId)
            assertEquals(listOf(downloadsPhoto), restartedVm.state.value.photos)
            assertEquals(listOf(20L), restartedVm.state.value.recentFolderIds)

            restartedVm.selectFolder(10L)
            advanceUntilIdle()
            assertEquals(listOf(10L, 20L), restartedVm.state.value.recentFolderIds)

            restartedVm.selectFolder(null)
            advanceUntilIdle()
            assertNull(restartedVm.state.value.selectedFolderId)
            assertEquals(listOf(10L, 20L), restartedVm.state.value.recentFolderIds)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun missingStoredFolderFallsBackToAllPhotosAndClearsSetting() =
        runTest(mainDispatcher.dispatcher) {
            val allPhotos = listOf(photo(1), photo(2))
            val folders = listOf(folder(10L, "Kamera", 2, 1))
            val repository =
                FakePhotoRepository().apply {
                    photos = allPhotos
                    photosByFolder = mapOf(10L to allPhotos)
                    this.folders = folders
                }
            val (store, scope, dir) = settingsStore()
            store.updateGalleryFolder(999L)
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertFalse(vm.state.value.hasError)
            assertNull(vm.state.value.selectedFolderId)
            assertEquals(allPhotos, vm.state.value.photos)
            assertNull(store.current().galleryFolderId)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun repositoryErrorShowsErrorState() =
        runTest(mainDispatcher.dispatcher) {
            val repository =
                FakePhotoRepository().apply {
                    loadError = IOException("storage failed")
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertTrue(vm.state.value.hasError)
            assertTrue(
                vm.state.value.photos
                    .isEmpty(),
            )

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun concurrentRefreshCancelsPreviousLoadAndKeepsNewestResult() =
        runTest(mainDispatcher.dispatcher) {
            val stalePhoto = photo(1)
            val freshPhoto = photo(2)
            val firstStarted = CompletableDeferred<Unit>()
            val firstGate = CompletableDeferred<Unit>()
            var calls = 0
            val repository =
                FakePhotoRepository().apply {
                    folders = listOf(folder(10L, "Kamera", 1, 2))
                    onRecentPhotos = { _, _, _ ->
                        val callIndex = ++calls
                        if (callIndex == 1) {
                            firstStarted.complete(Unit)
                            firstGate.await()
                            listOf(stalePhoto)
                        } else {
                            listOf(freshPhoto)
                        }
                    }
                }
            val (store, scope, dir) = settingsStore()
            store.current()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            firstStarted.await()
            vm.refresh()
            advanceUntilIdle()
            firstGate.complete(Unit)
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertEquals(listOf(freshPhoto), vm.state.value.photos)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun newPhotoAppearsAfterDebouncedChangeSignal() =
        runTest(mainDispatcher.dispatcher) {
            val initialPhoto = photo(1)
            val newPhoto = photo(2)
            var queryCount = 0
            val repository =
                FakePhotoRepository().apply {
                    photos = listOf(initialPhoto)
                    folders = listOf(folder(10L, "Kamera", 1, 1))
                    onRecentPhotos = { _, _, _ ->
                        queryCount += 1
                        photos
                    }
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()
            assertEquals(listOf(initialPhoto), vm.state.value.photos)
            assertEquals(1, queryCount)

            val observeJob = launch { vm.observeChanges() }
            advanceUntilIdle()

            repository.photos = listOf(newPhoto, initialPhoto)
            repository.emitChange()
            advanceTimeBy(300L)
            assertEquals(1, queryCount)
            repository.emitChange()
            advanceTimeBy(499L)
            assertEquals(1, queryCount)

            advanceTimeBy(1L)
            advanceUntilIdle()

            assertEquals(2, queryCount)
            assertEquals(listOf(newPhoto, initialPhoto), vm.state.value.photos)
            assertFalse(vm.state.value.isLoading)
            assertFalse(vm.state.value.isRefreshing)

            observeJob.cancel()
            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun quietRefreshKeepsPhotosWhileRefreshingAndOnFailure() =
        runTest(mainDispatcher.dispatcher) {
            val initialPhotos = listOf(photo(1), photo(2))
            val refreshStarted = CompletableDeferred<Unit>()
            val refreshGate = CompletableDeferred<Unit>()
            var failSecondCall = false
            var calls = 0
            val repository =
                FakePhotoRepository().apply {
                    folders = listOf(folder(10L, "Kamera", 2, 1))
                    onRecentPhotos = { _, _, _ ->
                        calls += 1
                        if (calls == 1) {
                            initialPhotos
                        } else {
                            refreshStarted.complete(Unit)
                            refreshGate.await()
                            if (failSecondCall) throw IOException("transient failure")
                            initialPhotos
                        }
                    }
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()
            assertEquals(initialPhotos, vm.state.value.photos)
            assertEquals(0L, vm.state.value.scrollToTopSequence)

            failSecondCall = true
            vm.refresh()
            refreshStarted.await()

            assertFalse(vm.state.value.isLoading)
            assertTrue(vm.state.value.isRefreshing)
            assertFalse(vm.state.value.isPullRefreshing)
            assertEquals(initialPhotos, vm.state.value.photos)

            vm.pullToRefresh()
            advanceUntilIdle()
            assertTrue(vm.state.value.isPullRefreshing)
            vm.refresh()
            advanceUntilIdle()
            assertTrue(vm.state.value.isPullRefreshing)

            refreshGate.complete(Unit)
            advanceUntilIdle()
            assertFalse(vm.state.value.isPullRefreshing)

            assertFalse(vm.state.value.isLoading)
            assertFalse(vm.state.value.isRefreshing)
            assertFalse(vm.state.value.hasError)
            assertEquals(initialPhotos, vm.state.value.photos)
            assertEquals(0L, vm.state.value.scrollToTopSequence)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun pullToRefreshRecoversFromErrorStateWithoutFullScreenSpinner() =
        runTest(mainDispatcher.dispatcher) {
            val recoveredPhoto = photo(1)
            val gate = CompletableDeferred<Unit>()
            val repository =
                FakePhotoRepository().apply {
                    loadError = IOException("temporary")
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()
            assertTrue(vm.state.value.hasError)

            repository.loadError = null
            repository.onRecentPhotos = { _, _, _ ->
                gate.await()
                listOf(recoveredPhoto)
            }
            vm.pullToRefresh()
            advanceUntilIdle()

            assertFalse(vm.state.value.isLoading)
            assertTrue(vm.state.value.isRefreshing)
            assertTrue(vm.state.value.isPullRefreshing)
            assertTrue(vm.state.value.hasError)

            gate.complete(Unit)
            advanceUntilIdle()

            assertFalse(vm.state.value.isRefreshing)
            assertFalse(vm.state.value.isPullRefreshing)
            assertFalse(vm.state.value.hasError)
            assertEquals(listOf(recoveredPhoto), vm.state.value.photos)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun periodFilterUsesLocalCalendarDaysAndCombinesWithAlbum() =
        runTest(mainDispatcher.dispatcher) {
            val vienna = ZoneId.of("Europe/Vienna")
            // 2026-06-15T00:30+02:00 (22:30 UTC on June 14 -> tests local calendar day in Vienna).
            val nowInstant = LocalDateTime.parse("2026-06-15T00:30:00").atZone(vienna).toInstant()
            val clock = Clock.fixed(nowInstant, vienna)

            val todayPhoto = photo(1, viennaMillis("2026-06-15T00:05:00"))
            val yesterdayLatePhoto = photo(2, viennaMillis("2026-06-14T23:55:00"))
            val sixDaysAgoStart = photo(3, viennaMillis("2026-06-09T00:00:00"))
            val sevenDaysAgoPhoto = photo(4, viennaMillis("2026-06-08T23:59:59"))
            val lastYearPhoto = photo(5, viennaMillis("2025-12-31T23:59:59"))

            val allCamera = listOf(todayPhoto, yesterdayLatePhoto, sixDaysAgoStart, sevenDaysAgoPhoto, lastYearPhoto)
            val downloadsOnly = listOf(yesterdayLatePhoto)
            val repository =
                FakePhotoRepository().apply {
                    photos = allCamera
                    photosByFolder = mapOf(10L to allCamera, 20L to downloadsOnly)
                    folders = listOf(folder(10L, "Kamera", 5, 1), folder(20L, "Downloads", 1, 2))
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store, clock, vienna)

            vm.refresh()
            advanceUntilIdle()
            assertEquals(GalleryPeriod.ALL, vm.state.value.selectedPeriod)
            assertEquals(allCamera, vm.state.value.photos)

            vm.selectPeriod(GalleryPeriod.TODAY)
            advanceUntilIdle()
            assertEquals(listOf(todayPhoto), vm.state.value.photos)
            assertEquals(1L, vm.state.value.scrollToTopSequence)

            vm.selectPeriod(GalleryPeriod.LAST_7_DAYS)
            advanceUntilIdle()
            assertEquals(listOf(todayPhoto, yesterdayLatePhoto, sixDaysAgoStart), vm.state.value.photos)

            vm.selectPeriod(GalleryPeriod.THIS_YEAR)
            advanceUntilIdle()
            assertEquals(
                listOf(todayPhoto, yesterdayLatePhoto, sixDaysAgoStart, sevenDaysAgoPhoto),
                vm.state.value.photos,
            )

            vm.selectFolder(20L)
            advanceUntilIdle()
            assertEquals(downloadsOnly, vm.state.value.photos)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun periodFilterIsNotStoredAndResetRestoresAllInSelectedAlbum() =
        runTest(mainDispatcher.dispatcher) {
            val vienna = ZoneId.of("Europe/Vienna")
            val nowInstant = LocalDateTime.parse("2026-06-15T10:00:00").atZone(vienna).toInstant()
            val clock = Clock.fixed(nowInstant, vienna)
            val oldDownload = photo(1, viennaMillis("2026-06-10T12:00:00"))
            val repository =
                FakePhotoRepository().apply {
                    photos = listOf(oldDownload)
                    photosByFolder = mapOf(20L to listOf(oldDownload))
                    folders = listOf(folder(20L, "Downloads", 1, 1))
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store, clock, vienna)

            vm.selectFolder(20L)
            advanceUntilIdle()
            vm.selectPeriod(GalleryPeriod.TODAY)
            advanceUntilIdle()
            assertTrue(
                vm.state.value.photos
                    .isEmpty(),
            )

            vm.resetFilters()
            advanceUntilIdle()
            assertEquals(GalleryPeriod.ALL, vm.state.value.selectedPeriod)
            assertEquals(20L, vm.state.value.selectedFolderId)
            assertEquals(listOf(oldDownload), vm.state.value.photos)

            vm.selectPeriod(GalleryPeriod.LAST_30_DAYS)
            advanceUntilIdle()
            val restartedVm = GalleryViewModel(repository, store, clock, vienna)
            restartedVm.refresh()
            advanceUntilIdle()
            assertEquals(GalleryPeriod.ALL, restartedVm.state.value.selectedPeriod)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun loadMoreRaisesLimitBy120UntilExhaustedAndPreservesLimitOnRefresh() =
        runTest(mainDispatcher.dispatcher) {
            val allPhotos = (1L..150L).map { photo(it) }
            val requestedLimits = mutableListOf<Int>()
            val repository =
                FakePhotoRepository().apply {
                    photos = allPhotos
                    folders = listOf(folder(10L, "Kamera", 150, 1))
                    onRecentPhotos = { limit, _, _ ->
                        requestedLimits += limit
                        allPhotos.take(limit)
                    }
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            advanceUntilIdle()
            assertEquals(listOf(120), requestedLimits)
            assertEquals(120, vm.state.value.photos.size)
            assertTrue(vm.state.value.hasMorePhotos)

            vm.loadMore()
            advanceUntilIdle()
            assertEquals(listOf(120, 240), requestedLimits)
            assertEquals(150, vm.state.value.photos.size)
            assertFalse(vm.state.value.hasMorePhotos)
            assertFalse(vm.state.value.isLoadingMore)

            // No-op when all matching photos are loaded.
            vm.loadMore()
            advanceUntilIdle()
            assertEquals(listOf(120, 240), requestedLimits)

            // Quiet refresh preserves raised limit (240).
            vm.refresh()
            advanceUntilIdle()
            assertEquals(listOf(120, 240, 240), requestedLimits)

            // Changing period resets limit back to 120.
            vm.selectPeriod(GalleryPeriod.ALL)
            vm.selectPeriod(GalleryPeriod.LAST_7_DAYS)
            advanceUntilIdle()
            assertEquals(listOf(120, 240, 240, 120), requestedLimits)

            scope.cancel()
            dir.deleteRecursively()
        }

    @Test
    fun staleReloadNeverOverwritesNewerSelection() =
        runTest(mainDispatcher.dispatcher) {
            val stalePhoto = photo(1)
            val filteredPhoto = photo(2)
            val refreshStarted = CompletableDeferred<Unit>()
            val refreshGate = CompletableDeferred<Unit>()
            val repository =
                FakePhotoRepository().apply {
                    folders = listOf(folder(10L, "Kamera", 2, 1))
                    onRecentPhotos = { _, _, sinceMillis ->
                        if (sinceMillis == null) {
                            refreshStarted.complete(Unit)
                            refreshGate.await()
                            listOf(stalePhoto)
                        } else {
                            listOf(filteredPhoto)
                        }
                    }
                }
            val (store, scope, dir) = settingsStore()
            val vm = GalleryViewModel(repository, store)

            vm.refresh()
            refreshStarted.await()
            vm.selectPeriod(GalleryPeriod.TODAY)
            advanceUntilIdle()

            refreshGate.complete(Unit)
            advanceUntilIdle()

            assertEquals(GalleryPeriod.TODAY, vm.state.value.selectedPeriod)
            assertEquals(listOf(filteredPhoto), vm.state.value.photos)
            assertFalse(vm.state.value.isLoading)

            scope.cancel()
            dir.deleteRecursively()
        }

    private fun settingsStore(): Triple<SettingsStore, CoroutineScope, java.io.File> {
        val dir = Files.createTempDirectory("multiposter-gallery-vm").toFile()
        val scope = CoroutineScope(SupervisorJob() + mainDispatcher.dispatcher)
        val store = SettingsStore(dir.resolve("settings.json"), scope)
        return Triple(store, scope, dir)
    }

    private fun viennaMillis(isoLocalDateTime: String): Long =
        LocalDateTime
            .parse(isoLocalDateTime)
            .atZone(ZoneId.of("Europe/Vienna"))
            .toInstant()
            .toEpochMilli()

    private fun photo(
        id: Long,
        dateTakenMillis: Long = id * 1000L,
    ): Photo =
        Photo(
            mediaId = id,
            mediaUri = TestUri("content://media/images/$id"),
            displayName = "photo-$id.jpg",
            dateTakenMillis = dateTakenMillis,
        )

    private fun folder(
        id: Long,
        name: String,
        count: Int,
        coverId: Long,
    ): PhotoFolder =
        PhotoFolder(
            id = id,
            name = name,
            photoCount = count,
            coverUri = TestUri("content://media/images/$coverId"),
        )
}
