package org.aufner.multiposter.ui

import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.PhotoFolder

private const val SELECTED_ROW_ALPHA = 0.14f

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun FolderPickerSheet(
    folders: List<PhotoFolder>,
    recentFolderIds: List<Long>,
    selectedFolderId: Long?,
    totalPhotoCount: Int,
    onSelect: (Long?) -> Unit,
    onDismiss: () -> Unit,
) {
    // Hidden start plus no partial stop: opens fully expanded (replaces skipPartiallyExpanded).
    val sheetState = rememberBottomSheetState(SheetValue.Hidden, setOf(SheetValue.Hidden, SheetValue.Expanded))
    val focusManager = LocalFocusManager.current
    var query by rememberSaveable { mutableStateOf("") }
    var sortOrder by rememberSaveable { mutableStateOf(FolderSortOrder.NEWEST_FIRST) }

    val allPhotosLabel = stringResource(R.string.gallery_all_photos)
    val unnamedFolderLabel = stringResource(R.string.gallery_folder_unnamed)
    val allCoverUri = folders.firstOrNull()?.coverUri
    val recentFolders =
        remember(recentFolderIds, folders) {
            resolveRecentFolders(recentFolderIds, folders)
        }
    val sortedAllFolders =
        remember(folders, sortOrder, unnamedFolderLabel) {
            sortFolders(folders, sortOrder, unnamedFolderLabel)
        }
    val filteredFolders =
        remember(sortedAllFolders, query, unnamedFolderLabel) {
            filterFolders(sortedAllFolders, query, unnamedFolderLabel)
        }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surface,
        contentColor = MaterialTheme.colorScheme.onSurface,
    ) {
        Column(Modifier.fillMaxWidth().padding(bottom = 24.dp)) {
            Text(
                text = stringResource(R.string.gallery_folder_picker_title),
                style = MaterialTheme.typography.titleLarge,
                modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp),
            )
            OutlinedTextField(
                value = query,
                onValueChange = { query = it },
                placeholder = { Text(stringResource(R.string.gallery_folder_search_hint)) },
                leadingIcon = {
                    Icon(
                        painter = painterResource(R.drawable.ic_search),
                        contentDescription = null,
                    )
                },
                trailingIcon = {
                    if (query.isNotEmpty()) {
                        IconButton(onClick = { query = "" }) {
                            Icon(
                                painter = painterResource(R.drawable.ic_close),
                                contentDescription = stringResource(R.string.gallery_folder_search_clear),
                            )
                        }
                    }
                },
                singleLine = true,
                keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
                keyboardActions = KeyboardActions(onSearch = { focusManager.clearFocus() }),
                modifier =
                    Modifier
                        .fillMaxWidth()
                        .padding(horizontal = 24.dp, vertical = 8.dp),
            )
            LazyColumn(Modifier.fillMaxWidth().weight(1f, fill = false)) {
                if (query.isBlank()) {
                    item(key = "all-photos") {
                        FolderRow(
                            name = allPhotosLabel,
                            relativePath = "",
                            photoCount = totalPhotoCount,
                            coverUri = allCoverUri,
                            selected = selectedFolderId == null,
                            onClick = { onSelect(null) },
                        )
                    }
                    if (recentFolders.isNotEmpty()) {
                        item(key = "header-recent") {
                            SectionHeader(title = stringResource(R.string.gallery_folders_recent))
                        }
                        items(recentFolders, key = { "recent:${it.id}" }) { folder ->
                            FolderRow(
                                name = folder.name.ifBlank { unnamedFolderLabel },
                                relativePath = folder.relativePath,
                                photoCount = folder.photoCount,
                                coverUri = folder.coverUri,
                                selected = selectedFolderId == folder.id,
                                onClick = { onSelect(folder.id) },
                            )
                        }
                    }
                    item(key = "header-all") {
                        AlbumSortHeader(
                            title = stringResource(R.string.gallery_folders_all),
                            sortOrder = sortOrder,
                            onToggleSort = { sortOrder = sortOrder.toggled() },
                        )
                    }
                    if (sortedAllFolders.isEmpty()) {
                        item(key = "empty-all") {
                            EmptyFoldersMessage()
                        }
                    } else {
                        items(sortedAllFolders, key = { "all:${it.id}" }) { folder ->
                            FolderRow(
                                name = folder.name.ifBlank { unnamedFolderLabel },
                                relativePath = folder.relativePath,
                                photoCount = folder.photoCount,
                                coverUri = folder.coverUri,
                                selected = selectedFolderId == folder.id,
                                onClick = { onSelect(folder.id) },
                            )
                        }
                    }
                } else if (filteredFolders.isEmpty()) {
                    item(key = "empty-search") {
                        EmptyFoldersMessage()
                    }
                } else {
                    item(key = "header-search") {
                        AlbumSortHeader(
                            title = stringResource(R.string.gallery_folders_search_results),
                            sortOrder = sortOrder,
                            onToggleSort = { sortOrder = sortOrder.toggled() },
                        )
                    }
                    items(filteredFolders, key = { "search:${it.id}" }) { folder ->
                        FolderRow(
                            name = folder.name.ifBlank { unnamedFolderLabel },
                            relativePath = folder.relativePath,
                            photoCount = folder.photoCount,
                            coverUri = folder.coverUri,
                            selected = selectedFolderId == folder.id,
                            onClick = { onSelect(folder.id) },
                        )
                    }
                }
            }
        }
    }
}

@Composable
private fun SectionHeader(title: String) {
    Text(
        text = title,
        style = MaterialTheme.typography.labelLarge,
        color = MaterialTheme.colorScheme.secondary,
        modifier = Modifier.padding(start = 24.dp, end = 24.dp, top = 16.dp, bottom = 4.dp),
    )
}

@Composable
private fun AlbumSortHeader(
    title: String,
    sortOrder: FolderSortOrder,
    onToggleSort: () -> Unit,
) {
    val sortLabel =
        stringResource(
            if (sortOrder == FolderSortOrder.NEWEST_FIRST) {
                R.string.gallery_folder_sort_newest
            } else {
                R.string.gallery_folder_sort_az
            },
        )
    val sortDescription =
        stringResource(
            if (sortOrder == FolderSortOrder.NEWEST_FIRST) {
                R.string.gallery_folder_sort_to_az_description
            } else {
                R.string.gallery_folder_sort_to_newest_description
            },
        )
    Row(
        modifier =
            Modifier
                .fillMaxWidth()
                .padding(start = 24.dp, end = 12.dp, top = 12.dp, bottom = 4.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween,
    ) {
        Text(
            text = title,
            style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.secondary,
        )
        TextButton(
            onClick = onToggleSort,
            modifier =
                Modifier
                    .heightIn(min = 48.dp)
                    .semantics { contentDescription = sortDescription },
        ) {
            Icon(
                painter = painterResource(R.drawable.ic_sort),
                contentDescription = null,
                modifier = Modifier.size(18.dp),
            )
            Spacer(Modifier.width(6.dp))
            Text(sortLabel)
        }
    }
}

@Composable
private fun EmptyFoldersMessage() {
    Box(
        modifier = Modifier.fillMaxWidth().padding(horizontal = 24.dp, vertical = 32.dp),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text = stringResource(R.string.gallery_folders_empty),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
    }
}

@Composable
private fun FolderRow(
    name: String,
    relativePath: String,
    photoCount: Int,
    coverUri: Uri?,
    selected: Boolean,
    onClick: () -> Unit,
) {
    val countLabel = pluralStringResource(R.plurals.gallery_photo_count, photoCount, photoCount)
    val rowBackground =
        if (selected) {
            MaterialTheme.colorScheme.primary.copy(alpha = SELECTED_ROW_ALPHA)
        } else {
            Color.Transparent
        }
    val titleColor =
        if (selected) {
            MaterialTheme.colorScheme.primary
        } else {
            MaterialTheme.colorScheme.onSurface
        }
    Row(
        modifier =
            Modifier
                .fillMaxWidth()
                .heightIn(min = 64.dp)
                .background(rowBackground)
                .selectable(selected = selected, role = Role.RadioButton, onClick = onClick)
                .padding(horizontal = 24.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (coverUri != null) {
            AsyncImage(
                model = coverUri,
                contentDescription = stringResource(R.string.gallery_folder_cover_description, name),
                contentScale = ContentScale.Crop,
                modifier = Modifier.size(48.dp).clip(MaterialTheme.shapes.small),
            )
        } else {
            Surface(
                color = MaterialTheme.colorScheme.background,
                shape = MaterialTheme.shapes.small,
                modifier = Modifier.size(48.dp),
            ) {}
        }
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            Text(
                text = name,
                style = MaterialTheme.typography.bodyLarge,
                color = titleColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis,
            )
            if (relativePath.isNotBlank()) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(
                        text = relativePath,
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    Text(
                        text = stringResource(R.string.gallery_folder_path_separator_count, countLabel),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        maxLines = 1,
                    )
                }
            } else {
                Text(
                    text = countLabel,
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                )
            }
        }
        Spacer(Modifier.width(12.dp))
        Box(modifier = Modifier.size(24.dp), contentAlignment = Alignment.Center) {
            if (selected) {
                Icon(
                    painter = painterResource(R.drawable.ic_check),
                    contentDescription = null,
                    tint = MaterialTheme.colorScheme.primary,
                    modifier = Modifier.size(24.dp),
                )
            }
        }
    }
}

private fun FolderSortOrder.toggled(): FolderSortOrder =
    if (this == FolderSortOrder.NEWEST_FIRST) {
        FolderSortOrder.ALPHABETICAL
    } else {
        FolderSortOrder.NEWEST_FIRST
    }
