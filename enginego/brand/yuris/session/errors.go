package session

type errorString string

func (e errorString) Error() string { return string(e) }

const (
	errNotOpen  = errorString("yuris session: engine not open")
	errBadEntry = errorString("yuris session: bad entry")
)
