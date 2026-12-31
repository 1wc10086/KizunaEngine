package session

import (
	"encoding/binary"
	"fmt"

	"kizuna/enginego/brand/softpal/format"
	"kizuna/enginego/brand/softpal/script"
	"kizuna/enginego/brand/softpal/vm"
)

// loadAssets opens the fixed SoftPAL core files. The resource manager decides
// whether each comes from the loose directory or a PAC, so this function only
// names them. Optional files (graphic.dat) keep the engine usable on releases
// that never shipped them.
func loadAssets(rm *format.ResourceManager, registered bool) (vm.Assets, error) {
	var assets vm.Assets
	scriptAsset, err := rm.Open("Script.src")
	if err != nil {
		return assets, fmt.Errorf("softpal: open Script.src: %w", err)
	}
	image, err := script.Parse(scriptAsset.Bytes)
	if err != nil {
		return assets, fmt.Errorf("softpal: parse Script.src: %w", err)
	}
	fileDat, err := openCore(rm, "File.dat")
	if err != nil {
		return assets, err
	}
	textDat, err := openCore(rm, "Text.dat")
	if err != nil {
		return assets, err
	}
	memDat, err := openCore(rm, "Mem.dat")
	if err != nil {
		return assets, err
	}
	pointDat, err := openCore(rm, "Point.dat")
	if err != nil {
		return assets, err
	}
	points, err := script.ParsePointTable(pointDat)
	if err != nil {
		return assets, fmt.Errorf("softpal: parse Point.dat: %w", err)
	}
	var graphicDat []byte
	if graphic, err := rm.OpenDecrypting("graphic.dat"); err == nil {
		graphicDat = graphic.Bytes
	} else if !format.IsAssetNotFound(err) {
		return assets, fmt.Errorf("softpal: open graphic.dat: %w", err)
	}

	graphicIndex, _ := format.ParseGraphicIndex(graphicDat, rm.Nls())
	assets = vm.Assets{
		Script:              image,
		Points:              points,
		FileDat:             fileDat,
		TextDat:             textDat,
		MemDat:              memDat,
		GraphicDat:          graphicDat,
		GraphicIndex:        graphicIndex,
		Registered:          registered,
		Extended:            probeExtendedSoftPAL(scriptAsset.Bytes),
		TextDatMultilingual: multilingualTextTable(textDat),
		NLS:                 rm.Nls(),
		FileLayout:          vm.DetectFileDatLayout(fileDat),
	}
	return assets, nil
}

// openCore opens one required core table, decrypting `$`-obfuscated payloads.
func openCore(rm *format.ResourceManager, name string) ([]byte, error) {
	asset, err := rm.OpenDecrypting(name)
	if err != nil {
		return nil, fmt.Errorf("softpal: open %s: %w", name, err)
	}
	return asset.Bytes, nil
}

// probeExtendedSoftPAL detects the later extension set by an aligned extcall
// opcode/category pair: the FHD script uses 18:121 as a millisecond clock.
// This is a capability probe, not a version string, so it stays independent of
// file names.
func probeExtendedSoftPAL(scriptBytes []byte) bool {
	if len(scriptBytes) <= 12 {
		return false
	}
	probe := []byte{0x17, 0x00, 0x01, 0x00, 0x79, 0x00, 0x12, 0x00}
	body := scriptBytes[12:]
	for off := 0; off+len(probe) <= len(body); off += 4 {
		match := true
		for i := range probe {
			if body[off+i] != probe[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// multilingualTextTable recognises the FHD UTF-16 text pool: a
// $TEXT_LIST__ header followed by sequential record ids and NUL-terminated
// UTF-16 strings. Two valid records are enough evidence; a single-byte pool
// whose first bytes happen to parse fails the sequential-id check.
func multilingualTextTable(bytes []byte) bool {
	const probeRecords = 64
	if len(bytes) < 16 || string(bytes[:12]) != "$TEXT_LIST__" {
		return false
	}
	probed := 0
	var previousID uint32
	hasPrevious := false
	position := 16
	for probed < probeRecords {
		if position+4 > len(bytes) {
			break
		}
		id := binary.LittleEndian.Uint32(bytes[position:])
		if hasPrevious && id != previousID+1 {
			return false
		}
		previousID, hasPrevious = id, true
		position += 4
		terminator := -1
		for p := position; p+2 <= len(bytes); p += 2 {
			if bytes[p] == 0 && bytes[p+1] == 0 {
				terminator = p - position
				break
			}
		}
		if terminator < 0 {
			return false
		}
		position += terminator + 2
		probed++
	}
	return probed >= 2
}
