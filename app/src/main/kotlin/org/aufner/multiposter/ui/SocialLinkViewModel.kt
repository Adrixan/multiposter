package org.aufner.multiposter.ui

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import org.aufner.multiposter.domain.ChatTarget
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.SocialAccounts
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.messenger.SocialException
import java.net.URI
import java.net.URISyntaxException

/** After these failures the user can try again without a new sign-in. */
private val keepsSession =
    setOf(
        SocialError.NETWORK,
        SocialError.TIMEOUT,
        SocialError.RATE_LIMITED,
        SocialError.REJECTED,
        SocialError.STORE,
        SocialError.DESTINATION_CONFLICT,
    )

internal class SocialLinkViewModel(
    private val accounts: SocialAccounts,
) : ViewModel() {
    var busy by mutableStateOf(false)
        private set
    var error by mutableStateOf<SocialError?>(null)
        private set
    var done by mutableStateOf(false)
        private set
    var hooks by mutableStateOf<List<ChatTarget>>(emptyList())
        private set
    var sites by mutableStateOf<List<ChatTarget>>(emptyList())
        private set
    var address by mutableStateOf("")

    /** The page of the service that is open for the sign-in. */
    var page by mutableStateOf<String?>(null)
        private set

    /** What the signed-in account can post to, if there is more than one destination. */
    var choices by mutableStateOf<List<ChatTarget>>(emptyList())
        private set
    private var session = ""
    var secret by mutableStateOf("")
    var name by mutableStateOf("")
    private var operation: Job? = null
    private var run = 0

    fun signIn() =
        perform {
            accounts.bluesky.signIn(name, secret)
            done = true
        }

    fun begin(network: Network) {
        val login = signInPage(network)
        if (login != null && session.isEmpty()) {
            if (busy) return
            error = null
            page = login
            return
        }
        perform {
            if (login != null) {
                // Only the check failed the last time, so the finished sign-in is still good.
                connect(network)
            } else {
                val url =
                    if (network == Network.MASTODON) {
                        accounts.mastodon.beginSignIn(name)
                    } else {
                        accounts.wordpress.beginSignIn(address)
                    }
                if (!isAuthorizationUrl(url)) throw SocialException(SocialError.SERVER_UNSUPPORTED)
                page = url
            }
        }
    }

    fun closePage(problem: SocialError? = null) {
        page = null
        error = problem
    }

    /** Takes the session of a photo network, or the address with which Mastodon and WordPress return. */
    fun signedIn(
        network: Network,
        result: String,
    ) {
        if (page == null) return
        closePage()
        perform {
            when (network) {
                Network.MASTODON -> {
                    accounts.mastodon.finishSignIn(result)
                    done = true
                }

                Network.WORDPRESS -> {
                    accounts.wordpress.finishSignIn(address, result)
                    address = ""
                    sites = accounts.wordpress.targets()
                }

                else -> {
                    session = result
                    connect(network)
                }
            }
        }
    }

    fun choose(
        network: Network,
        ids: Collection<String>,
    ) = perform { connect(network, ids) }

    private suspend fun connect(
        network: Network,
        picked: Collection<String>? = null,
    ) {
        val account = accounts.photos.getValue(network)
        try {
            if (picked == null) choices = account.choices(session)
            val ids = picked ?: choices.map { it.id }.ifEmpty { listOf("") }
            if (picked == null && ids.size > 1) return
            for (id in ids) {
                account.link(session, id)
                sites = account.targets()
            }
            session = ""
            choices = emptyList()
        } catch (failure: SocialException) {
            if (failure.kind !in keepsSession) {
                session = ""
                choices = emptyList()
            }
            throw failure
        }
    }

    fun loadSites(
        network: Network = Network.WORDPRESS,
        removeId: String? = null,
    ) = perform {
        if (network == Network.WORDPRESS) {
            if (removeId != null) accounts.wordpress.remove(removeId)
            sites = accounts.wordpress.targets()
        } else {
            val account = accounts.photos.getValue(network)
            if (removeId != null) account.remove(removeId)
            sites = account.targets()
        }
    }

    fun linkSite() =
        perform {
            accounts.wordpress.link(address, name, secret)
            secret = ""
            name = ""
            address = ""
            sites = accounts.wordpress.targets()
        }

    fun load() = perform { hooks = accounts.discord.targets() }

    fun add() =
        perform {
            accounts.discord.add(secret, name)
            secret = ""
            name = ""
            hooks = accounts.discord.targets()
        }

    fun edit(
        id: String,
        newName: String?,
    ) = perform {
        if (newName == null) accounts.discord.remove(id) else accounts.discord.rename(id, newName)
        hooks = accounts.discord.targets()
    }

    private fun perform(action: suspend () -> Unit) {
        if (busy || done || page != null) return
        busy = true
        error = null
        val current = ++run
        operation =
            viewModelScope.launch {
                try {
                    action()
                    if (done) {
                        secret = ""
                        name = ""
                    }
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (failure: SocialException) {
                    error = failure.kind
                } catch (_: Exception) {
                    error = SocialError.UNKNOWN
                } finally {
                    // A run cancelled by leave() must not release a newer one.
                    if (run == current) busy = false
                }
            }
    }

    fun leave() {
        operation?.cancel()
        run++
        busy = false
        secret = ""
        name = ""
        session = ""
        choices = emptyList()
        page = null
        hooks = emptyList()
        sites = emptyList()
        address = ""
        error = null
        done = false
    }

    override fun onCleared() = leave()
}

internal fun isAuthorizationUrl(value: String): Boolean =
    try {
        val uri = URI(value)
        uri.scheme == "https" && !uri.host.isNullOrEmpty() && uri.rawUserInfo == null
    } catch (_: URISyntaxException) {
        false
    }
