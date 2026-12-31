// Package miscops installs the remaining ShiinaRio window, event, input,
// system, menu, printf and legacy-engine opcodes that the base runtime and
// the text, file, media, graphics and native family packages leave
// unhandled.
//
// # What is registered
//
// Register mirrors OpenShiina's ScnVm.Window.cpp, ScnVm.Events.cpp,
// ScnVm.Misc.cpp, ScnVm.Menus.cpp, ScnVm.Printf.cpp, ScnVm.Engine250.cpp,
// ScnVm.Engine234.cpp, ScnVm.Engine233.cpp and ScnVm.OldEngines.cpp. It
// installs nothing that the base runtime, textops, fileops, mediaops,
// graphicsops or nativeops already registered, and it registers a
// version-specific opcode only when the selected opcode table defines that
// opcode (Machine.Opcodes().HasLayout):
//
//   - Window: 07EE/07EF Get/SetClassLong, 07B2 FindWindow, 07B3 window handle,
//     07BC/07BD Post/SendMessage, 07D1 UpdateWindow, 07D2 ValidateRect,
//     07A8/07A9 Set/GetWindowText, 0960/097E edit-box controls,
//     0778/0776 full screen, 079E/079F maximise box, and the globals
//     076C/076D/078A/0794/07E4 (activate, deactivate, close, Alt+Enter,
//     message hook slot).
//   - Events: 0AF0 WM_TIMER slot, 0AFA/0AFB Set/KillTimer, 0848/0849/084A
//     per-message slot registration — all live: the machine's message slots
//     are the delivery path and one frame hook fires due 0AFA timers.
//   - Misc: 02C1 GlobalMemoryStatus, 03EC DirectInput key with repeat,
//     03ED/03EE 256-byte keyboard device state, 06C3 DirectShow release,
//     0140 CreateProcess.
//   - Menus/utility: 06CC Direct3D 9, 07E5/07E6 background flag, 0A00 screen
//     size, 09DD GetSystemMetrics, 0898/08AC/08C0/08F2/08E8/08FC menu handles,
//     0014 task start value, 030C/030D 16-bit memory, 0390 swap, 09EC
//     GetWindowRect, 0A06 WS_THICKFRAME, 0395 NOT, 0BCC strchr, and the
//     0294/0295 script-slot sorts (qsort and comb sort).
//   - Printf: 02DA wvsprintfA over a dword list, 02DB wsprintfA over the
//     VARGS operands, with native %d/%u/%x/%X/%c/%s semantics (flags - 0 #,
//     width, precision, h/l, 1024-byte cap) over CP932 bytes.
//   - Engine250 (plain): 1072 box blur, 0410 keyboard mode, 077A window
//     size, 02FD/02FE zlib pack/unpack. (0113 is fileops'; 009C's glyph is
//     the text family's.)
//   - Engine234 (plain, plus <236): 0502 fade-screen, 0A28 game folder,
//     0A5C MMX query, and the PolledOld loop wrapping
//     0456/0458/03BD/03BC/03B6/05B9/06E8 below v2.36.
//   - Engine233 (plain): 0263 gosub-by-index, 073E display mode, 07C6 engine
//     flag, 08CA/08D4 menu bar, 004A/004B/004C CPU pause values, 050A
//     crossfade. (<236: 0190 DLL load, 0A29/0A2A folder paths, 073A
//     DirectShow, 0580 window-movie seek, 0581 loop count, 0654 setting,
//     and the 06DD/06DE/06E0 music delegates; <240: FDF2/FDFC/FE06/FE10
//     operand reads, 0532/0533/0534 MI4 bitmaps, 07BE WaitMessage. 0029 is
//     the runtime core's SleepOld; the 0578-057F/09CF window movie is
//     mediaops'.)
//   - OldEngines (plain): 0191 DLL-by-name call (GetFreeDiskSpace only),
//     03CA/03CB performance counter, 0474/0475 click slots, 050C rectangle
//     crossfade, 053C ScrollWindowEx, 077C SetWindowPos, 08A2/08B6 popup
//     menu. (Flag files 0138-013B, 0119 and 0A3D are fileops'; 0064/0065/
//     007A/00AA/00AE are textops'; 06EB is mediaops'.)
//
// Version boundaries follow the opcode tables automatically. In particular
// 07EE/07EF begin at v2.11, 03EC at v2.15, 02C1 at v2.16, 030C/030D at v2.18,
// 0014 at v2.30, 06CC at v2.49 and 0A06 only at v2.50 (0778 at v2.47,
// 0848-084A and 0294/0295 at v2.44, 03ED/03EE/0BCC at v2.33). The <236
// families (PolledOld, the Register234 opcodes) register for versions
// 0..235 and the <240 ones for 0..239, consulted in that order exactly as
// native HandlerFor consults them. Opcodes absent from a version's table
// are not registered at all.
//
// # Already handled elsewhere
//
// ScnVm.Input.cpp's 03E8, 03E9, 03EA, 03EB, 03F2, 044C, 0456, 0457, 0458,
// 0459, 0460, 0461, 046A and 0492 are runtime handlers (0456/0458 are
// PolledOld-wrapped below v2.36, which delegates back to them);
// ScnVm.System.cpp's 00FA/00FD/00FE/00FF, 02BC/02BD, 03C0/03C2, 049C/049D,
// 06A4/06BA/06BB/06C2, 073F, 0780, 07E8, 09E2 and 09F6 are runtime handlers;
// ScnVm.Misc.cpp's 00CE-00D1 and 0A30/0A31 are fileops handlers; 0136
// (Window) and 012D (Menus) are fileops handlers; 0028/0029 (SleepOld), the
// 03BB/03BC/03BE stopwatch, 0500 and 04BD are runtime handlers; the music
// stream opcodes (06D6-06F0 incl. 06E8/06EB) and the pre-2.40 window movie
// (0578-057F, 09CF, and 0580/0581 for 234..239) are mediaops handlers.
// miscops never replaces any of them except through the documented
// version-range wrappers that delegate to the captured base handler.
//
// # Runtime and host gaps kept explicit
//
//   - Timers and message slots fire: 0849 registrations are mirrored into
//     Machine.RegisterMessageSlot (Machine.MessageHook delivers them), and
//     one AddFrameHook per Machine fires due 0AFA timers at the
//     PumpMessages points — MessageHook(WM_TIMER, id, 0) first, else the
//     0AF0 slot run synchronously, as ScnVm::FireTimers does. 0848 clears
//     every registration miscops mirrored (slots registered directly on
//     the machine by other code are not miscops' to clear).
//   - 0294/0295 run their comparator through
//     Machine.RunSlotSyncPreservingQuit, which mirrors native's
//     save/restore of QuitRequested around RunSlotSync. The native direct
//     compare16 fast path is not taken (miscops cannot see nativeops'
//     routine table to prove a slot is that routine), so a compare16 sort
//     re-runs the slot per comparison: same result, slower.
//   - 07D1 calls Machine.NotePaint + ShowFrame on every execution. Native
//     counts a paint only when Paint() actually painted; the Go machine
//     has no invalid-region queue, so 03BD -- whose base handler observes
//     NotePaint -- may wait one extra frame after a no-op UpdateWindow.
//   - 07BC/07BD offer every posted message to Machine.WindowMessage, then
//     quit on WM_CLOSE/WM_DESTROY. Native's opcode form only quits on
//     close and never reaches the hooks; a posted message is
//     indistinguishable from a host one once queued, hence the dispatch.
//   - 079E/079F are no-ops in native too (they evaluate nothing); 07D2
//     evaluates and drops, as native does.
//   - PolledOld waits, it does not cache: a second poll in one frame
//     returns StatusWait and the instruction re-reads fresh next frame
//     (native returns 3 with PC rewound; no value is stored or replayed).
//     03BD's special round/PC rule is ported with Machine.Rounds() as the
//     round counter. The wrappers delegate to the handler captured at
//     Register time via Machine.HandlerFor, so mediaops must be registered
//     before miscops for 05B9/06E8 to be wrapped — the session does so.
//   - 0502's start level comes from engine global 0x4880D8 (the last 0500
//     level, 256/never when unset, read as 255), and the fade writes
//     surface 0 through the render package's 24-bit ShowAtLevel, the same
//     limit as the runtime's 0500. 050A/050C crossfade raw surface bytes
//     exactly as native, at any depth.
//   - 0532's MI4 files are decoded by a port of formats/Mi4.cpp in mi4.go
//     (v2 coding first, v1 on failure). 0534 writes through the raw
//     surface descriptor, clipped, and presents when its target is 0.
//   - 06DD/06DE below v2.36 delegate to mediaops' instant fade targets:
//     native's stepped FadeOld lives in mediaops' private stream state.
//     06E0 delegates likewise (its base semantics already match). 0581
//     delegates for 234..239 and answers -1 (closed) below, where the
//     window-movie loop count is mediaops-private. 0579 still waits
//     through mediaops' waitMovie where native returns started.
//   - 0191 answers only GetFreeDiskSpace (64 GB into b[990]/b[991]); any
//     other library function is a script error, as native's throw is.
//     Popup menus (08A2/08B6) are handles nothing shows, like the menu
//     bar: no item is ever chosen and native's menu-closed message never
//     arrives. 053C presents the rectangle's surface whole (the Go
//     machine has no invalid-region queue).
//   - 07E5/07E6 update engine global 0x13B43D0, but the runtime's already
//     registered 07E8 answers from Config.Background and has no setter. A
//     session cannot make 07E8 observe the toggle without a runtime change.
//   - 0A00 sets the runtime's reserved client-width stand-in
//     (engine global 0x13B44E4), so 0456/0457/0492 and Machine.ClientWidth use
//     the new width. Machine.ClientHeight has no such stand-in; it stays the
//     configured screen height. Colour depth, the surface-retention bit and
//     the separate-window bit are not applied.
//   - 03EC/03ED/03EE read Host.Active/Host.KeyDown and Host.Milliseconds
//     directly. Runtime's unexported keyDown also folds queued PostInput
//     events; those are not visible here.
//   - Controls (0960/097E), the menu bar (0898/08AC/08C0/08F2/08E8/08FC) and
//     the window frame (079E/079F/0A06) are emulated handles and tables only.
//     The host draws no Win32 control or menu; the game surface and any real
//     window chrome remain Flutter's. Title and full-screen changes go through
//     Host.SetTitle and Host.SetFullScreen.
//
// The package has no cgo, no UI dependency and no external data. It uses only
// the exported runtime Host, memory, engine-global and presentation methods.
//
// # Integration
//
// Call miscops.Register(machine) after runtime.NewMachine and after the
// other family registrations it wraps (session/session.go calls textops,
// graphicsops, fileops, mediaops, then miscops, then nativeops). Register
// is idempotent: a second call on the same Machine leaves the first
// handlers — including the version-range wrappers — in place.
package miscops
