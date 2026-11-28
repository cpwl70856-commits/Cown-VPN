plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val libboxAar = file("libs/libbox.aar")

android {
    namespace = "com.user.mywgclient"
    compileSdk = 35

    defaultConfig {
        applicationId = "com.user.mywgclient"
        minSdk = 26
        targetSdk = 35
        versionCode = 1
        versionName = "0.1.0"
    }

    buildTypes {
        release {
            isMinifyEnabled = false
            proguardFiles(
                getDefaultProguardFile("proguard-android-optimize.txt"),
                "proguard-rules.pro",
            )
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
        // tunnel 1.0.20260102 uses Java 8+ APIs (Optional, streams, records).
        isCoreLibraryDesugaringEnabled = true
    }
    kotlinOptions {
        jvmTarget = "17"
    }
    buildFeatures {
        viewBinding = true
    }
    lint {
        disable += "GradleDependency"
    }
    sourceSets {
        getByName("main") {
            if (libboxAar.exists()) {
                java.srcDir("src/libbox/java")
            } else {
                java.srcDir("src/nolibbox/java")
            }
        }
    }
}

dependencies {
    coreLibraryDesugaring("com.android.tools:desugar_jdk_libs:2.0.4")
    implementation("com.wireguard.android:tunnel:1.0.20260102")
    // These stay on the compileSdk 35 line. Newer AndroidX releases require
    // compileSdk 36+ and a newer Android Gradle Plugin.
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.appcompat:appcompat:1.7.0")
    implementation("com.google.android.material:material:1.12.0")
    implementation("com.journeyapps:zxing-android-embedded:4.3.0")
    implementation("org.yaml:snakeyaml:2.2")
    if (libboxAar.exists()) {
        implementation(files(libboxAar))
    }
    testImplementation("junit:junit:4.13.2")
}
