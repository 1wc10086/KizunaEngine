package com.kizuna.engine

import android.media.AudioAttributes
import android.media.MediaPlayer
import android.os.Build
import android.os.Handler
import android.os.Looper
import android.util.Log
import io.flutter.plugin.common.BinaryMessenger
import io.flutter.plugin.common.MethodCall
import io.flutter.plugin.common.MethodChannel
import java.io.FileInputStream

/** Device playback for engine-resolved local files. Script timing stays in Go. */
internal class FileAudioChannel(messenger: BinaryMessenger) : MethodChannel.MethodCallHandler {
    private val channel = MethodChannel(messenger, "kizuna/file_audio")
    private val handler = Handler(Looper.getMainLooper())
    private val voices = mutableMapOf<Int, Voice>()
    private var nextId = 1

    init {
        channel.setMethodCallHandler(this)
    }

    private inner class Voice(
        val id: Int,
        val player: MediaPlayer,
        var pending: MethodChannel.Result?,
        var paused: Boolean,
        var looping: Boolean,
    ) {
        var startMs = 0
        var loopStartMs = 0
        var loopEndMs = 0
        var seeking = false
        var gain = 1f
        var pan = 0f
        fun applyVolume() {
            // Keep pan independent of fade and gain commands on this voice.
            player.setVolume(gain * (1f - pan.coerceAtLeast(0f)), gain * (1f + pan.coerceAtMost(0f)))
        }
        val hasRegion get() = loopEndMs > loopStartMs
        val boundary = Runnable {
            if (voices[id] === this) {
                operate(this) {
                    val remaining = loopEndMs - player.currentPosition
                    if (remaining <= 0) seek(this, loopStartMs)
                    else watchBoundary(this)
                }
            }
        }
        val prepareTimeout = Runnable {
            Log.w(TAG, "Audio preparation timed out")
            release(id)
        }
    }

    override fun onMethodCall(call: MethodCall, result: MethodChannel.Result) {
        when (call.method) {
            "ready" -> result.success(true)
            "start" -> start(call, result)
            "stop" -> {
                call.argument<Int>("id")?.let(::release)
                result.success(null)
            }
            else -> {
                if (call.method !in setOf("volume", "pan", "pause", "timeline", "loop", "position")) {
                    result.notImplemented()
                    return
                }
                val voice = call.argument<Int>("id")?.let(voices::get)
                if (voice == null) {
                    result.success(null)
                    return
                }
                var value: Any? = null
                operate(voice) {
                    when (call.method) {
                        "volume" -> {
                            voice.gain = gain(call)
                            voice.applyVolume()
                        }
                        "pan" -> {
                            voice.pan = (call.argument<Double>("pan") ?: 0.0).toFloat().coerceIn(-1f, 1f)
                            voice.applyVolume()
                        }
                        "pause" -> {
                            voice.paused = call.argument<Boolean>("paused") == true
                            if (voice.paused) voice.player.pause() else if (!voice.seeking) voice.player.start()
                            watchBoundary(voice)
                        }
                        "timeline" -> {
                            voice.loopStartMs = call.argument<Int>("loopStartMs") ?: 0
                            voice.loopEndMs = call.argument<Int>("loopEndMs") ?: 0
                            configureLoop(voice)
                        }
                        "loop" -> {
                            voice.looping = call.argument<Boolean>("loop") == true
                            voice.loopStartMs = call.argument<Int>("loopStartMs") ?: 0
                            voice.loopEndMs = call.argument<Int>("loopEndMs") ?: 0
                            configureLoop(voice)
                        }
                        "position" -> value = voice.player.currentPosition
                    }
                }
                result.success(value)
            }
        }
    }

    private fun start(call: MethodCall, result: MethodChannel.Result) {
        val path = call.argument<String>("path")
        if (path == null) {
            result.success(null)
            return
        }
        val player = MediaPlayer()
        val id = nextId++
        val voice = Voice(
            id,
            player,
            result,
            call.argument<Boolean>("paused") == true,
            call.argument<Boolean>("loop") == true,
        )
        voice.startMs = call.argument<Int>("startMs") ?: 0
        voices[id] = voice
        operate(voice) {
            player.setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(AudioAttributes.USAGE_GAME)
                    .setContentType(AudioAttributes.CONTENT_TYPE_MUSIC)
                    .build()
            )
            // The app opens the file. The media service receives a descriptor,
            // so cache files can stay under the app's private data directory.
            FileInputStream(path).use { player.setDataSource(it.fd) }
            player.setOnErrorListener { _, what, extra ->
                Log.w(TAG, "MediaPlayer error $what/$extra")
                release(id)
                true
            }
            player.setOnCompletionListener {
                if (voices[id] === voice) {
                    if (voice.looping && voice.hasRegion) operate(voice) { seek(voice, voice.loopStartMs) }
                    else release(id)
                }
            }
            player.setOnSeekCompleteListener {
                if (voices[id] === voice) operate(voice) {
                    voice.seeking = false
                    if (!voice.paused) player.start()
                    watchBoundary(voice)
                }
            }
            player.setOnPreparedListener {
                if (voices[id] === voice) operate(voice) {
                    voice.gain = gain(call)
                    voice.applyVolume()
                    player.isLooping = voice.looping
                    if (voice.startMs > 0) seek(voice, voice.startMs)
                    else if (!voice.paused) player.start()
                    handler.removeCallbacks(voice.prepareTimeout)
                    voice.pending?.success(id)
                    voice.pending = null
                }
            }
            handler.postDelayed(voice.prepareTimeout, 5000)
            player.prepareAsync()
        }
    }

    private fun configureLoop(voice: Voice) {
        voice.player.isLooping = voice.looping && !voice.hasRegion
        watchBoundary(voice)
    }

    private fun seek(voice: Voice, position: Int) {
        voice.seeking = true
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            voice.player.seekTo(position.toLong(), MediaPlayer.SEEK_CLOSEST)
        } else {
            @Suppress("DEPRECATION")
            voice.player.seekTo(position)
        }
    }

    private fun watchBoundary(voice: Voice) {
        handler.removeCallbacks(voice.boundary)
        if (!voice.looping || !voice.hasRegion || voice.paused || voice.seeking) return
        val remaining = voice.loopEndMs - voice.player.currentPosition
        handler.postDelayed(voice.boundary, remaining.toLong().coerceIn(1L, 500L))
    }

    private fun gain(call: MethodCall): Float =
        (call.argument<Double>("volume") ?: 1.0).toFloat().coerceIn(0f, 1f)

    private fun operate(voice: Voice, action: () -> Unit) {
        try {
            action()
        } catch (e: Exception) {
            Log.w(TAG, "Local audio rejected", e)
            release(voice.id)
        }
    }

    private fun release(id: Int) {
        val voice = voices.remove(id) ?: return
        handler.removeCallbacks(voice.boundary)
        handler.removeCallbacks(voice.prepareTimeout)
        voice.player.release()
        voice.pending?.success(null)
        voice.pending = null
    }

    fun close() {
        channel.setMethodCallHandler(null)
        voices.keys.toList().forEach(::release)
    }

    private companion object {
        const val TAG = "KizunaFileAudio"
    }
}
