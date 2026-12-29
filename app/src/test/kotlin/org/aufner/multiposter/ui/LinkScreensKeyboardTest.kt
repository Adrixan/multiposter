package org.aufner.multiposter.ui

import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import org.junit.Assert.assertEquals
import org.junit.Test

class LinkScreensKeyboardTest {
    @Test
    fun myOrgCodeUsesAsciiTextKeyboardWithoutAutocorrectOrAutocapitalization() {
        assertEquals(KeyboardType.Ascii, myOrgCodeKeyboardOptions.keyboardType)
        assertEquals(false, myOrgCodeKeyboardOptions.autoCorrectEnabled)
        assertEquals(KeyboardCapitalization.None, myOrgCodeKeyboardOptions.capitalization)
    }

    @Test
    fun loginCodeKeepsNumberPasswordKeyboard() {
        assertEquals(KeyboardType.NumberPassword, loginCodeKeyboardOptions.keyboardType)
    }
}
