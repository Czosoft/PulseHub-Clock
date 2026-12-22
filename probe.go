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

// Subtraction in 64-bit NTP fixed point also handles an era rollover.
func ntpMetrics(b []byte, sent, received time.Time) *timing {
	t1 := binary.BigEndian.Uint64(b[24:])
	t2 := binary.BigEndian.Uint64(b[32:])
	t3 := binary.BigEndian.Uint64(b[40:])
	elapsed := received.Sub(sent)
	if step := time.Duration(received.UnixNano()-sent.UnixNano()) - elapsed; elapsed < 0 || step.Abs() > time.Millisecond {
		return nil
	}
	const micros = 1e6 / (1 << 32)
	processing := float64(int64(t3-t2)) * micros
	rtt := float64(elapsed) / 1000
	result := &timing{RTT: math.Round(rtt*10) / 10}
	if t2 == 0 || t3 == 0 || b[0]>>6 == 3 || b[1] == 0 || b[1] >= 16 || processing < 0 || processing > rtt+1 {
		return result
	}
	offset := (float64(int64(t2-t1))*micros + float64(int64(t3-t1))*micros - rtt) / 2
	offset = math.Round(offset*10) / 10
	result.Offset = &offset
	return result
}

func ntp(ip netip.Addr, o *Observation) error {
	req := make([]byte, 48)
	req[0] = 0x23
	req[2] = 6
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 123)))
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	now := time.Now()
	binary.BigEndian.PutUint32(req[40:], uint32(now.Unix()+2208988800))
	binary.BigEndian.PutUint32(req[44:], uint32(uint64(now.Nanosecond())<<32/1000000000))
	if _, err = conn.Write(req); err != nil {
		return err
	}
	var buf [1024]byte
	n, e := conn.Read(buf[:])
	received := time.Now()
	b := buf[:n]
	if e != nil {
		return e
	}
	if len(b) < 48 || b[0]&7 != 4 || ((b[0]>>3)&7 != 4 && (b[0]>>3)&7 != 3) || !bytes.Equal(b[24:32], req[40:48]) || b[1] > 16 || (b[1] != 0 && binary.BigEndian.Uint64(b[40:48]) == 0) {
		return errors.New("invalid NTP response or mismatched origin timestamp")
	}
	o.Timing = ntpMetrics(b, now, received)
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
type timing struct {
	RTT    float64
	Offset *float64 `json:",omitempty"`
}
type Observation struct {
	Timing        *timing `json:"-"`
	Position      *Position
	ST, NTP       bool
	Leap, Stratum uint8
}
