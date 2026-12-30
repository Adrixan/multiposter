package org.aufner.multiposter.ui

import android.app.Activity
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Button
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.lifecycle.viewmodel.compose.viewModel
import kotlinx.coroutines.launch
import org.aufner.multiposter.MultiposterApp
import org.aufner.multiposter.R
import org.aufner.multiposter.messenger.KeepAliveState

@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SignalLinkScreen(back: () -> Unit) {
    val context = LocalContext.current
    val app = context.applicationContext as MultiposterApp
    val model =
        viewModel {
            SignalLinkViewModel(
                app.container.signalAccount,
                app.container.pairingKeepAlive,
                { SignalShare(app.cacheDir) },
            )
        }
    DisposableEffect(model) {
        model.enter()
        onDispose { if ((context as? Activity)?.isChangingConfigurations != true) model.leave() }
    }
    val state by model.state.collectAsState()
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.network_signal)) },
                navigationIcon = {
                    TextButton(onClick = back, modifier = Modifier.heightIn(min = 48.dp)) {
                        Text(stringResource(R.string.back_action))
                    }
                },
            )
        },
    ) { padding ->
        Column(
            modifier =
                Modifier
                    .padding(padding)
                    .verticalScroll(rememberScrollState())
                    .fillMaxWidth()
                    .padding(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            horizontalAlignment = Alignment.Start,
        ) {
            val status =
                when (val current = state) {
                    SignalLinkState.Starting -> R.string.signal_starting
                    is SignalLinkState.Waiting -> R.string.signal_waiting
                    SignalLinkState.Linked -> R.string.linked
                    SignalLinkState.Expired -> R.string.signal_expired
                    is SignalLinkState.Failed -> current.message
                }
            val colors = MaterialTheme.colorScheme
            val statusColor =
                when (state) {
                    SignalLinkState.Linked -> colors.primary
                    SignalLinkState.Expired, is SignalLinkState.Failed -> colors.error
                    SignalLinkState.Starting, is SignalLinkState.Waiting -> colors.onSurface
                }
            Text(
                stringResource(status),
                modifier = Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite },
                color = statusColor,
            )
            when (val current = state) {
                SignalLinkState.Starting -> {
                    LinearProgressIndicator(modifier = Modifier.fillMaxWidth())
                }

                is SignalLinkState.Waiting -> {
                    SignalWaiting(model, current)
                }

                SignalLinkState.Linked -> {
                    Button(onClick = back, modifier = Modifier.heightIn(min = 48.dp)) {
                        Text(stringResource(R.string.settings_action))
                    }
                }

                SignalLinkState.Expired, is SignalLinkState.Failed -> {
                    Button(onClick = model::newCode, modifier = Modifier.heightIn(min = 48.dp)) {
                        Text(stringResource(R.string.signal_new))
                    }
                }
            }
        }
    }
}

@Composable
private fun SignalWaiting(
    model: SignalLinkViewModel,
    waiting: SignalLinkState.Waiting,
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var sharing by remember(waiting) { mutableStateOf(false) }
    var failed by remember(waiting) { mutableStateOf(false) }
    val background by model.background.collectAsState()
    Column(
        modifier = Modifier.fillMaxWidth(),
        verticalArrangement = Arrangement.spacedBy(16.dp),
        horizontalAlignment = Alignment.Start,
    ) {
        Surface(
            color = Color.White,
            shape = RoundedCornerShape(12.dp),
            modifier =
                Modifier
                    .align(Alignment.CenterHorizontally)
                    .widthIn(max = 360.dp)
                    .fillMaxWidth()
                    .aspectRatio(1f),
        ) {
            Image(
                bitmap = remember(waiting) { waiting.code.bitmap().asImageBitmap() },
                contentDescription = stringResource(R.string.signal_code_description),
                modifier = Modifier.fillMaxSize(),
                filterQuality = FilterQuality.None,
            )
        }
        Text(
            stringResource(R.string.signal_warning),
            modifier = Modifier.fillMaxWidth(),
            color = MaterialTheme.colorScheme.error,
        )
        Button(
            enabled = !sharing,
            modifier = Modifier.heightIn(min = 48.dp),
            onClick = {
                sharing = true
                scope.launch {
                    val file = model.share(waiting)
                    failed = file == null || !context.shareFile(file, "image/png")
                    sharing = false
                }
            },
        ) {
            Text(stringResource(R.string.signal_share))
        }
        if (failed) {
            Text(stringResource(R.string.signal_share_failed), color = MaterialTheme.colorScheme.error)
        }
        if (background != KeepAliveState.RUNNING && background != KeepAliveState.REQUESTED) {
            Text(stringResource(R.string.signal_background), color = MaterialTheme.colorScheme.error)
        }
        Text(stringResource(R.string.signal_steps), modifier = Modifier.fillMaxWidth())
        TextButton(onClick = model::newCode, modifier = Modifier.heightIn(min = 48.dp)) {
            Text(stringResource(R.string.signal_new))
        }
    }
}
