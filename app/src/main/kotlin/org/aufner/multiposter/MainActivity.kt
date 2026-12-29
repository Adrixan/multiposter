package org.aufner.multiposter

import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.view.WindowManager
import androidx.activity.SystemBarStyle
import androidx.activity.compose.BackHandler
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.viewModels
import androidx.compose.material3.SnackbarHostState
import androidx.lifecycle.lifecycleScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.ui.ComposeScreen
import org.aufner.multiposter.ui.GalleryScreen
import org.aufner.multiposter.ui.NavigationViewModel
import org.aufner.multiposter.ui.Screen
import org.aufner.multiposter.ui.SendResult
import org.aufner.multiposter.ui.SettingsScreen
import org.aufner.multiposter.ui.SignalLinkScreen
import org.aufner.multiposter.ui.SocialLinkScreen
import org.aufner.multiposter.ui.TelegramLinkScreen
import org.aufner.multiposter.ui.WhatsAppLinkScreen
import org.aufner.multiposter.ui.resultMessage
import org.aufner.multiposter.ui.theme.MultiposterTheme

/** Single activity: launcher and the ACTION_SEND share target for images. */
class MainActivity : androidx.activity.ComponentActivity() {
    private val nav: NavigationViewModel by viewModels()
    private val snackbarHostState = SnackbarHostState()
    private var opening: Job? = null

    override fun onSaveInstanceState(outState: Bundle) {
        val link = (nav.screen as? Screen.Link)?.network
        if (link in restorableLinks) outState.putString("link", link?.name)
        super.onSaveInstanceState(outState)
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        // The app is always dark, so the system bars need light icons in every system theme.
        val darkBars = SystemBarStyle.dark(Color.TRANSPARENT)
        enableEdgeToEdge(statusBarStyle = darkBars, navigationBarStyle = darkBars)
        setContent { MultiposterTheme { AppNavigation() } }
        val name = savedInstanceState?.getString("link")
        val link = restorableLinks.firstOrNull { it.name == name }
        when {
            nav.started -> Unit
            link != null -> nav.screen = Screen.Link(link)
            savedInstanceState == null -> handleShareIntent(intent)
        }
        nav.started = true
    }

    @androidx.compose.runtime.Composable
    private fun AppNavigation() {
        val screen = nav.screen
        val isLinking = screen is Screen.Link
        androidx.compose.runtime.DisposableEffect(isLinking) {
            if (isLinking) {
                window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            } else {
                window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            }
            onDispose { window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE) }
        }
        // The compose screen decides itself what Back means during a run.
        BackHandler(screen is Screen.Link || screen is Screen.Settings) {
            nav.screen = if (screen is Screen.Link) Screen.Settings else nav.returnTo
        }
        ScreenContent(screen)
    }

    @androidx.compose.runtime.Composable
    private fun ScreenContent(current: Screen) {
        when (current) {
            Screen.Gallery -> {
                GalleryScreen(
                    onPhotoSelected = ::openPhoto,
                    onSettings = { nav.openSettings(from = current) },
                    snackbarHostState = snackbarHostState,
                )
            }

            Screen.Settings -> {
                SettingsScreen(
                    onBack = { nav.screen = nav.returnTo },
                    onLink = { nav.screen = Screen.Link(it) },
                )
            }

            is Screen.Link -> {
                val back = { nav.screen = Screen.Settings }
                when (current.network) {
                    Network.TELEGRAM -> {
                        TelegramLinkScreen(back, back)
                    }

                    Network.SIGNAL -> {
                        SignalLinkScreen(back)
                    }

                    Network.WHATSAPP -> {
                        WhatsAppLinkScreen(back, back)
                    }

                    else -> {
                        SocialLinkScreen(current.network, back)
                    }
                }
            }

            is Screen.Compose -> {
                ComposeScreen(
                    uri = current.uri,
                    photo = current.photo,
                    sessionId = current.sessionId,
                    draft = nav.draft,
                    onSettings = { nav.openSettings(from = current) },
                    onChange = { isRunning, draft ->
                        nav.isRunning = isRunning
                        nav.draft = draft
                    },
                    onFinished = ::finishPost,
                )
            }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        handleShareIntent(intent)
    }

    private fun openPhoto(uri: Uri) {
        if (nav.isRunning) {
            nav.waitingPhoto = uri
            return
        }
        opening?.cancel()
        opening =
            lifecycleScope.launch {
                val photo = (application as MultiposterApp).container.photoRepository.resolveShared(uri)
                nav.openPhoto(uri, photo)
            }
    }

    private fun finishPost(result: SendResult?) {
        nav.isRunning = false
        nav.screen = Screen.Gallery
        val waiting = nav.waitingPhoto
        nav.waitingPhoto = null
        if (waiting != null) openPhoto(waiting)
        if (result != null) {
            lifecycleScope.launch { snackbarHostState.showSnackbar(resources.resultMessage(result)) }
        }
    }

    private fun handleShareIntent(intent: Intent?) {
        if (intent?.action != Intent.ACTION_SEND) return
        val uri =
            if (android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU) {
                intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
            } else {
                @Suppress("DEPRECATION")
                intent.getParcelableExtra(Intent.EXTRA_STREAM)
            } ?: return
        if (uri.authority != "$packageName.signalcode") openPhoto(uri)
    }

    private companion object {
        /** Their screens keep a running sign-in through a rotation. */
        val restorableLinks =
            Network.entries - setOf(Network.TELEGRAM, Network.WHATSAPP)
    }
}
