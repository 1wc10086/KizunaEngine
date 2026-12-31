package session

import (
	"os"
	"path/filepath"

	"kizuna/enginego/brand/yuris/diag"
	"kizuna/enginego/brand/yuris/format"
	"kizuna/enginego/brand/yuris/rt"
	"kizuna/enginego/brand/yuris/vfs"
)

// openDataSource reuses the reference port's archive discovery. Updates must
// be pushed after all base archives in a root, not just after data.ypf. Later
// host roots remain overlays, including when an extra root only has loose data.
func openDataSource(dir string, extraDirs []string) (*vfs.Mount, diag.Diag) {
	return openDataSourceWithCodec(dir, extraDirs, format.CodecCp932)
}

func openDataSourceWithCodec(dir string, extraDirs []string, codec format.Codec) (*vfs.Mount, diag.Diag) {
	mount := vfs.NewMount(codec)
	roots := append([]string{dir}, extraDirs...)
	seenRoots := make(map[string]bool, len(roots))
	for _, root := range roots {
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if seenRoots[root] {
			continue
		}
		seenRoots[root] = true
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}

		plan := planDataRoot(root)
		for _, path := range plan.packs {
			// Keep probing the remaining split packs when a separately installed
			// archive is unsupported; boot will diagnose a missing required table.
			if src, d := vfs.OpenYpfSource(path, codec); d.Code == "" {
				mount.Push(src)
			}
		}
		for _, dir := range plan.loose {
			if src, d := vfs.OpenDirSource(dir, codec); d.Code == "" {
				mount.Push(src)
			}
		}
	}
	if mount.Layers() == 0 {
		return nil, diag.WithDetail(diag.Fatal(diag.CodeVfsMissing, diag.BoundaryData),
			"no ypf pack or loose directory under %s", dir)
	}
	return mount, diag.Diag{}
}

type dataRootPlan struct {
	packs []string
	loose []string
}

func planDataRoot(root string) dataRootPlan {
	plan := dataRootPlan{}
	if project, d := rt.DiscoverProject(root, nil); d.Code == "" {
		packs := project.Packs()
		plan.packs = append(plan.packs, packs.Base...)
		plan.packs = append(plan.packs, packs.Updates...)
		if data := project.DataRoot(); data != root {
			if _, loose := project.Loose(); loose {
				plan.loose = append(plan.loose, data)
			}
		}
	}
	// The host also exposes compiler tables and root-level patch files. Some
	// extra roots contain arbitrary asset paths and have no SDK data marker.
	plan.loose = append(plan.loose, root)
	return plan
}
