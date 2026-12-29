package org.aufner.multiposter.ui

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.FlowPreview
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.debounce
import kotlinx.coroutines.launch
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoFolder
import org.aufner.multiposter.domain.PhotoRepository
import org.aufner.multiposter.settings.SettingsStore
import java.time.Clock
import java.time.Instant
import java.time.ZoneId

enum class GalleryPeriod {
    ALL,
    TODAY,
    LAST_7_DAYS,
    LAST_30_DAYS,
    THIS_YEAR,
}

data class GalleryUiState(
    val photos: List<Photo> = emptyList(),
    val folders: List<PhotoFolder> = emptyList(),
    val recentFolderIds: List<Long> = emptyList(),
    val selectedFolderId: Long? = null,
    val selectedPeriod: GalleryPeriod = GalleryPeriod.ALL,
    val isLoading: Boolean = true,
    val isRefreshing: Boolean = false,
    /** True only while a refresh the user pulled for is running; automatic refreshes stay invisible. */
    val isPullRefreshing: Boolean = false,
    val isLoadingMore: Boolean = false,
    val hasMorePhotos: Boolean = false,
    val hasError: Boolean = false,
    val scrollToTopSequence: Long = 0L,
) {
    val canLoadMore: Boolean
        get() = hasMorePhotos && !isLoading && !isRefreshing && !isLoadingMore && !hasError
}

class GalleryViewModel(
    private val photoRepository: PhotoRepository,
    private val settingsStore: SettingsStore,
    private val clock: Clock = Clock.systemDefaultZone(),
    private val zoneId: ZoneId = clock.zone,
) : ViewModel() {
    private val mutableState = MutableStateFlow(GalleryUiState())
    val state: StateFlow<GalleryUiState> = mutableState.asStateFlow()

    private var loadJob: Job? = null
    private var loadSequence = 0L
    private var photoLimit = GALLERY_PAGE_SIZE
    private var hasLoadedOnce = false

    fun refresh() {
        val current = mutableState.value
        val quiet = !current.isLoading && (current.photos.isNotEmpty() || (hasLoadedOnce && !current.hasError))
        load(
            LoadRequest(
                requestedFolderId = null,
                useStoredFolder = true,
                period = current.selectedPeriod,
                limit = photoLimit,
                quiet = quiet,
                scrollToTop = false,
            ),
        )
    }

    fun pullToRefresh() {
        val current = mutableState.value
        load(
            LoadRequest(
                requestedFolderId = null,
                useStoredFolder = true,
                period = current.selectedPeriod,
                limit = photoLimit,
                quiet = true,
                scrollToTop = false,
                pulledByUser = true,
            ),
        )
    }

    fun selectFolder(folderId: Long?) {
        photoLimit = GALLERY_PAGE_SIZE
        load(
            LoadRequest(
                requestedFolderId = folderId,
                useStoredFolder = false,
                period = mutableState.value.selectedPeriod,
                limit = photoLimit,
                quiet = false,
                scrollToTop = true,
            ),
        )
    }

    fun selectPeriod(period: GalleryPeriod) {
        val current = mutableState.value
        if (period == current.selectedPeriod && !current.hasError) return
        photoLimit = GALLERY_PAGE_SIZE
        load(
            LoadRequest(
                requestedFolderId = null,
                useStoredFolder = true,
                period = period,
                limit = photoLimit,
                quiet = false,
                scrollToTop = true,
            ),
        )
    }

    fun resetFilters() {
        val current = mutableState.value
        if (current.selectedPeriod != GalleryPeriod.ALL) {
            selectPeriod(GalleryPeriod.ALL)
        } else if (current.selectedFolderId != null) {
            selectFolder(null)
        }
    }

    fun loadMore() {
        val current = mutableState.value
        if (!current.canLoadMore) return

        val nextLimit = photoLimit + GALLERY_PAGE_SIZE
        val sequence = ++loadSequence
        loadJob?.cancel()
        loadJob =
            viewModelScope.launch {
                mutableState.value = mutableState.value.copy(isLoadingMore = true)
                try {
                    val sinceMillis = current.selectedPeriod.sinceMillis(clock, zoneId)
                    val photos =
                        photoRepository.recentPhotos(
                            limit = nextLimit,
                            folderId = current.selectedFolderId,
                            sinceMillis = sinceMillis,
                        )
                    if (sequence == loadSequence) {
                        photoLimit = nextLimit
                        mutableState.value =
                            mutableState.value.copy(
                                photos = photos,
                                isLoadingMore = false,
                                hasMorePhotos = photos.size >= nextLimit,
                            )
                    }
                } catch (exception: CancellationException) {
                    throw exception
                } catch (_: Exception) {
                    if (sequence == loadSequence) {
                        mutableState.value =
                            mutableState.value.copy(
                                isLoadingMore = false,
                                hasMorePhotos = false,
                            )
                    }
                }
            }
    }

    @OptIn(FlowPreview::class)
    suspend fun observeChanges() {
        photoRepository.changes
            .debounce(CHANGE_DEBOUNCE_MILLIS)
            .collect {
                refresh()
            }
    }

    private fun load(request: LoadRequest) {
        loadJob?.cancel()
        val sequence = ++loadSequence
        loadJob =
            viewModelScope.launch {
                val nextScrollSequence = prepareLoadingState(request)
                try {
                    val loaded = fetchGalleryState(request, nextScrollSequence)
                    if (sequence == loadSequence) {
                        hasLoadedOnce = true
                        mutableState.value = loaded
                    }
                } catch (exception: CancellationException) {
                    throw exception
                } catch (_: Exception) {
                    if (sequence == loadSequence) {
                        applyLoadFailure(quiet = request.quiet)
                    }
                }
            }
    }

    private fun prepareLoadingState(request: LoadRequest): Long {
        val previous = mutableState.value
        val initialFolderId =
            if (request.useStoredFolder) previous.selectedFolderId else request.requestedFolderId
        val nextScrollSequence =
            if (request.scrollToTop) previous.scrollToTopSequence + 1L else previous.scrollToTopSequence
        mutableState.value =
            previous.copy(
                photos = if (request.quiet) previous.photos else emptyList(),
                selectedFolderId = initialFolderId,
                selectedPeriod = request.period,
                isLoading = !request.quiet,
                isRefreshing = request.quiet,
                // An automatic refresh that replaces a pulled one keeps its indicator until the end
                isPullRefreshing = request.quiet && (request.pulledByUser || previous.isPullRefreshing),
                isLoadingMore = false,
                hasMorePhotos = if (request.quiet) previous.hasMorePhotos else false,
                hasError = if (request.quiet) previous.hasError else false,
                scrollToTopSequence = nextScrollSequence,
            )
        return nextScrollSequence
    }

    private suspend fun fetchGalleryState(
        request: LoadRequest,
        scrollToTopSequence: Long,
    ): GalleryUiState {
        val desiredFolderId = resolveDesiredFolderId(request.requestedFolderId, request.useStoredFolder)
        val folders = photoRepository.folders()
        val effectiveFolderId = validateFolderId(desiredFolderId, folders)
        val recentFolderIds = settingsStore.current().recentGalleryFolderIds
        val sinceMillis = request.period.sinceMillis(clock, zoneId)
        val photos = photoRepository.recentPhotos(request.limit, effectiveFolderId, sinceMillis)
        return GalleryUiState(
            photos = photos,
            folders = folders,
            recentFolderIds = recentFolderIds,
            selectedFolderId = effectiveFolderId,
            selectedPeriod = request.period,
            isLoading = false,
            isRefreshing = false,
            isPullRefreshing = false,
            isLoadingMore = false,
            hasMorePhotos = photos.size >= request.limit,
            hasError = false,
            scrollToTopSequence = scrollToTopSequence,
        )
    }

    private fun applyLoadFailure(quiet: Boolean) {
        val current = mutableState.value
        val keepOldPhotos = quiet && current.photos.isNotEmpty()
        mutableState.value =
            current.copy(
                photos = if (keepOldPhotos) current.photos else emptyList(),
                isLoading = false,
                isRefreshing = false,
                isPullRefreshing = false,
                isLoadingMore = false,
                hasMorePhotos = if (keepOldPhotos) current.hasMorePhotos else false,
                hasError = !keepOldPhotos,
            )
    }

    private suspend fun resolveDesiredFolderId(
        requestedFolderId: Long?,
        useStoredFolder: Boolean,
    ): Long? =
        if (useStoredFolder) {
            settingsStore.current().galleryFolderId
        } else {
            settingsStore.updateGalleryFolder(requestedFolderId)
            requestedFolderId
        }

    private suspend fun validateFolderId(
        desiredFolderId: Long?,
        folders: List<PhotoFolder>,
    ): Long? =
        if (desiredFolderId != null && folders.none { it.id == desiredFolderId }) {
            settingsStore.updateGalleryFolder(null)
            null
        } else {
            desiredFolderId
        }
}

private data class LoadRequest(
    val requestedFolderId: Long?,
    val useStoredFolder: Boolean,
    val period: GalleryPeriod,
    val limit: Int,
    val quiet: Boolean,
    val scrollToTop: Boolean,
    val pulledByUser: Boolean = false,
)

/** Local calendar-day start timestamp in [zoneId] (inclusive: TODAY = 1 day, LAST_7_DAYS = 7 days). */
internal fun GalleryPeriod.sinceMillis(
    clock: Clock,
    zoneId: ZoneId,
): Long? {
    val today = Instant.now(clock).atZone(zoneId).toLocalDate()
    val startDate =
        when (this) {
            GalleryPeriod.ALL -> null
            GalleryPeriod.TODAY -> today
            GalleryPeriod.LAST_7_DAYS -> today.minusDays(DAYS_IN_WEEK - 1L)
            GalleryPeriod.LAST_30_DAYS -> today.minusDays(DAYS_IN_MONTH - 1L)
            GalleryPeriod.THIS_YEAR -> today.withDayOfYear(1)
        }
    return startDate?.atStartOfDay(zoneId)?.toInstant()?.toEpochMilli()
}

private const val GALLERY_PAGE_SIZE = 120
private const val CHANGE_DEBOUNCE_MILLIS = 500L
private const val DAYS_IN_WEEK = 7L
private const val DAYS_IN_MONTH = 30L
