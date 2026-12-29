package org.aufner.multiposter.ui

import org.aufner.multiposter.domain.Network

/** The page on which a service asks for user name and password, and the cookies that prove a finished sign-in. */
private class WebSignIn(
    val page: String,
    val cookies: Set<String>,
    val marker: String? = null,
)

private val webSignIns =
    mapOf(
        Network.X to WebSignIn("https://x.com/i/flow/login", setOf("auth_token", "ct0")),
        Network.THREADS to WebSignIn("https://www.threads.com/login", setOf("sessionid", "csrftoken")),
        Network.INSTAGRAM to WebSignIn("https://www.instagram.com/accounts/login/", setOf("sessionid", "csrftoken")),
        // Pinterest gives visitors a session cookie too. Only _auth tells the two apart.
        Network.PINTEREST to
            WebSignIn("https://www.pinterest.com/login/", setOf("_pinterest_sess", "csrftoken"), "_auth=1"),
    )

/** Null for services that name their page themselves. */
internal fun signInPage(network: Network): String? = webSignIns[network]?.page

/** Picks the service's own session from the page's [cookies], or null while the user is not signed in. */
internal fun sessionFrom(
    network: Network,
    cookies: String?,
): String? {
    val signIn = webSignIns[network] ?: return null
    val pairs = cookies.orEmpty().split(';').map(String::trim)
    val values =
        signIn.cookies.map { name ->
            val value = pairs.firstOrNull { it.startsWith("$name=") }?.substringAfter('=')
            name to value.orEmpty().removeSurrounding("\"")
        }
    val finished = values.all { it.second.isNotBlank() } && (signIn.marker == null || signIn.marker in pairs)
    return if (finished) values.joinToString("; ") { (name, value) -> "$name=$value" } else null
}

internal enum class PageStep { OPEN, FINISH, BLOCK }

/** The sign-in page may only lead to encrypted pages, never into other apps, and ends at the app's own address. */
internal fun pageStep(
    network: Network,
    url: String,
    mainFrame: Boolean,
): PageStep {
    val end = "multiposter://${network.name.lowercase()}"
    val scheme = url.substringBefore(':').lowercase()
    return when {
        mainFrame && signInPage(network) == null && (url == end || url.startsWith("$end?")) -> PageStep.FINISH
        scheme == "https" -> PageStep.OPEN
        !mainFrame && scheme in setOf("about", "blob", "data") -> PageStep.OPEN
        else -> PageStep.BLOCK
    }
}
