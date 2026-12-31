package session

// sceneSource 把 format.ScenePck 适配成 vm.SceneSource。
//
// 这一层解决一个具体问题：format 表达的是"包"（场景名表、增量命令表、
// 字符串编码），VM 需要的是"场景流"（按编号解压、按编号取命令偏移）。
// 适配放在 session 而不是 vm，是为了让 vm 不依赖 format 包（测试里可以用
// 内存场景夹具）。

import (
	"fmt"
	"os"

	"kizuna/enginego/brand/siglus/format"
	"kizuna/enginego/brand/siglus/resource"
	"kizuna/enginego/brand/siglus/vm"
)

type sceneSource struct {
	pck *format.ScenePck
}

func (s *sceneSource) SceneCount() int { return s.pck.SceneCount() }

func (s *sceneSource) FindSceneNo(name string) int { return s.pck.FindSceneNo(name) }

func (s *sceneSource) FindIncCmdNo(name string) (uint32, bool) {
	return s.pck.FindIncCmdNo(name)
}

func (s *sceneSource) SceneData(scnNo int) []byte { return s.pck.SceneData(scnNo) }

func (s *sceneSource) IncCmd(index uint32) (int32, int32, bool) {
	// 按序号取增量命令（不是按 (场景,偏移) 反查）。
	return s.pck.IncCmd(index)
}

func (s *sceneSource) IncCmdCount() int { return s.pck.IncCmdCount() }

func (s *sceneSource) IncProp(index int) (int32, int32, bool) {
	p, ok := s.pck.IncPropAt(index)
	if !ok {
		return 0, 0, false
	}
	return p.Form, p.Size, true
}

func (s *sceneSource) IncPropCount() int { return s.pck.IncPropCount() }

func (s *sceneSource) IncCmdName(index uint32) string { return s.pck.IncCmdName(index) }

func (s *sceneSource) StringCodec() vm.SceneCodec {
	return vm.SceneCodecFromFormat(s.pck.Codec == format.SceneStringsXor)
}

func (s *sceneSource) SceneNameByNo(no int) string { return s.pck.SceneNameByNo(no) }

func (s *Session) sceneSourceForAppendLocked(appendDir string) (*sceneSource, string, error) {
	if s.vm == nil || s.sceneSrc == nil {
		return nil, "", errNotOpen
	}
	if appendDir == s.appendDir {
		return s.sceneSrc, s.scenePckPath, nil
	}
	requestedPath := resource.SceneFileForAppend(s.root, appendDir)
	if requestedPath == "" {
		return nil, "", fmt.Errorf("siglus: Scene.pck missing for append %q", appendDir)
	}
	if requestedPath == s.scenePckPath {
		return s.sceneSrc, requestedPath, nil
	}
	raw, err := os.ReadFile(requestedPath)
	if err != nil {
		return nil, "", fmt.Errorf("siglus: read Scene.pck for append %q: %w", appendDir, err)
	}
	pck, err := format.ScenePckLazyFromBytes(raw, s.scenePckOptions)
	if err != nil {
		return nil, "", fmt.Errorf("siglus: open Scene.pck for append %q: %w", appendDir, err)
	}
	return &sceneSource{pck: pck}, requestedPath, nil
}

// Saves store offsets relative to one append's bytecode. Validate the saved
// PC against that package before changing either the stage or the VM.
func (source *sceneSource) validateSavedScene(appendDir, sceneName string, sceneNo, pc int) (int, error) {
	if sceneName != "" {
		sceneNo = source.FindSceneNo(sceneName)
	}
	data := source.SceneData(sceneNo)
	if len(data) == 0 {
		return sceneNo, fmt.Errorf("siglus: scene %q (%d) missing for append %q", sceneName, sceneNo, appendDir)
	}
	stream, err := vm.NewSceneStream(data, source.StringCodec())
	if err == nil {
		err = stream.SetPC(pc)
	}
	if err != nil {
		return sceneNo, fmt.Errorf("siglus: restore scene %q at PC %#x: %w", sceneName, pc, err)
	}
	return sceneNo, nil
}

func (s *Session) installAppendSceneLocked(source *sceneSource, scenePath, appendDir, appendName string) {
	if source != s.sceneSrc {
		s.pck = source.pck
		s.sceneSrc = source
		s.scenePckPath = scenePath
		s.vm.ReplaceSceneSource(source)
		s.info.SceneCount = source.SceneCount()
	}
	if appendDir != s.appendDir || appendName != s.appendName {
		s.setActiveAppendLocked(appendDir, appendName)
	}
}

func (s *Session) prepareSceneRestoreLocked(appendDir, appendName, sceneName string, sceneNo, pc int) (int, func(), error) {
	source, scenePath, err := s.sceneSourceForAppendLocked(appendDir)
	if err != nil {
		return sceneNo, nil, err
	}
	sceneNo, err = source.validateSavedScene(appendDir, sceneName, sceneNo, pc)
	if err != nil {
		return sceneNo, nil, err
	}
	return sceneNo, func() { s.installAppendSceneLocked(source, scenePath, appendDir, appendName) }, nil
}
