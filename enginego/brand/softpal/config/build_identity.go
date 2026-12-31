package config

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"

	"kizuna/enginego/brand/softpal/format"
)

// IsAuditedKoikake checks both members of the binary pair documented in
// softpal-rs/assets/native_profile.rs. Dispatch capability alone cannot
// establish the original save layout.
func IsAuditedKoikake(root string) bool {
	return matchesBinary(root, palDllCandidates, 1_250_304,
		"2a43bc4408aff086c18dc73ccd2d35be4f8a56cf8b3e82da7b75f80ffe61625e") &&
		matchesBinary(root, []string{"koikake.exe", "Koikake.exe", "KOIKAKE.EXE", "Game.exe", "game.exe", "GAME.EXE"}, 773_120,
			"93f228aa413aece0f047b27ddb1ea26d4e50316304e6c4029eae4a1a844f437b")
}

func matchesBinary(root string, candidates []string, size int64, digest string) bool {
	found := false
	for _, name := range candidates {
		path := filepath.Join(root, name)
		if !format.IsFile(path) {
			continue
		}
		actual, err := format.FileLen(path)
		if err != nil || actual != size {
			return false
		}
		data, err := format.ReadRange(path, 0, size)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
			return false
		}
		found = true
	}
	return found
}
