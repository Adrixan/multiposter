package org.aufner.multiposter.data

import kotlin.math.roundToInt

private const val DAY_MILLIS = 24 * 60 * 60 * 1000L
private const val MAX_RELATIVE_PATH_LENGTH = 200

internal fun targetSize(
    width: Int,
    height: Int,
    maxEdge: Int,
): Pair<Int, Int> {
    require(width > 0) { "width must be positive" }
    require(height > 0) { "height must be positive" }
    require(maxEdge > 0) { "maxEdge must be positive" }

    val scale = minOf(1.0, maxEdge.toDouble() / maxOf(width, height))
    return (width * scale).roundToInt().coerceAtLeast(1) to
        (height * scale).roundToInt().coerceAtLeast(1)
}

internal fun normaliseRelativePath(input: String): String? {
    val normalised = input.trimEnd('/') + "/"
    val validLength =
        input.isNotEmpty() && input.length <= MAX_RELATIVE_PATH_LENGTH &&
            normalised.length <= MAX_RELATIVE_PATH_LENGTH
    val validContent =
        input.none { Character.isISOControl(it) } &&
            (input.startsWith("Pictures/") || input.startsWith("DCIM/")) &&
            input.split('/').none { it == ".." }
    return normalised.takeIf { validLength && validContent && !input.startsWith('/') }
}

internal fun isStale(
    lastModifiedMillis: Long,
    nowMillis: Long,
): Boolean =
    lastModifiedMillis < nowMillis &&
        nowMillis > Long.MIN_VALUE + DAY_MILLIS &&
        lastModifiedMillis < nowMillis - DAY_MILLIS
