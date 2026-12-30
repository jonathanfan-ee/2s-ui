package core

import (
	"net/netip"
	"sync"
	"sync/atomic"
	"time"
)

// Source traffic is diagnostic only. Keep the accumulator across core restarts
// and separate from the counters that enforce client quotas.
type SourceKey struct {
	User string
	IP   netip.Addr
	Hour int64
}

type sourceShard struct {
	sync.Mutex
	values map[SourceKey]UserBytes
}

type sourceMeter struct {
	shards   [32]sourceShard
	overflow atomic.Bool
}

var sourceTraffic atomic.Pointer[sourceMeter]

func EnableSourceTraffic(on bool) {
	if !on {
		sourceTraffic.Store(nil)
		return
	}
	if sourceTraffic.Load() == nil {
		sourceTraffic.CompareAndSwap(nil, new(sourceMeter))
	}
}

func SourceTrafficEnabled() bool { return sourceTraffic.Load() != nil }

func (i *ConnectionInfo) countSource(up, down int64) {
	if m := sourceTraffic.Load(); m != nil {
		m.record(i.User, i.RawSource.Addr, up, down, time.Now().Unix())
	}
}

func (m *sourceMeter) record(user string, ip netip.Addr, up, down, now int64) {
	ip = ip.Unmap().WithZone("")
	if user == "" || !ip.IsValid() || ip.IsUnspecified() || ip.IsLoopback() || (up == 0 && down == 0) {
		return
	}
	// No destination, port, payload or masked IP-limit identity in the key.
	k := SourceKey{user, ip, now - now%3600}
	b := ip.As16()
	s := &m.shards[(b[15]^b[7]^b[13])%32]
	s.Lock()
	defer s.Unlock()
	if s.values == nil {
		s.values = make(map[SourceKey]UserBytes)
	}
	v, ok := s.values[k]
	if !ok && len(s.values) >= 1024 {
		m.overflow.Store(true)
		return
	}
	v.Up += up
	v.Down += down
	s.values[k] = v
}

// DrainSourceTraffic swaps maps under short locks, never holding them during I/O.
func DrainSourceTraffic() (map[SourceKey]UserBytes, bool) {
	m := sourceTraffic.Load()
	if m == nil {
		return nil, false
	}
	out := make(map[SourceKey]UserBytes)
	for i := range m.shards {
		s := &m.shards[i]
		s.Lock()
		batch := s.values
		s.values = nil
		s.Unlock()
		for k, v := range batch {
			out[k] = v
		}
	}
	return out, m.overflow.Swap(false)
}
