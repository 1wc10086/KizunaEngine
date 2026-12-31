cmake_minimum_required(VERSION 3.28)

# KizunaEngine native core (`enginekr`).
#
# Structure and build rules deliberately mirror LiarUtil.Flutter: the tree is split
# into include/ (feature contracts), src/ (feature implementations), utility/
# (shared helpers), third_party/ (the *only* place a non-std header is included) and
# ffi/ (the C ABI the Flutter bridge opens). Every translation unit except the
# vendored third_party tree speaks `import std;`; third_party wraps a C library once
# and everything above it only imports the wrapper module.
#
# Why the strict split matters here: TJS2, XP3, PNG/JPEG/WebP and PCRE2 are all
# pre-existing C/C++ code with their own macros (`TJS_N`, `Bytef`, `pcre2_*`). If a
# feature module included them directly, those macros would leak into our public
# surface and a library upgrade could silently break an unrelated module. Keeping
# them in third_party means one file changes per library, not ten.
# Standard-library BMI is explicitly built from the selected toolchain below.
# CMake's automatic import-std discovery can choose the runner's host library
# while cross-compiling with the Android NDK.
project(KizunaEngineKR
    VERSION 1.0.0
    DESCRIPTION "KiriKiri (krkr) core with a Flutter front end"
    LANGUAGES C CXX)

# 必须在 project() 之后以 CACHE FORCE 关掉自动合成：CMake >= 3.30 在
# project() 时按编译器探测把 CMAKE_CXX_MODULE_STD 初始化为 ON，并在构建期
# 为每个目标合成宿主标准库的 std BMI（@cmake_cxx_std@synth_*）；
# project() 之前的普通变量会被这次初始化覆盖。合成的 BMI 与本工程的
# enginekr_std 目标冲突（Windows 报 module location disagreement，
# Linux 上选到 libstdc++ 的 std.cc 根本编不过）。源码里所有 import std
# 都链 enginekr::std 提供的那一份，不需要 CMake 再合成。
set(CMAKE_CXX_MODULE_STD OFF CACHE BOOL "" FORCE)

# Apple's platform files are Objective-C++ (NSBundle/UIKit/Metal).
if(APPLE)
    enable_language(OBJCXX)
endif()

list(APPEND CMAKE_MODULE_PATH "${CMAKE_CURRENT_SOURCE_DIR}/cmake")

set(CMAKE_CXX_STANDARD 23)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_EXTENSIONS OFF)
# CMake must scan every translation unit for module dependencies; without this the
# imported modules are invisible to the ninja dyndep graph and builds fail with
# "module not found" depending on file order.
set(CMAKE_CXX_SCAN_FOR_MODULES ON)
set(CMAKE_POSITION_INDEPENDENT_CODE ON)
set(CMAKE_EXPORT_COMPILE_COMMANDS ON)

if(NOT CMAKE_BUILD_TYPE AND NOT CMAKE_CONFIGURATION_TYPES)
    set(CMAKE_BUILD_TYPE Release CACHE STRING "Build type" FORCE)
endif()

include(ProjectOptions)
include(StdModule)
include(CompilerSettings)
include(Dependencies)

enginekr_configure_std_module()

add_subdirectory(third_party)
add_subdirectory(utility)
add_subdirectory(src)
add_subdirectory(ffi)

# 兜底再对工程内全部目标显式关掉目标级 CXX_MODULE_STD 属性：CMake 在部分
# 编译器（NDK / brew LLVM）下会为单独链接了某些编译特性或依赖的目标合成 std BMI，
# 形成 enginekr_std@synth_0 与 synth_1 多份同模块 BMI（Disagreement of location）。
# 所有 import std 都只由 enginekr_std 的 FILE_SET CXX_MODULES 提供。
get_property(_enginekr_all_targets DIRECTORY PROPERTY BUILDSYSTEM_TARGETS)
foreach(_dir IN ITEMS third_party third_party/krkr_engine utility src ffi)
    get_property(_sub_targets DIRECTORY "${CMAKE_CURRENT_SOURCE_DIR}/${_dir}" PROPERTY BUILDSYSTEM_TARGETS)
    list(APPEND _enginekr_all_targets ${_sub_targets})
endforeach()
foreach(_tgt IN LISTS _enginekr_all_targets)
    get_target_property(_aliased ${_tgt} ALIASED_TARGET)
    if(NOT _aliased)
        set_property(TARGET ${_tgt} PROPERTY CXX_MODULE_STD OFF)
    endif()
endforeach()

if(ENGINEKR_BUILD_TESTS AND EXISTS "${CMAKE_CURRENT_SOURCE_DIR}/tests/CMakeLists.txt")
    enable_testing()
    add_subdirectory(tests)
endif()
