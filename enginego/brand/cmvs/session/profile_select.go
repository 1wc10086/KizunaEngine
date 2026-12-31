// 对应 Rust profile/select.rs（含 profile.rs 的 Registry 定义）：从只读证据选择
// profile，数据被改过时回退到已知可执行文件。
// 文件发现复用 format/detect.go 的 FindGameDir（比 Rust 固定路径更宽松），
// 但 start 脚本歧义检查与证据标签仍按 Rust 语义处理。
package session

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/brand/cmvs/format"
)

// startScriptPaths / scriptArchivePath 是 Rust select.rs 的 START_SCRIPTS 与
// SCRIPT_ARCHIVE；用于错误文本与歧义检查。
var startScriptPaths = []string{
	"data/pack/start.ps3",
	"data/pack/start.ps2",
	"data/pack/start.pss",
}

const scriptArchivePath = "data/pack/script.cpz"

// FileEvidence 是单个文件的证据：显示标签（通常是相对游戏根目录的路径）+ SHA-256。
type FileEvidence struct {
	Path   string
	SHA256 [32]byte
}

// ReadFileEvidence 对应 FileEvidence::read：流式计算 SHA-256。
func ReadFileEvidence(path, label string) (FileEvidence, error) {
	sha, err := format.FileSHA256Hex(path)
	if err != nil {
		return FileEvidence{}, err
	}
	return FileEvidence{Path: label, SHA256: profileSHA256(sha)}, nil
}

// Evidence 是选择 profile 的只读证据集合。
type Evidence struct {
	StartScript   *FileEvidence
	ScriptArchive *FileEvidence
	Executables   []FileEvidence
}

// EvidenceExecutablesIn 对应 Evidence::executables_in：对 root 下存在的已知
// 可执行文件逐个计算哈希，顺序与 format.ExecutableNames 一致。
func EvidenceExecutablesIn(root string) ([]FileEvidence, error) {
	var out []FileEvidence
	for _, name := range format.ExecutableNames {
		path := filepath.Join(root, name)
		st, err := os.Stat(path)
		if err != nil || st.IsDir() {
			continue
		}
		file, err := ReadFileEvidence(path, name)
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, nil
}

// GameFiles 是按固定文件名找到的游戏文件（相对游戏根目录）。
type GameFiles struct {
	StartScript   string
	ScriptArchive string
}

// DiscoverGameFiles 对应 GameFiles::discover。复用 format.FindGameDir 的目录识别，
// 再补上 Rust 的歧义规则：同一目录下多于一个 start.ps3/ps2/pss 即报错。
func DiscoverGameFiles(root string) (GameFiles, *SelectionError) {
	layout, ok := format.FindGameDir(root)
	if !ok || layout.StartScript == "" {
		return GameFiles{}, selectionMissing(strings.Join(startScriptPaths, " or "))
	}
	if layout.ScriptArchive == "" {
		return GameFiles{}, selectionMissing(scriptArchivePath)
	}
	dir := filepath.Dir(layout.StartScript)
	found := 0
	for _, name := range startScriptPaths {
		st, err := os.Stat(filepath.Join(dir, filepath.Base(name)))
		if err == nil && !st.IsDir() {
			found++
		}
	}
	if found > 1 {
		return GameFiles{}, selectionAmbiguousStartScript()
	}
	label := func(p string) string {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return strings.ReplaceAll(p, "\\", "/")
		}
		return strings.ReplaceAll(rel, "\\", "/")
	}
	return GameFiles{StartScript: label(layout.StartScript), ScriptArchive: label(layout.ScriptArchive)}, nil
}

// StartName 对应 GameFiles::start_name：记录为当前脚本的基名（原始引擎的命名）。
func (f GameFiles) StartName() []byte {
	name := filepath.Base(f.StartScript)
	if name == "" || name == "." {
		name = "start.ps3"
	}
	return []byte(name)
}

// SelectionBasis 是 profile 被选中的依据。
type SelectionBasis int

const (
	// SelectionExplicit：显式选择 profile；记录匹配只用于报告。
	SelectionExplicit SelectionBasis = iota
	// SelectionData：数据哈希命中记录；没有已知可执行文件。
	SelectionData
	// SelectionDataAndBinary：数据哈希命中，且现存的每个可执行文件都是该 profile 的二进制。
	SelectionDataAndBinary
	// SelectionBinary：数据被修改；现存的每个可执行文件唯一确定一个游戏记录。
	SelectionBinary
)

// String 与 Rust `{:?}` 的变体名一致（日志里 basis=...）。
func (b SelectionBasis) String() string {
	switch b {
	case SelectionExplicit:
		return "Explicit"
	case SelectionData:
		return "Data"
	case SelectionDataAndBinary:
		return "DataAndBinary"
	case SelectionBinary:
		return "Binary"
	}
	return ""
}

// ProfileSelection 是选中的 profile 及其证据。
type ProfileSelection struct {
	Profile *EngineProfile
	// Record 是由数据或唯一匹配的已知可执行文件确定的记录。
	Record   *GameRecord
	Basis    SelectionBasis
	Evidence []string
}

// Game 是选中的 profile 与识别它所用的文件。
type Game struct {
	Files     GameFiles
	Selection ProfileSelection
}

// SelectionErrorKind 是选择错误类别（Rust SelectionError 的变体）。
type SelectionErrorKind int

const (
	SelectionIo SelectionErrorKind = iota
	SelectionMissingFile
	SelectionAmbiguousStartScript
	SelectionUnknownProfile
	SelectionNoDataEvidence
	SelectionUnknownGame
	SelectionUnknownBinary
)

// SelectionError 对应 Rust SelectionError；Err 只在 IO 类别使用。
type SelectionError struct {
	Kind     SelectionErrorKind
	Err      error
	Name     string
	Evidence []string
	Game     string
	File     string
	SHA256   [32]byte
}

func selectionIO(err error) *SelectionError { return &SelectionError{Kind: SelectionIo, Err: err} }
func selectionMissing(name string) *SelectionError {
	return &SelectionError{Kind: SelectionMissingFile, Name: name}
}
func selectionAmbiguousStartScript() *SelectionError {
	return &SelectionError{Kind: SelectionAmbiguousStartScript}
}
func selectionUnknownProfile(id string) *SelectionError {
	return &SelectionError{Kind: SelectionUnknownProfile, Name: id}
}
func selectionNoDataEvidence() *SelectionError { return &SelectionError{Kind: SelectionNoDataEvidence} }
func selectionUnknownGame(evidence []string) *SelectionError {
	return &SelectionError{Kind: SelectionUnknownGame, Evidence: evidence}
}
func selectionUnknownBinary(game, file string, sha [32]byte) *SelectionError {
	return &SelectionError{Kind: SelectionUnknownBinary, Game: game, File: file, SHA256: sha}
}

// Error 对应 Rust SelectionError 的 Display，文本逐字一致。
func (e *SelectionError) Error() string {
	switch e.Kind {
	case SelectionIo:
		return "profile evidence: " + e.Err.Error()
	case SelectionMissingFile:
		return "profile evidence: missing " + e.Name
	case SelectionAmbiguousStartScript:
		return "profile evidence: more than one of start.ps3/ps2/pss exists"
	case SelectionUnknownProfile:
		return "unknown engine profile " + e.Name
	case SelectionNoDataEvidence:
		return "no start script or script archive to identify the game; explicit profile selection required"
	case SelectionUnknownGame:
		return fmt.Sprintf("game data matches no recorded game (%s); explicit profile selection required",
			strings.Join(e.Evidence, "; "))
	case SelectionUnknownBinary:
		return fmt.Sprintf("%s sha256=%s is not a recorded executable of %s (unregistered patch?); explicit profile selection required",
			e.File, hex.EncodeToString(e.SHA256[:]), e.Game)
	}
	return ""
}

// Unwrap 对应 Rust Error::source 只转发 IO 错误的行为。
func (e *SelectionError) Unwrap() error {
	if e.Kind == SelectionIo {
		return e.Err
	}
	return nil
}

// Registry 是可信运行时 profile 与游戏记录表。
type Registry struct {
	profiles []*EngineProfile
	games    []GameRecord
}

// NewRegistry 对应 Registry::new。
func NewRegistry(profiles []*EngineProfile, games []GameRecord) *Registry {
	return &Registry{profiles: profiles, games: games}
}

// Profiles 对应 Registry::profiles。
func (r *Registry) Profiles() []*EngineProfile { return r.profiles }

// Games 对应 Registry::games。
func (r *Registry) Games() []GameRecord { return r.games }

// Profile 对应 Registry::profile。
func (r *Registry) Profile(id string) *EngineProfile {
	for _, p := range r.profiles {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ResolveProfile 对应 Registry::resolve_profile：先按 profile ID，再按登记的游戏名。
func (r *Registry) ResolveProfile(selector string) *EngineProfile {
	if p := r.Profile(selector); p != nil {
		return p
	}
	for i := range r.games {
		if r.games[i].Game == selector {
			return r.Profile(r.games[i].Profile)
		}
	}
	return nil
}

// Binary 对应 Registry::binary：按可执行文件哈希找 profile 与身份。
func (r *Registry) Binary(sha256 [32]byte) (*EngineProfile, *Binary) {
	for _, p := range r.profiles {
		if b := p.Binary(sha256); b != nil {
			return p, b
		}
	}
	return nil, nil
}

func selectionDescribe(kind string, file FileEvidence) string {
	return fmt.Sprintf("%s %s sha256=%s", kind, file.Path, hex.EncodeToString(file.SHA256[:]))
}

func selectionStartMatches(g *GameRecord, file FileEvidence) bool {
	for _, known := range g.StartScripts {
		if known.SHA256 == file.SHA256 {
			return true
		}
	}
	return false
}

func selectionExecutablesMatch(g *GameRecord, executables []FileEvidence) bool {
	if len(executables) == 0 {
		return false
	}
	for _, exe := range executables {
		found := false
		for _, known := range g.Executables {
			if known.SHA256 == exe.SHA256 {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Select 对应 Registry::select。explicit 为 nil 表示未显式选择。
func (r *Registry) Select(explicit *string, evidence Evidence) (ProfileSelection, *SelectionError) {
	var notes []string
	if evidence.StartScript != nil {
		notes = append(notes, selectionDescribe("start", *evidence.StartScript))
	}
	if evidence.ScriptArchive != nil {
		notes = append(notes, selectionDescribe("archive", *evidence.ScriptArchive))
	}
	for _, f := range evidence.Executables {
		notes = append(notes, selectionDescribe("executable", f))
	}

	var dataMatches []*GameRecord
	if evidence.StartScript != nil || evidence.ScriptArchive != nil {
		for i := range r.games {
			g := &r.games[i]
			if evidence.StartScript != nil && !selectionStartMatches(g, *evidence.StartScript) {
				continue
			}
			if evidence.ScriptArchive != nil && evidence.ScriptArchive.SHA256 != g.ScriptArchive.SHA256 {
				continue
			}
			dataMatches = append(dataMatches, g)
		}
	}

	uniqueData := func(matches []*GameRecord) *GameRecord {
		if len(matches) == 1 {
			return matches[0]
		}
		if len(matches) > 1 && len(evidence.Executables) > 0 {
			var narrowed []*GameRecord
			for _, g := range matches {
				if selectionExecutablesMatch(g, evidence.Executables) {
					narrowed = append(narrowed, g)
				}
			}
			if len(narrowed) == 1 {
				return narrowed[0]
			}
		}
		return nil
	}

	if explicit != nil {
		profile := r.ResolveProfile(*explicit)
		if profile == nil {
			return ProfileSelection{}, selectionUnknownProfile(*explicit)
		}
		var matchingProfile []*GameRecord
		for _, g := range dataMatches {
			if g.Profile == profile.ID {
				matchingProfile = append(matchingProfile, g)
			}
		}
		record := uniqueData(matchingProfile)
		if record != nil {
			notes = append(notes, fmt.Sprintf("data matches game %s (%s)", record.Game, record.Profile))
		} else if game := uniqueData(dataMatches); game != nil {
			notes = append(notes, fmt.Sprintf("data matches game %s (%s)", game.Game, game.Profile))
			notes = append(notes, "explicit profile differs; game record not applied")
		} else if len(dataMatches) > 0 {
			notes = append(notes, "explicit profile differs; game record not applied")
		}
		return ProfileSelection{
			Profile:  profile,
			Record:   record,
			Basis:    SelectionExplicit,
			Evidence: notes,
		}, nil
	}

	data := uniqueData(dataMatches)
	if data != nil {
		notes = append(notes, fmt.Sprintf("data matches game %s (%s)", data.Game, data.Profile))
	}
	if evidence.StartScript == nil && evidence.ScriptArchive == nil {
		return ProfileSelection{}, selectionNoDataEvidence()
	}
	var game *GameRecord
	if data != nil {
		game = data
	} else {
		var candidates []*GameRecord
		for i := range r.games {
			if selectionExecutablesMatch(&r.games[i], evidence.Executables) {
				candidates = append(candidates, &r.games[i])
			}
		}
		if len(candidates) != 1 {
			return ProfileSelection{}, selectionUnknownGame(notes)
		}
		game = candidates[0]
		// 被改过的哈希是预期内的；只属于另一个游戏的哈希不是。
		conflict := false
		for i := range r.games {
			other := &r.games[i]
			if other.Game == game.Game {
				continue
			}
			if evidence.StartScript != nil &&
				!selectionStartMatches(game, *evidence.StartScript) &&
				selectionStartMatches(other, *evidence.StartScript) {
				conflict = true
				break
			}
			if evidence.ScriptArchive != nil &&
				game.ScriptArchive.SHA256 != evidence.ScriptArchive.SHA256 &&
				other.ScriptArchive.SHA256 == evidence.ScriptArchive.SHA256 {
				conflict = true
				break
			}
		}
		if conflict {
			return ProfileSelection{}, selectionUnknownGame(notes)
		}
		notes = append(notes, fmt.Sprintf("modified data; executables uniquely match game %s (%s)", game.Game, game.Profile))
	}

	for _, exe := range evidence.Executables {
		found := false
		for _, known := range game.Executables {
			if known.SHA256 == exe.SHA256 {
				found = true
				break
			}
		}
		if !found {
			return ProfileSelection{}, selectionUnknownBinary(game.Game, exe.Path, exe.SHA256)
		}
	}

	profile := r.Profile(game.Profile)
	if profile == nil {
		return ProfileSelection{}, selectionUnknownProfile(game.Profile)
	}
	basis := SelectionDataAndBinary
	if data == nil {
		basis = SelectionBinary
	} else if len(evidence.Executables) == 0 {
		basis = SelectionData
	}
	return ProfileSelection{Profile: profile, Record: game, Basis: basis, Evidence: notes}, nil
}

// IdentifyGame 对应 Registry::identify_game：读取启动脚本、封包与可执行文件的
// 哈希来识别游戏目录，不执行也不修改游戏文件。
func (r *Registry) IdentifyGame(root string, explicit *string) (Game, *SelectionError) {
	files, selErr := DiscoverGameFiles(root)
	if selErr != nil {
		return Game{}, selErr
	}
	startSHA, err := format.FileSHA256Hex(filepath.Join(root, files.StartScript))
	if err != nil {
		return Game{}, selectionIO(err)
	}
	archiveSHA, err := format.FileSHA256Hex(filepath.Join(root, files.ScriptArchive))
	if err != nil {
		return Game{}, selectionIO(err)
	}
	executables, err := EvidenceExecutablesIn(root)
	if err != nil {
		return Game{}, selectionIO(err)
	}
	evidence := Evidence{
		StartScript:   &FileEvidence{Path: files.StartScript, SHA256: profileSHA256(startSHA)},
		ScriptArchive: &FileEvidence{Path: files.ScriptArchive, SHA256: profileSHA256(archiveSHA)},
		Executables:   executables,
	}
	selection, selErr := r.Select(explicit, evidence)
	if selErr != nil {
		return Game{}, selErr
	}
	return Game{Files: files, Selection: selection}, nil
}

// LogLines 对应 ProfileSelection::log_lines：日志与回放头里的 `#` 注释行。
func (p ProfileSelection) LogLines() []string {
	record := "-"
	if p.Record != nil {
		record = p.Record.Game
	}
	lines := []string{fmt.Sprintf("# engine profile %s basis=%s record=%s", p.Profile.ID, p.Basis, record)}
	for _, e := range p.Evidence {
		lines = append(lines, "# profile evidence: "+e)
	}
	return lines
}
