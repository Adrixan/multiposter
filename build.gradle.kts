// Top-level build. Plugins are declared here with `apply false` so every module uses one version; the Kotlin
// JVM plugin also raises the Kotlin Gradle plugin that AGP's built-in Kotlin uses to the catalog version.
plugins {
    alias(libs.plugins.android.application) apply false
    alias(libs.plugins.kotlin.jvm) apply false
    alias(libs.plugins.kotlin.compose) apply false
    alias(libs.plugins.kotlin.serialization) apply false
}

buildscript {
    configurations.classpath {
        resolutionStrategy.activateDependencyLocking()
    }
    dependencies {
        constraints {
            libs.bundles.security.floors
                .get()
                .forEach { classpath("${it.module}:${it.version}") }
        }
    }
}

val securityFloors =
    libs.bundles.security.floors
        .get()
        .map { "${it.module}:${it.version}" }

allprojects {
    dependencyLocking {
        lockAllConfigurations()
    }
    configurations.configureEach {
        if (isCanBeDeclared) {
            securityFloors.forEach { dependencyConstraints.add(project.dependencies.constraints.create(it)) }
        }
    }
}

// Static analysis runs on isolated tool classpaths, so the tools' own Kotlin versions never clash with the build.
val detektTool: Configuration = configurations.create("detektTool")
val ktlintTool: Configuration = configurations.create("ktlintTool")

dependencies {
    detektTool(libs.detekt.cli)
    ktlintTool(libs.ktlint.cli) {
        attributes {
            attribute(Bundling.BUNDLING_ATTRIBUTE, objects.named(Bundling.EXTERNAL))
        }
    }
}

tasks.register<JavaExec>("detekt") {
    group = "verification"
    description = "Runs detekt on all Kotlin sources."
    classpath = detektTool
    mainClass.set("io.gitlab.arturbosch.detekt.cli.Main")
    args(
        "--input",
        "app/src",
        "--config",
        "config/detekt/detekt.yml",
        "--build-upon-default-config",
        "--jvm-target",
        "17",
        "--report",
        "txt:build/reports/detekt/detekt.txt",
    )
}

tasks.register<JavaExec>("ktlintCheck") {
    group = "verification"
    description = "Checks Kotlin code style with ktlint."
    classpath = ktlintTool
    mainClass.set("com.pinterest.ktlint.Main")
    args("--relative", "app/src/**/*.kt", "*.gradle.kts", "app/*.gradle.kts")
}

tasks.register<JavaExec>("ktlintFormat") {
    group = "formatting"
    description = "Fixes Kotlin code style with ktlint."
    classpath = ktlintTool
    mainClass.set("com.pinterest.ktlint.Main")
    jvmArgs("--add-opens=java.base/java.lang=ALL-UNNAMED")
    args("-F", "app/src/**/*.kt", "*.gradle.kts", "app/*.gradle.kts")
}
