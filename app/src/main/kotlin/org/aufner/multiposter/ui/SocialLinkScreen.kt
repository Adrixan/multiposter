package org.aufner.multiposter.ui

import android.app.Activity
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.text.InputType
import android.text.TextWatcher
import android.view.View
import android.view.accessibility.AccessibilityNodeInfo
import android.view.inputmethod.EditorInfo
import android.webkit.WebView
import android.widget.EditText
import androidx.annotation.StringRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.net.toUri
import androidx.core.widget.doAfterTextChanged
import androidx.lifecycle.viewmodel.compose.viewModel
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.domain.Network
import org.aufner.multiposter.messenger.SocialError

private const val BLUESKY_PASSWORDS = "https://bsky.app/settings/app-passwords"

@Composable
@OptIn(ExperimentalMaterial3Api::class)
fun SocialLinkScreen(
    network: Network,
    back: () -> Unit,
) {
    val context = LocalContext.current
    val app = context.applicationContext as MultiposterApp
    val model = viewModel(key = network.name) { SocialLinkViewModel(app.container.social) }
    DisposableEffect(model) {
        onDispose {
            // A rotation keeps the inputs and the running request.
            if ((context as? Activity)?.isChangingConfigurations != true) model.leave()
        }
    }
    LaunchedEffect(model) {
        if (network == Network.DISCORD && model.hooks.isEmpty() && model.error == null) model.load()
    }
    LaunchedEffect(model.done) { if (model.done) back() }
    val page = model.page
    if (page != null) {
        if (WebView.getCurrentWebViewPackage() == null) {
            LaunchedEffect(model) { model.closePage(SocialError.NO_BROWSER) }
        } else {
            SignInPage(network, page, model)
        }
        return
    }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(networkLabel(network)) },
                navigationIcon = {
                    TextButton(onClick = back) { Text(stringResource(R.string.back_action)) }
                },
            )
        },
    ) { padding ->
        Column(
            modifier =
                Modifier
                    .padding(padding)
                    .imePadding()
                    .verticalScroll(rememberScrollState())
                    .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            when (network) {
                Network.BLUESKY -> BlueskyForm(model)
                Network.MASTODON -> MastodonForm(model)
                Network.DISCORD -> DiscordForm(model)
                Network.WORDPRESS -> WordPressForm(model)
                Network.TELEGRAM, Network.WHATSAPP, Network.SIGNAL -> error("Unexpected link screen")
                else -> PhotoForm(network, model)
            }
        }
    }
}

private fun Context.openBrowser(url: String): Boolean =
    try {
        startActivity(Intent(Intent.ACTION_VIEW, url.toUri()).addCategory(Intent.CATEGORY_BROWSABLE))
        true
    } catch (_: ActivityNotFoundException) {
        false
    } catch (_: SecurityException) {
        false
    }

@Composable
internal fun LinkFeedback(
    model: SocialLinkViewModel,
    vararg wording: Pair<SocialError, Int>,
) {
    if (model.busy) LinearProgressIndicator(Modifier.fillMaxWidth())
    model.error?.let {
        Text(
            stringResource(wording.toMap()[it] ?: it.messageRes),
            color = MaterialTheme.colorScheme.error,
            modifier = Modifier.semantics { liveRegion = LiveRegionMode.Polite },
        )
    }
}

@Composable
private fun BlueskyForm(model: SocialLinkViewModel) {
    val context = LocalContext.current
    Text(stringResource(R.string.bluesky_hint))
    TextButton(
        onClick = { if (!context.openBrowser(BLUESKY_PASSWORDS)) model.closePage(SocialError.NO_BROWSER) },
    ) {
        Text(stringResource(R.string.bluesky_open))
    }
    NameField(model, R.string.bluesky_handle)
    SecretField(model, R.string.bluesky_password)
    LinkFeedback(model)
    Button(onClick = model::signIn, enabled = !model.busy && model.name.isNotBlank() && model.secret.isNotBlank()) {
        Text(stringResource(R.string.link_action))
    }
}

@Composable
private fun MastodonForm(model: SocialLinkViewModel) {
    Text(stringResource(R.string.mastodon_hint))
    NameField(model, R.string.mastodon_server)
    LinkFeedback(model)
    Button(onClick = { model.begin(Network.MASTODON) }, enabled = !model.busy && model.name.isNotBlank()) {
        Text(stringResource(R.string.sign_in_action))
    }
}

@Composable
internal fun NameField(
    model: SocialLinkViewModel,
    @StringRes label: Int,
) {
    OutlinedTextField(
        value = model.name,
        onValueChange = { model.name = it },
        singleLine = true,
        enabled = !model.busy,
        label = { Text(stringResource(label)) },
        modifier = Modifier.fillMaxWidth(),
    )
}

private class LabelDelegate(
    private val label: String,
) : View.AccessibilityDelegate() {
    override fun onInitializeAccessibilityNodeInfo(
        host: View,
        info: AccessibilityNodeInfo,
    ) {
        super.onInitializeAccessibilityNodeInfo(host, info)
        info.hintText = label
    }
}

/** Android's editor flags exclude this field from autofill, keyboard learning and view state. */
@Composable
internal fun SecretField(
    model: SocialLinkViewModel,
    @StringRes label: Int,
) {
    val color = MaterialTheme.colorScheme.onSurface.toArgb()
    val labelText = stringResource(label)
    // The visible label stays while typing; TalkBack reads it from the field itself.
    Text(labelText, Modifier.clearAndSetSemantics { }, style = MaterialTheme.typography.labelLarge)
    AndroidView(
        modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp),
        factory = { context ->
            EditText(context).apply {
                setSingleLine()
                inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD or
                    InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
                imeOptions = EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING or EditorInfo.IME_ACTION_DONE
                importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
                importantForContentCapture = View.IMPORTANT_FOR_CONTENT_CAPTURE_NO_EXCLUDE_DESCENDANTS
                isSaveEnabled = false
                isSaveFromParentEnabled = false
                tag = doAfterTextChanged { model.secret = it.toString() }
            }
        },
        update = {
            it.setTextColor(color)
            it.isEnabled = !model.busy
            it.accessibilityDelegate = LabelDelegate(labelText)
            if (model.secret != it.text.toString()) {
                it.setText(model.secret)
                it.setSelection(it.length())
            }
        },
        onRelease = {
            // Wipe the view only: after a rotation the model still needs the input.
            it.removeTextChangedListener(it.tag as TextWatcher)
            it.text.clear()
        },
    )
}
