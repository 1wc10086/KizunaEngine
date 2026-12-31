//---------------------------------------------------------------------------
// 离屏自动化测试宿主接口
//
// 桌面 SDL3 环境实现（environ/sdl3/sdl3_autotest.cpp）：整帧呈现缓存、按帧步进、
// 合成输入注入与整帧导出，供 tests/ 下的脚本宿主与命令行开关使用。
// 由 ENABLE_AUTOTEST 控制是否编入（根 CMakeLists.txt）；关闭时下面的声明换成
// 头文件内的空实现，调用点无需 #ifdef，主循环与送显路径不留任何运行时代价。
// 引擎其它部分不依赖本接口的行为。
//---------------------------------------------------------------------------
#ifndef PlatformAutoTestH
#define PlatformAutoTestH

#include <cstdint>
#include <vector>
#include "tjsTypes.h"

#if defined(_KRKRSDL3_USE_SDL3) && !defined(_KRKRSDL3_OHOS) && defined(_KRKRSDL3_AUTOTEST)

namespace krkrsdl3
{
// 解析 -offscreen / -silent / -frames / -dump / -at_harness，
// 需在窗口与音频初始化之前调用
void TVPAutoTestSetup();
// 本次运行是否真的用到了测试宿主（任一开关给出、或脚本预约过抓帧）。
// 主循环与送显路径只保留这一个判断：普通进游戏恒假，
// ENABLE_AUTOTEST=OFF 时它是 inline 常量 false，判定整块消失。
bool TVPAutoTestActive();
bool TVPAutoTestOffscreen();
bool TVPAutoTestSilent();
// 呈现帧数上限，0 表示不限（-frames=N）
tjs_uint64 TVPAutoTestFrameBudget();
// 结束时导出最后一帧的路径（-dump=PATH），空串表示不导出
const char* TVPAutoTestDumpPath();

// 预约抓取下一帧；只有预约后送显的那一帧才会被回读缓存
void TVPAutoTestArmCapture();
bool TVPAutoTestCapturePending();
void TVPAutoTestReleaseFrame();
// 送显入口：已预约时经渲染后端的 LockTexture 取走这一帧（各后端统一走这条通路）
void TVPAutoTestCaptureTexture(void* texture, int width, int height);
// 软件后端的直通入口：绘制缓冲已是 CPU 像素，省掉"先拷进窗口贴图再回读"的整帧拷贝。
// 返回 true 表示这一帧已被收下（调用方不必再上传窗口贴图）。
bool TVPAutoTestCapturePixels(const uint8_t* pixels, int width, int height, int pitch);
// 最近一次缓存帧的像素（RGBA 字节序，与引擎内部位图一致）
bool TVPAutoTestGetFrame(std::vector<uint8_t>& pixels, tjs_int& width, tjs_int& height,
                         tjs_int& pitch);
// 借用缓存帧的像素指针（不拷贝，省掉整帧 memcpy）。指针在下一帧被缓存前有效，
// 调用方必须在本线程用完即弃；所有抓帧都在引擎线程上发生。
bool TVPAutoTestFrameView(const uint8_t** pixels, tjs_int& width, tjs_int& height,
                          tjs_int& pitch);
// 内容版本：像素真的变化才自增，尺寸变化也算一次。宿主用它判断"这一帧是不是
// 和上次交付的一样"，比重新计算像素指纹便宜几个数量级。
tjs_uint64 TVPAutoTestFrameVersion();
// Shares the same lifetime as FrameView. One update generation per pixel row.
const std::uint64_t* TVPAutoTestRowVersions();
// 缓存帧的尺寸（不拷贝像素）。游戏切换分辨率时像素可能完全一样（黑→黑），
// 宿主仅凭内容版本会漏掉尺寸变化，所以 compose 先用它比较宽高。
bool TVPAutoTestFrameSize(tjs_int& width, tjs_int& height);
// 把最近一次缓存帧写成图片（扩展名 png / bmp）
bool TVPAutoTestSaveFrame(const char* path);
// 缓存帧的 RGB 指纹（FNV-1a，无帧为 0）与平均亮度 0-255（无帧为 -1）
tjs_uint64 TVPAutoTestChecksum();
tjs_int TVPAutoTestBrightness();
// 已呈现帧计数（每次送显加一）
tjs_uint64 TVPAutoTestFrameCount();
void TVPAutoTestNoteFrame();
// 立即跑完 count 个完整帧（与模态窗口同一驱动路径），返回实际跑过的帧数
tjs_int TVPAutoTestStepFrames(tjs_int count);
// 游戏正常启动之后执行 -at_harness=PATH 指定的脚本宿主（TJS）
void TVPAutoTestRunHarness();

// 合成输入注入：坐标是窗口像素坐标，与真实鼠标事件的解释方式一致
void TVPAutoTestWarpMouse(tjs_int x, tjs_int y);
// button：0 左键 / 1 右键 / 2 中键
void TVPAutoTestMouseButton(bool down, tjs_int button, tjs_int x, tjs_int y);
void TVPAutoTestMouseWheel(tjs_int x, tjs_int y, float dx, float dy);
// 键名用 SDL 扫描码名（A / F1 / RETURN / SPACE / LEFT ...）
bool TVPAutoTestKeyDown(const char* key, bool down);
void TVPAutoTestTextInput(const char* utf8);
// 最近一次注入/导出的失败原因，无失败为空串
const char* TVPAutoTestLastError();
// 记录失败原因，供宿主（krkr.cpp 的 open）在 SDL_AppInit 失败时上报给 UI。
// SDL_AppInit 里每个失败点都必须先写原因再返回 SDL_APP_FAILURE，
// 否则宿主只能拿到笼统的 "SDL AppInit failed"，真机排障无从下手。
void TVPAutoTestSetLastError(const char* reason);
} // namespace krkrsdl3

#else

// 未编入测试宿主：保持同名入口，全部内联成空操作
namespace krkrsdl3
{
inline void TVPAutoTestSetup() {}
inline bool TVPAutoTestActive() { return false; }
inline bool TVPAutoTestOffscreen() { return false; }
inline bool TVPAutoTestSilent() { return false; }
inline tjs_uint64 TVPAutoTestFrameBudget() { return 0; }
inline const char* TVPAutoTestDumpPath() { return ""; }
inline void TVPAutoTestArmCapture() {}
inline bool TVPAutoTestCapturePending() { return false; }
inline void TVPAutoTestReleaseFrame() {}
inline void TVPAutoTestCaptureTexture(void*, int, int) {}
inline bool TVPAutoTestCapturePixels(const uint8_t*, int, int, int) { return false; }
inline bool TVPAutoTestGetFrame(std::vector<uint8_t>&, tjs_int&, tjs_int&, tjs_int&)
{
    return false;
}
inline bool TVPAutoTestFrameView(const uint8_t**, tjs_int&, tjs_int&, tjs_int&)
{
    return false;
}
inline tjs_uint64 TVPAutoTestFrameVersion() { return 0; }
inline const std::uint64_t* TVPAutoTestRowVersions() { return nullptr; }
inline bool TVPAutoTestFrameSize(tjs_int&, tjs_int&) { return false; }
inline bool TVPAutoTestSaveFrame(const char*) { return false; }
inline tjs_uint64 TVPAutoTestChecksum() { return 0; }
inline tjs_int TVPAutoTestBrightness() { return -1; }
inline tjs_uint64 TVPAutoTestFrameCount() { return 0; }
inline void TVPAutoTestNoteFrame() {}
inline tjs_int TVPAutoTestStepFrames(tjs_int) { return 0; }
inline void TVPAutoTestRunHarness() {}
inline void TVPAutoTestWarpMouse(tjs_int, tjs_int) {}
inline void TVPAutoTestMouseButton(bool, tjs_int, tjs_int, tjs_int) {}
inline void TVPAutoTestMouseWheel(tjs_int, tjs_int, float, float) {}
inline bool TVPAutoTestKeyDown(const char*, bool) { return false; }
inline void TVPAutoTestTextInput(const char*) {}
inline const char* TVPAutoTestLastError() { return "AutoTest host not built (ENABLE_AUTOTEST=OFF)"; }
inline void TVPAutoTestSetLastError(const char*) {}
} // namespace krkrsdl3

#endif

#endif
