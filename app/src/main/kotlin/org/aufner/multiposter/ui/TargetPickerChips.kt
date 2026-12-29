package org.aufner.multiposter.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.AssistChip
import androidx.compose.material3.FilterChip
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.TargetKind
import org.aufner.multiposter.settings.RecipientList

/** Search and filters for many recipients. Each chip appears only when it can split what is there. */
@Composable
internal fun TargetSearch(
    state: ComposeUiState,
    query: String,
    filter: TargetFilter,
    onFocus: (Boolean) -> Unit,
    onChange: (String, TargetFilter) -> Unit,
) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        OutlinedTextField(
            value = query,
            onValueChange = { onChange(it, filter) },
            label = { Text(stringResource(R.string.search_label)) },
            leadingIcon = { Icon(painterResource(R.drawable.ic_search), contentDescription = null) },
            trailingIcon = {
                if (query.isNotEmpty()) {
                    IconButton(onClick = { onChange("", filter) }) {
                        Icon(painterResource(R.drawable.ic_close), stringResource(R.string.search_clear))
                    }
                }
            },
            singleLine = true,
            modifier =
                Modifier.fillMaxWidth().padding(horizontal = 16.dp).onFocusChanged { onFocus(it.isFocused) },
        )
        Row(
            Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 16.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            PickerChip(filter.selectedOnly, stringResource(R.string.filter_selected)) {
                onChange(query, filter.copy(selectedOnly = !filter.selectedOnly))
            }
            if (filter.defaultsOnly || state.targets.any { it.isDefault }) {
                PickerChip(filter.defaultsOnly, stringResource(R.string.section_standard)) {
                    onChange(query, filter.copy(defaultsOnly = !filter.defaultsOnly))
                }
            }
            val networks = state.targets.map { it.target.network }.distinct()
            if (networks.size > 1) {
                networks.sorted().forEach { network ->
                    PickerChip(network in filter.networks, networkLabel(network)) {
                        onChange(query, filter.copy(networks = filter.networks.toggled(network)))
                    }
                }
            }
            val kinds = TargetKind.entries.filter { kind -> state.targets.any { it.target.kind == kind } }
            if (kinds.size > 1) {
                kinds.forEach { kind ->
                    PickerChip(kind in filter.kinds, targetKindLabel(kind)) {
                        onChange(query, filter.copy(kinds = filter.kinds.toggled(kind)))
                    }
                }
            }
        }
    }
}

@Composable
private fun PickerChip(
    selected: Boolean,
    label: String,
    onClick: () -> Unit,
) {
    FilterChip(
        selected = selected,
        onClick = onClick,
        label = { Text(label) },
        modifier = Modifier.heightIn(min = 48.dp),
    )
}

/** Ticks or unticks everything the search or the filters currently show. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun MatchActions(
    rows: List<TargetUiState>,
    onSetSelected: (Set<String>, Boolean) -> Unit,
) {
    val keys = rows.mapTo(mutableSetOf()) { it.target.key }
    FlowRow(Modifier.padding(horizontal = 4.dp)) {
        if (rows.any { !it.selected }) {
            TextButton(onClick = { onSetSelected(keys, true) }, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(pluralStringResource(R.plurals.select_matches, rows.size, rows.size))
            }
        }
        if (rows.any { it.selected }) {
            TextButton(onClick = { onSetSelected(keys, false) }, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(stringResource(R.string.deselect_matches))
            }
        }
    }
}

/** Saved lists: one tap ticks the recipients of a list, a second tap unticks them. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun RecipientListBar(
    state: ComposeUiState,
    onToggle: (RecipientList) -> Unit,
    onSave: () -> Unit,
    onManage: () -> Unit,
) {
    val lists = state.settings.recipientLists
    Column(Modifier.padding(horizontal = 16.dp)) {
        PickerHeading(R.string.recipient_lists_title) {
            if (lists.isNotEmpty()) {
                TextButton(onClick = onManage, modifier = Modifier.heightIn(min = 48.dp)) {
                    Text(stringResource(R.string.recipient_list_manage_action))
                }
            }
        }
        FlowRow(
            horizontalArrangement = Arrangement.spacedBy(8.dp),
            verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            lists.forEach { list -> RecipientListChip(list, state) { onToggle(list) } }
            AssistChip(
                onClick = onSave,
                enabled = canSaveAsList(state),
                label = { Text(stringResource(R.string.recipient_list_save_action)) },
                modifier = Modifier.heightIn(min = 48.dp),
            )
        }
    }
}

/** A list of one, or one that exists already, saves no taps. */
internal fun canSaveAsList(state: ComposeUiState): Boolean {
    val keys = state.selectedKeys
    return keys.size > 1 && state.settings.recipientLists.none { it.keys == keys }
}

/** Heading with an optional action that keeps its place, so nothing below moves while ticking. */
@Composable
internal fun PickerHeading(
    titleRes: Int,
    action: @Composable () -> Unit = {},
) {
    Row(Modifier.fillMaxWidth().heightIn(min = 48.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(
            stringResource(titleRes),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.weight(1f).semantics { heading() },
        )
        action()
    }
}

@Composable
private fun RecipientListChip(
    list: RecipientList,
    state: ComposeUiState,
    onClick: () -> Unit,
) {
    val known = state.knownKeys
    val available = availableListKeys(list, known).size
    val total = list.keys.size
    val missing = total - available
    val description =
        pluralStringResource(R.plurals.recipient_list_chip_description, total, list.name, available, total)
    FilterChip(
        selected = isRecipientListActive(list, known, state.selectedKeys + state.pendingKeys),
        enabled = available > 0,
        onClick = onClick,
        label = {
            Column {
                Text(list.name)
                if (missing > 0) {
                    Text(
                        pluralStringResource(R.plurals.recipient_list_missing, missing, missing),
                        style = MaterialTheme.typography.labelSmall,
                    )
                }
            }
        },
        modifier = Modifier.heightIn(min = 48.dp).semantics { contentDescription = description },
    )
}

private fun <T> Set<T>.toggled(value: T): Set<T> = if (value in this) this - value else this + value
