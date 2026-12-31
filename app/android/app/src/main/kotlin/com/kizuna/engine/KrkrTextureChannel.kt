package com.kizuna.engine

import android.view.Surface
import io.flutter.embedding.engine.FlutterEngine
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import io.flutter.view.TextureRegistry
import java.util.concurrent.atomic.AtomicLong

internal class KrkrTextureChannel(engine: FlutterEngine) : MethodChannel.MethodCallHandler {
    private companion object {
        val nextToken = AtomicLong(1)
    }

    private val renderer = engine.renderer
    private val channel = MethodChannel(engine.dartExecutor.binaryMessenger, "kizuna/krkr_texture")
    private val producers = mutableMapOf<Long, TextureRegistry.SurfaceProducer>()

    init {
        channel.setMethodCallHandler(this)
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        try {
            when (call.method) {
                "configure" -> {
                    val width = call.argument<Int>("width") ?: 0
                    val height = call.argument<Int>("height") ?: 0
                    val token = call.argument<Number>("token")?.toLong()
                    require(width in 1..8192 && height in 1..8192)
                    result.success(configure(token, width, height))
                }
                "release" -> {
                    call.argument<Number>("token")?.toLong()?.let(::release)
                    result.success(null)
                }
                else -> result.notImplemented()
            }
        } catch (error: Exception) {
            result.error("KRKR_TEXTURE", error.message, null)
        } catch (error: LinkageError) {
            result.error("KRKR_TEXTURE", error.message, null)
        }
    }

    private fun configure(previous: Long?, width: Int, height: Int): Map<String, Long>? {
        // SDL's Activity-specific JNI entry point is kept private by the
        // library export map. Our bridge uses only Flutter's Surface.
        System.loadLibrary("enginekr")
        val token = previous ?: nextToken.getAndIncrement()
        val producer = producers[token] ?: renderer.createSurfaceProducer().also {
            producers[token] = it
            it.setCallback(object : TextureRegistry.SurfaceProducer.Callback {
                override fun onSurfaceCleanup() {
                    nativeSurface(token, null, it.width, it.height)
                }

                override fun onSurfaceAvailable() {
                    if (producers[token] === it) {
                        nativeSurface(token, it.surface, it.width, it.height)
                    }
                }
            })
        }
        try {
            producer.setSize(width, height)
            if (nativeSurface(token, producer.surface, width, height)) {
                return mapOf("token" to token, "id" to producer.id())
            }
            release(token)
            return null
        } catch (error: Throwable) {
            release(token)
            throw error
        }
    }

    private fun release(token: Long) {
        val producer = producers.remove(token) ?: return
        try {
            // The native call only signals the worker. Releasing the
            // consumer also wakes a worker blocked on a full buffer queue.
            nativeClose(token)
        } finally {
            producer.setCallback(null)
            producer.release()
        }
    }

    fun close() {
        channel.setMethodCallHandler(null)
        producers.keys.toList().forEach(::release)
    }

    private external fun nativeSurface(token: Long, surface: Surface?, width: Int, height: Int): Boolean
    private external fun nativeClose(token: Long)
}
