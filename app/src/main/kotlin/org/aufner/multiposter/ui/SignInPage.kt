package org.aufner.multiposter.ui

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.view.ViewGroup.LayoutParams
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebSettings
import android.webkit.WebStorage
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.net.toUri
import kotlinx.coroutines.delay
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.SocialError

private const val POLL_MILLIS = 700L

/** Some services replace a cookie right after the sign-in, so the session must stay the same for a moment. */
private const val STABLE_POLLS = 2
private const val LOADED = 100

/** What the bar above the page shows. */
private class PageStatus {
    var host by mutableStateOf("")
    var progress by mutableIntStateOf(0)
    var failed by mutableStateOf(false)
}

/**
 * The service's own sign-in page. The user types the password there: this app neither reads nor stores it,
 * and only takes the finished sign-in. The bar always names the site that asks for the password.
 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SignInPage(
    network: Network,
    start: String,
    model: SocialLinkViewModel,
) {
    val status = remember { PageStatus().apply { host = start.toUri().host.orEmpty() } }
    var web by remember { mutableStateOf<WebView?>(null) }
    BackHandler { web?.takeIf { it.canGoBack() }?.goBack() ?: model.closePage() }
    LaunchedEffect(network) { model.awaitSession(network) }
    Scaffold(
        topBar = {
            TopAppBar(
                title = {
                    Column {
                        Text(networkLabel(network), maxLines = 1, overflow = TextOverflow.Ellipsis)
                        Text(
                            status.host,
                            maxLines = 1,
                            overflow = TextOverflow.StartEllipsis,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                },
                navigationIcon = {
                    TextButton(onClick = { model.closePage() }) { Text(stringResource(R.string.cancel_action)) }
                },
                actions = {
                    TextButton(onClick = { web?.reload() }) { Text(stringResource(R.string.reload_action)) }
                },
            )
        },
    ) { padding ->
        Column(
            Modifier
                .fillMaxSize()
                .padding(padding)
                .consumeWindowInsets(padding)
                .imePadding(),
        ) {
            if (status.progress < LOADED && !status.failed) {
                LinearProgressIndicator(progress = { status.progress / LOADED.toFloat() }, Modifier.fillMaxWidth())
            }
            if (status.failed) {
                Text(
                    stringResource(SocialError.NETWORK.messageRes),
                    color = MaterialTheme.colorScheme.error,
                    modifier = Modifier.padding(16.dp).semantics { liveRegion = LiveRegionMode.Polite },
                )
                Button(onClick = { web?.reload() }, Modifier.padding(horizontal = 16.dp)) {
                    Text(stringResource(R.string.retry_action))
                }
            }
            SignInView(network, start, model, status) { web = it }
        }
    }
}

@Composable
private fun SignInView(
    network: Network,
    start: String,
    model: SocialLinkViewModel,
    status: PageStatus,
    onCreated: (WebView) -> Unit,
) {
    AndroidView(
        modifier = Modifier.fillMaxSize(),
        factory = { context ->
            WebView(context).apply {
                // Without a fixed size WebView tells the page that its window is 0 high. Pages that fill the window
                // (X, Threads, Instagram) then stay blank, while pages that scroll still show.
                layoutParams = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.MATCH_PARENT)
                restrict()
                webViewClient = SignInClient(network, model, status)
                webChromeClient =
                    object : WebChromeClient() {
                        override fun onProgressChanged(
                            view: WebView,
                            newProgress: Int,
                        ) {
                            status.progress = newProgress
                        }
                    }
                forgetVisits { loadUrl(start) }
                onCreated(this)
            }
        },
        update = { it.visibility = if (status.failed) WebView.INVISIBLE else WebView.VISIBLE },
        onRelease = {
            it.forgetVisits()
            it.destroy()
        },
    )
}

// The sign-in pages do not work without scripts. No app object is exposed to them.
@SuppressLint("SetJavaScriptEnabled")
private fun WebView.restrict() =
    settings.run {
        javaScriptEnabled = true
        domStorageEnabled = true
        allowFileAccess = false
        allowContentAccess = false
        setGeolocationEnabled(false)
        mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
    }

/** Every sign-in starts and ends without traces of another account. */
private fun WebView.forgetVisits(then: () -> Unit = {}) {
    clearCache(true)
    WebStorage.getInstance().deleteAllData()
    CookieManager.getInstance().run {
        removeAllCookies { then() }
        flush()
    }
}

private suspend fun SocialLinkViewModel.awaitSession(network: Network) {
    val address = signInPage(network) ?: return
    var last: String? = null
    var unchanged = 0
    while (unchanged < STABLE_POLLS) {
        delay(POLL_MILLIS)
        val session = sessionFrom(network, CookieManager.getInstance().getCookie(address))
        unchanged = if (session != null && session == last) unchanged + 1 else 0
        last = session
    }
    last?.let { signedIn(network, it) }
}

private class SignInClient(
    private val network: Network,
    private val model: SocialLinkViewModel,
    private val status: PageStatus,
) : WebViewClient() {
    override fun shouldOverrideUrlLoading(
        view: WebView,
        request: WebResourceRequest,
    ): Boolean {
        val step = pageStep(network, request.url.toString(), request.isForMainFrame)
        if (step == PageStep.FINISH) model.signedIn(network, request.url.toString())
        return step != PageStep.OPEN
    }

    override fun onPageStarted(
        view: WebView,
        url: String,
        favicon: Bitmap?,
    ) {
        status.failed = false
        status.host = url.toUri().host.orEmpty()
    }

    override fun onReceivedError(
        view: WebView,
        request: WebResourceRequest,
        error: WebResourceError,
    ) {
        if (!request.isForMainFrame) return
        // A form that ends in a redirect to the app may arrive here instead of in shouldOverrideUrlLoading.
        if (shouldOverrideUrlLoading(view, request)) return
        status.failed = true
    }

    override fun onRenderProcessGone(
        view: WebView,
        detail: RenderProcessGoneDetail,
    ): Boolean {
        model.closePage(SocialError.UNKNOWN)
        return true
    }
}
