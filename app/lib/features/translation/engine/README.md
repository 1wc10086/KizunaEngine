# Translation runtime

Flutter views render state and send commands to `TranslationNotifier`. The
notifier persists files and presets through `SettingsRepository` and delegates
I/O to `TranslationEngine`. The Go playback runtime is not part of translation.

Each `LuaWorker` owns one Lua 5.4 state and, when translating, one document. It
loads modules only from Flutter assets. The `codec` registry selects a format,
retains raw bytes and codec metadata, applies the translated units, and encodes
the result. `translation_engine.lua` decides the batch size, model protocol,
retry strategy, and whether to write output.

The VM's synchronous `host` functions provide JSON, zlib and event reporting.
Lua returns a batch of actions rather than trying to suspend a Lua C frame.
Dart waits for HTTP responses (or a document action), then feeds an ordered
array back to `step`. Responses may arrive out of order on the network, but
Lua receives them in the same order as the requests in its batch.

A task cancellation aborts its HTTP requests and drops later results. Output
staging preserves the input and, for DSK, its PFT companion. Output is not
published before all files are staged; cancellation is ignored once the final
rename has committed. A failed paired rename rolls back any installed member.

Android CI builds the same unmodified Lua release for Linux host tests and the
target Android ABI. Tests exercise the actual Dart/Lua boundary with a fake
model and synthetic scripts; no provider credentials or game data are needed.
