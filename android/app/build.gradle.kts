plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val libboxAar = file("libs/libbox.aar")

val libboxMissingMessage = """
============================================================
未找到 android/app/libs/libbox.aar。
这次构建不会失败：应用仍可编译，节点也可以管理，单元测试不需要这个文件。
连接时会提示如何获取 libbox。

在仓库根目录运行：
  ./android/scripts/fetch_libbox.sh
或在 android 目录运行：
  ./gradlew fetchLibbox

脚本会优先尝试下载预编译 libbox.aar（GitHub：singbox-android/libbox 的 Release，资产名 libbox.aar，默认对应 sing-box 1.14.6）。
下载会显示进度或已下载大小；失败会自动重试，并尽可能断点续传。
下载失败（HTTP 404、网络错误、主/次版本不匹配、文件无效）才会在本机编译。同一主版本里若有更新的补丁，脚本会提示，但不会自动跨次版本或主版本。
本机编译需要 Go 1.26+、OpenJDK 17、Android SDK、NDK，以及 GOPATH/bin 里的 gomobile 和 gobind。
要跳过下载、直接编译：COWN_FORCE_BUILD_LIBBOX=1。版本：SING_BOX_VERSION（默认 1.14.6）。
生成 AAR 后请重新 Sync，并重新编译安装。不要把 AAR 提交进 git。
============================================================
""".trimIndent()

var libboxHintPrinted = false

fun warnIfLibboxMissing() {
    if (libboxAar.exists() || libboxHintPrinted) {
        return
    }
    libboxHintPrinted = true
    logger.lifecycle(libboxMissingMessage)
}

// Printed while Gradle configures the project, so Android Studio Sync shows it.
warnIfLibboxMissing()

tasks.register("checkLibbox") {
    group = "cown"
    description = "缺少 libbox.aar 时打印中文说明。不让构建失败。"
    doLast {
        warnIfLibboxMissing()
    }
}

tasks.register<Exec>("fetchLibbox") {
    group = "cown"
    description = "优先下载预编译 libbox.aar；失败则本地编译。产物被 gitignore。"
    workingDir = rootProject.layout.projectDirectory.asFile
    commandLine("sh", "scripts/fetch_libbox.sh")
}

afterEvaluate {
    tasks.named("preBuild").configure {
        dependsOn("checkLibbox")
    }
}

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
