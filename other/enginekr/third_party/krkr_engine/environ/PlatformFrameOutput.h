#pragma once

#include <cstdint>

namespace krkrsdl3
{
// The host may display the texture only after its producer has posted a frame.
enum class FrameOutputStatus : std::uint32_t { unavailable, queued, ready, failed, resize };

#if defined(__ANDROID__)
FrameOutputStatus TVPSubmitAndroidFrame(std::uint64_t token, std::uint64_t version,
    const std::uint8_t* pixels, int width, int height, int pitch,
    const std::uint64_t* rowVersions);
#else
inline FrameOutputStatus TVPSubmitAndroidFrame(std::uint64_t, std::uint64_t,
    const std::uint8_t*, int, int, int, const std::uint64_t*)
{
    return FrameOutputStatus::unavailable;
}
#endif
}
