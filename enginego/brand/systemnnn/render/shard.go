package render

// The default shatter mesh reproduces the reference's irregular star of
// triangles and quads: four rays per side, jittered perimeter positions and an
// uneven split along each ray. Faces store their vertex count followed by the
// vertex indices, exactly like the C++ array<int,5>.
type shardMesh struct {
	vertices []Point
	faces    [][5]int
}

var defaultShardMesh = buildDefaultShardMesh()

func buildDefaultShardMesh() shardMesh {
	const raysPerSide = 4
	const rayCount = 4 * raysPerSide
	mesh := shardMesh{
		vertices: make([]Point, 1+2*rayCount),
		faces:    make([][5]int, 2*rayCount),
	}
	impact := Point{455, 443}
	corners := [4]Point{{0, 0}, {0, ShardExtent}, {ShardExtent, ShardExtent}, {ShardExtent, 0}}
	mesh.vertices[0] = impact
	along := func(from, to Point, percent int) Point {
		return Point{from.X + (to.X-from.X)*percent/100, from.Y + (to.Y-from.Y)*percent/100}
	}
	seed := uint32(0x454d4246)
	jitter := func(limit int) int {
		seed = seed*1664525 + 1013904223
		return int((seed >> 16) % uint32(limit))
	}
	for i := 0; i < rayCount; i++ {
		side := i / raysPerSide
		segment := i % raysPerSide
		percent := 0
		if segment != 0 {
			percent = segment*100/raysPerSide + jitter(17) - 8
		}
		edge := along(corners[side], corners[(side+1)%len(corners)], percent)
		mesh.vertices[1+i] = along(impact, edge, 38+jitter(29))
		mesh.vertices[1+rayCount+i] = edge
	}
	// The scanline renderers follow the two edges down from the top vertex.
	topFirst := func(face [5]int) [5]int {
		count := face[0]
		top := 0
		for i := 1; i < count; i++ {
			p := mesh.vertices[face[i+1]]
			q := mesh.vertices[face[top+1]]
			if p.Y < q.Y || (p.Y == q.Y && p.X < q.X) {
				top = i
			}
		}
		var ordered [5]int
		ordered[0] = face[0]
		for i := 0; i < count; i++ {
			ordered[i+1] = face[1+(top+i)%count]
		}
		return ordered
	}
	outer := rayCount
	for i := 0; i < rayCount; i++ {
		inner := 1 + i
		next := 1 + (i+1)%rayCount
		mesh.faces[i*2] = topFirst([5]int{3, 0, inner, next})
		mesh.faces[i*2+1] = topFirst([5]int{4, inner, inner + outer, next + outer, next})
	}
	return mesh
}

// ScaleShardVertex maps a mesh vertex from the 1024-unit shard space onto a
// surface, keeping the reference's (width-1) endpoint.
func ScaleShardVertex(vertex Point, width, height int) Point {
	return Point{vertex.X * (width - 1) / ShardExtent, vertex.Y * (height - 1) / ShardExtent}
}

func scaleShardVertex(vertex Point, width, height int) Point {
	return ScaleShardVertex(vertex, width, height)
}
