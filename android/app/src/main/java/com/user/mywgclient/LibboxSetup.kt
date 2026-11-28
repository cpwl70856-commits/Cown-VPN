package com.user.mywgclient

/**
 * Copy-paste instructions shown when libbox.aar was not compiled into the app.
 * The AAR stays out of git. Nodes can still be managed.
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

        脚本需要 Go 1.26 或更新（sing-box $SING_BOX_VERSION 的 go.mod；至少 Go 1.25）、OpenJDK 17、Android SDK、NDK，以及 GOPATH/bin 里的 gomobile 和 gobind。
        生成 android/app/libs/libbox.aar 之后，请重新 Sync，再重新编译并安装。不要把 AAR 提交进 git。
        只生成文件、不重新编译的话，连接仍会失败。当前不会改用旧的 WireGuard 隧道。
    """.trimIndent()
}
