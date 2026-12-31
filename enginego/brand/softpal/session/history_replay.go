package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func (s *Session) historyCheckpointPath(id int32) string {
	return filepath.Join(s.saveDir, "kizuna_history", fmt.Sprintf("hist%08x.kzsp", id))
}

func (s *Session) nextHistoryIDLocked() int32 {
	if s.historyNext == 0 {
		entries, _ := os.ReadDir(filepath.Dir(s.historyCheckpointPath(0)))
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || len(name) != 17 || !strings.HasPrefix(name, "hist") || !strings.HasSuffix(name, ".kzsp") {
				continue
			}
			if id, err := strconv.ParseUint(name[4:12], 16, 31); err == nil {
				s.historyNext = max(s.historyNext, int32(id))
			}
		}
	}
	if s.historyNext == 0x7fffffff {
		return 0
	}
	s.historyNext++
	return s.historyNext
}

func (s *Session) writeHistoryCheckpointLocked(id int32, data []byte) error {
	return writeAtomic(s.historyCheckpointPath(id), data)
}

func (s *Session) readHistoryCheckpointLocked(id int32) ([]byte, error) {
	f, err := os.Open(s.historyCheckpointPath(id))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, portableSnapshotLimit+1))
	if len(data) > portableSnapshotLimit {
		return nil, fmt.Errorf("softpal: invalid history checkpoint size")
	}
	return data, err
}
