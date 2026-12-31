# The C ABI the Flutter app opens.
#
# Shared builds produce libenginekr.so / enginekr.dll / libenginekr.dylib, whose file
# name is the contract with Dart/native.dart. iOS has no usable shared library, so
# ENGINEKR_BUILD_SHARED=OFF builds the same adapter as a static archive that Runner
# links directly; the exported symbols are still KzcEngine* so they can coexist
# with the Go bridge's KzEngine* in one process.
if(ENGINEKR_BUILD_SHARED)
    add_library(enginekr_ffi SHARED)
else()
    add_library(enginekr_ffi STATIC)
endif()
target_sources(enginekr_ffi PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/enginekr_ffi.cpp")
# The C ABI itself is a module (include/enginekr/ffi/api.cppm): it is ours, small,
# and every consumer is in this target, so there is no header to keep.
target_sources(enginekr_ffi PRIVATE
    FILE_SET CXX_MODULES
        BASE_DIRS "${CMAKE_CURRENT_SOURCE_DIR}/include"
        FILES "${CMAKE_CURRENT_SOURCE_DIR}/include/enginekr/ffi/api.cppm")
# 崩溃日志是进程级胶水（signal 处理器 + 面包屑），独立于协议/引擎逻辑，
# 保持普通 TU（只 import C ABI 声明，不 import std/std 模块初始化器），
# 静态初始化期也能运行。Windows 的 MSVC 没有
# sigaction/ucontext/dladdr/_Unwind_Backtrace，用同一 ABI 的独立实现。
if(WIN32)
    target_sources(enginekr_ffi PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/crashlog_windows.cpp")
else()
    target_sources(enginekr_ffi PRIVATE "${CMAKE_CURRENT_SOURCE_DIR}/crashlog.cpp")
endif()
target_compile_definitions(enginekr_ffi PRIVATE ENGINE_VERSION="${ENGINEKR_VERSION}")
target_link_libraries(enginekr_ffi PRIVATE enginekr_core)
# The file name is what Dart opens, so it must not gain an ABI suffix:
# libenginekr.so on Android/Linux.
set_target_properties(enginekr_ffi PROPERTIES
    OUTPUT_NAME enginekr
    CXX_VISIBILITY_PRESET hidden
    VISIBILITY_INLINES_HIDDEN ON)

enginekr_apply_common_flags(enginekr_ffi)
if(ANDROID)
    # Flutter loads this library directly. SDL's JNI_OnLoad expects an SDLActivity
    # and must stay private while our Surface bridge is resolved by the JVM.
    set(_android_exports "${CMAKE_CURRENT_SOURCE_DIR}/android.exports")
    target_link_options(enginekr_ffi PRIVATE "LINKER:-z,max-page-size=16384"
        "LINKER:--version-script,${_android_exports}")
    set_property(TARGET enginekr_ffi APPEND PROPERTY LINK_DEPENDS "${_android_exports}")
endif()

# Copies the freshly built library into the Flutter jniLibs tree so Gradle
# packages it. Keeping this as a target means CI only runs
# `cmake --build --target flutter_install` and never repeats ABI path logic.
if(ENGINEKR_FLUTTER_JNILIBS AND ENGINEKR_BUILD_SHARED)
    if(ANDROID)
        set(_enginekr_jni_abi "${ANDROID_ABI}")
    else()
        set(_enginekr_jni_abi "host")
    endif()
    add_custom_target(flutter_install
        COMMAND ${CMAKE_COMMAND} -E make_directory
            "${ENGINEKR_FLUTTER_JNILIBS}/${_enginekr_jni_abi}"
        COMMAND ${CMAKE_COMMAND} -E copy_if_different
            "$<TARGET_FILE:enginekr_ffi>"
            "${ENGINEKR_FLUTTER_JNILIBS}/${_enginekr_jni_abi}/libenginekr.so"
        DEPENDS enginekr_ffi
        COMMENT "Staging libenginekr.so for the Flutter APK (${_enginekr_jni_abi})"
        VERBATIM)
endif()
