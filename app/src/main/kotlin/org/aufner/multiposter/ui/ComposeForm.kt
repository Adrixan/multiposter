package org.aufner.multiposter.ui

import android.net.Uri
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.Button
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import coil3.compose.AsyncImage
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.settings.RecipientList

private const val LARGE_TEXT = 1.3f
private const val SEARCH_KEY = "search"

internal class ComposeFormActions(
    val onCaption: (String) -> Unit,
    val picker: PickerActions,
    val lists: RecipientListActions,
    val onRetryNetwork: (Network) -> Unit,
    val failed: FailedPostActions,
    val onSettings: () -> Unit,
)

internal class FailedPostActions(
    val onVerify: (TargetUiState) -> Unit,
    val onRetry: (TargetUiState) -> Unit,
    /** Finish the post in the app of its service. */
    val onHandOver: (TargetUiState) -> Unit,
)

internal class PickerActions(
    val onSetSelected: (Set<String>, Boolean) -> Unit,
    val onClear: () -> Unit,
    /** The list was searched or filtered; ticked recipients move to "Deine Auswahl" again. */
    val onSearchChanged: () -> Unit,
    val onSearchFocus: (Boolean) -> Unit,
    val onToggleDefault: (String) -> Unit,
)

internal class RecipientListActions(
    val onToggle: (RecipientList) -> Unit,
    val onSave: () -> Unit,
    val onManage: () -> Unit,
)

/** Photo and text on top, then saved lists, then recipients; a run shows only the recipients it goes to. */
@Composable
internal fun ComposeForm(
    source: Uri,
    state: ComposeUiState,
    actions: ComposeFormActions,
    padding: PaddingValues,
    isSearching: Boolean,
) {
    var query by rememberSaveable { mutableStateOf("") }
    var filter by rememberSaveable { mutableStateOf(TargetFilter()) }
    val listState = rememberLazyListState()
    val many = state.hasManyTargets()
    val sections = if (many) pickerSections(state, query, filter) else pickerSections(state)
    LaunchedEffect(state.isLocked, state.isSending) {
        if (state.isLocked) listState.scrollToItem(0)
    }
    // Next to the keyboard there is room for results only when the search field sits at the top.
    LaunchedEffect(isSearching, query) {
        val search = listState.layoutInfo.visibleItemsInfo.find { it.key == SEARCH_KEY }
        if (isSearching && search != null) listState.scrollToItem(search.index)
    }
    LazyColumn(state = listState, modifier = Modifier.fillMaxSize().padding(padding)) {
        item(key = "post") { PostContent(source, state, actions.onCaption) }
        if (!state.isLocked) {
            pickerHead(state, actions)
            if (many) {
                item(key = SEARCH_KEY) {
                    TargetSearch(state, query, filter, actions.picker.onSearchFocus) { newQuery, newFilter ->
                        query = newQuery
                        filter = newFilter
                        actions.picker.onSearchChanged()
                    }
                }
                if (isNarrowed(query, filter)) {
                    item(key = "matches") {
                        val rows = sections.flatMap { it.rows }
                        if (rows.isEmpty()) {
                            Text(stringResource(R.string.search_filter_empty), Modifier.padding(16.dp))
                        } else {
                            MatchActions(rows, actions.picker.onSetSelected)
                        }
                    }
                }
            }
        }
        targetSections(state, sections, actions)
        if (!state.isLocked) pickerFoot(state, actions)
    }
}

private fun LazyListScope.pickerHead(
    state: ComposeUiState,
    actions: ComposeFormActions,
) {
    if (state.targets.size > 1 || state.settings.recipientLists.isNotEmpty()) {
        item(key = "lists") {
            RecipientListBar(state, actions.lists.onToggle, actions.lists.onSave, actions.lists.onManage)
        }
    }
    state.messengers.filter { it.hasError }.forEach { messenger ->
        item(key = "error-${messenger.network}") {
            NetworkError(messenger, actions)
        }
    }
    if (state.targets.size > 1) {
        item(key = "recipients") {
            Column(Modifier.padding(horizontal = 16.dp)) {
                PickerHeading(R.string.recipients_title) {
                    TextButton(
                        onClick = actions.picker.onClear,
                        enabled = state.selectedRows.isNotEmpty() || state.pendingKeys.isNotEmpty(),
                        modifier = Modifier.heightIn(min = 48.dp),
                    ) {
                        Text(stringResource(R.string.selection_clear))
                    }
                }
            }
        }
    }
}

private fun LazyListScope.targetSections(
    state: ComposeUiState,
    sections: List<PickerSection>,
    actions: ComposeFormActions,
) {
    sections.forEach { section ->
        if (section.id != PLAIN_SECTION) {
            stickyHeader(key = "head-${section.id}", contentType = "head") { SectionHeader(section) }
        }
        items(section.rows, key = { it.target.key }, contentType = { "row" }) { row ->
            val key = row.target.key
            if (state.isLocked) {
                RunRow(row, section.showNetwork, isRunning = state.isSending, actions.failed)
            } else {
                PickerRow(
                    row = row,
                    showNetwork = section.showNetwork,
                    onSelect = { actions.picker.onSetSelected(setOf(key), it) },
                    onToggleDefault = { actions.picker.onToggleDefault(key) },
                )
            }
        }
    }
}

private fun LazyListScope.pickerFoot(
    state: ComposeUiState,
    actions: ComposeFormActions,
) {
    val loading = state.messengers.filter { it.isLoading }
    if (loading.isNotEmpty()) {
        item(key = "loading") {
            // Networks count as linked only once they answered: naming all of them would fill the screen.
            val names = loading.filter { it.isLinked == true }.map { networkLabel(it.network) }
            Text(
                if (names.isEmpty()) {
                    stringResource(R.string.targets_loading)
                } else {
                    stringResource(R.string.network_groups_loading, names.joinToString())
                },
                Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
            )
        }
    }
    val noneLinked = state.messengers.isNotEmpty() && state.messengers.all { it.isLinked == false }
    val settled = state.messengers.none { it.isLoading || it.hasError }
    item(key = "foot") {
        Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
            when {
                noneLinked -> {
                    Text(stringResource(R.string.networks_empty), Modifier.padding(vertical = 8.dp))
                    Button(onClick = actions.onSettings, modifier = Modifier.heightIn(min = 52.dp)) {
                        Text(stringResource(R.string.networks_link_first))
                    }
                }

                settled && state.targets.isEmpty() -> {
                    Text(stringResource(R.string.groups_empty), Modifier.padding(vertical = 8.dp))
                }
            }
        }
    }
}

@Composable
private fun NetworkError(
    messenger: MessengerUiState,
    actions: ComposeFormActions,
) {
    val name = networkLabel(messenger.network)
    Column(Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) {
        Text(
            messenger.errorRes?.let { "$name: ${stringResource(it)}" }
                ?: stringResource(R.string.network_groups_failed, name),
            color = MaterialTheme.colorScheme.error,
        )
        FlowRow(horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            TextButton(
                contentPadding = PaddingValues(),
                onClick = { actions.onRetryNetwork(messenger.network) },
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text(stringResource(R.string.network_groups_retry, name))
            }
            TextButton(
                contentPadding = PaddingValues(),
                onClick = actions.onSettings,
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text(stringResource(R.string.settings_action))
            }
        }
    }
}

/** Small photo next to the text, so that recipients start on the first screen; a tap shows the whole photo. */
@Composable
private fun PostContent(
    source: Uri,
    state: ComposeUiState,
    onCaption: (String) -> Unit,
) {
    var enlarged by rememberSaveable { mutableStateOf(false) }
    val photo: @Composable () -> Unit = {
        AsyncImage(
            model = source,
            contentDescription = stringResource(R.string.compose_photo_description),
            modifier =
                Modifier
                    .size(96.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .clickable(onClickLabel = stringResource(R.string.photo_enlarge)) { enlarged = true },
            contentScale = ContentScale.Crop,
        )
    }
    val text: @Composable (Modifier) -> Unit = { modifier ->
        if (state.isLocked) {
            Text(state.caption, modifier)
        } else {
            OutlinedTextField(
                value = state.caption,
                onValueChange = onCaption,
                label = { Text(stringResource(R.string.caption_label)) },
                keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Sentences),
                minLines = 2,
                maxLines = 8,
                modifier = modifier,
            )
        }
    }
    if (LocalDensity.current.fontScale > LARGE_TEXT) {
        Column(Modifier.padding(16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            photo()
            text(Modifier.fillMaxWidth())
        }
    } else {
        Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            photo()
            text(Modifier.weight(1f))
        }
    }
    if (enlarged) {
        Dialog(onDismissRequest = { enlarged = false }) {
            AsyncImage(
                model = source,
                contentDescription = stringResource(R.string.compose_photo_description),
                modifier =
                    Modifier
                        .fillMaxWidth()
                        .clickable(onClickLabel = stringResource(R.string.photo_close)) { enlarged = false },
                contentScale = ContentScale.Fit,
            )
        }
    }
}
