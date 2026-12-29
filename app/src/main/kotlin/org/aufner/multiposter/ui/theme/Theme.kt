package org.aufner.multiposter.ui.theme

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.graphics.Color

// Bioluminescent Night (~/.config/ai/BRANDING.md): dark only.
val VoidCharcoal = Color(0xFF121212)
val DeepSlate = Color(0xFF1E1E1E)
val StarlightGrey = Color(0xFFE0E0E0)
val DigitalFern = Color(0xFF4ADE80)
val CyberMint = Color(0xFFA7F3D0)
val SignalAmber = Color(0xFFF59E0B)

// Neutral steps and a dark green, so that no Material default colour shows through.
private val RaisedSlate = Color(0xFF262626)
private val HighSlate = Color(0xFF2E2E2E)
private val OutlineGrey = Color(0xFF8A8A8A)
private val DividerGrey = Color(0xFF444444)
private val DeepFern = Color(0xFF1B3D2A)
private val DeepAmber = Color(0xFF3D2A0A)

private val colors =
    darkColorScheme(
        primary = DigitalFern,
        onPrimary = VoidCharcoal,
        secondary = CyberMint,
        onSecondary = VoidCharcoal,
        error = SignalAmber,
        onError = VoidCharcoal,
        background = VoidCharcoal,
        onBackground = StarlightGrey,
        surface = DeepSlate,
        onSurface = StarlightGrey,
        surfaceVariant = DeepSlate,
        onSurfaceVariant = StarlightGrey,
        primaryContainer = DeepFern,
        onPrimaryContainer = CyberMint,
        inversePrimary = DeepFern,
        secondaryContainer = DeepFern,
        onSecondaryContainer = CyberMint,
        tertiary = CyberMint,
        onTertiary = VoidCharcoal,
        tertiaryContainer = DeepFern,
        onTertiaryContainer = CyberMint,
        errorContainer = DeepAmber,
        onErrorContainer = SignalAmber,
        surfaceTint = DeepSlate,
        inverseSurface = StarlightGrey,
        inverseOnSurface = VoidCharcoal,
        outline = OutlineGrey,
        outlineVariant = DividerGrey,
        surfaceDim = VoidCharcoal,
        surfaceBright = HighSlate,
        surfaceContainerLowest = VoidCharcoal,
        surfaceContainerLow = DeepSlate,
        surfaceContainer = DeepSlate,
        surfaceContainerHigh = RaisedSlate,
        surfaceContainerHighest = HighSlate,
    )

@Composable
fun MultiposterTheme(content: @Composable () -> Unit) {
    MaterialTheme(colorScheme = colors, content = content)
}
