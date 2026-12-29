package org.aufner.multiposter.ui

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SheetValue
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import org.aufner.multiposter.R
import org.aufner.multiposter.settings.MAX_RECIPIENT_LIST_NAME_LENGTH
import org.aufner.multiposter.settings.RecipientList
import org.aufner.multiposter.settings.SettingsStore
import org.aufner.multiposter.settings.findRecipientListByName

/** Name dialog for saving; an existing name first offers to replace that list, never silently. */
@Composable
internal fun SaveRecipientListDialogHost(
    lists: List<RecipientList>,
    selectedKeys: Set<String>,
    settingsStore: SettingsStore,
    scope: CoroutineScope,
    onDismiss: () -> Unit,
) {
    var listName by rememberSaveable { mutableStateOf("") }
    var nameError by rememberSaveable { mutableIntStateOf(0) }
    var replaceCandidateId by rememberSaveable { mutableStateOf<String?>(null) }
    val replaceCandidate = lists.firstOrNull { it.id == replaceCandidateId }
    val confirmSave: () -> Unit = {
        val trimmed = listName.trim()
        val existing = findRecipientListByName(lists, trimmed)
        when {
            trimmed.isEmpty() -> {
                nameError = R.string.recipient_list_name_empty
            }

            trimmed.length > MAX_RECIPIENT_LIST_NAME_LENGTH -> {
                nameError = R.string.recipient_list_name_too_long
            }

            existing != null && existing.id != replaceCandidateId -> {
                replaceCandidateId = existing.id
                nameError = 0
            }

            else -> {
                scope.launch {
                    if (existing == null) {
                        settingsStore.saveRecipientList(trimmed, selectedKeys)
                    } else {
                        settingsStore.replaceRecipientListMembers(existing.id, selectedKeys)
                    }
                }
                onDismiss()
            }
        }
    }
    RecipientListNameDialog(
        title = stringResource(R.string.recipient_list_dialog_title),
        name = listName,
        errorRes = nameError,
        supportingText = replaceCandidate?.let { stringResource(R.string.recipient_list_replace_hint, it.name) },
        confirmLabel =
            stringResource(
                if (replaceCandidate != null) R.string.recipient_list_replace_action else R.string.save_action,
            ),
        onNameChange = {
            listName = it
            nameError = 0
            replaceCandidateId = null
        },
        onConfirm = confirmSave,
        onDismiss = onDismiss,
    )
}

/** Manage sheet plus its rename and delete dialogs; delete asks for confirmation first. */
@Composable
internal fun ManageRecipientListsOverlay(
    lists: List<RecipientList>,
    selectedKeys: Set<String>,
    settingsStore: SettingsStore,
    scope: CoroutineScope,
    showSheet: Boolean,
    onDismissSheet: () -> Unit,
) {
    var renameListId by rememberSaveable { mutableStateOf<String?>(null) }
    var renameName by rememberSaveable { mutableStateOf("") }
    var renameError by rememberSaveable { mutableIntStateOf(0) }
    var deleteListId by rememberSaveable { mutableStateOf<String?>(null) }
    val renameList = lists.firstOrNull { it.id == renameListId }
    val deleteList = lists.firstOrNull { it.id == deleteListId }
    val confirmRename: () -> Unit = {
        val trimmed = renameName.trim()
        val duplicate = findRecipientListByName(lists.filterNot { it.id == renameListId }, trimmed)
        when {
            trimmed.isEmpty() -> {
                renameError = R.string.recipient_list_name_empty
            }

            trimmed.length > MAX_RECIPIENT_LIST_NAME_LENGTH -> {
                renameError = R.string.recipient_list_name_too_long
            }

            duplicate != null -> {
                renameError = R.string.recipient_list_name_duplicate
            }

            else -> {
                renameList?.let { list -> scope.launch { settingsStore.renameRecipientList(list.id, trimmed) } }
                renameListId = null
            }
        }
    }
    if (showSheet) {
        ManageRecipientListsSheet(
            lists = lists,
            canReplace = selectedKeys.isNotEmpty(),
            onRename = { list ->
                renameListId = list.id
                renameName = list.name
                renameError = 0
            },
            onReplace = { id -> scope.launch { settingsStore.replaceRecipientListMembers(id, selectedKeys) } },
            onDelete = { list -> deleteListId = list.id },
            onDismiss = onDismissSheet,
        )
    }
    if (renameList != null) {
        RecipientListNameDialog(
            title = stringResource(R.string.recipient_list_rename_title),
            name = renameName,
            errorRes = renameError,
            supportingText = null,
            confirmLabel = stringResource(R.string.save_action),
            onNameChange = {
                renameName = it
                renameError = 0
            },
            onConfirm = confirmRename,
            onDismiss = { renameListId = null },
        )
    }
    if (deleteList != null) {
        DeleteRecipientListDialog(
            name = deleteList.name,
            onConfirm = {
                scope.launch { settingsStore.deleteRecipientList(deleteList.id) }
                deleteListId = null
            },
            onDismiss = { deleteListId = null },
        )
    }
}

/** Name dialog for saving and renaming; errors appear at the field, [supportingText] offers the replace. */
@Composable
internal fun RecipientListNameDialog(
    title: String,
    name: String,
    errorRes: Int,
    supportingText: String?,
    confirmLabel: String,
    onNameChange: (String) -> Unit,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(title) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                OutlinedTextField(
                    value = name,
                    onValueChange = onNameChange,
                    label = { Text(stringResource(R.string.recipient_list_name_label)) },
                    isError = errorRes != 0,
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
                if (errorRes != 0) {
                    Text(
                        stringResource(errorRes),
                        color = MaterialTheme.colorScheme.error,
                        style = MaterialTheme.typography.bodySmall,
                    )
                }
                if (supportingText != null) {
                    Text(supportingText, style = MaterialTheme.typography.bodySmall)
                }
            }
        },
        confirmButton = {
            TextButton(onClick = onConfirm, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(confirmLabel)
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(stringResource(R.string.cancel_action))
            }
        },
    )
}

@Composable
internal fun DeleteRecipientListDialog(
    name: String,
    onConfirm: () -> Unit,
    onDismiss: () -> Unit,
) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text(stringResource(R.string.recipient_list_delete_title, name)) },
        text = { Text(stringResource(R.string.recipient_list_delete_message)) },
        confirmButton = {
            TextButton(
                onClick = onConfirm,
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
                modifier = Modifier.heightIn(min = 48.dp),
            ) {
                Text(stringResource(R.string.recipient_list_delete_action))
            }
        },
        dismissButton = {
            TextButton(onClick = onDismiss, modifier = Modifier.heightIn(min = 48.dp)) {
                Text(stringResource(R.string.cancel_action))
            }
        },
    )
}

/** Every saved list with rename, replace-members and delete; delete asks for confirmation first. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ManageRecipientListsSheet(
    lists: List<RecipientList>,
    canReplace: Boolean,
    onRename: (RecipientList) -> Unit,
    onReplace: (String) -> Unit,
    onDelete: (RecipientList) -> Unit,
    onDismiss: () -> Unit,
) {
    val sheetState = rememberBottomSheetState(SheetValue.Hidden, setOf(SheetValue.Hidden, SheetValue.Expanded))
    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = MaterialTheme.colorScheme.surface,
        contentColor = MaterialTheme.colorScheme.onSurface,
    ) {
        Column(
            modifier =
                Modifier
                    .fillMaxWidth()
                    .verticalScroll(rememberScrollState())
                    .padding(horizontal = 24.dp)
                    .padding(bottom = 24.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(stringResource(R.string.recipient_list_manage_title), style = MaterialTheme.typography.titleLarge)
            if (lists.isEmpty()) {
                Text(stringResource(R.string.recipient_lists_empty))
            }
            lists.forEach { list ->
                ManageListRow(list, canReplace, onRename, onReplace, onDelete)
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun ManageListRow(
    list: RecipientList,
    canReplace: Boolean,
    onRename: (RecipientList) -> Unit,
    onReplace: (String) -> Unit,
    onDelete: (RecipientList) -> Unit,
) {
    val renameDescription = stringResource(R.string.recipient_list_rename_description, list.name)
    val replaceDescription = stringResource(R.string.recipient_list_replace_description, list.name)
    val deleteDescription = stringResource(R.string.recipient_list_delete_description, list.name)
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(list.name, style = MaterialTheme.typography.titleMedium)
        Text(
            pluralStringResource(R.plurals.recipient_list_member_count, list.keys.size, list.keys.size),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            TextButton(
                onClick = { onRename(list) },
                modifier =
                    Modifier
                        .heightIn(min = 48.dp)
                        .semantics { contentDescription = renameDescription },
            ) {
                Text(stringResource(R.string.recipient_list_rename_action))
            }
            TextButton(
                onClick = { onReplace(list.id) },
                enabled = canReplace,
                modifier =
                    Modifier
                        .heightIn(min = 48.dp)
                        .semantics { contentDescription = replaceDescription },
            ) {
                Text(stringResource(R.string.recipient_list_replace_members_action))
            }
            TextButton(
                onClick = { onDelete(list) },
                colors = ButtonDefaults.textButtonColors(contentColor = MaterialTheme.colorScheme.error),
                modifier =
                    Modifier
                        .heightIn(min = 48.dp)
                        .semantics { contentDescription = deleteDescription },
            ) {
                Text(stringResource(R.string.recipient_list_delete_action))
            }
        }
    }
}
