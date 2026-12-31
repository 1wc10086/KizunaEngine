package com.kizuna.engine

import android.app.Activity
import android.content.Intent
import android.content.pm.ShortcutInfo
import android.content.pm.ShortcutManager
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.drawable.Icon
import android.os.Build
import android.util.Log
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.File
import java.io.FileInputStream

/**
 * 桌面固定快捷方式（Android 8.0+ 的 ShortcutManager.requestPinShortcut）。
 *
 * 一部游戏一个固定 id（目录哈希）：用户重复创建同一部游戏时更新已有
 * 快捷方式，而不是在桌面堆出一排同名图标。
 *
 * 深链接不走自定义 scheme：快捷方式的 Intent 仍指向 MainActivity，
 * 把游戏目录放在 extra 里（[EXTRA_DIR]）。Flutter 没有现成的
 * intent→路由桥，所以目录由这里经 MethodChannel 递给 Dart，
 * 路由跳转逻辑留在 Dart 层（与 go_router 的路径语义一致）。
 */
internal class HomeShortcutChannel(
    private val activity: Activity,
    messenger: BinaryMessenger,
) : MethodChannel.MethodCallHandler {
    private val channel = MethodChannel(messenger, CHANNEL)

    // 冷启动时目录先存这里，Dart 首帧后调 takePendingDir 取走；
    // 热启动（应用在跑）走 onNewIntent 时直接推送，推送失败也有这里兜底。
    @Volatile
    private var pendingDir: String? = null

    init {
        channel.setMethodCallHandler(this)
    }

    /** MainActivity 的 onNewIntent / 冷启动入口共用：把目录递给 Dart。 */
    fun handleIntent(intent: Intent?) {
        val dir = intent?.getStringExtra(EXTRA_DIR)
        if (dir.isNullOrEmpty()) {
            return
        }
        pendingDir = dir
        try {
            channel.invokeMethod("openGame", dir)
        } catch (error: Exception) {
            // Dart 侧处理器可能还没注册（引擎刚起）：静默失败，
            // takePendingDir 在首帧后会取走同一目录，不丢。
            Log.w(TAG, "openGame push failed", error)
        }
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "create" -> {
                val name = call.argument<String>("name")
                val dir = call.argument<String>("dir")
                if (name.isNullOrEmpty() || dir.isNullOrEmpty()) {
                    result.success(false)
                    return
                }
                result.success(
                    createShortcut(name, dir, call.argument<String>("iconPath")),
                )
            }
            "takePendingDir" -> {
                val dir = pendingDir
                pendingDir = null
                result.success(dir)
            }
            else -> result.notImplemented()
        }
    }

    private fun createShortcut(name: String, dir: String, iconPath: String?): Boolean {
        val intent = Intent(activity, MainActivity::class.java).apply {
            action = Intent.ACTION_VIEW
            putExtra(EXTRA_DIR, dir)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        val id = "game_" + dir.hashCode().toString(16)
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            val manager =
                activity.getSystemService(ShortcutManager::class.java) ?: return false
            if (!manager.isRequestPinShortcutSupported) {
                return false
            }
            val info = ShortcutInfo.Builder(activity, id)
                .setShortLabel(name)
                .setLongLabel(name)
                .setIcon(loadIcon(iconPath))
                .setIntent(intent)
                .build()
            return try {
                manager.requestPinShortcut(info, null)
            } catch (error: Exception) {
                Log.w(TAG, "requestPinShortcut failed", error)
                false
            }
        }
        // Android 8.0 以前只有广播通道（新启动器多半忽略，发失败也不影响应用）。
        val broadcast = Intent("com.android.launcher.action.INSTALL_SHORTCUT").apply {
            putExtra(Intent.EXTRA_SHORTCUT_NAME, name)
            putExtra(Intent.EXTRA_SHORTCUT_INTENT, intent)
            putExtra(
                Intent.EXTRA_SHORTCUT_ICON_RESOURCE,
                Intent.ShortcutIconResource.fromContext(
                    activity,
                    activity.applicationInfo.icon,
                ),
            )
            putExtra("duplicate", false)
        }
        activity.sendBroadcast(broadcast)
        return true
    }

    private fun loadIcon(iconPath: String?): Icon {
        val bitmap = iconPath?.takeIf { it.isNotEmpty() }?.let(::decodeIconBitmap)
        return if (bitmap != null) {
            Icon.createWithBitmap(bitmap)
        } else {
            Icon.createWithResource(activity, activity.applicationInfo.icon)
        }
    }

    /**
     * 相册/封面图缩到桌面图标尺寸。先读 bounds 算采样比再解码：
     * 相册原图动不动几千像素，整图解码只为一个 192px 图标纯属浪费，
     * 还可能直接 OOM。
     */
    private fun decodeIconBitmap(path: String): Bitmap? {
        return try {
            val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
            FileInputStream(File(path)).use { BitmapFactory.decodeStream(it, null, bounds) }
            if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
                return null
            }
            var sample = 1
            while (
                bounds.outWidth / (sample * 2) >= TARGET_ICON_PX &&
                bounds.outHeight / (sample * 2) >= TARGET_ICON_PX
            ) {
                sample *= 2
            }
            val options = BitmapFactory.Options().apply { inSampleSize = sample }
            val decoded = FileInputStream(File(path)).use {
                BitmapFactory.decodeStream(it, null, options)
            } ?: return null
            if (decoded.width == TARGET_ICON_PX && decoded.height == TARGET_ICON_PX) {
                decoded
            } else {
                Bitmap.createScaledBitmap(decoded, TARGET_ICON_PX, TARGET_ICON_PX, true)
            }
        } catch (error: Exception) {
            Log.w(TAG, "decode shortcut icon failed", error)
            null
        }
    }

    fun close() {
        channel.setMethodCallHandler(null)
    }

    companion object {
        const val EXTRA_DIR = "kizuna_dir"
        private const val CHANNEL = "kizuna/shortcut"
        private const val TAG = "KizunaShortcut"
        private const val TARGET_ICON_PX = 192
    }
}
