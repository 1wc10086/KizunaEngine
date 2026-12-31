package diag

// 稳定错误码表（yuris 命名空间）。
//
// 码是数据：可计数、可进 golden、可直链 docs/divergences。
// 新增码必须同时进 AllCodes；唯一性由测试守卫。
// 与参考实现（yu-format/code.rs + yu-rt/code.rs）逐项一致。

// 格式边界（.ybn 家族解码）。
const (
	CodeMagic          = "fmt.magic"
	CodeVersion        = "fmt.version"
	CodeTruncated      = "fmt.truncated"
	CodeCount          = "fmt.count"
	CodeLimit          = "fmt.limit"
	CodeYbnUnsupported = "fmt.ybn.unsupported"
	CodeYbnKey         = "fmt.ybn.key"
	CodeYbnArgs        = "fmt.ybn.args"
	CodeYbnOpcode      = "fmt.ybn.opcode"
	CodeYbnLayout      = "fmt.ybn.layout"
	CodeYscfField      = "fmt.yscf.field"
	CodeYsvField       = "fmt.ysv.field"
	CodeYstlField      = "fmt.ystl.field"
	CodeCodecInvalid   = "fmt.codec.invalid"
	CodeCodecName      = "fmt.codec.name"
	CodeYssdCodec      = "fmt.yssd.codec"
	CodeYcgCodec       = "fmt.ycg.codec"
	CodeYcgUnsupported = "fmt.ycg.unsupported"
)

// 表装载边界（A5：缺表拒绝启动）。
const (
	CodeTableMissing     = "table.missing"
	CodeTableIncomplete  = "table.incomplete"
	CodeTableBadMagic    = "table.bad_magic"
	CodeTableVersion     = "table.version"
	CodeTableReference   = "table.reference"
	CodeTableUnsupported = "table.unsupported"
	CodeTableFallback    = "table.fallback"
)

// 运行核边界。
const (
	CodeCmdUnimplemented = "rt.cmd.unimplemented"
	CodeCmdAlignedStub   = "rt.cmd.aligned_stub"
	CodeCmdUnknown       = "rt.cmd.unknown"
	CodeCmdWindows       = "rt.cmd.windows"
	CodeCmdSlot          = "rt.cmd.slot"
	CodeTask             = "rt.task"
	CodeScriptPos        = "rt.scriptpos"
	CodeNesting          = "rt.nesting"
	CodeLabel            = "rt.label"
	CodeVarUndeclared    = "rt.var.undeclared"
	CodeVarShape         = "rt.var.shape"
	CodeVarType          = "rt.var.type"
	CodeExprMalformed    = "rt.expr.malformed"
	CodeExprUnsupported  = "rt.expr.unsupported"
	CodeExprDivZero      = "rt.expr.div_zero"
	CodeSysvarUnimpl     = "rt.sysvar.unimplemented"
	CodeSysvarReadonly   = "rt.sysvar.readonly"
	CodeSysvarWrite      = "rt.sysvar.write"
	CodeScriptError      = "rt.script.error"
	CodeDialog           = "rt.dialog"
	CodeInternal         = "rt.internal"
	CodeUndetermined     = "rt.undetermined"
	CodeMovieAsset       = "rt.movie.asset"
	CodeMovieFile        = "rt.movie.file"
	CodeMoviePlayback    = "rt.movie.playback"
	CodeCSV              = "rt.csv"
	CodeVarDim           = "rt.var.dim"
	CodeTextFlag         = "rt.text.flag"
	CodeTextLayer        = "rt.text.layer"
	CodeTextOutLimit     = "rt.text.out.limit"
)

// 日志设施边界（yu-log 的 log.* 码域）。
const (
	// CodeLogIO 是日志写盘失败(队列溢出/磁盘错误)。
	CodeLogIO = "log.io"
	// CodeLogJSON 是 JSONL 行解析失败。
	CodeLogJSON = "log.json"
)

// 对拍基建边界（yu-trace 的 trace.* 码域）。
const (
	// CodeTraceSchema 是录制记录与协议不匹配(sub/kind 错配等)。
	CodeTraceSchema = "trace.record.schema"
	// CodeTraceReplay 是回放与录制不一致。
	CodeTraceReplay = "trace.replay.mismatch"
	// CodeTraceHash 是内容身份校验失败。
	CodeTraceHash = "trace.hash.mismatch"
)

// 域边界（图形/声音/存档/输入等）。
const (
	CodeGfxUnimplemented   = "gfx.unimplemented"
	CodeGfxLayer           = "gfx.layer"
	CodeGfxTexture         = "gfx.texture"
	CodeGfxAsset           = "gfx.asset"
	CodeSoundUnimplemented = "sound.unimplemented"
	CodeSoundAsset         = "sound.asset"
	CodeSaveIO             = "save.io"
	CodeSaveCorrupt        = "save.corrupt"
	CodeVfsMissing         = "vfs.missing"
	CodeVfsUnsupported     = "vfs.unsupported"
	CodeVfsYpfChecksum     = "vfs.ypf.checksum"
)

// 数据源边界（与参考实现 yu-log::code::vfs 逐项一致）。
//
// 注意 `vfs.path.collision` 是三级命名（不是 `vfs.path_collision`）：码本身
// 是数据，历史拼写不同会让 golden/直链 divergences 对不上，因此不能沿用。
const (
	CodeVfsNotDir            = "vfs.not_dir"
	CodeVfsPath              = "vfs.path"
	CodeVfsPathCollision     = "vfs.path.collision"
	CodeVfsIO                = "vfs.io"
	CodeVfsYpfBadMagic       = "vfs.ypf.bad_magic"
	CodeVfsYpfBadVersion     = "vfs.ypf.bad_version"
	CodeVfsYpfBadHeader      = "vfs.ypf.bad_header"
	CodeVfsYpfBadIndex       = "vfs.ypf.bad_index"
	CodeVfsYpfUnknownDialect = "vfs.ypf.unknown_dialect"
	CodeVfsYpfUnsupported    = "vfs.ypf.unsupported"
	CodeVfsYpfDecompress     = "vfs.ypf.decompress"
	CodeVfsYpfBadEntry       = "vfs.ypf.bad_entry"
	CodeVfsYpfHashMismatch   = "vfs.ypf.hash_mismatch"
	CodeVfsYpfAmbiguousKey   = "vfs.ypf.ambiguous_key"
	CodeVfsYpfDuplicateName  = "vfs.ypf.duplicate_name"
	CodeVfsYpfAliasCollision = "vfs.ypf.alias_collision"
)

// AllCodes 是全部已登记错误码（顺序稳定）。
var AllCodes = []string{
	CodeMagic, CodeVersion, CodeTruncated, CodeCount, CodeLimit,
	CodeYbnUnsupported, CodeYbnKey, CodeYbnArgs, CodeYbnOpcode, CodeYbnLayout,
	CodeYscfField, CodeYsvField, CodeYstlField, CodeCodecInvalid, CodeCodecName,
	CodeYssdCodec, CodeYcgCodec, CodeYcgUnsupported,
	CodeTableMissing, CodeTableIncomplete, CodeTableBadMagic, CodeTableVersion,
	CodeTableReference, CodeTableUnsupported, CodeTableFallback,
	CodeCmdUnimplemented, CodeCmdAlignedStub, CodeCmdUnknown, CodeCmdWindows,
	CodeCmdSlot, CodeTask, CodeScriptPos, CodeNesting, CodeLabel,
	CodeVarUndeclared, CodeVarShape, CodeVarType, CodeVarDim,
	CodeExprMalformed, CodeExprUnsupported, CodeExprDivZero,
	CodeSysvarUnimpl, CodeSysvarReadonly, CodeSysvarWrite,
	CodeScriptError, CodeDialog, CodeInternal, CodeUndetermined,
	CodeMovieAsset, CodeMovieFile, CodeMoviePlayback, CodeCSV,
	CodeTextFlag, CodeTextLayer, CodeTextOutLimit,
	CodeGfxUnimplemented, CodeGfxLayer, CodeGfxTexture, CodeGfxAsset,
	CodeSoundUnimplemented, CodeSoundAsset,
	CodeSaveIO, CodeSaveCorrupt,
	CodeVfsMissing, CodeVfsUnsupported, CodeVfsYpfChecksum,
	CodeVfsNotDir, CodeVfsPath, CodeVfsPathCollision, CodeVfsIO,
	CodeVfsYpfBadMagic, CodeVfsYpfBadVersion, CodeVfsYpfBadHeader, CodeVfsYpfBadIndex,
	CodeVfsYpfUnknownDialect, CodeVfsYpfUnsupported, CodeVfsYpfDecompress,
	CodeVfsYpfBadEntry, CodeVfsYpfHashMismatch, CodeVfsYpfAmbiguousKey,
	CodeVfsYpfDuplicateName, CodeVfsYpfAliasCollision,
	CodeLogIO, CodeLogJSON,
	CodeTraceSchema, CodeTraceReplay, CodeTraceHash,
}

// IsRegistered 报告码是否已登记（诊断自检与测试用）。
func IsRegistered(code string) bool {
	for _, c := range AllCodes {
		if c == code {
			return true
		}
	}
	return false
}
