#include "PlatformFrameOutput.h"

#include <android/native_window_jni.h>
#include <android/log.h>
#include <EGL/egl.h>
#include <GLES2/gl2.h>

#include <chrono>
#include <condition_variable>
#include <cstring>
#include <memory>
#include <mutex>
#include <thread>
#include <unordered_map>
#include <utility>
#include <vector>

namespace
{
using krkrsdl3::FrameOutputStatus;

struct WindowRelease
{
    void operator()(ANativeWindow* window) const { ANativeWindow_release(window); }
};
using Window = std::shared_ptr<ANativeWindow>;

struct CapturedFrame
{
    std::vector<std::uint8_t> pixels;
    std::vector<std::uint64_t> rows;
    int width = 0;
    int height = 0;
    std::uint64_t version = 0;
};

class WindowRenderer
{
public:
    ~WindowRenderer()
    {
        if (display_ == EGL_NO_DISPLAY)
            return;
        eglMakeCurrent(display_, EGL_NO_SURFACE, EGL_NO_SURFACE, EGL_NO_CONTEXT);
        if (context_ != EGL_NO_CONTEXT)
            eglDestroyContext(display_, context_);
        if (surface_ != EGL_NO_SURFACE)
            eglDestroySurface(display_, surface_);
        eglReleaseThread();
    }

    bool open(ANativeWindow* window)
    {
        // Flutter and the producer may use the same EGLDisplay. Manage only
        // the window and context owned by this renderer.
        static const EGLDisplay display = [] {
            const auto value = eglGetDisplay(EGL_DEFAULT_DISPLAY);
            return value != EGL_NO_DISPLAY && eglInitialize(value, nullptr, nullptr)
                ? value : EGL_NO_DISPLAY;
        }();
        display_ = display;
        if (display_ == EGL_NO_DISPLAY || !eglBindAPI(EGL_OPENGL_ES_API))
            return false;

        constexpr EGLint attributes[]{EGL_SURFACE_TYPE, EGL_WINDOW_BIT,
            EGL_RENDERABLE_TYPE, EGL_OPENGL_ES2_BIT, EGL_RED_SIZE, 8,
            EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_ALPHA_SIZE, 8, EGL_NONE};
        EGLConfig config = nullptr;
        EGLint count = 0;
        if (!eglChooseConfig(display_, attributes, &config, 1, &count) || count == 0)
            return false;
        constexpr EGLint contextAttributes[]{EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE};
        context_ = eglCreateContext(display_, config, EGL_NO_CONTEXT, contextAttributes);
        surface_ = eglCreateWindowSurface(display_, config, window, nullptr);
        if (context_ == EGL_NO_CONTEXT || surface_ == EGL_NO_SURFACE ||
            !eglMakeCurrent(display_, surface_, surface_, context_))
            return false;

        constexpr char vertex[] =
            "attribute vec2 position; varying vec2 uv;"
            "void main(){gl_Position=vec4(position,0.0,1.0);"
            "uv=vec2((position.x+1.0)*0.5,(1.0-position.y)*0.5);}";
        constexpr char fragment[] =
            "precision mediump float; varying vec2 uv; uniform sampler2D frame;"
            "void main(){gl_FragColor=texture2D(frame,uv);}";
        const GLuint vs = shader(GL_VERTEX_SHADER, vertex);
        const GLuint fs = shader(GL_FRAGMENT_SHADER, fragment);
        if (!vs || !fs)
            return false;
        const GLuint program = glCreateProgram();
        glAttachShader(program, vs);
        glAttachShader(program, fs);
        glBindAttribLocation(program, 0, "position");
        glLinkProgram(program);
        glDeleteShader(vs);
        glDeleteShader(fs);
        GLint linked = 0;
        glGetProgramiv(program, GL_LINK_STATUS, &linked);
        if (!linked)
            return false;

        glUseProgram(program);
        glActiveTexture(GL_TEXTURE0);
        glUniform1i(glGetUniformLocation(program, "frame"), 0);
        glGenTextures(1, &texture_);
        glBindTexture(GL_TEXTURE_2D, texture_);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MIN_FILTER, GL_NEAREST);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_MAG_FILTER, GL_NEAREST);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_S, GL_CLAMP_TO_EDGE);
        glTexParameteri(GL_TEXTURE_2D, GL_TEXTURE_WRAP_T, GL_CLAMP_TO_EDGE);
        glPixelStorei(GL_UNPACK_ALIGNMENT, 1);

        static constexpr GLfloat vertices[]{-1, -1, 1, -1, -1, 1, 1, 1};
        glVertexAttribPointer(0, 2, GL_FLOAT, GL_FALSE, 0, vertices);
        glEnableVertexAttribArray(0);
        eglSwapInterval(display_, 0);
        return glGetError() == GL_NO_ERROR;
    }

    bool post(const CapturedFrame& frame)
    {
        const auto width = frame.width;
        const auto height = frame.height;
        int first = 0, end = height;
        if (width != width_ || height != height_)
        {
            glTexImage2D(GL_TEXTURE_2D, 0, GL_RGBA, width, height, 0,
                         GL_RGBA, GL_UNSIGNED_BYTE, nullptr);
            glViewport(0, 0, width, height);
            width_ = width;
            height_ = height;
        }
        else
        {
            while (first < end && frame.rows[first] <= uploadedVersion_)
                ++first;
            while (end > first && frame.rows[end - 1] <= uploadedVersion_)
                --end;
        }
        // Use a single upload for the changed vertical range. The draw still
        // covers the complete Surface because its back buffers can rotate.
        if (end > first)
            glTexSubImage2D(GL_TEXTURE_2D, 0, 0, first, width, end - first,
                            GL_RGBA, GL_UNSIGNED_BYTE,
                            frame.pixels.data() + static_cast<std::size_t>(first) * width * 4);
        glDrawArrays(GL_TRIANGLE_STRIP, 0, 4);
        if (glGetError() != GL_NO_ERROR || !eglSwapBuffers(display_, surface_))
            return false;
        uploadedVersion_ = frame.version;
        return true;
    }

private:
    static GLuint shader(GLenum type, const char* source)
    {
        const GLuint result = glCreateShader(type);
        if (!result)
            return 0;
        glShaderSource(result, 1, &source, nullptr);
        glCompileShader(result);
        GLint compiled = 0;
        glGetShaderiv(result, GL_COMPILE_STATUS, &compiled);
        if (compiled)
            return result;
        glDeleteShader(result);
        return 0;
    }

    EGLDisplay display_ = EGL_NO_DISPLAY;
    EGLContext context_ = EGL_NO_CONTEXT;
    EGLSurface surface_ = EGL_NO_SURFACE;
    GLuint texture_ = 0;
    std::uint64_t uploadedVersion_ = 0;
    int width_ = 0;
    int height_ = 0;
};

class FrameOutput
{
public:
    void update(Window window, int width, int height)
    {
        std::lock_guard lock(mutex_);
        window_ = std::move(window);
        width_ = width;
        height_ = height;
        ++surfaceVersion_;
        haveFrame_ = false;
        dirty_ = false;
        posted_ = false;
        failed_ = workerFailed_;
        ready_.notify_one();
    }

    FrameOutputStatus submit(std::uint64_t version, const std::uint8_t* pixels,
                             int width, int height, int pitch,
                             const std::uint64_t* rowVersions)
    {
        std::lock_guard lock(mutex_);
        if (width != width_ || height != height_)
            return FrameOutputStatus::resize;
        if (failed_)
            return FrameOutputStatus::failed;
        if (!window_)
            return FrameOutputStatus::queued;
        if (pixels && rowVersions && (!haveFrame_ || version != frameVersion_))
        {
            // Compare against this buffer's version, which may predate several
            // dropped or superseded frames. Each buffer keeps the rows it owns.
            const auto row = static_cast<std::size_t>(width) * 4;
            const bool resized = pending_.width != width || pending_.height != height;
            pending_.pixels.resize(row * height);
            pending_.rows.assign(rowVersions, rowVersions + height);
            if (resized && static_cast<int>(row) == pitch)
                std::memcpy(pending_.pixels.data(), pixels, pending_.pixels.size());
            else
                for (int y = 0; y < height; ++y)
                    if (resized || rowVersions[y] > pending_.version)
                        std::memcpy(pending_.pixels.data() + row * y,
                                    pixels + static_cast<std::size_t>(pitch) * y, row);
            if (dirty_)
                ++replaced_;
            pending_.width = width;
            pending_.height = height;
            pending_.version = version;
            frameVersion_ = version;
            haveFrame_ = true;
            dirty_ = true;
            ready_.notify_one();
        }
        return posted_ ? FrameOutputStatus::ready : FrameOutputStatus::queued;
    }

    void fail()
    {
        std::lock_guard lock(mutex_);
        workerFailed_ = failed_ = true;
    }

    void close()
    {
        std::lock_guard lock(mutex_);
        closed_ = true;
        ready_.notify_one();
    }

    void run()
    {
        std::uint64_t activeVersion = 0;
        Window activeWindow;
        std::unique_ptr<WindowRenderer> renderer;
        CapturedFrame upload;
        using Clock = std::chrono::steady_clock;
        auto sampleStarted = Clock::now();
        unsigned postedCount = 0;
        long long maxPostUs = 0;
        for (;;)
        {
            Window window;
            std::uint64_t version;
            bool draw;
            {
                std::unique_lock lock(mutex_);
                ready_.wait(lock, [&] { return closed_ || dirty_ ||
                                              surfaceVersion_ != activeVersion; });
                if (closed_)
                    return;
                version = surfaceVersion_;
                window = window_;
                draw = dirty_ && haveFrame_ && window;
                if (draw)
                    std::swap(pending_, upload);
                dirty_ = false;
            }

            if (version != activeVersion)
            {
                renderer.reset();
                activeWindow = std::move(window);
                activeVersion = version;
            }
            if (!draw || !activeWindow)
                continue;

            if (!renderer)
            {
                renderer = std::make_unique<WindowRenderer>();
                if (!renderer->open(activeWindow.get()))
                    renderer.reset();
            }
            const auto postStarted = Clock::now();
            const bool posted = renderer && renderer->post(upload);
            const auto now = Clock::now();
            const auto postUs = static_cast<long long>(
                std::chrono::duration_cast<std::chrono::microseconds>(now - postStarted).count());
            if (posted)
                ++postedCount;
            if (postUs > maxPostUs)
                maxPostUs = postUs;
            const auto elapsed = std::chrono::duration_cast<std::chrono::milliseconds>(
                now - sampleStarted).count();
            unsigned replaced = 0;
            {
                std::lock_guard lock(mutex_);
                if (surfaceVersion_ == version)
                {
                    posted_ = posted;
                    failed_ = !posted;
                }
                if (elapsed >= 10000)
                    replaced = std::exchange(replaced_, 0u);
            }
            if (elapsed >= 10000)
            {
                __android_log_print(ANDROID_LOG_INFO, "kizuna-krkr",
                    "texture posted=%u replaced=%u interval_ms=%lld longest_post_us=%lld",
                    postedCount, replaced, static_cast<long long>(elapsed), maxPostUs);
                sampleStarted = now;
                postedCount = 0;
                maxPostUs = 0;
            }

        }
    }

private:
    std::mutex mutex_;
    std::condition_variable ready_;
    Window window_;
    CapturedFrame pending_;
    unsigned replaced_ = 0;
    std::uint64_t surfaceVersion_ = 0;
    std::uint64_t frameVersion_ = 0;
    int width_ = 0;
    int height_ = 0;
    bool haveFrame_ = false;
    bool dirty_ = false;
    bool posted_ = false;
    bool failed_ = false;
    bool workerFailed_ = false;
    bool closed_ = false;
};

std::mutex registryMutex;
std::unordered_map<std::uint64_t, std::shared_ptr<FrameOutput>> outputs;

std::shared_ptr<FrameOutput> lookup(std::uint64_t token)
{
    std::lock_guard lock(registryMutex);
    const auto found = outputs.find(token);
    return found == outputs.end() ? nullptr : found->second;
}
}

krkrsdl3::FrameOutputStatus krkrsdl3::TVPSubmitAndroidFrame(
    std::uint64_t token, std::uint64_t version, const std::uint8_t* pixels,
    int width, int height, int pitch, const std::uint64_t* rowVersions)
{
    try
    {
        auto output = lookup(token);
        return output ? output->submit(version, pixels, width, height, pitch, rowVersions)
                      : FrameOutputStatus::unavailable;
    }
    catch (...)
    {
        return FrameOutputStatus::failed;
    }
}

extern "C" JNIEXPORT jboolean JNICALL
Java_com_kizuna_engine_KrkrTextureChannel_nativeSurface(
    JNIEnv* env, jobject, jlong token, jobject surface, jint width, jint height)
{
    try
    {
        Window window;
        if (surface)
        {
            auto* native = ANativeWindow_fromSurface(env, surface);
            if (!native)
                return JNI_FALSE;
            window.reset(native, WindowRelease{});
        }

        auto output = lookup(token);
        if (!output && window)
        {
            output = std::make_shared<FrameOutput>();
            {
                std::lock_guard lock(registryMutex);
                outputs.emplace(token, output);
            }
            try
            {
                std::thread([output] {
                    try { output->run(); }
                    catch (...) { output->fail(); }
                }).detach();
            }
            catch (...)
            {
                std::lock_guard lock(registryMutex);
                outputs.erase(token);
                return JNI_FALSE;
            }
        }
        if (output)
            output->update(std::move(window), width, height);
        return output ? JNI_TRUE : JNI_FALSE;
    }
    catch (...)
    {
        return JNI_FALSE;
    }
}

extern "C" JNIEXPORT void JNICALL
Java_com_kizuna_engine_KrkrTextureChannel_nativeClose(JNIEnv*, jobject, jlong token)
{
    std::shared_ptr<FrameOutput> output;
    {
        std::lock_guard lock(registryMutex);
        if (const auto found = outputs.find(token); found != outputs.end())
        {
            output = std::move(found->second);
            outputs.erase(found);
        }
    }
    if (output)
        output->close();
}
