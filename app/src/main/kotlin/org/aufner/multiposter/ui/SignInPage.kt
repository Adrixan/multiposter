package org.aufner.multiposter.ui

import android.annotation.SuppressLint
import android.graphics.Bitmap
import android.view.ViewGroup.LayoutParams
import android.webkit.CookieManager
import android.webkit.RenderProcessGoneDetail
import android.webkit.WebChromeClient
import android.webkit.WebResourceError
import android.webkit.WebResourceRequest
import android.webkit.WebResourceResponse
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
    var problem by mutableStateOf<PageProblem?>(null)
    var limited by mutableStateOf(false)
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
    LaunchedEffect(network) { model.awaitSession(network) { web?.url } }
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
            if (status.progress < LOADED && status.problem == null) {
                LinearProgressIndicator(progress = { status.progress / LOADED.toFloat() }, Modifier.fillMaxWidth())
            }
            val problem = status.problem
            if (problem != null) {
                PageNote(stringResource(problem.messageRes, networkLabel(network)))
                Button(onClick = { web?.reload() }, Modifier.padding(horizontal = 16.dp)) {
                    Text(stringResource(R.string.retry_action))
                }
            } else if (status.limited) {
                PageNote(stringResource(R.string.page_limited_hint, networkLabel(network)))
            }
            SignInView(network, start, model, status) { web = it }
        }
    }
}

@Composable
private fun PageNote(text: String) =
    Text(
        text,
        color = MaterialTheme.colorScheme.error,
        modifier = Modifier.padding(16.dp).semantics { liveRegion = LiveRegionMode.Polite },
    )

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
                forgetAccount(network) { loadUrl(start) }
                onCreated(this)
            }
        },
        update = { it.visibility = if (status.problem != null) WebView.INVISIBLE else WebView.VISIBLE },
        onRelease = {
            it.forgetAccount(network, refused = status.problem != null)
            it.destroy()
        },
    )
}

// The sign-in pages do not work without scripts. No app object is exposed to them.
@SuppressLint("SetJavaScriptEnabled")
internal fun WebView.restrict() =
    settings.run {
        javaScriptEnabled = true
        domStorageEnabled = true
        allowFileAccess = false
        allowContentAccess = false
        setGeolocationEnabled(false)
        mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
    }

/** Every sign-in starts and ends without traces of another account, and starts afresh after a refused page. */
internal fun WebView.forgetAccount(
    network: Network,
    refused: Boolean = false,
    then: () -> Unit = {},
) {
    if (!refused && keepsVisit(network) { CookieManager.getInstance().getCookie(it) }) return then()
    clearCache(true)
    WebStorage.getInstance().deleteAllData()
    CookieManager.getInstance().run {
        removeAllCookies { then() }
        flush()
    }
}

private suspend fun SocialLinkViewModel.awaitSession(
    network: Network,
    currentPage: () -> String?,
) {
    if (signInPage(network) == null) return
    var last: String? = null
    var unchanged = 0
    while (unchanged < STABLE_POLLS) {
        delay(POLL_MILLIS)
        val session = finishedSession(network, currentPage()) { CookieManager.getInstance().getCookie(it) }
        unchanged = if (session != null && session == last) unchanged + 1 else 0
        last = session
    }
    last?.let { signedIn(network, it) }
}

private const val PAGE_KIND = "location.protocol"
private const val ERROR_PAGE = "\"chrome-error:\""

private class SignInClient(
    private val network: Network,
    private val model: SocialLinkViewModel,
    private val status: PageStatus,
) : WebViewClient() {
    private var refusal: PageProblem? = null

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
        status.problem = null
        status.limited = false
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
        status.problem = PageProblem.OFFLINE
    }

    override fun onReceivedHttpError(
        view: WebView,
        request: WebResourceRequest,
        errorResponse: WebResourceResponse,
    ) {
        if (request.isForMainFrame) {
            refusal = httpProblem(errorResponse.statusCode)
        } else if (limitsPage(network, request.url.host, errorResponse.statusCode)) {
            status.limited = true
        }
    }

    // A refusal can come with a page of the service that explains it. Without one the browser shows its own error page.
    override fun onPageFinished(
        view: WebView,
        url: String,
    ) {
        val problem = refusal ?: return
        refusal = null
        view.evaluateJavascript(PAGE_KIND) { if (it == ERROR_PAGE) status.problem = problem }
    }

    override fun onRenderProcessGone(
        view: WebView,
        detail: RenderProcessGoneDetail,
    ): Boolean {
        model.closePage(SocialError.UNKNOWN)
        return true
    }
}
