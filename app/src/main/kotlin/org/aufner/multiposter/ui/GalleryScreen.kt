package org.aufner.multiposter.ui

import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilterChip
import androidx.compose.material3.FilterChipDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.SnackbarHost
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.ViewModelProvider.AndroidViewModelFactory
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import kotlinx.coroutines.flow.distinctUntilChanged
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.settings.SettingsStoreProvider

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun GalleryScreen(
    onPhotoSelected: (Uri) -> Unit,
    onSettings: () -> Unit,
    snackbarHostState: SnackbarHostState,
) {
    val activity = LocalActivity.current ?: return
    val context = LocalContext.current
    val viewModel: GalleryViewModel =
        viewModel(
            factory =
                viewModelFactory {
                    initializer {
                        val container = (this[AndroidViewModelFactory.APPLICATION_KEY] as MultiposterApp).container
                        GalleryViewModel(
                            container.photoRepository,
                            SettingsStoreProvider.get(context),
                        )
                    }
                },
        )
    val state by viewModel.state.collectAsState()
    var access by remember { mutableStateOf(galleryAccess(activity)) }
    val hasPermission = access != GalleryAccess.NONE
    var showFolderSheet by remember { mutableStateOf(false) }
    val permissionLauncher =
        rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
            val updated = galleryAccess(activity)
            access = updated
            if (updated != GalleryAccess.NONE) viewModel.refresh()
        }
    val lifecycleOwner = LocalLifecycleOwner.current
    DisposableEffect(lifecycleOwner) {
        val observer =
            LifecycleEventObserver { _, event ->
                if (event == Lifecycle.Event.ON_RESUME) {
                    val updated = galleryAccess(activity)
                    access = updated
                    if (updated != GalleryAccess.NONE) viewModel.refresh()
                }
            }
        lifecycleOwner.lifecycle.addObserver(observer)
        onDispose { lifecycleOwner.lifecycle.removeObserver(observer) }
    }
    LaunchedEffect(lifecycleOwner, hasPermission) {
        if (hasPermission) {
            lifecycleOwner.repeatOnLifecycle(Lifecycle.State.STARTED) {
                viewModel.observeChanges()
            }
        }
    }
    val allPhotosLabel = stringResource(R.string.gallery_all_photos)
    val unnamedFolderLabel = stringResource(R.string.gallery_folder_unnamed)
    val totalPhotoCount =
        maxOf(
            state.folders.sumOf { it.photoCount },
            if (state.selectedFolderId == null) state.photos.size else 0,
        )
    val selectedFolder = state.selectedFolderId?.let { id -> state.folders.firstOrNull { it.id == id } }
    val currentFolderName =
        if (selectedFolder == null) allPhotosLabel else selectedFolder.name.ifBlank { unnamedFolderLabel }
    val currentFolderCount = selectedFolder?.photoCount ?: totalPhotoCount

    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.gallery_title)) },
                actions = {
                    TextButton(onClick = onSettings, modifier = Modifier.height(48.dp)) {
                        Text(stringResource(R.string.settings_action))
                    }
                },
            )
        },
        snackbarHost = { SnackbarHost(snackbarHostState) },
    ) { padding ->
        if (!hasPermission) {
            PermissionExplanation(
                modifier = Modifier.padding(padding),
                onRequest = { permissionLauncher.launch(galleryPermissions()) },
            )
        } else {
            GalleryBody(
                state = state,
                currentFolderName = currentFolderName,
                currentFolderCount = currentFolderCount,
                hasPartialAccess = access == GalleryAccess.PARTIAL,
                onOpenFolders = { showFolderSheet = true },
                onSelectPeriod = viewModel::selectPeriod,
                onSelectMore = { permissionLauncher.launch(galleryPermissions()) },
                onPullToRefresh = viewModel::pullToRefresh,
                onRetry = viewModel::refresh,
                onResetFilters = viewModel::resetFilters,
                onLoadMore = viewModel::loadMore,
                onPhotoSelected = onPhotoSelected,
                modifier = Modifier.padding(padding),
            )
        }
    }

    if (showFolderSheet && hasPermission) {
        FolderPickerSheet(
            folders = state.folders,
            recentFolderIds = state.recentFolderIds,
            selectedFolderId = state.selectedFolderId,
            totalPhotoCount = totalPhotoCount,
            onSelect = { folderId ->
                showFolderSheet = false
                viewModel.selectFolder(folderId)
            },
            onDismiss = { showFolderSheet = false },
        )
    }
}

@Composable
@OptIn(ExperimentalMaterial3Api::class)
private fun GalleryBody(
    state: GalleryUiState,
    currentFolderName: String,
    currentFolderCount: Int,
    hasPartialAccess: Boolean,
    onOpenFolders: () -> Unit,
    onSelectPeriod: (GalleryPeriod) -> Unit,
    onSelectMore: () -> Unit,
    onPullToRefresh: () -> Unit,
    onRetry: () -> Unit,
    onResetFilters: () -> Unit,
    onLoadMore: () -> Unit,
    onPhotoSelected: (Uri) -> Unit,
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val gridState = rememberLazyGridState()
    val pullToRefreshState = rememberPullToRefreshState()
    val currentState by rememberUpdatedState(state)
    var handledScrollSequence by rememberSaveable { mutableLongStateOf(state.scrollToTopSequence) }

    LaunchedEffect(state.scrollToTopSequence, state.isLoading) {
        if (!state.isLoading && state.scrollToTopSequence != handledScrollSequence) {
            handledScrollSequence = state.scrollToTopSequence
            gridState.scrollToItem(0)
        }
    }
    LaunchedEffect(gridState) {
        snapshotFlow {
            val layoutInfo = gridState.layoutInfo
            val totalItems = layoutInfo.totalItemsCount
            val lastVisible = layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: -1
            currentState.canLoadMore && totalItems > 0 && lastVisible >= totalItems - LOAD_MORE_THRESHOLD
        }.distinctUntilChanged().collect { shouldLoadMore ->
            if (shouldLoadMore) onLoadMore()
        }
    }

    Column(modifier.fillMaxSize()) {
        if (!state.isLoading || state.folders.isNotEmpty()) {
            FolderSelectorButton(
                folderName = currentFolderName,
                photoCount = currentFolderCount,
                enabled = !state.isLoading,
                onClick = onOpenFolders,
            )
            PeriodFilterRow(
                selectedPeriod = state.selectedPeriod,
                enabled = !state.isLoading,
                onSelectPeriod = onSelectPeriod,
            )
        }
        if (hasPartialAccess) {
            PartialAccessBanner(onSelectMore = onSelectMore)
        }
        PullToRefreshBox(
            isRefreshing = state.isPullRefreshing,
            onRefresh = onPullToRefresh,
            state = pullToRefreshState,
            modifier = Modifier.weight(1f).fillMaxWidth(),
            indicator = {
                PullToRefreshDefaults.Indicator(
                    state = pullToRefreshState,
                    isRefreshing = state.isPullRefreshing,
                    containerColor = MaterialTheme.colorScheme.surface,
                    color = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.align(Alignment.TopCenter),
                )
            },
        ) {
            GalleryPhotoGridOrState(
                state = state,
                gridState = gridState,
                context = context,
                onRetry = onRetry,
                onResetFilters = onResetFilters,
                onPhotoSelected = onPhotoSelected,
            )
        }
    }
}

@Composable
private fun GalleryPhotoGridOrState(
    state: GalleryUiState,
    gridState: LazyGridState,
    context: Context,
    onRetry: () -> Unit,
    onResetFilters: () -> Unit,
    onPhotoSelected: (Uri) -> Unit,
) {
    when {
        state.isLoading -> {
            Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
                CircularProgressIndicator()
            }
        }

        state.hasError -> {
            CenteredMessage(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()),
                message = stringResource(R.string.gallery_error),
                action = stringResource(R.string.retry_action),
                onAction = onRetry,
            )
        }

        state.photos.isEmpty() -> {
            val isFiltered = state.selectedPeriod != GalleryPeriod.ALL || state.selectedFolderId != null
            CenteredMessage(
                modifier = Modifier.fillMaxSize().verticalScroll(rememberScrollState()),
                message =
                    stringResource(
                        if (isFiltered) R.string.gallery_filtered_empty else R.string.gallery_empty,
                    ),
                action = if (isFiltered) stringResource(R.string.gallery_reset_filter_action) else null,
                onAction = if (isFiltered) onResetFilters else null,
            )
        }

        else -> {
            LazyVerticalGrid(
                columns = GridCells.Adaptive(GALLERY_CELL_SIZE),
                state = gridState,
                modifier = Modifier.fillMaxSize(),
                contentPadding = PaddingValues(4.dp),
                verticalArrangement = Arrangement.spacedBy(4.dp),
                horizontalArrangement = Arrangement.spacedBy(4.dp),
            ) {
                items(state.photos, key = { it.mediaId }) { photo ->
                    val request =
                        remember(context, photo.mediaUri, photo.dateModifiedSeconds) {
                            ImageRequest
                                .Builder(context)
                                .data(photo.mediaUri)
                                .memoryCacheKeyExtra(
                                    MODIFIED_CACHE_KEY,
                                    photo.dateModifiedSeconds.toString(),
                                ).build()
                        }
                    AsyncImage(
                        model = request,
                        contentDescription = stringResource(R.string.photo_description, photo.displayName),
                        modifier =
                            Modifier
                                .fillMaxWidth()
                                .aspectRatio(1f)
                                .clickable(role = Role.Button) { onPhotoSelected(photo.mediaUri) },
                        contentScale = ContentScale.Crop,
                    )
                }
                if (state.isLoadingMore) {
                    item(
                        key = "loading-more",
                        span = { GridItemSpan(maxLineSpan) },
                    ) {
                        Box(
                            modifier = Modifier.fillMaxWidth().padding(16.dp),
                            contentAlignment = Alignment.Center,
                        ) {
                            CircularProgressIndicator(
                                modifier = Modifier.size(24.dp),
                                strokeWidth = 2.dp,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun PeriodFilterRow(
    selectedPeriod: GalleryPeriod,
    enabled: Boolean,
    onSelectPeriod: (GalleryPeriod) -> Unit,
) {
    val chipColors =
        FilterChipDefaults.filterChipColors(
            containerColor = MaterialTheme.colorScheme.surface,
            labelColor = MaterialTheme.colorScheme.onSurface,
            selectedContainerColor = MaterialTheme.colorScheme.primary.copy(alpha = SELECTED_CHIP_ALPHA),
            selectedLabelColor = MaterialTheme.colorScheme.primary,
            selectedLeadingIconColor = MaterialTheme.colorScheme.primary,
            disabledContainerColor = MaterialTheme.colorScheme.surface,
            disabledLabelColor = MaterialTheme.colorScheme.onSurface.copy(alpha = DISABLED_ALPHA),
            disabledSelectedContainerColor = MaterialTheme.colorScheme.primary.copy(alpha = DISABLED_CHIP_ALPHA),
        )
    Row(
        modifier =
            Modifier
                .fillMaxWidth()
                .horizontalScroll(rememberScrollState())
                .padding(horizontal = 16.dp, vertical = 4.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        GalleryPeriod.entries.forEach { period ->
            val labelRes =
                when (period) {
                    GalleryPeriod.ALL -> R.string.gallery_period_all
                    GalleryPeriod.TODAY -> R.string.gallery_period_today
                    GalleryPeriod.LAST_7_DAYS -> R.string.gallery_period_week
                    GalleryPeriod.LAST_30_DAYS -> R.string.gallery_period_month
                    GalleryPeriod.THIS_YEAR -> R.string.gallery_period_year
                }
            val label = stringResource(labelRes)
            val description = stringResource(R.string.gallery_period_chip_description, label)
            val selected = period == selectedPeriod
            FilterChip(
                selected = selected,
                onClick = { onSelectPeriod(period) },
                enabled = enabled,
                label = { Text(label, maxLines = 1) },
                colors = chipColors,
                border =
                    FilterChipDefaults.filterChipBorder(
                        enabled = enabled,
                        selected = selected,
                        borderColor = MaterialTheme.colorScheme.onSurface.copy(alpha = CHIP_BORDER_ALPHA),
                        selectedBorderColor = MaterialTheme.colorScheme.primary,
                        disabledBorderColor = MaterialTheme.colorScheme.onSurface.copy(alpha = DISABLED_BORDER_ALPHA),
                        disabledSelectedBorderColor = MaterialTheme.colorScheme.primary.copy(alpha = DISABLED_ALPHA),
                    ),
                modifier = Modifier.semantics { contentDescription = description },
            )
        }
    }
}

@Composable
private fun FolderSelectorButton(
    folderName: String,
    photoCount: Int,
    enabled: Boolean,
    onClick: () -> Unit,
) {
    val countLabel = pluralStringResource(R.plurals.gallery_photo_count, photoCount, photoCount)
    val description = stringResource(R.string.gallery_folder_selector_description, folderName, countLabel)
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        modifier =
            Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp, vertical = 8.dp)
                .heightIn(min = 48.dp)
                .semantics { contentDescription = description },
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.SpaceBetween,
        ) {
            Text(
                text = folderName,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
                modifier = Modifier.weight(1f).padding(end = 12.dp),
            )
            Text(
                text = stringResource(R.string.gallery_folder_count_dropdown, countLabel),
                maxLines = 1,
            )
        }
    }
}

@Composable
private fun PartialAccessBanner(onSelectMore: () -> Unit) {
    Row(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = stringResource(R.string.gallery_partial_access_hint),
            style = MaterialTheme.typography.bodySmall,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis,
            modifier = Modifier.weight(1f).padding(end = 8.dp),
        )
        TextButton(
            onClick = onSelectMore,
            modifier = Modifier.heightIn(min = 48.dp),
        ) {
            Text(stringResource(R.string.gallery_select_more_action))
        }
    }
}

@Composable
private fun PermissionExplanation(
    modifier: Modifier,
    onRequest: () -> Unit,
) {
    Column(
        modifier = modifier.fillMaxSize().padding(24.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(stringResource(R.string.gallery_permission_explanation))
        Spacer(Modifier.height(16.dp))
        Button(onClick = onRequest, modifier = Modifier.height(48.dp)) {
            Text(stringResource(R.string.gallery_permission_action))
        }
    }
}

@Composable
private fun CenteredMessage(
    modifier: Modifier,
    message: String,
    action: String? = null,
    onAction: (() -> Unit)? = null,
) {
    Column(
        modifier = modifier.fillMaxSize().padding(24.dp),
        verticalArrangement = Arrangement.Center,
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Text(message)
        if (action != null && onAction != null) {
            Spacer(Modifier.height(12.dp))
            Button(onClick = onAction, modifier = Modifier.height(48.dp)) {
                Text(action)
            }
        }
    }
}

private enum class GalleryAccess { NONE, PARTIAL, FULL }

private fun galleryPermissions(): Array<String> =
    when {
        Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE -> {
            arrayOf(Manifest.permission.READ_MEDIA_IMAGES, Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED)
        }

        Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU -> {
            arrayOf(Manifest.permission.READ_MEDIA_IMAGES)
        }

        else -> {
            arrayOf(Manifest.permission.READ_EXTERNAL_STORAGE)
        }
    }

private fun galleryAccess(activity: Activity): GalleryAccess =
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.UPSIDE_DOWN_CAKE) {
        when {
            ContextCompat.checkSelfPermission(activity, Manifest.permission.READ_MEDIA_IMAGES) ==
                PackageManager.PERMISSION_GRANTED -> GalleryAccess.FULL

            ContextCompat.checkSelfPermission(activity, Manifest.permission.READ_MEDIA_VISUAL_USER_SELECTED) ==
                PackageManager.PERMISSION_GRANTED -> GalleryAccess.PARTIAL

            else -> GalleryAccess.NONE
        }
    } else if (
        ContextCompat.checkSelfPermission(activity, galleryPermissions().first()) == PackageManager.PERMISSION_GRANTED
    ) {
        GalleryAccess.FULL
    } else {
        GalleryAccess.NONE
    }

private val GALLERY_CELL_SIZE = 110.dp
private const val LOAD_MORE_THRESHOLD = 12
private const val MODIFIED_CACHE_KEY = "date_modified"
private const val SELECTED_CHIP_ALPHA = 0.16f
private const val CHIP_BORDER_ALPHA = 0.24f
private const val DISABLED_ALPHA = 0.38f
private const val DISABLED_CHIP_ALPHA = 0.08f
private const val DISABLED_BORDER_ALPHA = 0.12f
