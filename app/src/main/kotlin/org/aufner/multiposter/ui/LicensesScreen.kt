package org.aufner.multiposter.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.aufner.multiposter.R

private const val SOURCE_PAGE = "https://github.com/Adrixan/multiposter"

/** The bundled projects with their licence texts, written by scripts/licenses.py. One text is open at a time. */
@Composable
@OptIn(ExperimentalMaterial3Api::class)
internal fun LicensesScreen(onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val assets = LocalContext.current.assets
    val sections by produceState(emptyList<LicenseSection>()) {
        value =
            withContext(Dispatchers.IO) {
                licenseSections(assets.open("licenses.txt").bufferedReader().use { it.readText() })
            }
    }
    val links = LocalUriHandler.current
    var open by rememberSaveable { mutableIntStateOf(-1) }
    Scaffold(
        topBar = {
            TopAppBar(
                title = { Text(stringResource(R.string.licenses_title)) },
                navigationIcon = {
                    TextButton(onClick = onBack, modifier = Modifier.height(48.dp)) {
                        Text(stringResource(R.string.back_action))
                    }
                },
            )
        },
    ) { padding ->
        LazyColumn(Modifier.padding(padding), contentPadding = PaddingValues(16.dp)) {
            item {
                Text(stringResource(R.string.licenses_own))
                TextButton(onClick = { links.openUri(SOURCE_PAGE) }, contentPadding = PaddingValues(0.dp)) {
                    Text(stringResource(R.string.source_action))
                }
                Text(stringResource(R.string.licenses_help), Modifier.padding(bottom = 12.dp))
            }
            sections.forEachIndexed { index, section ->
                item {
                    Text(
                        section.title,
                        Modifier
                            .fillMaxWidth()
                            .clickable { open = if (open == index) -1 else index }
                            .heightIn(min = 48.dp)
                            .padding(vertical = 12.dp),
                    )
                }
                if (open == index) {
                    items(section.paragraphs) {
                        Text(
                            it,
                            Modifier.padding(bottom = 8.dp),
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                            style = MaterialTheme.typography.bodySmall,
                        )
                    }
                }
            }
        }
    }
}

internal class LicenseSection(
    val title: String,
    val paragraphs: List<String>,
)

/** Sections end with a form feed; the first line is the title. */
internal fun licenseSections(text: String): List<LicenseSection> =
    text.split('\u000C').map { section ->
        LicenseSection(
            section.substringBefore('\n'),
            section
                .substringAfter('\n', "")
                .split("\n\n")
                .map(String::trim)
                .filter(String::isNotEmpty),
        )
    }
