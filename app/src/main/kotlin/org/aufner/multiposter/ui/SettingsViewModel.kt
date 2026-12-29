package org.aufner.multiposter.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import org.aufner.multiposter.AppContainer
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.AfterSend
import org.aufner.multiposter.domain.Messenger
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.domain.photoNetworks
import org.aufner.multiposter.messenger.SignalError
import org.aufner.multiposter.messenger.SignalException
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.messenger.SocialException
import org.aufner.multiposter.messenger.WhatsAppUnlinkResult
import org.aufner.multiposter.settings.Settings
import org.aufner.multiposter.settings.SettingsStore

data class SettingsUiState(
    val settings: Settings = Settings(),
    val linkStates: Map<Network, Boolean?> = emptyMap(),
    val errors: Map<Network, Int> = emptyMap(),
    val unlinking: Set<Network> = emptySet(),
    val localOnlyNetworks: Set<Network> = emptySet(),
    val unlinkFailed: Map<Network, Int> = emptyMap(),
    val damaged: Set<Network> = emptySet(),
)

class SettingsViewModel(
    private val settingsStore: SettingsStore,
    private val messengers: List<Messenger>,
    private val resetAccount: suspend (Network) -> Unit,
    private val unlinkAccount: suspend (Network) -> Boolean,
) : ViewModel() {
    private val mutableState =
        MutableStateFlow(
            SettingsUiState(linkStates = messengers.associate { it.network to null }),
        )
    val state: StateFlow<SettingsUiState> = mutableState.asStateFlow()

    /** Kept here so that the list stays open when the user comes back from linking one of its accounts. */
    var showMore by mutableStateOf(false)

    init {
        viewModelScope.launch {
            settingsStore.settings.collect { mutableState.value = mutableState.value.copy(settings = it) }
        }
    }

    private val checks = mutableMapOf<Network, kotlinx.coroutines.Job>()

    fun refreshLinkStates() {
        messengers.forEach { messenger ->
            val network = messenger.network
            if (network in state.value.unlinking) return@forEach
            checks[network]?.cancel()
            mutableState.value =
                state.value.copy(
                    linkStates = state.value.linkStates + (network to null),
                    errors = state.value.errors - network,
                    damaged = state.value.damaged - network,
                )
            checks[network] =
                viewModelScope.launch {
                    try {
                        val linked = messenger.isLinked()
                        val localOnly = state.value.localOnlyNetworks
                        mutableState.value =
                            state.value.copy(
                                linkStates = state.value.linkStates + (network to linked),
                                localOnlyNetworks = if (linked) localOnly - network else localOnly,
                            )
                    } catch (cancelled: CancellationException) {
                        throw cancelled
                    } catch (failure: SignalException) {
                        linkError(network, failure.kind.messageRes, failure.kind == SignalError.STORE)
                    } catch (failure: SocialException) {
                        linkError(network, failure.kind.messageRes, failure.kind == SocialError.STORE)
                    } catch (_: Exception) {
                        linkError(network, R.string.status_unavailable)
                    }
                }
        }
    }

    private fun linkError(
        network: Network,
        message: Int,
        damaged: Boolean = false,
    ) {
        mutableState.value =
            state.value.copy(
                errors = state.value.errors + (network to message),
                damaged = if (damaged) state.value.damaged + network else state.value.damaged,
            )
    }

    fun unlink(network: Network) {
        if (network == Network.DISCORD || network == Network.WORDPRESS || network in photoNetworks) return
        disconnect(network) { unlinkAccount(network) }
    }

    /** Deletes a damaged local store, which cannot sign out by itself. */
    fun reset(network: Network) {
        if (network !in state.value.damaged) return
        disconnect(network) {
            resetAccount(network)
            true
        }
    }

    private fun disconnect(
        network: Network,
        action: suspend () -> Boolean,
    ) {
        if (network in state.value.unlinking) return
        checks[network]?.cancel()
        mutableState.value =
            state.value.copy(
                unlinking = state.value.unlinking + network,
                localOnlyNetworks = state.value.localOnlyNetworks - network,
                unlinkFailed = state.value.unlinkFailed - network,
            )
        viewModelScope.launch {
            try {
                val localOnly = action()
                mutableState.value =
                    mutableState.value.copy(
                        linkStates = mutableState.value.linkStates + (network to false),
                        unlinking = mutableState.value.unlinking - network,
                        errors = mutableState.value.errors - network,
                        damaged = mutableState.value.damaged - network,
                        localOnlyNetworks =
                            if (localOnly) {
                                mutableState.value.localOnlyNetworks + network
                            } else {
                                mutableState.value.localOnlyNetworks - network
                            },
                    )
            } catch (exception: CancellationException) {
                throw exception
            } catch (failure: SignalException) {
                unlinkError(network, failure.kind.messageRes, failure.kind == SignalError.STORE)
            } catch (failure: SocialException) {
                unlinkError(network, failure.kind.messageRes, failure.kind == SocialError.STORE)
            } catch (_: Exception) {
                unlinkError(network, R.string.unlink_failed)
            }
        }
    }

    private fun unlinkError(
        network: Network,
        message: Int,
        damaged: Boolean = false,
    ) {
        mutableState.value =
            state.value.copy(
                unlinking = state.value.unlinking - network,
                damaged = if (damaged) state.value.damaged + network else state.value.damaged,
                unlinkFailed = state.value.unlinkFailed + (network to message),
            )
    }

    fun updateCaption(caption: String) {
        viewModelScope.launch { settingsStore.updateCaption(caption) }
    }

    fun updateAfterSend(afterSend: AfterSend) {
        viewModelScope.launch { settingsStore.updateAfterSend(afterSend) }
    }

    fun updateMoveFolder(folder: String) {
        viewModelScope.launch { settingsStore.updateMoveFolder(folder) }
    }
}

internal suspend fun AppContainer.unlinkAccount(network: Network): Boolean =
    when (network) {
        Network.TELEGRAM -> {
            telegramAccount.unlink()
            false
        }

        Network.WHATSAPP -> {
            whatsappAccount.unlink() == WhatsAppUnlinkResult.LOCAL_ONLY
        }

        Network.SIGNAL -> {
            signalAccount.unlink()
        }

        Network.BLUESKY -> {
            social.bluesky.unlink()
        }

        Network.MASTODON -> {
            social.mastodon.unlink()
        }

        else -> {
            error("Remove individual destinations")
        }
    }

internal suspend fun AppContainer.resetAccount(network: Network) =
    when (network) {
        Network.SIGNAL -> signalAccount.reset()
        Network.BLUESKY -> social.bluesky.reset()
        Network.MASTODON -> social.mastodon.reset()
        Network.DISCORD -> social.discord.reset()
        Network.WORDPRESS -> social.wordpress.reset()
        Network.TELEGRAM, Network.WHATSAPP -> error("No separate reset")
        else -> social.photos.getValue(network).reset()
    }
