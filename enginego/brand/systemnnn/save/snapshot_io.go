package save

// Minimal interfaces for upper layers (session/game) to plug their runtime
// state into the snapshot codec. The save package intentionally does not
// import those packages, which keeps the dependency direction acyclic.

import "errors"

// SnapshotSource is implemented by a runtime state that can serialize itself
// with the reference snapshot encoding.
type SnapshotSource interface {
	SaveSnapshot(out *SnapshotWriter)
}

// SnapshotTarget is implemented by a runtime state that can consume a
// snapshot produced by SnapshotSource.
type SnapshotTarget interface {
	LoadSnapshot(in *SnapshotReader) error
}

// CaptureSnapshot runs source.SaveSnapshot and returns the encoded bytes.
func CaptureSnapshot(source SnapshotSource) ([]byte, error) {
	if source == nil {
		return nil, errors.New("snapshot: nil source")
	}
	out := NewSnapshotWriter(0)
	source.SaveSnapshot(out)
	if err := out.Err(); err != nil {
		return nil, err
	}
	return out.Bytes, nil
}

// RestoreSnapshot decodes data into target. A truncated buffer is reported
// even when the target stopped reading early, so partial input never passes as
// a complete snapshot.
func RestoreSnapshot(data []byte, target SnapshotTarget) error {
	if target == nil {
		return errors.New("snapshot: nil target")
	}
	in := NewSnapshotReader(data)
	if err := target.LoadSnapshot(in); err != nil {
		return err
	}
	return in.Err()
}
