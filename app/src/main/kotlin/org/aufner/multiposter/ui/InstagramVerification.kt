package org.aufner.multiposter.ui

import android.graphics.Bitmap
import android.view.ViewGroup.LayoutParams
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebResourceRequest
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.ui.window.SecureFlagPolicy
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.PhotoAccount
import org.aufner.multiposter.messenger.SocialError
import org.aufner.multiposter.messenger.SocialException
import kotlin.coroutines.resume

/** Only a user action can commit a refreshed session. The original cookies may already look signed in. */
@Composable
internal fun InstagramVerification(
    row: TargetUiState,
    account: PhotoAccount,
    onClose: (Boolean) -> Unit,
) {
    val page = row.instagramCheck?.page ?: return
    val scope = rememberCoroutineScope()
    var web by remember { mutableStateOf<WebView?>(null) }
    var host by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var problem by remember { mutableStateOf<Int?>(null) }
    val id = row.target.id
    LaunchedEffect(web) {
        val view = web ?: return@LaunchedEffect
        try {
            val cookies = account.instagramCookies(id)
            view.prepareCheck(page, cookies)
        } catch (failure: SocialException) {
            problem = failure.kind.messageRes
        }
    }
    Dialog(
        onDismissRequest = { if (!busy) onClose(false) },
        properties = DialogProperties(usePlatformDefaultWidth = false, securePolicy = SecureFlagPolicy.SecureOn),
    ) {
        Surface(modifier = Modifier.fillMaxSize()) {
            Column(Modifier.imePadding()) {
                FlowRow {
                    TextButton(onClick = { onClose(false) }, enabled = !busy) {
                        Text(stringResource(R.string.cancel_action))
                    }
                    TextButton(enabled = !busy && host.isNotEmpty(), onClick = {
                        val view = web ?: return@TextButton
                        busy = true
                        scope.launch {
                            problem = refreshFromPage(account, id, view)
                            busy = false
                            if (problem == null) onClose(true)
                        }
                    }) {
                        Text(stringResource(R.string.instagram_confirm))
                    }
                }
                Text(
                    row.target.title,
                    Modifier.padding(horizontal = 16.dp),
                    style = MaterialTheme.typography.titleSmall,
                )
                if (host.isNotEmpty()) {
                    Text(host, Modifier.padding(horizontal = 16.dp), style = MaterialTheme.typography.bodySmall)
                }
                val colors = MaterialTheme.colorScheme
                Text(
                    stringResource(problem ?: R.string.instagram_prompt),
                    Modifier
                        .padding(
                            horizontal = 16.dp,
                            vertical = 8.dp,
                        ).semantics { liveRegion = LiveRegionMode.Polite },
                    color = if (problem == null) colors.onSurface else colors.error,
                    style = MaterialTheme.typography.bodyMedium,
                )
                if (busy) LinearProgressIndicator()
                AndroidView(
                    modifier = Modifier.fillMaxSize(),
                    factory = { context ->
                        WebView(context).apply {
                            layoutParams = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
                            isSaveEnabled = false
                            restrict()
                            settings.cacheMode = android.webkit.WebSettings.LOAD_NO_CACHE
                            webViewClient = VerificationClient({ host = it }) { onClose(false) }
                            web = this
                        }
                    },
                    onRelease = {
                        it.stopLoading()
                        it.forgetAccount(Network.INSTAGRAM, refused = true)
                        it.destroy()
                    },
                )
            }
        }
    }
}

private suspend fun refreshFromPage(
    account: PhotoAccount,
    id: String,
    view: WebView,
): Int? {
    val session =
        finishedSession(Network.INSTAGRAM, view.url) { CookieManager.getInstance().getCookie(it) }
            ?: return R.string.instagram_prompt
    return try {
        account.refreshInstagram(id, session)
        null
    } catch (failure: SocialException) {
        when (failure.kind) {
            SocialError.BAD_LOGIN -> R.string.instagram_wrong
            SocialError.CHALLENGE -> R.string.instagram_challenge
            else -> failure.kind.messageRes
        }
    }
}

private suspend fun WebView.prepareCheck(
    page: String,
    cookies: String,
) {
    if (!instagramPage(page)) throw SocialException(SocialError.BAD_INPUT)
    suspendCancellableCoroutine { continuation ->
        forgetAccount(Network.INSTAGRAM, refused = true) { continuation.resume(Unit) }
    }
    val manager = CookieManager.getInstance()
    for (pair in cookies.split("; ")) {
        val accepted =
            suspendCancellableCoroutine { continuation ->
                manager.setCookie(INSTAGRAM_WEB, verificationCookie(pair)) { continuation.resume(it) }
            }
        if (!accepted) throw SocialException(SocialError.BAD_LOGIN)
    }
    manager.flush()
    loadUrl(page)
}

private class VerificationClient(
    private val onHost: (String) -> Unit,
    private val close: () -> Unit,
) : WebViewClient() {
    override fun onPageStarted(
        view: WebView,
        url: String,
        favicon: Bitmap?,
    ) {
        if (instagramPage(url)) {
            onHost(url.substringAfter("https://").substringBefore('/'))
        } else {
            view.stopLoading()
            close()
        }
    }

    override fun shouldOverrideUrlLoading(
        view: WebView,
        request: WebResourceRequest,
    ): Boolean = request.isForMainFrame && !instagramPage(request.url.toString())

    override fun onRenderProcessGone(
        view: WebView,
        detail: RenderProcessGoneDetail,
    ): Boolean {
        close()
        return true
    }
}
