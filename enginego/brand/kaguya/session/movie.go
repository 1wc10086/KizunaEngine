package session

import (
	"os"
	"path/filepath"
	"strings"

	"kizuna/enginego/core"
)

func findOpeningMovie(root string, files []string) string {
	for _, name := range files {
		// v5.8 installations can list the opening movie separately from
		// their archives. Some releases omit the actual movie file.
		if !strings.EqualFold(name, "opening_demo.mpg") {
			continue
		}
		path := filepath.Join(root, name)
		if stat, err := os.Stat(path); err == nil && stat.Mode().IsRegular() && stat.Size() > 0 {
			return path
		}
	}
	return ""
}

func (s *Session) CurrentMovie() string { return s.moviePath }

func (s *Session) MovieSerial() int { return s.movieSerial }

func (s *Session) FinishMovie() (core.Step, error) {
	if s.moviePath != "" {
		s.moviePath = ""
		s.setMenu(menuTitle)
	}
	return s.step, nil
}
