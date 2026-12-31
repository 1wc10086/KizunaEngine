package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// The Flutter audio backend opens actual files. A name in a PAC archive is
// not a filesystem path, so materialize the resolved resource once per
// profile and keep its absolute filename for the completion callback.
func (s *Session) materializeAudioLocked(resource string) (string,error) {
	if path:=s.audioFiles[resource];path!="" {
		if info,err:=os.Stat(path);err==nil && info.Size()>0 {
			return path,nil
		}
	}
	source,err:=s.rm.OpenStream(resource)
	if err!=nil {return "",err}
	defer source.Close()
	if s.audioCacheRoot=="" {
		dir:=s.cacheDir
		if dir=="" {dir=os.TempDir()}
		dir,err=filepath.Abs(dir)
		if err!=nil {return "",err}
		if err=os.MkdirAll(dir,0755);err!=nil {return "",err}
		s.audioCacheRoot,err=os.MkdirTemp(dir,"softpal-audio-")
		if err!=nil {return "",err}
	}
	extension:=strings.ToLower(filepath.Ext(resource))
	switch extension {
	case ".ogg",".wav",".wma",".mp3",".mix":
	default:
		extension=".audio"
	}
	file,err:=os.CreateTemp(s.audioCacheRoot,"track-*"+extension)
	if err!=nil {return "",err}
	path:=file.Name()
	written,copyErr:=io.Copy(file,source)
	if written == 0 && copyErr == nil {
		copyErr = fmt.Errorf("empty audio resource")
	}
	closeErr:=file.Close()
	if copyErr!=nil || closeErr!=nil {
		_ = os.Remove(path)
		if copyErr!=nil {return "",copyErr}
		return "",closeErr
	}
	if s.audioFiles==nil {s.audioFiles=make(map[string]string)}
	s.audioFiles[resource]=path
	return path,nil
}
