package rm

import "strings"

// The kinds of day.
//
// A flight leaves once in each day of the world, and the days differ: a
// Tuesday has fewer travellers than a Sunday, and other travellers. A
// carrier therefore keeps a record of a flight for each kind of day
// (internal/market, KindOfDay). The memory has 1 kind in force. Each
// record that it gives, makes or lists is of that kind, so a forecast
// reads the departures of the days of that kind, and "the last departure"
// of a record is the last day of that kind. A memory with no kind in
// force keeps 1 record for a flight, as a world with no calendar does.

// kindMark is between a record's key and its kind in the memory's maps.
const kindMark = "#"

// SetKind puts a kind of day in force: "" for none.
func (m *Memory) SetKind(kind string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.kind = kind
}

// Kind is the kind of day in force.
func (m *Memory) Kind() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.kind
}

// keyed is a record's place in the maps for the kind in force. The
// caller holds the lock.
func (m *Memory) keyed(key string) string {
	if m.kind == "" {
		return key
	}
	return key + kindMark + m.kind
}

// ofKind says a place in the maps is of the kind in force, and gives the
// record's key. The caller holds the lock.
func (m *Memory) ofKind(place string) (key string, ok bool) {
	key, kind, _ := strings.Cut(place, kindMark)
	return key, kind == m.kind
}
