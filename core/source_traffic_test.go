package core

import (
	"context"
	"io"
	"net/netip"
	"sync"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/network"
)

type sourcePacket struct{ network.PacketConn }

func (sourcePacket) ReadPacket(b *buf.Buffer) (M.Socksaddr, error) {
	_, err := b.Write([]byte("hello"))
	return M.Socksaddr{}, err
}
func (sourcePacket) WritePacket(b *buf.Buffer, _ M.Socksaddr) error { b.Release(); return nil }
func (sourcePacket) Close() error                                   { return nil }

func TestSourceTrafficConnections(t *testing.T) {
	EnableSourceTraffic(true)
	defer EnableSourceTraffic(false)
	tr := NewConnTracker()
	meta := adapter.InboundContext{User: "alice", Source: M.Socksaddr{Addr: netip.MustParseAddr("::ffff:192.0.2.7"), Port: 51000}}
	c, peer := routeSession(t, tr, meta)
	go func() { peer.Write([]byte("hello")); io.ReadFull(peer, make([]byte, 3)) }()
	if _, err := io.ReadFull(c, make([]byte, 5)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write([]byte("hey")); err != nil {
		t.Fatal(err)
	}
	c.Close()
	meta.Source.Port++
	p := tr.RoutedPacketConnection(context.Background(), sourcePacket{}, meta, nil, nil)
	b := buf.NewPacket()
	if _, err := p.ReadPacket(b); err != nil {
		t.Fatal(err)
	}
	if err := p.WritePacket(b, M.Socksaddr{}); err != nil {
		t.Fatal(err)
	}
	p.Close()
	rows, lost := DrainSourceTraffic()
	if lost || len(rows) == 0 {
		t.Fatal(rows)
	}
	var sum UserBytes
	for k, n := range rows {
		if k.IP.String() != "192.0.2.7" || k.User != "alice" {
			t.Fatal(k)
		}
		sum.Up += n.Up
		sum.Down += n.Down
	}
	if sum.Up != 10 || sum.Down != 8 {
		t.Fatal(sum)
	}
	if r, _ := DrainSourceTraffic(); len(r) != 0 {
		t.Fatal("duplicate drain")
	}
}
func TestSourceTrafficConcurrent(t *testing.T) {
	EnableSourceTraffic(true)
	defer EnableSourceTraffic(false)
	m := sourceTraffic.Load()
	ip := netip.MustParseAddr("2001:db8::1")
	m.record("", ip, 1, 2, 3600)
	m.record("alice", netip.IPv6Loopback(), 1, 2, 3600)
	m.record("alice", netip.Addr{}, 1, 2, 3600)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for i := range 1000 {
				m.record("alice", ip, 3, 5, int64(3600+i))
			}
		})
	}
	var sum UserBytes
	drain := func() {
		r, _ := DrainSourceTraffic()
		for k, v := range r {
			if k.Hour != 3600 || k.IP != ip || k.User != "alice" {
				t.Fatal(k)
			}
			sum.Up += v.Up
			sum.Down += v.Down
		}
	}
	for range 50 {
		drain()
	}
	wg.Wait()
	drain()
	if sum.Up != 24000 || sum.Down != 40000 {
		t.Fatal(sum)
	}
}
