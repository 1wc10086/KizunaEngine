package runtime

// handlerRegistry is an ordered opcode-handler table. Base handlers apply to
// every engine version; version rules override a base handler for an inclusive
// version range. Later registrations win over earlier ones, matching the order
// in which ScnVm's constructor registers its opcode families (a later part
// replaces an earlier part's handler).
//
// Lookup deliberately consults overrides newest-first. This makes a package
// that registers an opcode for "all versions" after an older engine override
// actually take effect, which is what a caller replacing an opcode expects.
type handlerRegistry struct {
	base      map[uint16]Handler
	overrides []versionRule
}

type versionRule struct {
	minVersion int
	maxVersion int
	op         uint16
	handler    Handler
}

func newHandlerRegistry() handlerRegistry {
	return handlerRegistry{base: make(map[uint16]Handler)}
}

func (r *handlerRegistry) registerBase(op uint16, handler Handler) {
	if r.base == nil {
		r.base = make(map[uint16]Handler)
	}
	r.base[op] = handler
}

func (r *handlerRegistry) registerRange(minVersion, maxVersion int, op uint16, handler Handler) {
	r.overrides = append(r.overrides, versionRule{
		minVersion: minVersion,
		maxVersion: maxVersion,
		op:         op,
		handler:    handler,
	})
}

func (r *handlerRegistry) lookup(version int, op uint16) Handler {
	for i := len(r.overrides) - 1; i >= 0; i-- {
		rule := r.overrides[i]
		if rule.op == op && version >= rule.minVersion && version <= rule.maxVersion {
			return rule.handler
		}
	}
	return r.base[op]
}

func (r *handlerRegistry) has(version int, op uint16) bool {
	return r.lookup(version, op) != nil
}
