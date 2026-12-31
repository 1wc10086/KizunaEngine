package format

// Siglus EXE 16 字节密钥的资源内恢复（移植自 siglus_rs 的
// siglus_key_recovery crate，算法与上限逐项对应原实现）。
//
// 为什么需要它：Gameexe.dat 与 Scene.pck 的多数发行版在固定 XOR 表之外
// 还叠了一层“每 exe 一把”的 16 字节密钥。没有 key.toml 时 Go 侧只能
// 猜测——Gameexe 解不开（尺寸/启动场景全错）、Scene.pck 的每个场景块
// LZSS 头都是乱码，游戏在打开阶段直接失败。原版的做法是只凭加密资源
// 本身的约束把密钥算回来：
//
//  1. 每个 LZSS 块头明文是 [comp_size, org_size]，comp_size 已知 →
//     直接得到密钥前 4 字节（recoverSizePrefix）；
//  2. org_size 只能落在由压缩长度推导的合法区间 → 枚举最短场景的
//     org_size 得到 K4..K7 的候选域（bootstrapOrgSizeKeys）；
//  3. 场景头前 16 字节是常量 84 00 00 00 ... 84 00 00 00，符号化展开
//     前两个 LZSS flag 组即可把大部分密钥位置钉死（solveScenePrefix）；
//  4. 还差 ≤2 字节时爆破补齐，再对 Gameexe + 若干场景做硬校验
//     （完整解压 + 头部布局关系），唯一通过者即密钥。
//
// 上限（状态数 80000、爆破缺口 ≤2 字节、枚举 org ≤200 万等）与原版
// 一致：它们保证恢复在手机上不会无界吃内存；超过上限时宁可失败并走
// “无密钥”降级，也不能把打开过程拖死。

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf16"
)

// keyRecDebug 打开后打印恢复各阶段耗时与状态数（仅调试，默认关闭）。
var keyRecDebug = os.Getenv("KIZUNA_SIGLUS_KEYREC_DEBUG") != ""

func keyRecLog(format string, args ...any) {
	if keyRecDebug {
		fmt.Printf("[keyrec] "+format+"\n", args...)
	}
}

const (
	scenePackHeaderSize  = 23 * 4
	sceneHeaderSize      = 33 * 4
	maxSymbolicStates    = 80_000
	maxSymbolicSrc       = 512
	maxBruteMissingKey   = 2
	maxOrgTupleEnum      = 2_000_000
	maxOrgSplitDomain    = 8
	maxOrgSplitVariants  = 32
	maxReasonableDecomp  = 512 * 1024 * 1024
	keyCheckBlobs        = 4
	scenePackValidateMax = 16
	bruteChunk           = 2048
	maxBruteCandidates   = 64
)

// KeyStatus 是一把已配置密钥对资源包的校验结论（对应 Rust KeyStatus）。
type KeyStatus int

const (
	// KeyAccepted：密钥能解开至少一份资源。
	KeyAccepted KeyStatus = iota
	// KeyUnverifiable：场景块未压缩（easy-link），没有可校验结构，
	// 调用方必须保留已配置密钥且不得跑恢复（恢复在这种包上不可能收敛）。
	KeyUnverifiable
	// KeyMismatch：包声明已压缩，但该密钥解不开。
	KeyMismatch
)

// ResourcesRequireExeKey 只看两份资源头部的明文模式字，判断是否启用了
// per-exe 密钥层（对应 Rust resources_require_exe_key）。
func ResourcesRequireExeKey(game, scene []byte) (bool, error) {
	gameMode, ok := readU32LE(game, 4)
	if !ok {
		return false, errors.New("Gameexe.dat header is truncated")
	}
	sceneMode, ok := readU32LE(scene, 21*4)
	if !ok {
		return false, errors.New("Scene.pck header is truncated")
	}
	return gameMode != 0 || sceneMode != 0, nil
}

// ScenePackIsCompressed 判断 Scene.pck 场景块是否经 LZSS 压缩
// （original_source_header_size != 0，口径与解码器一致）。
func ScenePackIsCompressed(scene []byte) (bool, error) {
	v, ok := readU32LE(scene, 22*4)
	if !ok {
		return false, errors.New("Scene.pck missing original_source_header_size")
	}
	return v != 0, nil
}

// CheckExeKey 在不需要原编译器布局的前提下校验已配置密钥
// （对应 Rust check_key）：压缩包必须能用它解开，easy-link 包不可证伪。
func CheckExeKey(game, scene []byte, key *[16]byte) (KeyStatus, error) {
	gameState, gameErr := checkGameexeState(game, key)
	sceneState, sceneErr := checkScenePackState(scene, key)

	if sceneErr == nil && sceneState == resourceMismatch {
		return KeyMismatch, nil
	}
	if (sceneErr == nil && sceneState == resourceDecrypted) ||
		(gameErr == nil && gameState == resourceDecrypted) {
		return KeyAccepted, nil
	}
	// 其余情形密钥未被证明：要么是 easy-link，要么某份资源读不出来。
	if gameErr != nil {
		return KeyUnverifiable, gameErr
	}
	if sceneErr != nil {
		return KeyUnverifiable, sceneErr
	}
	return KeyUnverifiable, nil
}

// ValidateKeyQuick 按原编译器布局快速校验密钥（对应 Rust
// validate_key_quick）。false 表示不兼容，需要尝试完整恢复；error
// 表示这对资源不在可爆破格式内（如明文资源）。
func ValidateKeyQuick(game, scene []byte, key [16]byte) (bool, error) {
	gameMasked, err := parseGameexeMasked(game)
	if err != nil {
		return false, err
	}
	pack, err := parseScenePack(scene)
	if err != nil {
		return false, err
	}
	if len(pack.blobs) == 0 {
		return false, errors.New("Scene.pck contains no non-empty scene blob")
	}
	if !validateGameexeLzHeader(&key, gameMasked) {
		return false, nil
	}
	// Rust 的 take(4).all(...) 等价于“前 4 块全过才 true”。
	n := min(len(pack.blobs), 4)
	for i := 0; i < n; i++ {
		header, size, ok := decodeScenePrefix(&key, pack.blobs[i].masked)
		if !ok || !validateSceneHeader(header, size, true) {
			return false, nil
		}
	}
	return true, nil
}

type resourceState int

const (
	resourceDecrypted resourceState = iota
	resourceUnverifiable
	resourceMismatch
)

func checkGameexeState(game []byte, key *[16]byte) (resourceState, error) {
	if len(game) < 16 {
		return resourceUnverifiable, errors.New("Gameexe.dat is too small")
	}
	mode, ok := readU32LE(game, 4)
	if !ok {
		return resourceUnverifiable, errors.New("Gameexe.dat header is truncated")
	}
	if mode == 0 {
		return resourceUnverifiable, nil
	}
	masked := make([]byte, 0, len(game)-8)
	for i, b := range game[8:] {
		masked = append(masked, b^GameexeCode[i&0xff])
	}
	if len(masked) < 12 {
		return resourceUnverifiable, nil
	}
	if validateGameexeLzHeader(key, masked) {
		return resourceDecrypted, nil
	}
	return resourceMismatch, nil
}

func checkScenePackState(scene []byte, key *[16]byte) (resourceState, error) {
	mode, ok := readU32LE(scene, 21*4)
	if !ok {
		return resourceUnverifiable, errors.New("Scene.pck missing scn_data_exe_angou_mod")
	}
	if mode == 0 {
		return resourceUnverifiable, nil
	}
	ranges, err := scenePackBlobRanges(scene)
	if err != nil {
		return resourceUnverifiable, err
	}
	if len(ranges) == 0 {
		return resourceUnverifiable, errors.New("Scene.pck contains no non-empty scene blob")
	}
	compressed, err := ScenePackIsCompressed(scene)
	if err != nil {
		return resourceUnverifiable, err
	}
	n := min(len(ranges), keyCheckBlobs)
	for i := 0; i < n; i++ {
		chunk := scene[ranges[i].start:ranges[i].end]
		if !compressed {
			// easy-link：块本身就是编译好的场景对象（最多叠 exe 密钥与
			// 固定场景表），两种脱掩后只要有一是合法场景头即通过。
			raw := xorCycle16(chunk, key)
			easy := xorCycle16(xorCycle(chunk, SceneCode[:]), key)
			if sceneObjectAt(raw, len(raw)) || sceneObjectAt(easy, len(easy)) {
				return resourceDecrypted, nil
			}
			continue
		}
		masked := xorCycle(chunk, SceneCode[:])
		plain := decryptMasked(masked, key)
		if v, ok := readU32LE(plain, 0); !ok || int(v) != len(plain) {
			continue
		}
		orgLen := 0
		if v, ok := readU32LE(plain, 4); ok {
			orgLen = int(v)
		}
		maxOrg := min(maxLzOutputBound(len(plain)), maxReasonableDecomp)
		if orgLen < sceneHeaderSize || orgLen > maxOrg {
			continue
		}
		header, ok := decompressLzPrefixPartial(plain, len(plain), sceneHeaderSize)
		if !ok {
			continue
		}
		if sceneObjectLayoutOK(header, orgLen) {
			return resourceDecrypted, nil
		}
	}
	if compressed {
		return resourceMismatch, nil
	}
	return resourceUnverifiable, nil
}

func sceneObjectAt(data []byte, totalLen int) bool {
	if len(data) < sceneHeaderSize {
		return false
	}
	if v, ok := readU32LE(data, 0); !ok || v != sceneHeaderSize {
		return false
	}
	return sceneObjectLayoutOK(data[:sceneHeaderSize], totalLen)
}

// --- 资源解析 --------------------------------------------------------

type sceneBlob struct {
	sceneNo int
	masked  []byte
}

type blobRange struct {
	sceneNo int
	start   int
	end     int
}

type parsedScenePack struct {
	blobs []sceneBlob
}

func parseGameexeMasked(data []byte) ([]byte, error) {
	if len(data) < 16 {
		return nil, errors.New("Gameexe.dat is too small")
	}
	mode, ok := readU32LE(data, 4)
	if !ok {
		return nil, errors.New("Gameexe.dat header is truncated")
	}
	if mode == 0 {
		return nil, errors.New("Gameexe.dat says exe_angou_mode=0; crack mode requires normal EXE-key encryption")
	}
	payload := data[8:]
	if len(payload) < 12 {
		return nil, errors.New("Gameexe.dat encrypted payload is too small")
	}
	out := make([]byte, len(payload))
	for i, b := range payload {
		out[i] = b ^ GameexeCode[i&0xff]
	}
	return out, nil
}

// scenePackBlobRanges 读明文包头并给出每个非空场景块的范围。
// 与 Rust 一样刻意忽略加密模式字，好让调用方能检查非可爆破形态。
func scenePackBlobRanges(data []byte) ([]blobRange, error) {
	if len(data) < scenePackHeaderSize {
		return nil, errors.New("Scene.pck is too small for S_tnm_pack_scn_header")
	}
	headerSize, _ := readU32LE(data, 0)
	if int(headerSize) != scenePackHeaderSize {
		return nil, fmt.Errorf("Scene.pck header_size mismatch: got 0x%X, expected 0x%X", headerSize, scenePackHeaderSize)
	}
	indexOfs, _ := readU32LE(data, 17*4)
	indexCnt, _ := readU32LE(data, 18*4)
	dataOfs, _ := readU32LE(data, 19*4)
	dataCnt, _ := readU32LE(data, 20*4)
	if indexCnt != dataCnt {
		return nil, fmt.Errorf("Scene.pck index/data count mismatch: index_cnt=%d, data_cnt=%d", indexCnt, dataCnt)
	}
	// 溢出检查：索引表不得超出文件，数据区起点不得超出文件。
	if uint64(indexOfs) > uint64(len(data)) || uint64(indexOfs)+uint64(indexCnt)*8 > uint64(len(data)) ||
		uint64(dataOfs) > uint64(len(data)) {
		return nil, errors.New("Scene.pck index/data offsets are out of range")
	}
	var ranges []blobRange
	for no := 0; no < int(indexCnt); no++ {
		base := int(indexOfs) + no*8
		rel, _ := readU32LE(data, base)
		size, _ := readU32LE(data, base+4)
		if size == 0 {
			continue
		}
		start := uint64(dataOfs) + uint64(rel)
		end := start + uint64(size)
		if start < uint64(dataOfs) || end > uint64(len(data)) || size < 12 {
			return nil, fmt.Errorf("Scene.pck scene %d has an invalid encrypted blob range", no)
		}
		ranges = append(ranges, blobRange{sceneNo: no, start: int(start), end: int(end)})
	}
	return ranges, nil
}

func parseScenePack(data []byte) (*parsedScenePack, error) {
	if _, ok := readU32LE(data, 22*4); !ok {
		return nil, errors.New("Scene.pck missing original_source_header_size")
	}
	mode, ok := readU32LE(data, 21*4)
	if !ok {
		return nil, errors.New("Scene.pck missing scn_data_exe_angou_mod")
	}
	if mode == 0 {
		return nil, errors.New("Scene.pck says scn_data_exe_angou_mod=0; crack mode requires normal EXE-key encryption")
	}
	// 注意：不用 original_source_header_size 推断 LZSS 模式——该字段在
	// ORIGINAL_SOURCE_LINK 关闭时为 0，但正常块仍是 LZSS 的（与 Rust 同注）。
	ranges, err := scenePackBlobRanges(data)
	if err != nil {
		return nil, err
	}
	pack := &parsedScenePack{blobs: make([]sceneBlob, 0, len(ranges))}
	for _, r := range ranges {
		chunk := data[r.start:r.end]
		masked := make([]byte, len(chunk))
		for i, b := range chunk {
			masked[i] = b ^ SceneCode[i&0xff]
		}
		pack.blobs = append(pack.blobs, sceneBlob{sceneNo: r.sceneNo, masked: masked})
	}
	return pack, nil
}

func recoverSizePrefix(masked []byte, compressedSize int) ([4]byte, error) {
	if len(masked) < 4 || compressedSize < 0 || uint64(compressedSize) > 0xffffffff {
		return [4]byte{}, errors.New("encrypted LZSS blob cannot provide the compressed-size key prefix")
	}
	var size [4]byte
	binary.LittleEndian.PutUint32(size[:], uint32(compressedSize))
	return [4]byte{masked[0] ^ size[0], masked[1] ^ size[1], masked[2] ^ size[2], masked[3] ^ size[3]}, nil
}

// maxLzOutputBound 给定压缩长度下 LZSS 输出的最大字节数（饱和运算）。
func maxLzOutputBound(compLen int) int {
	const fullGroupBytes = 1 + 8*2
	const fullGroupOutput = 8 * 17
	if compLen < 8+1+1 {
		return 0
	}
	payload := compLen - (8 + 1 + 1)
	firstGroup := min(payload, 7*2)
	remaining := payload - firstGroup
	fullGroups := remaining / fullGroupBytes
	tail := (remaining % fullGroupBytes)
	if tail > 0 {
		tail--
	}
	tokenOutput := func(bytes int) int { return (bytes/2)*17 + bytes%2 }
	// 用 uint64 累加并饱和到 maxInt，避免大整数溢出回绕。
	total := uint64(1) + uint64(tokenOutput(firstGroup)) +
		uint64(fullGroups)*fullGroupOutput + uint64(tokenOutput(tail))
	if total > uint64(^uint(0)>>1) {
		return int(^uint(0) >> 1)
	}
	return int(total)
}

func decodedOrgSizeFromKey4(masked []byte, key4 [4]byte) (int, bool) {
	if len(masked) < 8 {
		return 0, false
	}
	var org [4]byte
	for i := 0; i < 4; i++ {
		org[i] = masked[4+i] ^ key4[i]
	}
	return int(binary.LittleEndian.Uint32(org[:])), true
}

func partialKey4(key *[16]partialKeyByte) ([4]byte, bool) {
	var out [4]byte
	for i := 0; i < 4; i++ {
		if !key[4+i].set {
			return out, false
		}
		out[i] = key[4+i].v
	}
	return out, true
}

func orgKeyTuple(masked []byte, orgSize int) ([4]byte, bool) {
	if len(masked) < 8 || orgSize < 0 || uint64(orgSize) > 0xffffffff {
		return [4]byte{}, false
	}
	var org [4]byte
	binary.LittleEndian.PutUint32(org[:], uint32(orgSize))
	return [4]byte{masked[4] ^ org[0], masked[5] ^ org[1], masked[6] ^ org[2], masked[7] ^ org[3]}, true
}

func sceneOrgTuplePlausible(masked []byte, key4 [4]byte) bool {
	org, ok := decodedOrgSizeFromKey4(masked, key4)
	if !ok {
		return false
	}
	maxOrg := min(maxLzOutputBound(len(masked)), maxReasonableDecomp)
	return org >= sceneHeaderSize && org <= maxOrg
}

func gameOrgTuplePlausible(masked []byte, key4 [4]byte) bool {
	org, ok := decodedOrgSizeFromKey4(masked, key4)
	if !ok {
		return false
	}
	maxOrg := min(maxLzOutputBound(len(masked)), maxReasonableDecomp)
	return org >= 2 && org <= maxOrg && (org&1) == 0
}

// --- 主恢复流程 --------------------------------------------------------

// RecoverExeKeyFromResources 仅凭加密资源恢复唯一的 16 字节 EXE 密钥
// （对应 Rust recover_key_from_resources）。只有通过硬校验的唯一候选
// 才返回；歧义或失败一律报错，由调用方走无密钥降级。
func RecoverExeKeyFromResources(game, scene []byte) ([16]byte, error) {
	gameMode, ok := readU32LE(game, 4)
	if !ok {
		return [16]byte{}, errors.New("Gameexe.dat header is truncated")
	}
	var gameMasked []byte
	if gameMode != 0 {
		m, err := parseGameexeMasked(game)
		if err != nil {
			return [16]byte{}, err
		}
		gameMasked = m
	}
	pack, err := parseScenePack(scene)
	if err != nil {
		return [16]byte{}, err
	}
	if len(pack.blobs) == 0 {
		return [16]byte{}, errors.New("Scene.pck contains no non-empty scene blob")
	}
	first := pack.blobs[0]
	var prefixSrc []byte
	var prefixSize int
	if gameMasked != nil {
		prefixSrc, prefixSize = gameMasked, len(gameMasked)
	} else {
		prefixSrc, prefixSize = first.masked, len(first.masked)
	}
	prefix, err := recoverSizePrefix(prefixSrc, prefixSize)
	if err != nil {
		return [16]byte{}, err
	}
	for _, blob := range pack.blobs {
		p, err := recoverSizePrefix(blob.masked, len(blob.masked))
		if err != nil {
			return [16]byte{}, err
		}
		if p != prefix {
			return [16]byte{}, fmt.Errorf("resource key mismatch before cracking: inconsistent LZSS length in scene %d", blob.sceneNo)
		}
	}
	var baseKey [16]partialKeyByte
	for i := 0; i < 4; i++ {
		baseKey[i] = partialKeyByte{set: true, v: prefix[i]}
	}

	t0 := time.Now()
	orgBootstrap, err := bootstrapOrgSizeKeys(pack, gameMasked, baseKey)
	if err != nil {
		return [16]byte{}, err
	}
	keyRecLog("org bootstrap: %d keys in %v (blobs=%d)", len(orgBootstrap), time.Since(t0), len(pack.blobs))
	var bootstrapKeys [][16]partialKeyByte
	for _, k := range orgBootstrap {
		more, err := bootstrapSceneHeaderKeys(pack, k)
		if err != nil {
			return [16]byte{}, err
		}
		bootstrapKeys = append(bootstrapKeys, more...)
	}
	bootstrapKeys = dedupPartialKeys(bootstrapKeys)
	keyRecLog("header bootstrap: %d keys total in %v", len(bootstrapKeys), time.Since(t0))

	// 种子场景按块大小分位抽样（与 Rust 同策略）：小块的符号展开便宜、
	// 大块的约束独特，两头都取能提高收敛率。
	bySize := make([]int, len(pack.blobs))
	for i := range bySize {
		bySize[i] = i
	}
	sort.Slice(bySize, func(a, b int) bool {
		return len(pack.blobs[bySize[a]].masked) < len(pack.blobs[bySize[b]].masked)
	})
	n := len(bySize)
	seedIndices := []int{}
	addSeed := func(idx int) {
		for _, s := range seedIndices {
			if s == idx {
				return
			}
		}
		seedIndices = append(seedIndices, idx)
	}
	for _, rank := range []int{0, n / 8, n / 4, n / 2, (n * 3) / 4, n - 1} {
		if rank < 0 {
			rank = 0
		}
		if rank >= n {
			rank = n - 1
		}
		addSeed(bySize[rank])
	}
	for i := 0; i < min(4, n); i++ {
		addSeed(bySize[i])
	}
	if len(seedIndices) > 8 {
		seedIndices = seedIndices[:8]
	}

	var fullCandidates [][16]byte
seeds:
	for _, seedIdx := range seedIndices {
		blob := pack.blobs[seedIdx]
		var crossScene [][]byte
		for _, other := range pack.blobs {
			if other.sceneNo != blob.sceneNo {
				crossScene = append(crossScene, other.masked)
			}
		}
		for ik, initialKey := range bootstrapKeys {
			ts := time.Now()
			found, err := solveScenePrefix(blob.masked, initialKey, gameMasked, crossScene)
			keyRecLog("seed scene=%d key#%d: %d found in %v", blob.sceneNo, ik, len(found), time.Since(ts))
			if err != nil {
				return [16]byte{}, err
			}
			fullCandidates = append(fullCandidates, found...)
			fullCandidates = dedupFullKeys(fullCandidates)
			if len(fullCandidates) > 0 {
				break seeds
			}
		}
	}

	if len(fullCandidates) == 0 {
		return [16]byte{}, errors.New("resource crack did not converge to a full 16-byte key from the Scene.pck header constraints")
	}
	if gameMasked != nil {
		kept := fullCandidates[:0]
		for _, c := range fullCandidates {
			if validateGameexeKey(&c, game) {
				kept = append(kept, c)
			}
		}
		fullCandidates = kept
	}
	kept := fullCandidates[:0]
	for _, c := range fullCandidates {
		if validateScenePackKey(&c, pack) {
			kept = append(kept, c)
		}
	}
	fullCandidates = dedupFullKeys(kept)
	switch len(fullCandidates) {
	case 0:
		return [16]byte{}, errors.New("all resource-crack candidates failed hard validation")
	case 1:
		return fullCandidates[0], nil
	default:
		return [16]byte{}, fmt.Errorf("resource crack was not unique: %d hard-valid candidates remain", len(fullCandidates))
	}
}

func bootstrapOrgSizeKeys(pack *parsedScenePack, gameMasked []byte, base [16]partialKeyByte) ([][16]partialKeyByte, error) {
	seed := pack.blobs[0]
	seedBound := maxLzOutputBound(len(seed.masked))
	for _, blob := range pack.blobs[1:] {
		if b := maxLzOutputBound(len(blob.masked)); b < seedBound {
			seed, seedBound = blob, b
		}
	}
	maxOrg := min(seedBound, maxReasonableDecomp)
	if maxOrg < sceneHeaderSize {
		return nil, fmt.Errorf("Scene.pck scene %d is too small to encode a 132-byte scene header", seed.sceneNo)
	}
	orgCount := maxOrg - sceneHeaderSize + 1
	if orgCount > maxOrgTupleEnum {
		// 枚举太贵：只保留已确定的 4 字节前缀，靠后续符号展开补齐。
		return [][16]partialKeyByte{base}, nil
	}
	var tuples [][4]byte
	for org := sceneHeaderSize; org <= maxOrg; org++ {
		if t, ok := orgKeyTuple(seed.masked, org); ok {
			tuples = append(tuples, t)
		}
	}
	// 同一 K4..K7 必须让每份资源都解出合法 org_size（Gameexe 额外要求偶数长）。
	kept := tuples[:0]
	for _, t := range tuples {
		ok := true
		for _, blob := range pack.blobs {
			if !sceneOrgTuplePlausible(blob.masked, t) {
				ok = false
				break
			}
		}
		if ok && gameMasked != nil && !gameOrgTuplePlausible(gameMasked, t) {
			ok = false
		}
		if ok {
			kept = append(kept, t)
		}
	}
	tuples = kept
	sort.Slice(tuples, func(i, j int) bool {
		for k := 0; k < 4; k++ {
			if tuples[i][k] != tuples[j][k] {
				return tuples[i][k] < tuples[j][k]
			}
		}
		return false
	})
	tuples = dedupTuples(tuples)
	if len(tuples) == 0 {
		return nil, errors.New("encrypted resource size constraints reject every K4..K7 tuple")
	}
	var domains [4]map[byte]bool
	for i := range domains {
		domains[i] = map[byte]bool{}
	}
	for _, t := range tuples {
		for i := 0; i < 4; i++ {
			domains[i][t[i]] = true
		}
	}
	// 小域（≤8）逐字节物化为变体；大域保持符号态，后续展开再钉。
	var split []int
	for i := 0; i < 4; i++ {
		if len(domains[i]) <= maxOrgSplitDomain {
			split = append(split, i)
		}
	}
	var variants [][16]partialKeyByte
	seen := map[[16]partialKeyByte]bool{}
	for _, t := range tuples {
		key := base
		ok := true
		for _, i := range split {
			ok = assignKey(&key, 4+i, t[i]) && ok
		}
		if ok && !seen[key] {
			seen[key] = true
			variants = append(variants, key)
			if len(variants) > maxOrgSplitVariants {
				break
			}
		}
	}
	if len(variants) > maxOrgSplitVariants || len(variants) == 0 {
		key := base
		for i := 0; i < 4; i++ {
			if len(domains[i]) == 1 {
				for v := range domains[i] {
					if !assignKey(&key, 4+i, v) {
						return nil, fmt.Errorf("org-size bootstrap disagrees on K%d", 4+i)
					}
				}
			}
		}
		variants = [][16]partialKeyByte{key}
	}
	return variants, nil
}

func dedupTuples(in [][4]byte) [][4]byte {
	out := in[:0]
	for i, t := range in {
		if i == 0 || t != in[i-1] {
			out = append(out, t)
		}
	}
	return out
}

func bootstrapSceneHeaderKeys(pack *parsedScenePack, base [16]partialKeyByte) ([][16]partialKeyByte, error) {
	var k11Allowed [256]bool
	for i := range k11Allowed {
		k11Allowed[i] = true
	}
	saw := false
	key := base
	for _, blob := range pack.blobs {
		if len(blob.masked) < 13 {
			continue
		}
		saw = true
		// S_tnm_scn_header 以 84 00 00 00 起头：输出位 0 无历史必是字面量
		// 0x84，位 1 必是字面量 0x00，位 2 是对零游程的 dist=1 回引
		// （原始 token 0x0010..0x0013）。三者直接钉死 K9/K10/K12 并把
		// K11 的候选收窄到每块至多 4 个值。
		exact := []struct {
			src, idx int
			plain    byte
		}{{9, 9, 0x84}, {10, 10, 0x00}, {12, 12, 0x00}}
		for _, e := range exact {
			if !assignKey(&key, e.idx, blob.masked[e.src]^e.plain) {
				return nil, fmt.Errorf("Scene.pck scene %d disagrees on directly recoverable key byte K%d", blob.sceneNo, e.idx)
			}
		}
		var local [256]bool
		for lo := byte(0x10); lo <= 0x13; lo++ {
			local[blob.masked[11]^lo] = true
		}
		for i := 0; i < 256; i++ {
			k11Allowed[i] = k11Allowed[i] && local[i]
		}
	}
	if !saw {
		return nil, errors.New("Scene.pck has no scene blob long enough for deterministic header bootstrap")
	}
	var variants [][16]partialKeyByte
	for v := 0; v < 256; v++ {
		if !k11Allowed[v] {
			continue
		}
		k := key
		if assignKey(&k, 11, byte(v)) {
			variants = append(variants, k)
		}
	}
	if len(variants) == 0 {
		return nil, errors.New("Scene.pck scenes disagree on the mandatory initial distance-1 LZSS back-reference")
	}
	return variants, nil
}

// --- 符号化展开 --------------------------------------------------------

type partialKeyByte struct {
	set bool
	v   byte
}

// symByte 是符号化输出字节：常量，或“某密钥字节 XOR 某密文字节”。
type symByte struct {
	isKey  bool
	keyIdx byte
	v      byte // 常量值（isKey=false）或密文字节（isKey=true）
}

// crackState 的 out 定长数组（≤132 字节）：值拷贝即克隆，无堆分配。
// 这是 Go 移植对 Rust Vec 克隆的关键适配——符号展开要克隆数十万次
// 状态，手机上逐次堆分配会把 GC 和内存压垮。outLen 之后的元素恒为零，
// 保证去重键（直接用结构体数组作 map 键）稳定。
type crackState struct {
	key    [16]partialKeyByte
	src    int
	out    [sceneHeaderSize]symByte
	outLen int
}

func (st *crackState) clone() crackState { return *st }

func assignKey(key *[16]partialKeyByte, idx int, value byte) bool {
	if key[idx].set {
		return key[idx].v == value
	}
	key[idx] = partialKeyByte{set: true, v: value}
	return true
}

func missingKeyCount(key *[16]partialKeyByte) int {
	n := 0
	for _, k := range key {
		if !k.set {
			n++
		}
	}
	return n
}

func fullKey(key *[16]partialKeyByte) ([16]byte, bool) {
	var out [16]byte
	for i := 0; i < 16; i++ {
		if !key[i].set {
			return out, false
		}
		out[i] = key[i].v
	}
	return out, true
}

func missingHist(states []crackState) map[int]int {
	h := map[int]int{}
	for i := range states {
		h[missingKeyCount(&states[i].key)]++
	}
	return h
}

func workerCount() int {
	n := runtime.NumCPU()
	if n < 1 {
		return 1
	}
	return n
}

func solveScenePrefix(masked []byte, initialKey [16]partialKeyByte, gameMasked []byte, crossScene [][]byte) ([][16]byte, error) {
	if len(masked) < 24 {
		return nil, nil
	}
	initial := crackState{key: initialKey, src: 8}
	first, err := expandFlagGroup(masked, initial)
	if err != nil {
		return nil, err
	}
	kept := first[:0]
	for _, s := range first {
		if partialSceneHeaderPlausible(&s.key, masked) && partialGameHeaderPlausible(&s.key, gameMasked) {
			kept = append(kept, s)
		}
	}
	first = dedupStates(kept)
	pruneStates(&first)
	keyRecLog("  group1 states=%d missing0=%d", len(first), missingHist(first))

	second, err := expandStatesParallel(masked, first, gameMasked)
	if err != nil {
		return nil, err
	}
	second = dedupStates(second)
	pruneStates(&second)
	keyRecLog("  group2 states=%d missingHist=%v", len(second), missingHist(second))

	full := completeNearKeys(masked, gameMasked, crossScene, second)
	full = dedupFullKeys(full)
	if len(full) > 0 {
		return full, nil
	}

	// 异常头可能让第二组在密钥位置重现前就结束；有界第三组兜底。
	var thirdInputs []crackState
	for _, s := range second {
		if missingKeyCount(&s.key) <= 4 {
			thirdInputs = append(thirdInputs, s)
		}
	}
	pruneStates(&thirdInputs)
	third, err := expandStatesParallel(masked, thirdInputs, gameMasked)
	if err != nil {
		return nil, err
	}
	third = dedupStates(third)
	pruneStates(&third)
	full = completeNearKeys(masked, gameMasked, crossScene, third)
	return dedupFullKeys(full), nil
}

func expandStatesParallel(masked []byte, states []crackState, gameMasked []byte) ([]crackState, error) {
	if len(states) == 0 {
		return nil, nil
	}
	workers := min(workerCount(), len(states))
	if workers <= 1 {
		var out []crackState
		for _, st := range states {
			expanded, err := expandFlagGroup(masked, st)
			if err != nil {
				return nil, err
			}
			for _, next := range expanded {
				if partialGameHeaderPlausible(&next.key, gameMasked) && partialSceneHeaderPlausible(&next.key, masked) {
					out = append(out, next)
				}
			}
			if len(out) > maxSymbolicStates*2 {
				out = dedupStates(out)
				pruneStates(&out)
			}
		}
		return out, nil
	}
	var nextIdx atomic.Int64
	results := make(chan []crackState, workers*2)
	errCh := make(chan error, 1)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(nextIdx.Add(1) - 1)
				if i >= len(states) {
					return
				}
				expanded, err := expandFlagGroup(masked, states[i])
				if err != nil {
					select {
					case errCh <- err:
					default:
					}
					return
				}
				var batch []crackState
				for _, next := range expanded {
					if partialGameHeaderPlausible(&next.key, gameMasked) && partialSceneHeaderPlausible(&next.key, masked) {
						batch = append(batch, next)
					}
				}
				if len(batch) > 0 {
					results <- batch
				}
			}
		}()
	}
	go func() {
		wg.Wait()
		close(results)
	}()
	var merged []crackState
	for batch := range results {
		merged = append(merged, batch...)
		if len(merged) > maxSymbolicStates*2 {
			merged = dedupStates(merged)
			pruneStates(&merged)
		}
	}
	// workers 已全部退出（results 已关）：errCh 有值才读，无错误时
	// 不能阻塞等——那是必死锁（无人再发送）。
	select {
	case err := <-errCh:
		if err != nil {
			return nil, err
		}
	default:
	}
	return merged, nil
}

func pruneStates(states *[]crackState) {
	if len(*states) <= maxSymbolicStates {
		return
	}
	sort.Slice(*states, func(i, j int) bool {
		ai, aj := assignedCount(&(*states)[i].key), assignedCount(&(*states)[j].key)
		if ai != aj {
			return ai > aj
		}
		if (*states)[i].outLen != (*states)[j].outLen {
			return (*states)[i].outLen > (*states)[j].outLen
		}
		return (*states)[i].src < (*states)[j].src
	})
	*states = (*states)[:maxSymbolicStates]
}

func assignedCount(key *[16]partialKeyByte) int {
	n := 0
	for _, k := range key {
		if k.set {
			n++
		}
	}
	return n
}

func partialGameHeaderPlausible(key *[16]partialKeyByte, gameMasked []byte) bool {
	if gameMasked == nil {
		return true
	}
	if len(gameMasked) < 8 {
		return false
	}
	var org [4]byte
	for i := 0; i < 4; i++ {
		if !key[4+i].set {
			return true
		}
		org[i] = gameMasked[4+i] ^ key[4+i].v
	}
	orgSize := int(binary.LittleEndian.Uint32(org[:]))
	maxOrg := min(maxLzOutputBound(len(gameMasked)), maxReasonableDecomp)
	return orgSize >= 2 && orgSize <= maxOrg && (orgSize&1) == 0
}

func partialSceneHeaderPlausible(key *[16]partialKeyByte, sceneMasked []byte) bool {
	key4, ok := partialKey4(key)
	if !ok {
		return true
	}
	return sceneOrgTuplePlausible(sceneMasked, key4)
}

type bruteJob struct {
	stateIdx int
	start    uint32
	end      uint32
}

func completeNearKeys(seedMasked, gameMasked []byte, crossScene [][]byte, states []crackState) [][16]byte {
	var jobs []bruteJob
	for idx := range states {
		missing := missingKeyCount(&states[idx].key)
		if missing > maxBruteMissingKey {
			continue
		}
		var combinations uint32
		switch missing {
		case 0:
			combinations = 1
		case 1:
			combinations = 256
		case 2:
			combinations = 65536
		}
		for start := uint32(0); start < combinations; {
			end := min(start+bruteChunk, combinations)
			jobs = append(jobs, bruteJob{stateIdx: idx, start: start, end: end})
			start = end
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	workers := min(workerCount(), len(jobs))
	var merged [][16]byte
	if workers <= 1 {
		for _, job := range jobs {
			bruteJobRun(job, states, seedMasked, gameMasked, crossScene, &merged)
			if len(merged) > maxBruteCandidates {
				return nil
			}
		}
	} else {
		var nextJob atomic.Int64
		var wg sync.WaitGroup
		var mu sync.Mutex
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				var local [][16]byte
				for {
					i := int(nextJob.Add(1) - 1)
					if i >= len(jobs) {
						break
					}
					bruteJobRun(jobs[i], states, seedMasked, gameMasked, crossScene, &local)
					if len(local) > maxBruteCandidates {
						break
					}
				}
				mu.Lock()
				merged = append(merged, local...)
				mu.Unlock()
			}()
		}
		wg.Wait()
	}
	merged = dedupFullKeys(merged)
	if len(merged) > maxBruteCandidates {
		return nil
	}
	return merged
}

func bruteJobRun(job bruteJob, states []crackState, seedMasked, gameMasked []byte, crossScene [][]byte, out *[][16]byte) {
	st := states[job.stateIdx]
	var missing []int
	for i := 0; i < 16; i++ {
		if !st.key[i].set {
			missing = append(missing, i)
		}
	}
	for code := job.start; code < job.end; code++ {
		partial := st.key
		switch len(missing) {
		case 0:
		case 1:
			partial[missing[0]] = partialKeyByte{set: true, v: byte(code)}
		case 2:
			partial[missing[0]] = partialKeyByte{set: true, v: byte(code >> 8)}
			partial[missing[1]] = partialKeyByte{set: true, v: byte(code)}
		default:
			return
		}
		key, ok := fullKey(&partial)
		if !ok {
			continue
		}
		tryCompletedKey(&key, seedMasked, gameMasked, crossScene, out)
		if len(*out) > maxBruteCandidates {
			return
		}
	}
}

func tryCompletedKey(key *[16]byte, seedMasked, gameMasked []byte, crossScene [][]byte, out *[][16]byte) {
	if !validateScenePrefix(key, seedMasked) {
		return
	}
	if gameMasked != nil && !validateGameexeLzHeader(key, gameMasked) {
		return
	}
	n := min(3, len(crossScene))
	for i := 0; i < n; i++ {
		if !validateScenePrefix(key, crossScene[i]) {
			return
		}
	}
	*out = append(*out, *key)
}

func validateGameexeLzHeader(key *[16]byte, masked []byte) bool {
	if len(masked) < 8 {
		return false
	}
	var h [8]byte
	for i := 0; i < 8; i++ {
		h[i] = masked[i] ^ key[i&0x0f]
	}
	comp := int(binary.LittleEndian.Uint32(h[0:4]))
	org := int(binary.LittleEndian.Uint32(h[4:8]))
	maxOrg := min(maxLzOutputBound(len(masked)), maxReasonableDecomp)
	return comp == len(masked) && org >= 2 && org <= maxOrg && (org&1) == 0
}

func expandFlagGroup(masked []byte, state crackState) ([]crackState, error) {
	if state.src >= len(masked) {
		return nil, nil
	}
	flagPos := state.src
	parallelFirstGroup := flagPos == 8 && state.outLen == 0
	flagKeyIdx := flagPos & 0x0f
	var flagStates []flaggedState
	if k := state.key[flagKeyIdx]; k.set {
		flag := masked[flagPos] ^ k.v
		if flagPos == 8 && state.outLen == 0 && (flag&0x07) != 0x03 {
			return nil, nil
		}
		st := state.clone()
		st.src++
		flagStates = append(flagStates, flaggedState{st, flag})
	} else if flagPos == 8 && state.outLen == 0 {
		// 首组前三 token 必为 0x84 字面量、0x00 字面量、零游程回引，
		// 故 flag 低三位固定 0b011（LSB 先行：bit0=1,bit1=1,bit2=0）。
		for f := 0; f < 256; f++ {
			flag := byte(f)
			if (flag & 0x07) != 0x03 {
				continue
			}
			st := state.clone()
			if assignKey(&st.key, flagKeyIdx, masked[flagPos]^flag) {
				st.src++
				flagStates = append(flagStates, flaggedState{st, flag})
			}
		}
	} else {
		for f := 0; f < 256; f++ {
			flag := byte(f)
			st := state.clone()
			if assignKey(&st.key, flagKeyIdx, masked[flagPos]^flag) {
				st.src++
				flagStates = append(flagStates, flaggedState{st, flag})
			}
		}
	}
	active := flagStates
	for bit := 0; bit < 8; bit++ {
		next := expandFlagBit(masked, active, uint(bit), parallelFirstGroup)
		next = dedupFlagStates(next)
		if len(next) > maxSymbolicStates {
			sort.Slice(next, func(i, j int) bool {
				ai, aj := assignedCount(&next[i].st.key), assignedCount(&next[j].st.key)
				if ai != aj {
					return ai > aj
				}
				if next[i].st.outLen != next[j].st.outLen {
					return next[i].st.outLen > next[j].st.outLen
				}
				return next[i].st.src < next[j].st.src
			})
			next = next[:maxSymbolicStates]
		}
		active = next
		keyRecLog("    flag@%d bit%d states=%d", flagPos, bit, len(active))
		if len(active) == 0 {
			break
		}
	}
	out := make([]crackState, len(active))
	for i, a := range active {
		out[i] = a.st
	}
	return out, nil
}

type flaggedState struct {
	st   crackState
	flag byte
}

type flaggedKey struct {
	st   crackStateKey
	flag byte
}

func dedupFlagStates(in []flaggedState) []flaggedState {
	seen := make(map[flaggedKey]bool, len(in))
	out := in[:0]
	for _, s := range in {
		k := flaggedKey{st: crackStateKeyOf(&s.st), flag: s.flag}
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}

func expandFlagBit(masked []byte, active []flaggedState, bit uint, parallel bool) []flaggedState {
	expandOne := func(st crackState, flag byte, out *[]flaggedState) {
		if st.outLen >= sceneHeaderSize {
			*out = append(*out, flaggedState{st, flag})
			return
		}
		if (flag>>bit)&1 != 0 {
			if st2, ok := expandLiteral(masked, st.clone()); ok {
				*out = append(*out, flaggedState{st2, flag})
			}
		} else {
			for _, st2 := range expandBackref(masked, st.clone()) {
				*out = append(*out, flaggedState{st2, flag})
			}
		}
	}
	workers := 1
	if parallel {
		workers = min(workerCount(), len(active))
	}
	if workers <= 1 {
		var next []flaggedState
		for _, a := range active {
			expandOne(a.st, a.flag, &next)
		}
		return next
	}
	buckets := make([][]flaggedState, workers)
	for i, a := range active {
		buckets[i%workers] = append(buckets[i%workers], a)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var next []flaggedState
	for _, bucket := range buckets {
		bucket := bucket
		wg.Add(1)
		go func() {
			defer wg.Done()
			var local []flaggedState
			for _, a := range bucket {
				expandOne(a.st, a.flag, &local)
			}
			mu.Lock()
			next = append(next, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return next
}

func expandLiteral(masked []byte, st crackState) (crackState, bool) {
	if st.src >= len(masked) || st.src >= maxSymbolicSrc {
		return st, false
	}
	idx := st.src & 0x0f
	var sym symByte
	if k := st.key[idx]; k.set {
		sym = symByte{v: masked[st.src] ^ k.v}
	} else {
		sym = symByte{isKey: true, keyIdx: byte(idx), v: masked[st.src]}
	}
	st.src++
	if !appendSymbolic(&st, sym) {
		return st, false
	}
	return st, true
}

func expandBackref(masked []byte, st crackState) []crackState {
	if st.src+1 >= len(masked) || st.src+1 >= maxSymbolicSrc || st.outLen == 0 {
		return nil
	}
	p0, p1 := st.src, st.src+1
	k0, k1 := p0&0x0f, p1&0x0f
	var b0Known, b1Known byte
	b0Set, b1Set := false, false
	if st.key[k0].set {
		b0Known, b0Set = masked[p0]^st.key[k0].v, true
	}
	if st.key[k1].set {
		b1Known, b1Set = masked[p1]^st.key[k1].v, true
	}
	if b0Set && b1Set {
		raw := uint16(b0Known) | uint16(b1Known)<<8
		if done, ok := applyBackrefRaw(st.clone(), raw); ok {
			return []crackState{done}
		}
		return nil
	}
	maxDist := min(st.outLen, 4095)
	var out []crackState
	for dist := 1; dist <= maxDist; dist++ {
		for length := 2; length <= 17; length++ {
			raw := uint16(dist)<<4 | uint16(length-2)
			lo, hi := byte(raw), byte(raw>>8)
			if b0Set && b0Known != lo {
				continue
			}
			if b1Set && b1Known != hi {
				continue
			}
			candidate := st.clone()
			if !assignKey(&candidate.key, k0, masked[p0]^lo) || !assignKey(&candidate.key, k1, masked[p1]^hi) {
				continue
			}
			if done, ok := applyBackrefRaw(candidate, raw); ok {
				out = append(out, done)
			}
		}
	}
	return out
}

func applyBackrefRaw(st crackState, raw uint16) (crackState, bool) {
	dist := int(raw >> 4)
	length := int(raw&0x0f) + 2
	if dist == 0 || dist > st.outLen {
		return st, false
	}
	st.src += 2
	for i := 0; i < length; i++ {
		if st.outLen >= sceneHeaderSize {
			break
		}
		srcIdx := st.outLen - dist
		if srcIdx < 0 {
			return st, false
		}
		sym := st.out[srcIdx]
		if !appendSymbolic(&st, sym) {
			return st, false
		}
	}
	return st, true
}

func appendSymbolic(st *crackState, sym symByte) bool {
	index := st.outLen
	if index >= len(st.out) {
		return false
	}
	st.out[index] = sym
	st.outLen++
	if expected, ok := exactSceneHeaderByte(index); ok {
		if !constrainSymbol(&st.key, sym, expected) {
			return false
		}
	}
	return checkAllExact(st) && checkPartialSceneHeader(st)
}

func exactSceneHeaderByte(index int) (byte, bool) {
	switch {
	case index == 0:
		return 0x84, true
	case index >= 1 && index <= 3:
		return 0x00, true
	case index == 12:
		return 0x84, true
	case index >= 13 && index <= 15:
		return 0x00, true
	}
	return 0, false
}

func constrainSymbol(key *[16]partialKeyByte, sym symByte, expected byte) bool {
	if !sym.isKey {
		return sym.v == expected
	}
	return assignKey(key, int(sym.keyIdx), sym.v^expected)
}

func checkAllExact(st *crackState) bool {
	for idx := 0; idx < st.outLen; idx++ {
		sym := st.out[idx]
		// 只查常量位（0-3 与 12-15）：其余位置没有期望值，扫全程纯浪费，
		// 而 appendSymbolic 在每个输出字节上都要调这里。
		if _, isExact := exactSceneHeaderByte(idx); !isExact {
			continue
		}
		expected, ok := exactSceneHeaderByte(idx)
		if !ok {
			continue
		}
		if v, resolved := resolveSym(sym, &st.key); resolved {
			if v != expected {
				return false
			}
		}
	}
	return true
}

func resolveSym(sym symByte, key *[16]partialKeyByte) (byte, bool) {
	if !sym.isKey {
		return sym.v, true
	}
	if k := key[sym.keyIdx]; k.set {
		return sym.v ^ k.v, true
	}
	return 0, false
}

func symDword(st *crackState, dwordIdx int) (uint32, bool) {
	base := dwordIdx * 4
	if base+4 > st.outLen {
		return 0, false
	}
	var b [4]byte
	for i := 0; i < 4; i++ {
		v, ok := resolveSym(st.out[base+i], &st.key)
		if !ok {
			return 0, false
		}
		b[i] = v
	}
	return binary.LittleEndian.Uint32(b[:]), true
}

func checkPartialSceneHeader(st *crackState) bool {
	d := func(i int) (uint32, bool) { return symDword(st, i) }
	if v, ok := d(0); ok && v != sceneHeaderSize {
		return false
	}
	if v, ok := d(3); ok && v != sceneHeaderSize {
		return false
	}
	if c4, ok4 := d(4); ok4 {
		if c6, ok6 := d(6); ok6 && c4 != c6 {
			return false
		}
	}
	if c14, ok14 := d(14); ok14 {
		if c16, ok16 := d(16); ok16 && c14 != c16 {
			return false
		}
		if c18, ok18 := d(18); ok18 && c14 != c18 {
			return false
		}
	}
	if c20, ok20 := d(20); ok20 {
		if c22, ok22 := d(22); ok22 && c20 != c22 {
			return false
		}
		if c24, ok24 := d(24); ok24 && c20 != c24 {
			return false
		}
	}
	if c26, ok26 := d(26); ok26 {
		if c28, ok28 := d(28); ok28 && c26 != c28 {
			return false
		}
	}
	if v, ok := d(4); ok && v > 16_000_000 {
		return false
	}
	if scnOfs, ok1 := d(1); ok1 {
		if scnSize, ok2 := d(2); ok2 {
			if labelOfs, ok3 := d(7); ok3 {
				if scnSize == 0 || labelOfs != scnOfs+scnSize {
					return false
				}
			}
		}
	}
	// 偏移链：每段 ofs = 上段 ofs + cnt*elem。任一段三元组齐全就必须成立。
	relations := []struct{ a, cnt, b, elem int }{
		{7, 8, 9, 4}, {9, 10, 11, 4}, {11, 12, 13, 8}, {13, 14, 15, 8},
		{15, 16, 17, 8}, {19, 20, 21, 4}, {21, 22, 23, 8}, {25, 26, 27, 8},
		{29, 30, 31, 4},
	}
	for _, r := range relations {
		av, aOk := d(r.a)
		cv, cOk := d(r.cnt)
		bv, bOk := d(r.b)
		if !checkOffsetRelationOpt(av, aOk, cv, cOk, bv, bOk, uint32(r.elem)) {
			return false
		}
	}
	for _, pair := range [][2]int{{17, 19}, {23, 25}, {27, 29}} {
		a, okA := d(pair[0])
		b, okB := d(pair[1])
		if okA && okB && (b < a || ((b-a)&1) != 0) {
			return false
		}
	}
	return true
}

func checkOffsetRelationOpt(a uint32, aOk bool, cnt uint32, cntOk bool, b uint32, bOk bool, elemSize uint32) bool {
	if !(aOk && cntOk && bOk) {
		return true
	}
	return cnt <= 16_000_000 && b == a+cnt*elemSize
}

func checkOffsetRelation(a, cnt, b uint32, elemSize uint32) bool {
	return cnt <= 16_000_000 && b == a+cnt*elemSize
}

// --- 校验 ------------------------------------------------------------

func decodeScenePrefix(key *[16]byte, masked []byte) ([]byte, int, bool) {
	if len(masked) < 12 {
		return nil, 0, false
	}
	take := min(len(masked), maxSymbolicSrc)
	plain := make([]byte, take)
	for i := 0; i < take; i++ {
		plain[i] = masked[i] ^ key[i&0x0f]
	}
	compLen, _ := readU32LE(plain, 0)
	orgLenV, _ := readU32LE(plain, 4)
	orgLen := int(orgLenV)
	maxOrg := min(maxLzOutputBound(len(masked)), maxReasonableDecomp)
	if int(compLen) != len(masked) || orgLen < sceneHeaderSize || orgLen > maxOrg {
		return nil, 0, false
	}
	decoded, ok := decompressLzPrefixPartial(plain, len(masked), sceneHeaderSize)
	return decoded, orgLen, ok
}

func validateScenePrefix(key *[16]byte, masked []byte) bool {
	header, size, ok := decodeScenePrefix(key, masked)
	if !ok {
		return false
	}
	return sceneObjectLayoutOK(header, size)
}

func validateScenePackKey(key *[16]byte, pack *parsedScenePack) bool {
	checked := 0
	for _, blob := range pack.blobs {
		plain := decryptMasked(blob.masked, key)
		compLenV, ok1 := readU32LE(plain, 0)
		orgLenV, ok2 := readU32LE(plain, 4)
		if !ok1 || !ok2 {
			return false
		}
		compLen, orgLen := int(compLenV), int(orgLenV)
		maxOrg := min(maxLzOutputBound(len(plain)), maxReasonableDecomp)
		if compLen != len(plain) || orgLen < sceneHeaderSize || orgLen > maxOrg {
			return false
		}
		decoded, ok := decompressSiglusLZ(plain)
		if !ok || len(decoded) != orgLen || !sceneObjectLayoutOK(decoded, orgLen) {
			return false
		}
		checked++
		if checked >= scenePackValidateMax {
			break
		}
	}
	return checked > 0
}

func validateGameexeKey(key *[16]byte, data []byte) bool {
	if len(data) < 16 {
		return false
	}
	if v, ok := readU32LE(data, 4); ok && v == 0 {
		return false
	}
	plain := make([]byte, len(data)-8)
	for i, b := range data[8:] {
		plain[i] = b ^ GameexeCode[i&0xff] ^ key[i&0x0f]
	}
	compLenV, ok1 := readU32LE(plain, 0)
	orgLenV, ok2 := readU32LE(plain, 4)
	if !ok1 || !ok2 {
		return false
	}
	compLen, orgLen := int(compLenV), int(orgLenV)
	maxOrg := min(maxLzOutputBound(len(plain)), maxReasonableDecomp)
	if compLen != len(plain) || orgLen == 0 || orgLen > maxOrg || (orgLen&1) != 0 {
		return false
	}
	decoded, ok := decompressSiglusLZ(plain)
	if !ok || len(decoded) != orgLen || len(decoded)&1 != 0 {
		return false
	}
	text, ok := decodeUTF16LEStrict(decoded)
	if !ok {
		return false
	}
	return looksLikeGameexeText(text)
}

func decodeUTF16LEStrict(data []byte) (string, bool) {
	if len(data)%2 != 0 {
		return "", false
	}
	words := make([]uint16, len(data)/2)
	for i := range words {
		words[i] = binary.LittleEndian.Uint16(data[2*i:])
	}
	// 手工拒绝孤代理项，对齐 Rust String::from_utf16 的 Err 语义。
	for i := 0; i < len(words); i++ {
		w := words[i]
		if w >= 0xD800 && w <= 0xDBFF {
			if i+1 >= len(words) || words[i+1] < 0xDC00 || words[i+1] > 0xDFFF {
				return "", false
			}
			i++
		} else if w >= 0xDC00 && w <= 0xDFFF {
			return "", false
		}
	}
	return string(utf16.Decode(words)), true
}

func looksLikeGameexeText(text string) bool {
	if text == "" {
		return false
	}
	useful, total := 0, 0
	for _, ch := range text {
		if total >= 8192 {
			break
		}
		total++
		if !unicode.IsControl(ch) || ch == '\r' || ch == '\n' || ch == '\t' {
			useful++
		}
	}
	return total > 0 && useful*100 >= total*90
}

func runtimeI32Usize(v uint32) int {
	n := int(int32(v))
	if n < 0 {
		return 0
	}
	return n
}

func runtimeRangeFits(ofs, cnt uint32, elemSize, chunkLen int) bool {
	o, c := runtimeI32Usize(ofs), runtimeI32Usize(cnt)
	end := int64(o) + int64(c)*int64(elemSize)
	return end <= int64(chunkLen)
}

func validateSceneRuntimeBounds(d *[33]uint32, chunkLen int) bool {
	scnOfs, scnSize := runtimeI32Usize(d[1]), runtimeI32Usize(d[2])
	if int64(scnOfs)+int64(scnSize) > int64(chunkLen) {
		return false
	}
	if !runtimeRangeFits(d[3], d[4], 8, chunkLen) {
		return false
	}
	if runtimeI32Usize(d[5]) > chunkLen {
		return false
	}
	if !runtimeRangeFits(d[7], d[8], 4, chunkLen) {
		return false
	}
	if !runtimeRangeFits(d[9], d[10], 4, chunkLen) {
		return false
	}
	return true
}

func sceneHeaderDwords(decoded []byte) ([33]uint32, bool) {
	var d [33]uint32
	for i := 0; i < 33; i++ {
		v, ok := readU32LE(decoded, i*4)
		if !ok {
			return d, false
		}
		d[i] = v
	}
	return d, true
}

func validateSceneHeader(decoded []byte, expectedOrgSize int, hasExpected bool) bool {
	if len(decoded) < sceneHeaderSize {
		return false
	}
	d, ok := sceneHeaderDwords(decoded)
	if !ok {
		return false
	}
	orgSize := expectedOrgSize
	if !hasExpected {
		orgSize = len(decoded)
	}
	if !validateSceneRuntimeBounds(&d, orgSize) {
		return false
	}
	if d[0] != sceneHeaderSize || d[3] != sceneHeaderSize {
		return false
	}
	if d[4] != d[6] || d[14] != d[16] || d[14] != d[18] || d[20] != d[22] || d[20] != d[24] || d[26] != d[28] {
		return false
	}
	if d[5] != 132+d[4]*8 {
		return false
	}
	if d[1] < d[5] || ((d[1]-d[5])&1) != 0 || d[2] == 0 || d[7] != d[1]+d[2] {
		return false
	}
	rels := []struct{ a, c, b int }{
		{7, 8, 9}, {9, 10, 11}, {11, 12, 13}, {13, 14, 15}, {15, 16, 17},
		{19, 20, 21}, {21, 22, 23}, {25, 26, 27}, {29, 30, 31},
	}
	elems := []uint32{4, 4, 8, 8, 8, 4, 8, 8, 4}
	for i, r := range rels {
		if !checkOffsetRelation(d[r.a], d[r.c], d[r.b], elems[i]) {
			return false
		}
	}
	for _, p := range [][2]int{{17, 19}, {23, 25}, {27, 29}} {
		if d[p[1]] < d[p[0]] || ((d[p[1]]-d[p[0]])&1) != 0 {
			return false
		}
	}
	if int64(d[31])+int64(d[32])*4 != int64(orgSize) {
		return false
	}
	for _, idx := range []int{1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 21, 23, 25, 27, 29, 31} {
		if int(d[idx]) > orgSize {
			return false
		}
	}
	return true
}

func sceneObjectLayoutOK(header []byte, orgSize int) bool {
	if len(header) < sceneHeaderSize {
		return false
	}
	d, ok := sceneHeaderDwords(header)
	if !ok {
		return false
	}
	if !validateSceneRuntimeBounds(&d, orgSize) {
		return false
	}
	if d[0] != sceneHeaderSize {
		return false
	}
	if d[4] != d[6] || d[14] != d[16] || d[14] != d[18] || d[20] != d[22] || d[20] != d[24] || d[26] != d[28] {
		return false
	}
	if d[2] == 0 || d[7] != d[1]+d[2] {
		return false
	}
	rels := []struct{ a, c, b int }{
		{7, 8, 9}, {9, 10, 11}, {11, 12, 13}, {13, 14, 15}, {15, 16, 17},
		{19, 20, 21}, {21, 22, 23}, {25, 26, 27}, {29, 30, 31},
	}
	elems := []uint32{4, 4, 8, 8, 8, 4, 8, 8, 4}
	for i, r := range rels {
		if !checkOffsetRelation(d[r.a], d[r.c], d[r.b], elems[i]) {
			return false
		}
	}
	for _, p := range [][2]int{{17, 19}, {23, 25}, {27, 29}} {
		if d[p[1]] < d[p[0]] || ((d[p[1]]-d[p[0]])&1) != 0 {
			return false
		}
	}
	if int64(d[31])+int64(d[32])*4 > int64(orgSize) {
		return false
	}
	for _, idx := range []int{1, 3, 5, 7, 9, 11, 13, 15, 17, 19, 21, 23, 25, 27, 29, 31} {
		if int(d[idx]) > orgSize {
			return false
		}
	}
	return true
}

func decompressLzPrefixPartial(buffer []byte, fullCompLen, target int) ([]byte, bool) {
	if len(buffer) < 8 {
		return nil, false
	}
	compLenV, _ := readU32LE(buffer, 0)
	orgLenV, _ := readU32LE(buffer, 4)
	compLen, orgLen := int(compLenV), int(orgLenV)
	maxOrg := min(maxLzOutputBound(fullCompLen), maxReasonableDecomp)
	if compLen != fullCompLen || orgLen < target || orgLen > maxOrg {
		return nil, false
	}
	out := make([]byte, 0, target)
	src := 8
	for len(out) < target {
		if src >= len(buffer) {
			return nil, false
		}
		flags := buffer[src]
		src++
		for bit := 0; bit < 8; bit++ {
			if len(out) >= target {
				break
			}
			if flags&1 != 0 {
				if src >= len(buffer) {
					return nil, false
				}
				out = append(out, buffer[src])
				src++
			} else {
				if src+1 >= len(buffer) {
					return nil, false
				}
				raw := uint16(buffer[src]) | uint16(buffer[src+1])<<8
				src += 2
				dist := int(raw >> 4)
				length := int(raw&0x0f) + 2
				if dist == 0 || dist > len(out) {
					return nil, false
				}
				for i := 0; i < length; i++ {
					if len(out) >= target {
						break
					}
					out = append(out, out[len(out)-dist])
				}
			}
			flags >>= 1
		}
	}
	return out, true
}

func decryptMasked(masked []byte, key *[16]byte) []byte {
	out := make([]byte, len(masked))
	for i, b := range masked {
		out[i] = b ^ key[i&0x0f]
	}
	return out
}

func xorCycle16(data []byte, key *[16]byte) []byte { return decryptMasked(data, key) }

func xorCycle(data, key []byte) []byte {
	out := make([]byte, len(data))
	for i, b := range data {
		out[i] = b ^ key[i%len(key)]
	}
	return out
}

func decompressSiglusLZ(buffer []byte) ([]byte, bool) {
	if len(buffer) < 8 {
		return nil, false
	}
	compLenV, _ := readU32LE(buffer, 0)
	decompLenV, _ := readU32LE(buffer, 4)
	compLen, decompLen := int(compLenV), int(decompLenV)
	if compLen != len(buffer) || decompLen == 0 {
		return nil, false
	}
	// 与调用方已把关的 max_org 一致：拒绝明显不可能的分配（防坏 key 触发巨量分配）。
	if decompLen > min(maxLzOutputBound(len(buffer)), maxReasonableDecomp) {
		return nil, false
	}
	out := make([]byte, decompLen)
	src, dst := 8, 0
	for dst < decompLen {
		if src >= len(buffer) {
			return nil, false
		}
		flags := buffer[src]
		src++
		for bit := 0; bit < 8; bit++ {
			if dst >= decompLen {
				break
			}
			if flags&1 != 0 {
				if src >= len(buffer) {
					return nil, false
				}
				out[dst] = buffer[src]
				dst++
				src++
			} else {
				if src+1 >= len(buffer) {
					return nil, false
				}
				raw := uint16(buffer[src]) | uint16(buffer[src+1])<<8
				src += 2
				dist := int(raw >> 4)
				length := int(raw&0x0f) + 2
				if dist == 0 || dist > dst {
					return nil, false
				}
				for i := 0; i < length; i++ {
					if dst >= decompLen {
						break
					}
					out[dst] = out[dst-dist]
					dst++
				}
			}
			flags >>= 1
		}
	}
	return out, true
}

func readU32LE(data []byte, off int) (uint32, bool) {
	if off < 0 || off+4 > len(data) {
		return 0, false
	}
	return binary.LittleEndian.Uint32(data[off:]), true
}

// --- 去重 --------------------------------------------------------------

// crackStateKey 把状态压成可比较的值类型作 map 键：结构体数组可直接
// 作键，去掉了拼字符串的分配（每次去重数万个状态，字符串方案在手机
// 上光分配就占大头）。
type crackStateKey struct {
	key    [16]partialKeyByte
	src    uint16
	outLen uint16
	out    [sceneHeaderSize]symByte
}

func crackStateKeyOf(st *crackState) crackStateKey {
	return crackStateKey{key: st.key, src: uint16(st.src), outLen: uint16(st.outLen), out: st.out}
}

func dedupStates(in []crackState) []crackState {
	seen := make(map[crackStateKey]bool, len(in))
	out := in[:0]
	for i := range in {
		k := crackStateKeyOf(&in[i])
		if !seen[k] {
			seen[k] = true
			out = append(out, in[i])
		}
	}
	return out
}

func dedupPartialKeys(in [][16]partialKeyByte) [][16]partialKeyByte {
	seen := make(map[[16]partialKeyByte]bool, len(in))
	out := in[:0]
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

func dedupFullKeys(in [][16]byte) [][16]byte {
	seen := make(map[[16]byte]bool, len(in))
	out := in[:0]
	for _, k := range in {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}
