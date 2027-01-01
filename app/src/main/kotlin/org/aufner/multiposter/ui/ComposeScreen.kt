package org.aufner.multiposter.ui

import android.app.Activity
import android.net.Uri
import android.widget.Toast
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.ViewModelProvider.AndroidViewModelFactory
import androidx.lifecycle.viewmodel.compose.viewModel
import androidx.lifecycle.viewmodel.initializer
import androidx.lifecycle.viewmodel.viewModelFactory
import kotlinx.coroutines.launch
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoRepository
import org.aufner.multiposter.settings.SettingsStoreProvider

/**
 * One post from text to result. [onChange] reports whether a run is going, so that a shared photo has to wait, and the
 * unsent changes for the next photo. [onFinished] gets the result of a run, or null when nothing was started.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComposeScreen(
    uri: Uri,
    photo: Photo?,
    sessionId: Long,
    draft: ComposeDraft?,
    onSettings: () -> Unit,
    onChange: (isRunning: Boolean, draft: ComposeDraft?) -> Unit,
    onFinished: (SendResult?) -> Unit,
) {
    val viewModel = composeViewModel(uri, photo, sessionId, draft)
    val state by viewModel.state.collectAsState()
    var askStop by rememberSaveable { mutableStateOf(false) }
    // Keys the user wants to send again although at least one post may have arrived.
    var askRetry by rememberSaveable { mutableStateOf(emptyList<String>()) }
    ReloadAfterSettings(viewModel, state)
    KeepScreenOn(state.isSending)
    PhotoRequest(viewModel, state.photoRequest, photo)
    LaunchedEffect(state) { onChange(state.isLocked, state.unsentDraft()) }
    LaunchedEffect(state.isComplete) {
        if (state.isComplete) onFinished(state.result)
    }
    val back = {
        when {
            state.isSending -> askStop = true
            state.isLocked -> viewModel.conclude()
            !state.isComplete -> onFinished(null)
        }
    }
    val retry: (Set<String>) -> Unit = { keys ->
        val unclear = state.targets.any { it.target.key in keys && it.uncertain }
        if (unclear) askRetry = keys.toList() else viewModel.retry(keys)
    }
    var searchFocused by remember { mutableStateOf(false) }
    val isSearching = searchFocused && isKeyboardOpen()
    val openSettings = {
        viewModel.visitingSettings = true
        onSettings()
    }
    BackHandler(onBack = back)
    Scaffold(
        modifier = Modifier.imePadding(),
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.compose_title)) },
                navigationIcon = {
                    TextButton(onClick = back, modifier = Modifier.heightIn(min = 48.dp)) {
                        Text(stringResource(R.string.back_action))
                    }
                },
            )
        },
        bottomBar = {
            // The keyboard takes half the screen; results matter more there. Closing it brings the button back.
            if (!isSearching) {
                SendBar(state, SendBarActions(viewModel::send, viewModel::stopSending, retry, viewModel::conclude))
            }
        },
    ) { padding ->
        ComposeContent(viewModel, state, padding, isSearching, { searchFocused = it }, openSettings, retry)
    }
    StopQuestion(state, askStop, onClose = { askStop = false }, onStop = viewModel::stopSending)
    if (askRetry.isNotEmpty()) {
        UnclearRetryDialog(
            rows = state.targets.filter { it.target.key in askRetry },
            onDismiss = { askRetry = emptyList() },
            onRetry = viewModel::retry,
        )
    }
    if (state.showAfterSend) AfterSendSheet(viewModel::choosePhotoAction)
}

/** The question before a running send is stopped. It closes by itself when the run ends first. */
@Composable
private fun StopQuestion(
    state: ComposeUiState,
    asked: Boolean,
    onClose: () -> Unit,
    onStop: () -> Unit,
) {
    LaunchedEffect(state.isSending) { if (!state.isSending) onClose() }
    if (asked && state.isSending && !state.isStopping) StopSendingDialog(onDismiss = onClose, onStop = onStop)
}

@Composable
private fun isKeyboardOpen(): Boolean {
    val keyboard = WindowInsets.ime
    val density = LocalDensity.current
    val open by remember(keyboard, density) { derivedStateOf { keyboard.getBottom(density) > 0 } }
    return open
}

/** Linked services may have changed while the user was in the settings. */
@Composable
private fun ReloadAfterSettings(
    viewModel: ComposeViewModel,
    state: ComposeUiState,
) {
    DisposableEffect(viewModel) {
        if (viewModel.visitingSettings) {
            viewModel.visitingSettings = false
            state.messengers.forEach { viewModel.retryGroups(it.network) }
        }
        onDispose {}
    }
}

@Composable
private fun composeViewModel(
    uri: Uri,
    photo: Photo?,
    sessionId: Long,
    draft: ComposeDraft?,
): ComposeViewModel {
    val context = LocalContext.current
    return viewModel(
        key = "compose:$sessionId",
        factory =
            viewModelFactory {
                initializer {
                    val container = (this[AndroidViewModelFactory.APPLICATION_KEY] as MultiposterApp).container
                    ComposeViewModel(
                        NewPost(uri, photo, draft),
                        container.messengers,
                        container.photoRepository,
                        SettingsStoreProvider.get(context),
                        container.pairingKeepAlive,
                    )
                }
            },
    )
}

@Composable
private fun ComposeContent(
    viewModel: ComposeViewModel,
    state: ComposeUiState,
    padding: PaddingValues,
    isSearching: Boolean,
    onSearchFocus: (Boolean) -> Unit,
    onSettings: () -> Unit,
    onRetry: (Set<String>) -> Unit,
) {
    val context = LocalContext.current
    val settingsStore = SettingsStoreProvider.get(context)
    val scope = rememberCoroutineScope()
    var showSaveDialog by rememberSaveable { mutableStateOf(false) }
    var showManageSheet by rememberSaveable { mutableStateOf(false) }
    var verifying by remember { mutableStateOf<TargetUiState?>(null) }
    verifying?.let { row ->
        val app = context.applicationContext as MultiposterApp
        val account =
            app.container.social.photos
                .getValue(row.target.network)
        val updatedMessage = stringResource(R.string.instagram_updated)
        InstagramVerification(row, account) { updated ->
            verifying = null
            if (updated) viewModel.sessionUpdated(row.target.key, updatedMessage)
        }
    }
    val lists = state.settings.recipientLists
    ComposeForm(
        source = viewModel.source,
        state = state,
        actions =
            ComposeFormActions(
                onCaption = viewModel::setCaption,
                picker =
                    PickerActions(
                        onSetSelected = viewModel::setSelected,
                        onClear = { viewModel.edit { it.withoutSelection() } },
                        onSearchChanged = { viewModel.edit { it.repinned() } },
                        onSearchFocus = onSearchFocus,
                        onToggleDefault = { key -> scope.launch { settingsStore.toggleDefaultKey(key) } },
                    ),
                lists =
                    RecipientListActions(
                        onToggle = { list -> viewModel.edit { it.withListToggled(list) } },
                        onSave = { showSaveDialog = true },
                        onManage = { showManageSheet = true },
                    ),
                onRetryNetwork = viewModel::retryGroups,
                failed =
                    FailedPostActions(
                        onVerify = { verifying = it },
                        onRetry = { onRetry(setOf(it.target.key)) },
                        onHandOver = { row ->
                            scope.launch {
                                val photo = viewModel.preparedFile
                                if (photo == null || !context.handOver(row.target.network, photo, state.caption)) {
                                    Toast.makeText(context, R.string.hand_over_failed, Toast.LENGTH_LONG).show()
                                }
                            }
                        },
                    ),
                onSettings = onSettings,
            ),
        padding = padding,
        isSearching = isSearching,
    )
    if (showSaveDialog) {
        SaveRecipientListDialogHost(lists, state.selectedKeys, settingsStore, scope) { showSaveDialog = false }
    }
    ManageRecipientListsOverlay(lists, state.selectedKeys, settingsStore, scope, showManageSheet) {
        showManageSheet = false
    }
}

/** Opens Android's own dialog for deleting or moving; the choice survives a rotation in the view model. */
@Composable
private fun PhotoRequest(
    viewModel: ComposeViewModel,
    request: PhotoAction?,
    photo: Photo?,
) {
    val repository = (LocalContext.current.applicationContext as MultiposterApp).container.photoRepository
    val launcher =
        rememberLauncherForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { result ->
            viewModel.onPhotoActionResult(result.resultCode == Activity.RESULT_OK)
        }
    LaunchedEffect(request) {
        if (request != null && photo != null) {
            viewModel.onPhotoRequestShown()
            launcher.launch(repository.requestFor(request, photo))
        }
    }
}

private fun PhotoRepository.requestFor(
    action: PhotoAction,
    photo: Photo,
): IntentSenderRequest {
    val pendingIntent =
        when (action) {
            PhotoAction.DELETE -> deleteRequest(photo)
            PhotoAction.MOVE -> writeRequest(photo)
        }
    return IntentSenderRequest.Builder(pendingIntent.intentSender).build()
}

@Composable
private fun KeepScreenOn(active: Boolean) {
    val view = LocalView.current
    DisposableEffect(active) {
        view.keepScreenOn = active
        onDispose { view.keepScreenOn = false }
    }
}
