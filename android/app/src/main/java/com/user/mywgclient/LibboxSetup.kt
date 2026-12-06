package com.user.mywgclient

/**
 * Copy-paste instructions shown when libbox.aar was not packaged into the app.
 * The fetch script tries a prebuilt AAR first. The file stays out of git.
 * Nodes can still be managed.
 */
internal object LibboxSetup {
    const val fetchCommand = "./android/scripts/fetch_libbox.sh"
    const val gradleCommand = "./gradlew fetchLibbox"

    fun missingMessage(): String = """
        未找到 libbox（sing-box $SING_BOX_VERSION），暂时无法连接。节点仍可以导入和管理。

        请在仓库根目录运行：
          $fetchCommand
        或在 android 目录运行：
          $gradleCommand

        脚本会优先尝试下载预编译 libbox.aar（GitHub 仓库 singbox-android/libbox 的 Release，资产名 libbox.aar；不是 SagerNet/sing-box 官方附件）。
        下载会显示进度或已下载大小；失败会自动重试，并尽可能断点续传。
        只有下载失败，或设置了 COWN_FORCE_BUILD_LIBBOX=1，才在本机编译。版本可用 SING_BOX_VERSION 指定，默认是 $SING_BOX_VERSION。同一主版本里若有更新的补丁，脚本会提示，但不会自动跨次版本或主版本。
        编译需要 Go 1.26 或更新（sing-box $SING_BOX_VERSION 的 go.mod；至少 Go 1.25）、OpenJDK 17、Android SDK、NDK，以及 GOPATH/bin 里的 gomobile 和 gobind。
        生成 android/app/libs/libbox.aar 之后，请重新 Sync，再重新编译并安装。不要把 AAR 提交进 git。
        只生成文件、不重新编译的话，连接仍会失败。当前不会改用旧的 WireGuard 隧道。
    """.trimIndent()
}
