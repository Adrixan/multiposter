package org.aufner.multiposter.ui

import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import org.aufner.multiposter.domain.AfterSend
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.Photo
import org.aufner.multiposter.domain.PhotoRepository
import org.aufner.multiposter.domain.SendOutcome
import org.aufner.multiposter.messenger.PairingKeepAlive
import org.aufner.multiposter.messenger.SignalException
import org.aufner.multiposter.messenger.SocialException
import org.aufner.multiposter.settings.SettingsStore
import java.io.File

class ComposeViewModel(
    private val post: NewPost,
    private val messengers: List<Messenger>,
    private val photoRepository: PhotoRepository,
    private val settingsStore: SettingsStore,
    private val keepAlive: PairingKeepAlive? = null,
) : ViewModel() {
    val source: Uri = post.source
    private val photo: Photo? = post.photo
    private val mutableState =
        MutableStateFlow(ComposeUiState(messengers = messengers.map { MessengerUiState(it.network) }))
    val state: StateFlow<ComposeUiState> = mutableState.asStateFlow()
    internal var preparedFile: File? = null
        private set(value) {
            if (field != value) field?.delete()
            field = value
        }
    private var pendingPhotoAction: PhotoAction? = null
    private var runCaption = ""
    private val loads = mutableMapOf<Network, Job>()
    internal var visitingSettings = false

    init {
        viewModelScope.launch {
            settingsStore.settings.collect { settings ->
                val first = state.value.isLoading
                mutableState.update { old ->
                    old.copy(
                        settings = settings,
                        isLoading = false,
                        caption = if (first) post.draft?.caption ?: settings.caption else old.caption,
                        pendingKeys = if (first) post.draft?.keys ?: preselectedKeys(settings) else old.pendingKeys,
                        targets = old.targets.map { it.copy(isDefault = it.target.key in settings.defaultKeys) },
                    )
                }
                if (first) messengers.forEach { retryGroups(it.network) }
            }
        }
    }

    /** Changes caption or selection; ignored once a run has started. */
    internal fun edit(transform: (ComposeUiState) -> ComposeUiState) {
        if (!state.value.isLocked) mutableState.update { transform(it).copy(prepareFailed = false) }
    }

    fun retryGroups(network: Network) {
        if (state.value.isLocked) return
        // Returning from Settings can invalidate a list that is still in flight.
        loads[network]?.cancel()
        mutableState.update { state ->
            state.withMessenger(network) {
                it.copy(isLoading = true, hasError = false, errorRes = null, isLinked = null)
            }
        }
        loads[network] = viewModelScope.launch { mutableState.loadMessenger(network, messengers) }
    }

    /** Starts the run; [withoutMissing] leaves out the recipients of networks that do not answer. */
    fun send(withoutMissing: Boolean = false) {
        val before = state.value
        val current = if (withoutMissing) before.withoutMissing() else before
        if (!canStartSending(current)) return
        // A network that is down today keeps its place in tomorrow's preselection.
        val remembered = if (withoutMissing) before.selectedKeys + before.pendingKeys else current.selectedKeys
        mutableState.value = current.copy(isSending = true, prepareFailed = false)
        viewModelScope.launch {
            runCaption = current.caption
            try {
                settingsStore.updateCaption(current.caption)
                settingsStore.updateSelectedKeys(remembered)
                preparedFile = photoRepository.prepareJpeg(source)
            } catch (exception: CancellationException) {
                throw exception
            } catch (_: Exception) {
                mutableState.update { it.copy(isSending = false, isStopping = false, prepareFailed = true) }
                return@launch
            }
            sendAll(current.selectedRows)
        }
    }

    /** Sends the failed posts of the finished run again to exactly the given recipients. */
    fun retry(keys: Set<String>) {
        val rows = state.value.selectedRows.filter { it.target.key in keys && it.retryable }
        if (rows.isEmpty() || state.value.isSending || preparedFile == null) return
        mutableState.update { state ->
            state.copy(
                isSending = true,
                targets =
                    state.targets.map {
                        if (it.target.key in keys && it.retryable) it.copy(status = TargetStatus.WAITING) else it
                    },
            )
        }
        viewModelScope.launch { sendAll(rows) }
    }

    /** Lets the post in progress finish; the remaining recipients are marked as not sent. */
    fun stopSending() {
        mutableState.update { it.copy(isStopping = it.isSending) }
    }

    internal fun sessionUpdated(
        key: String,
        message: String,
    ) {
        mutableState.update { state ->
            state.withTarget(key) { it.copy(instagramCheck = null, failureReason = message) }
        }
    }

    /** Ends the finished run: the photo gets its configured treatment when at least one post went out. */
    fun conclude() {
        val current = state.value
        if (current.isSending || current.isComplete) return
        preparedFile = null
        when {
            photo == null || current.targets.none { it.status == TargetStatus.SENT } -> complete(PhotoResult.KEPT)
            current.settings.afterSend == AfterSend.ASK -> mutableState.update { it.copy(showAfterSend = true) }
            else -> choosePhotoAction(current.settings.afterSend)
        }
    }

    fun choosePhotoAction(choice: AfterSend) {
        val action =
            when (choice) {
                AfterSend.DELETE -> PhotoAction.DELETE
                AfterSend.MOVE -> PhotoAction.MOVE
                AfterSend.KEEP, AfterSend.ASK -> null
            }
        if (action == null) {
            complete(PhotoResult.KEPT)
        } else {
            pendingPhotoAction = action
            mutableState.update { it.copy(showAfterSend = false, photoRequest = action) }
        }
    }

    /** Android's dialog is open; it must not open again after a rotation. */
    fun onPhotoRequestShown() {
        mutableState.update { it.copy(photoRequest = null) }
    }

    fun onPhotoActionResult(approved: Boolean) {
        val action = pendingPhotoAction ?: return
        pendingPhotoAction = null
        when {
            !approved || photo == null -> complete(PhotoResult.KEPT)
            action == PhotoAction.DELETE -> complete(PhotoResult.DELETED)
            else -> viewModelScope.launch { complete(photoRepository.moveTo(photo, state.value.settings.moveFolder)) }
        }
    }

    override fun onCleared() {
        preparedFile = null
    }

    private fun complete(photoResult: PhotoResult) {
        mutableState.update { state ->
            val sent = state.targets.count { it.status == TargetStatus.SENT }
            state.copy(
                showAfterSend = false,
                photoRequest = null,
                isComplete = true,
                result =
                    SendResult(
                        sent = sent,
                        failed = state.targets.count { it.selected && it.status == TargetStatus.FAILED },
                        photo = photoResult.takeIf { sent > 0 },
                    ),
            )
        }
    }

    private suspend fun sendAll(rows: List<TargetUiState>) {
        val file = preparedFile ?: return
        val attempt = keepAlive?.start()
        try {
            rows.forEach { row ->
                if (state.value.isStopping) {
                    mutableState.update { state ->
                        // A row that failed before keeps its reason.
                        state.withTarget(row.target.key) { row.copy(status = TargetStatus.FAILED, retryable = true) }
                    }
                } else {
                    sendTarget(row, file)
                }
            }
        } finally {
            attempt?.let { keepAlive.stop(it) }
        }
        mutableState.update { it.copy(isSending = false, isStopping = false) }
        if (state.value.selectedRows.none { it.status == TargetStatus.FAILED }) conclude()
    }

    private suspend fun sendTarget(
        row: TargetUiState,
        file: File,
    ) {
        val target = row.target
        mutableState.update { state -> state.withTarget(target.key) { it.copy(status = TargetStatus.SENDING) } }
        val outcome =
            try {
                messengers.first { it.network == target.network }.sendPhoto(target, file, runCaption)
            } catch (exception: CancellationException) {
                throw exception
            } catch (_: Exception) {
                SendOutcome.Failed("", uncertain = true)
            }
        val sent =
            row.copy(
                status = TargetStatus.SENT,
                failureReason = null,
                retryable = false,
                uncertain = false,
                instagramCheck = null,
            )
        mutableState.update { state ->
            state.withTarget(target.key) {
                when (outcome) {
                    SendOutcome.Sent -> {
                        sent
                    }

                    is SendOutcome.Failed -> {
                        row.copy(
                            status = TargetStatus.FAILED,
                            failureReason = outcome.reason.ifBlank { null },
                            retryable = true,
                            uncertain = outcome.uncertain,
                            instagramCheck = outcome.instagramCheck,
                        )
                    }
                }
            }
        }
    }
}

fun ComposeViewModel.setCaption(caption: String) = edit { it.copy(caption = caption) }

/** Ticks or unticks the given recipients. */
fun ComposeViewModel.setSelected(
    keys: Set<String>,
    selected: Boolean,
) = edit { state ->
    state.copy(targets = state.targets.map { if (it.target.key in keys) it.copy(selected = selected) else it })
}

private suspend fun MutableStateFlow<ComposeUiState>.loadMessenger(
    network: Network,
    messengers: List<Messenger>,
) {
    val errorRes =
        try {
            loadTargets(messengers.first { it.network == network })
            return
        } catch (exception: CancellationException) {
            throw exception
        } catch (failure: SignalException) {
            failure.kind.messageRes
        } catch (failure: SocialException) {
            failure.kind.messageRes
        } catch (_: Exception) {
            null
        }
    update { state ->
        state.withMessenger(network) { it.copy(isLoading = false, hasError = true, errorRes = errorRes) }
    }
}

/** Asks one service for its recipients and adds them to the state. */
private suspend fun MutableStateFlow<ComposeUiState>.loadTargets(messenger: Messenger) {
    val network = messenger.network
    if (!messenger.isLinked()) {
        update { state ->
            state
                .copy(targets = state.targets.filterNot { it.target.network == network })
                .withMessenger(network) { it.copy(isLinked = false, isLoading = false) }
        }
        return
    }
    update { state -> state.withMessenger(network) { it.copy(isLinked = true) } }
    val limit = messenger.captionLimit()
    val targets = messenger.listGroups()
    update { state ->
        // The recipients of a running post are fixed; a late network adds none.
        val base = if (state.isLocked) state.copy(pendingKeys = emptySet()) else state
        base
            .withLoadedTargets(network, targets)
            .withMessenger(network) { it.copy(isLoading = false, captionLimit = limit) }
    }
}

private suspend fun PhotoRepository.moveTo(
    photo: Photo,
    folder: String,
): PhotoResult =
    try {
        if (move(photo, folder)) PhotoResult.MOVED else PhotoResult.MOVE_FAILED
    } catch (exception: CancellationException) {
        throw exception
    } catch (_: Exception) {
        PhotoResult.MOVE_FAILED
    }
