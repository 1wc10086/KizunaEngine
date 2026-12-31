// Package engine 是 PC-98 UK2 运行时（AyPio "SOSAR SYSTEM"）的 Go 移植。
//
// 数据段偏移常量全部来自参考实现的 ds.rs；每个常量保留原来的线性地址，
// 方便与 UK2.EXE 的反汇编（word_2901C 之类）逐行对照。
package engine

// dsBase 是原版数据段的线性加载地址（seg dseg）。
const dsBase = 0x23610

// l 把 IDA 列表里的线性地址换算成数据段偏移。
func l(linear uint32) uint16 { return uint16(linear - dsBase) }

// ---- interpreter ----
// word_271A6: current MES program counter.
const MES_PC uint16 = 0x271A6 - dsBase

// word_271A8: current MES length.
const MES_LEN uint16 = 0x271A8 - dsBase

// word_271AA: MES buffer stack depth (bytes used by outer programs).
const MES_STACK uint16 = 0x271AA - dsBase

// word_2716A: last operand numeric width (1 = word, 0 = byte).
const OPERAND_WORD uint16 = 0x2716A - dsBase

// word_2716C: last operand kind (0 = number, 1 = string, 2 = large string).
const OPERAND_KIND uint16 = 0x2716C - dsBase

// word_2716E/word_27170: far pointer to the class-2 local table.
const LOCAL_TABLE uint16 = 0x2716E - dsBase

// dword_29076: current MES record (T0 slots at +0, count at +1A4).
const MES_RECORD uint16 = 0x29076 - dsBase

// word_2907E: condition flag of the last L-family test.
const COND_FLAG uint16 = 0x2907E - dsBase

// word_26714: class-0 immediate scratch word.
const IMM_SCRATCH uint16 = 0x26714 - dsBase

// word_26EE7/word_26EE9: 32-bit expression accumulator (DS:38D7).
const ACC_LO uint16 = 0x26EE7 - dsBase
const ACC_HI uint16 = 0x26EE9 - dsBase

// DS:3106 inline string assembly buffer.
const INLINE_BUF uint16 = 0x3106
const SYSTEM_WORDS uint16 = 0x3B62
const LARGE_STRINGS uint16 = 0x3B9C
const FIXED_STRINGS uint16 = 0x5312
const INDEXED_8 uint16 = 0x56B4
const INDEXED_5 uint16 = 0x57B4
const GLOBAL_SLOTS uint16 = 0x5A12
const INDIRECT_TABLE uint16 = 0x2B8

// unk_28ECC: current MES name; unk_28EDA: J3/restart MES name.
const CUR_MES_NAME uint16 = 0x28ECC - dsBase
const NEXT_MES_NAME uint16 = 0x28EDA - dsBase

// word_28FCA: two-character opcodes enabled.
const OPCODES_ENABLED uint16 = 0x28FCA - dsBase

// word_25DE0: CTRL+GRPH+SHIFT abort request.
const ABORT uint16 = 0x25DE0 - dsBase

// word_23B64: skip interpreter pre-instruction service.
const SKIP_SERVICE uint16 = 0x23B64 - dsBase

// ---- window objects ----
// dword_23B72: far pointer to the object pointer array (70 entries).
const OBJ_TABLE uint16 = 0x23B72 - dsBase

// word_2901C: live object count.
const OBJ_COUNT uint16 = 0x2901C - dsBase

// word_23B6E/70: MAKE_WIN.TAB template records, count word_28FEA.
const TEMPLATES uint16 = 0x23B6E - dsBase
const TEMPLATE_COUNT uint16 = 0x28FEA - dsBase

// word_28FF4: id of the top object after the last composition.
const TOP_OBJECT uint16 = 0x28FF4 - dsBase

// byte_28FE9 / byte_28FE8: object the interpreter waits on (W7/WF/WI).
const WAIT_OBJECT uint16 = 0x28FE9 - dsBase
const WAIT_FLAG uint16 = 0x28FE8 - dsBase

// word_28FEE: wait mode (0 page wait, 1 WI, 2 released).
const WAIT_MODE uint16 = 0x28FEE - dsBase

// word_2713E: text finished flag.
const TEXT_DONE uint16 = 0x2713E - dsBase

// word_29006: force redraw of unchanged cells.
const FORCE_REDRAW uint16 = 0x29006 - dsBase

// word_2900E: which of the two cell-owner maps is current.
const CELL_MAP_SEL uint16 = 0x2900E - dsBase

// DS:59D0: two far pointers to 40x25 cell-owner maps.
const CELL_MAPS uint16 = 0x59D0
const W_29008 uint16 = 0x29008 - dsBase
const FRAME_STYLE uint16 = 0x29010 - dsBase
const W_29004 uint16 = 0x29004 - dsBase
const W_29002 uint16 = 0x29002 - dsBase
const W_29000 uint16 = 0x29000 - dsBase
const W_29012 uint16 = 0x29012 - dsBase
const W_29014 uint16 = 0x29014 - dsBase
const W_29016 uint16 = 0x29016 - dsBase
const W_29018 uint16 = 0x29018 - dsBase
const W_2901A uint16 = 0x2901A - dsBase
const W_28FC4 uint16 = 0x28FC4 - dsBase
const W_28FC6 uint16 = 0x28FC6 - dsBase
const W_28FCC uint16 = 0x28FCC - dsBase
const W_28FEC uint16 = 0x28FEC - dsBase
const W_28FF0 uint16 = 0x28FF0 - dsBase
const W_28FF2 uint16 = 0x28FF2 - dsBase
const W_28FF8 uint16 = 0x28FF8 - dsBase
const W_28FFA uint16 = 0x28FFA - dsBase
const W_28FFC uint16 = 0x28FFC - dsBase
const W_28FFE uint16 = 0x28FFE - dsBase
const W_2900A uint16 = 0x2900A - dsBase
const W_2900C uint16 = 0x2900C - dsBase
const W_27140 uint16 = 0x27140 - dsBase
const W_27144 uint16 = 0x27144 - dsBase
const W_27152 uint16 = 0x27152 - dsBase

// word_23A5E: text speed (0 = normal, 1000 = instant).
const TEXT_SPEED uint16 = 0x23A5E - dsBase

// Window frame chip image (win.pdt1) and frame parts (win_disp.pdt1).
const WIN_CHIPS uint16 = 0x28FDC - dsBase
const WIN_DISP_CHIPS uint16 = 0x28FD4 - dsBase

// word_2710A: glyph drawing style.
const GLYPH_STYLE uint16 = 0x2710A - dsBase

// Text colours: word_28FBE shadow, word_28FC0 outline, word_28FC2 body.
const TEXT_SHADOW uint16 = 0x28FBE - dsBase
const TEXT_OUTLINE uint16 = 0x28FC0 - dsBase
const TEXT_COLOUR uint16 = 0x28FC2 - dsBase

// word_25D1E: glyph raster op (1..4).
const GLYPH_OP uint16 = 0x25D1E - dsBase

// word_25D20: last glyph was single-byte.
const GLYPH_HALF uint16 = 0x25D20 - dsBase

// far pointer to the half-width font captured from kana.pdt1.
const ANK_FONT uint16 = 0x25D22 - dsBase
const ANK_FONT_DATA uint16 = 0x5F2A

// dword at DS:F2 -> hankaku to zenkaku table.
const ZENKAKU_TABLE uint16 = 0x23702 - dsBase

// DS:2716 colour remap used by glyph drawing.
const GLYPH_COLOUR_MAP uint16 = 0x2716

// ---- graphics ----
// word_29085 display page, word_29083 access page.
const DISPLAY_PAGE uint16 = 0x29085 - dsBase
const ACCESS_PAGE uint16 = 0x29083 - dsBase

// DS:67C current palette, DS:69C + n*32 COLOR.TBL banks.
const PALETTE uint16 = 0x67C
const PALETTE_BANKS uint16 = 0x69C
const PALETTE_BANK_COUNT uint16 = 0x23DEC - dsBase
const PALETTE_LOCK uint16 = 0x23DEE - dsBase

// word_25DC4: PDT loads copy their palette into bank 1.
const PDT_PALETTE uint16 = 0x25DC4 - dsBase

// word_29F54/52/50/4E: last PDT rectangle (left, right, top, bottom).
const PDT_LEFT uint16 = 0x29F54 - dsBase
const PDT_RIGHT uint16 = 0x29F52 - dsBase
const PDT_TOP uint16 = 0x29F50 - dsBase
const PDT_BOTTOM uint16 = 0x29F4E - dsBase

// unk_23B78: current background PDT name.
const BG_NAME uint16 = 0x23B78 - dsBase

// word_25C54: EMS in use.
const EMS_ACTIVE uint16 = 0x25C54 - dsBase
const EMS_WANTED uint16 = 0x25C56 - dsBase

// ---- input ----
const MOUSE_X uint16 = 0x25D00 - dsBase
const MOUSE_Y uint16 = 0x25D02 - dsBase
const MOUSE_MIN_X uint16 = 0x25D04 - dsBase
const MOUSE_MAX_X uint16 = 0x25D06 - dsBase
const MOUSE_MIN_Y uint16 = 0x25D08 - dsBase
const MOUSE_MAX_Y uint16 = 0x25D0A - dsBase
const MOUSE_DIV_X uint16 = 0x25D0C - dsBase
const MOUSE_DIV_Y uint16 = 0x25D0E - dsBase
const MOUSE_MUL_X uint16 = 0x25D10 - dsBase
const MOUSE_MUL_Y uint16 = 0x25D12 - dsBase
const MOUSE_PREV_RIGHT uint16 = 0x25D1A - dsBase
const MOUSE_PREV_LEFT uint16 = 0x25D1C - dsBase

// word_294F7 left held, word_29505 right held.
const LEFT_HELD uint16 = 0x294F7 - dsBase
const RIGHT_HELD uint16 = 0x29505 - dsBase

// Press/release event counters.
const LEFT_PRESSES uint16 = 0x294F9 - dsBase
const LEFT_RELEASES uint16 = 0x294FB - dsBase
const RIGHT_PRESSES uint16 = 0x29507 - dsBase
const RIGHT_RELEASES uint16 = 0x29509 - dsBase
const LEFT_PRESS_X uint16 = 0x294FD - dsBase
const LEFT_PRESS_Y uint16 = 0x294FF - dsBase
const LEFT_RELEASE_X uint16 = 0x29501 - dsBase
const LEFT_RELEASE_Y uint16 = 0x29503 - dsBase
const RIGHT_PRESS_X uint16 = 0x2950B - dsBase
const RIGHT_PRESS_Y uint16 = 0x2950D - dsBase
const RIGHT_RELEASE_X uint16 = 0x2950F - dsBase
const RIGHT_RELEASE_Y uint16 = 0x29511 - dsBase

// byte_294F0: event counter lifetime in vsyncs.
const EVENT_LIFETIME uint16 = 0x294F0 - dsBase
const PRESS_TIMER uint16 = 0x29256 - dsBase
const RELEASE_TIMER uint16 = 0x29254 - dsBase

// word_294F3: software cursor shown; word_25CFE: cursor mode.
const CURSOR_SHOWN uint16 = 0x294F3 - dsBase
const CURSOR_SHOWN2 uint16 = 0x294F1 - dsBase
const CURSOR_MODE uint16 = 0x25CFE - dsBase
const CURSOR_ENABLED uint16 = 0x25CFA - dsBase
const CURSOR_SHAPE uint16 = 0x25CFC - dsBase
const CURSOR_FRAME uint16 = 0x25CF8 - dsBase
const CURSOR_FRAMES uint16 = 0x25CF6 - dsBase
const CURSOR_ANIM_RATE uint16 = 0x25CF4 - dsBase
const CURSOR_ANIM_COUNT uint16 = 0x25CEE - dsBase
const CURSOR_DATA uint16 = 0x83A
const CURSOR_SIZE uint16 = 0x501

// DS:6960: key-down table indexed by PC-98 scan code.
const KEY_TABLE uint16 = 0x6960

// DS:265A: scan code to ASCII table.
const KEY_ASCII uint16 = 0x265A

// word_25DE4: cursor-key/Return/Space/ESC input enabled.
const KEYS_ENABLED uint16 = 0x25DE4 - dsBase

// ---- timers ----
const TICKS uint16 = 0x2925A - dsBase
const TIMER_A uint16 = 0x29258 - dsBase
const FRAME_TIMER uint16 = 0x29252 - dsBase

// ---- map ----
const ENTITIES uint16 = 0x23B60 - dsBase
const ENTITY_COUNT uint16 = 0x23B5E - dsBase
const PLAYER uint16 = 0x2715E - dsBase
const LAST_MAP uint16 = 0x23B8A - dsBase
const INTERACT_ID uint16 = 0x2713C - dsBase
const MAP_EVENT uint16 = 0x2714E - dsBase
const FRAME_COUNTER uint16 = 0x2713A - dsBase
const FRAME_DELAY uint16 = 0x27138 - dsBase
const MAP_ACTIVE uint16 = 0x27148 - dsBase
const MAP_CELL_SEL uint16 = 0x27154 - dsBase
const MAP_CELLS uint16 = 0x3B52
const CHIP_BASE uint16 = 0x27110 - dsBase
const CHIP_OVERLAY uint16 = 0x27114 - dsBase
const SHARED_TILES uint16 = 0x27118 - dsBase

// ---- files ----
const SAVE_NAMES uint16 = 0x590C
const SAVE_COMMENT uint16 = 0x28EF4 - dsBase
const SAVE_DATE uint16 = 0x28EE8 - dsBase
const ENTITY_FILE uint16 = 0x2711C - dsBase
