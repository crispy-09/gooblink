import java.util.Properties

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
}

// An optional release key, never committed: `android/keystore.properties` (storeFile, storePassword, keyAlias,
// keyPassword; storeFile relative to `android/`) or the environment (GOOBLINK_KEYSTORE, GOOBLINK_KEYSTORE_PASSWORD,
// GOOBLINK_KEY_ALIAS, GOOBLINK_KEY_PASSWORD). Without one the release build is signed with this machine's debug key.
val releaseKey: Map<String, String>? = run {
    val file = rootProject.file("keystore.properties")
    val p = Properties()
    if (file.isFile) file.inputStream().use { p.load(it) }
    fun pick(prop: String, env: String) = p.getProperty(prop)?.takeIf { it.isNotBlank() } ?: System.getenv(env)?.takeIf { it.isNotBlank() }
    val m = mapOf(
        "storeFile" to pick("storeFile", "GOOBLINK_KEYSTORE"),
        "storePassword" to pick("storePassword", "GOOBLINK_KEYSTORE_PASSWORD"),
        "keyAlias" to pick("keyAlias", "GOOBLINK_KEY_ALIAS"),
        "keyPassword" to pick("keyPassword", "GOOBLINK_KEY_PASSWORD"),
    )
    when {
        m.values.all { it == null } -> null
        m.values.any { it == null } -> throw GradleException("Release signing: set all of storeFile, storePassword, keyAlias and keyPassword (keystore.properties or GOOBLINK_KEYSTORE…), or none")
        else -> m.mapValues { it.value!! }
    }
}

android {
    namespace = "dev.gooblink"
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "dev.gooblink"
        minSdk = 34
        targetSdk = 36
        versionCode = 1
        versionName = "1.0"
    }
    signingConfigs {
        if (releaseKey != null) create("release") {
            storeFile = rootProject.file(releaseKey.getValue("storeFile"))
            storePassword = releaseKey.getValue("storePassword")
            keyAlias = releaseKey.getValue("keyAlias")
            keyPassword = releaseKey.getValue("keyPassword")
        }
    }
    buildTypes {
        // The build to install for daily use. Not debuggable, so adb can't read the app's private files (the
        // pairing among them) the way it can a debug build's. Signed with the release key above when one is
        // given; otherwise with this machine's debug key, which is only for your own phone (android/README.md).
        release {
            isDebuggable = false
            isMinifyEnabled = false
            signingConfig = if (releaseKey != null) signingConfigs.getByName("release") else signingConfigs.getByName("debug")
        }
    }
    buildFeatures { compose = true }
    testOptions {
        unitTests.isReturnDefaultValues = true
        unitTests.isIncludeAndroidResources = true  // the screenshot test draws the screens under Robolectric
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

dependencies {
    implementation(platform("androidx.compose:compose-bom:2026.11.01"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.compose.material3:material3")
    implementation("androidx.activity:activity-compose:1.13.0")
    implementation("androidx.core:core-ktx:1.19.1")
    implementation(project(":goobkit"))
    // Nothing's Glyph Matrix SDK, for file progress on the back of the phone. Its licence doesn't allow passing it
    // on, so it is not in this repository: get it from Nothing's Glyph Matrix Developer Kit and put it in app/libs/.
    val glyphSdk = file("libs/glyph-matrix-sdk-2.0.aar")
    if (!glyphSdk.exists()) {
        throw GradleException(
            "Missing ${glyphSdk.path}: download glyph-matrix-sdk-2.0.aar from Nothing's Glyph Matrix Developer Kit " +
                "(github.com/Nothing-Developer-Programme/GlyphMatrix-Developer-Kit) and put it there. See android/README.md."
        )
    }
    implementation(files(glyphSdk))
    testImplementation("junit:junit:4.13.2")
    // Screens drawn off the phone (ScreenshotTest): Robolectric with native graphics, and Compose's test rule.
    testImplementation("org.robolectric:robolectric:4.18.1")
    testImplementation("androidx.compose.ui:ui-test-junit4")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
}
