package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"net/netip"

	"time"
)

func coord(v, max float64, dir byte) (float64, bool) {
	deg := math.Floor(v / 100)
	minutes := v - deg*100
	result := deg + minutes/60
	if !(v >= 0 && minutes < 60 && result <= max && dir <= 1) {
		return 0, false
	}
	if dir == 0 {
		result = -result
	}
	return result, true
}
func parse(b []byte) *Position {
	if len(b) != 30 || string(b[:3]) != "{ST" || b[29] != '}' {
		return nil
	}
	dbl := func(i int) float64 { return math.Float64frombits(binary.LittleEndian.Uint64(b[i : i+8])) }
	lon, ok1 := coord(dbl(3), 180, b[11])
	lat, ok2 := coord(dbl(12), 90, b[20])
	alt := dbl(21)
	if !ok1 || !ok2 || math.IsNaN(alt) || math.IsInf(alt, 0) {
		return nil
	}
	return &Position{Longitude: lon, Latitude: lat, AltitudeM: alt}
}
func query(ip netip.Addr, port uint16, req []byte) ([]byte, error) {
	c, e := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, port)))
	if e != nil {
		return nil, e
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if _, e = c.Write(req); e != nil {
		return nil, e
	}
	var b [1024]byte
	n, e := c.Read(b[:])
	return b[:n], e
}
func ntp(ip netip.Addr, o *Observation) error {
	req := make([]byte, 48)
	req[0] = 0x23
	req[2] = 6
	now := time.Now()
	binary.BigEndian.PutUint32(req[40:], uint32(now.Unix()+2208988800))
	binary.BigEndian.PutUint32(req[44:], uint32(uint64(now.Nanosecond())<<32/1000000000))
	b, e := query(ip, 123, req)
	if e != nil {
		return e
	}
	if len(b) < 48 || b[0]&7 != 4 || ((b[0]>>3)&7 != 4 && (b[0]>>3)&7 != 3) || !bytes.Equal(b[24:32], req[40:48]) || b[1] > 16 || (b[1] != 0 && binary.BigEndian.Uint64(b[40:48]) == 0) {
		return errors.New("invalid NTP response or mismatched origin timestamp")
	}
	o.NTP = true
	o.Stratum = b[1]
	o.Leap = b[0] >> 6
	if b[1] == 0 {
		return fmt.Errorf("NTP Kiss-o'-Death: %q", b[12:16])
	}
	return nil
}

// Read sends the existing ST query and one NTP request to the same board.
func Read(ip netip.Addr) (Observation, error, error) {
	var o Observation
	b, stErr := query(ip, 9999, []byte{0x7b, 0x53, 0x54, 0, 0x7d})
	o.Position = parse(b)
	o.ST = o.Position != nil
	if stErr == nil && !o.ST {
		stErr = fmt.Errorf("invalid ST frame, bytes: %d", len(b))
	}
	ntpErr := ntp(ip, &o)
	return o, stErr, ntpErr
}

type Position struct {
	Longitude, Latitude, AltitudeM float64
}
type Observation struct {
	Position      *Position
	ST, NTP       bool
	Leap, Stratum uint8
}
