import org.gradle.api.GradleException
import java.io.StringReader
import java.util.Properties

plugins {
    alias(libs.plugins.android.application)
    alias(libs.plugins.kotlin.compose)
    alias(libs.plugins.kotlin.serialization)
}

val localPropertiesText =
    providers
        .fileContents(rootProject.layout.projectDirectory.file("local.properties"))
        .asText
        .orNull
val localProperties =
    Properties().apply {
        if (localPropertiesText != null) {
            load(StringReader(localPropertiesText))
        }
    }
val rawTelegramApiId =
    localProperties
        .getProperty("multiposter.telegramApiId")
        ?.trim()
        ?.takeIf { it.isNotEmpty() }
        ?: providers
            .environmentVariable("TELEGRAM_APP_ID")
            .orNull
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
val rawTelegramApiHash =
    localProperties
        .getProperty("multiposter.telegramApiHash")
        ?.trim()
        ?.takeIf { it.isNotEmpty() }
        ?: providers
            .environmentVariable("TELEGRAM_APP_HASH")
            .orNull
            ?.trim()
            ?.takeIf { it.isNotEmpty() }
val (telegramApiId, telegramApiHash) = resolveTelegramAppCredentials(rawTelegramApiId, rawTelegramApiHash)

// Release signing (sideload key): keystore.properties (git-ignored) names the PKCS12 file, the file holding its
// password and the alias. Keys live in ~/.local/share/play-upload-keys, never in the repository.
// Without keystore.properties the release build stays unsigned.
private val releaseKey =
    providers
        .fileContents(rootProject.layout.projectDirectory.file("keystore.properties"))
        .asText
        .orNull
        ?.let(::parseReleaseKey)

android {
    namespace = "org.aufner.multiposter"
    compileSdk { version = release(37) { minorApiLevel = 2 } }

    defaultConfig {
        applicationId = "org.aufner.multiposter"
        minSdk = 30 // MediaStore createDeleteRequest and createWriteRequest need API 30.
        targetSdk = 36
        versionCode = 14
        versionName = "0.6.4"
        buildConfigField("long", "TELEGRAM_API_ID", "${telegramApiId}L")
        buildConfigField("String", "TELEGRAM_API_HASH", "\"$telegramApiHash\"")
    }

    signingConfigs {
        if (releaseKey != null) {
            create("release") {
                storeFile = releaseKey.storeFile
                storePassword = releaseKey.password
                keyAlias = releaseKey.alias
                keyPassword = releaseKey.password
                storeType = "PKCS12"
                enableV1Signing = false
                enableV2Signing = true
                enableV3Signing = true
            }
        }
    }

    buildTypes {
        release {
            if (releaseKey != null) {
                signingConfig = signingConfigs.getByName("release")
            }
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    buildFeatures {
        compose = true
        buildConfig = true
    }

    packaging {
        resources {
            excludes += "/META-INF/{AL2.0,LGPL2.1}"
        }
    }

    dependenciesInfo {
        includeInApk = false
        includeInBundle = false
    }

    lint {
        abortOnError = true
        warningsAsErrors = true
        checkDependencies = true
        // Version nags: versions are chosen by the registry lookup and the cooldown rule, not by lint.
        disable += setOf("GradleDependency", "NewerVersionAvailable", "AndroidGradlePluginVersion", "OldTargetApi")
    }

    testOptions {
        unitTests.isReturnDefaultValues = true
    }
}

kotlin {
    compilerOptions {
        allWarningsAsErrors.set(true)
    }
}

dependencies {
    // gomobile output of gocore (scripts/build-gocore.sh); absent until the NDK is installed.
    implementation(fileTree("libs") { include("*.aar") })
    implementation(libs.androidx.core.ktx)
    implementation(libs.zxing.core)
    implementation(libs.androidx.activity.compose)
    implementation(platform(libs.androidx.compose.bom))
    implementation(libs.androidx.compose.ui)
    implementation(libs.androidx.compose.ui.graphics)
    implementation(libs.androidx.compose.material3)
    implementation(libs.androidx.lifecycle.runtime.compose)
    implementation(libs.androidx.lifecycle.viewmodel.compose)
    implementation(libs.androidx.datastore)
    implementation(libs.kotlinx.serialization.json)
    implementation(libs.kotlinx.coroutines.android)
    implementation(libs.coil.compose)
    implementation(libs.androidx.compose.ui.tooling.preview)
    debugImplementation(libs.androidx.compose.ui.tooling)

    testImplementation(libs.junit4)
    testImplementation(libs.kotlinx.coroutines.test)
}

private class ReleaseKey(
    val storeFile: File,
    val password: String,
    val alias: String,
)

private fun parseReleaseKey(text: String): ReleaseKey {
    val props = Properties().apply { load(StringReader(text)) }

    fun required(name: String): String =
        props.getProperty(name)?.trim()?.takeIf { it.isNotEmpty() }
            ?: throw GradleException("keystore.properties: $name is missing.")
    val storeFile = File(required("storeFile"))
    val passwordFile = File(required("storePasswordFile"))
    if (!storeFile.isFile) throw GradleException("keystore.properties: storeFile does not exist.")
    if (!passwordFile.isFile) throw GradleException("keystore.properties: storePasswordFile does not exist.")
    val password = passwordFile.readText().trim()
    if (password.isEmpty()) throw GradleException("keystore.properties: the password file is empty.")
    return ReleaseKey(storeFile, password, required("keyAlias"))
}

private fun resolveTelegramAppCredentials(
    rawId: String?,
    rawHash: String?,
): Pair<Long, String> {
    if (rawId == null && rawHash == null) return 0L to ""
    if (rawId == null) {
        throw GradleException(
            "Incomplete Telegram credentials: multiposter.telegramApiId or TELEGRAM_APP_ID must be set.",
        )
    }
    if (rawHash == null) {
        throw GradleException(
            "Incomplete Telegram credentials: multiposter.telegramApiHash or TELEGRAM_APP_HASH must be set.",
        )
    }
    val apiId =
        rawId.toLongOrNull()?.takeIf { it > 0L && Regex("[0-9]+").matches(rawId) }
            ?: throw GradleException(
                "Invalid multiposter.telegramApiId / TELEGRAM_APP_ID: expected a positive integer.",
            )
    if (!Regex("[0-9a-f]{32}").matches(rawHash)) {
        throw GradleException(
            "Invalid multiposter.telegramApiHash / TELEGRAM_APP_HASH: expected 32 lowercase hex characters.",
        )
    }
    return apiId to rawHash
}
