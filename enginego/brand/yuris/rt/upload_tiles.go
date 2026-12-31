package rt

import "image"

// Texture pages are only a presentation cache. The live surface remains a
// single, straight RGBA image for COPY, image effects and save captures.
const (
	uploadTileWidth  = 128
	uploadTileHeight = 64
	maxUploadTiles   = 192
)

type uploadTiles struct {
	cols  int
	next  uint64
	cells []tileCell
}

type tileCell struct {
	rev   uint64
	alpha tileAlpha
}

type tileAlpha uint8

const (
	tileAlphaUnknown tileAlpha = iota
	tileAlphaNone
	tileAlphaVisible
)

type uploadTile struct {
	index int
	area  image.Rectangle
	rev   uint64
}

func (s *rsSurface) bounds() image.Rectangle { return image.Rect(0, 0, s.w, s.h) }

func (s *rsSurface) enableUploadTiles() {
	if s.tiles != nil {
		return
	}
	cols, rows := (s.w+uploadTileWidth-1)/uploadTileWidth, (s.h+uploadTileHeight-1)/uploadTileHeight
	count := cols * rows
	if count < 4 || count > maxUploadTiles {
		return
	}
	s.tiles = &uploadTiles{cols: cols, cells: make([]tileCell, count)}
}

func (s *rsSurface) dirtyUploadRect(rect image.Rectangle) {
	rect = rect.Intersect(s.bounds())
	if s.tiles == nil || rect.Empty() {
		return
	}
	tiles := s.tiles
	tiles.next++
	for y := rect.Min.Y / uploadTileHeight; y <= (rect.Max.Y-1)/uploadTileHeight; y++ {
		for x := rect.Min.X / uploadTileWidth; x <= (rect.Max.X-1)/uploadTileWidth; x++ {
			tiles.cells[y*tiles.cols+x] = tileCell{rev: tiles.next}
		}
	}
}

// dirtySmallUpload starts tracking only for writes with a useful local
// extent. For a surface already in use, even a full rewrite must be recorded.
func (s *rsSurface) dirtySmallUpload(rect image.Rectangle) {
	rect = rect.Intersect(s.bounds())
	if !rect.Empty() && rect.Dx()*rect.Dy() <= s.w*s.h/2 {
		s.enableUploadTiles()
	}
	s.dirtyUploadRect(rect)
}

func (s *rsSurface) uploadTile(index int) uploadTile {
	tiles := s.tiles
	x, y := index%tiles.cols*uploadTileWidth, index/tiles.cols*uploadTileHeight
	return uploadTile{index: index, area: image.Rect(x, y,
		min(s.w, x+uploadTileWidth), min(s.h, y+uploadTileHeight)), rev: tiles.cells[index].rev}
}

// Once known, blank tiles cost neither a draw nor a texture. Scan alpha only
// after a local write; source-over cannot see the color of a zero-alpha texel.
func (s *rsSurface) uploadTileVisible(tile uploadTile) bool {
	cell := &s.tiles.cells[tile.index]
	if cell.alpha == tileAlphaUnknown {
		cell.alpha = tileAlphaNone
		for y := tile.area.Min.Y; y < tile.area.Max.Y; y++ {
			start, end := (y*s.w+tile.area.Min.X)*4, (y*s.w+tile.area.Max.X)*4
			row := s.pix[start:end]
			for i := 3; i < len(row); i += 4 {
				if row[i] != 0 {
					cell.alpha = tileAlphaVisible
					return true
				}
			}
		}
	}
	return cell.alpha == tileAlphaVisible
}
