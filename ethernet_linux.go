package main

import (
	"context"
	"encoding/binary"
	"log"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// Resolve the capture port separately from the interface owning the IP.
func listenEthernet(ctx context.Context, name string, devices []Device, send func([]byte)) error {
	var nic *net.Interface
	var err error
	if name == "" {
		nic, err = hubInterface()
	} else {
		nic, err = net.InterfaceByName(name)
	}
	if err != nil {
		return err
	}
	// Neighbors belong to the L3 bridge. For a bridge with one physical
	// uplink, receive IEEE 1588 on that port (not on virtual guest ports).
	neighborNIC := nic.Name
	if name == "" {
		entries, _ := os.ReadDir(filepath.Join("/sys/class/net", nic.Name, "brif"))
		var physical []string
		for _, entry := range entries {
			if _, e := os.Stat(filepath.Join("/sys/class/net", entry.Name(), "device")); e == nil {
				physical = append(physical, entry.Name())
			}
		}
		if len(physical) == 1 {
			nic, err = net.InterfaceByName(physical[0])
			if err != nil {
				return err
			}
		}
	}
	return listenEthernetPort(ctx, nic, neighborNIC, name == "", devices, send)
}

func listenEthernetPort(ctx context.Context, nic *net.Interface, neighborNIC string, auto bool, devices []Device, send func([]byte)) error {
	fd, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(fd)
	// A bridge can consume ingress before protocol-specific sockets on its
	// member port see it. Use the early packet tap, installing the filter
	// before bind so unrelated traffic never reaches the socket queue.
	// SOCK_DGRAM strips the Ethernet header, so read skb protocol metadata.
	const skbProtocol = 0xfffff000 // SKF_AD_OFF + SKF_AD_PROTOCOL
	filter := []syscall.SockFilter{
		{Code: syscall.BPF_LD | syscall.BPF_W | syscall.BPF_ABS, K: skbProtocol},
		{Code: syscall.BPF_JMP | syscall.BPF_JEQ | syscall.BPF_K, K: 0x88f7, Jf: 1},
		{Code: syscall.BPF_RET | syscall.BPF_K, K: 2042},
		{Code: syscall.BPF_RET | syscall.BPF_K, K: 0},
	}
	if err = syscall.AttachLsf(fd, filter); err != nil {
		return err
	}
	proto := binary.NativeEndian.Uint16([]byte{0, syscall.ETH_P_ALL})
	if err = syscall.Bind(fd, &syscall.SockaddrLinklayer{Protocol: proto, Ifindex: nic.Index}); err != nil {
		return err
	}
	// Linux packet_mreq in native byte order. Subscribe without promiscuous mode.
	var req [16]byte
	binary.NativeEndian.PutUint32(req[:], uint32(nic.Index))
	binary.NativeEndian.PutUint16(req[4:], syscall.PACKET_MR_MULTICAST)
	binary.NativeEndian.PutUint16(req[6:], 6)
	copy(req[8:], []byte{0x01, 0x1b, 0x19, 0, 0, 0})
	if err = syscall.SetsockoptString(fd, syscall.SOL_PACKET, syscall.PACKET_ADD_MEMBERSHIP, string(req[:])); err != nil {
		return err
	}
	if err = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 1}); err != nil {
		return err
	}
	log.Printf("PTPv2 L2 passive listener ready on %s (neighbors on %s)", nic.Name, neighborNIC)
	var buf [2048]byte
	var next time.Time
	var nextNotice [256]time.Time
	nextLog := map[string]time.Time{}
	var neighbors map[string]string
	for {
		if ctx.Err() != nil {
			return nil
		}
		if time.Now().After(next) {
			if auto {
				raw, _ := os.ReadFile("/proc/net/arp")
				neighbors = localNeighbors(string(raw), neighborNIC)
			}
			for _, d := range devices {
				send(append([]byte{2}, net.ParseIP(d.IP).To4()...))
			}
			next = time.Now().Add(time.Second)
		}
		n, from, e := syscall.Recvfrom(fd, buf[6:], 0)
		if e == syscall.EINTR || e == syscall.EAGAIN {
			continue
		}
		if e != nil {
			return e
		}
		if ll, ok := from.(*syscall.SockaddrLinklayer); ok && ll.Pkttype == syscall.PACKET_MULTICAST {
			if ll.Halen != 6 {
				continue
			}
			mac := net.HardwareAddr(ll.Addr[:6]).String()
			ip := neighbors[mac]
			if auto {
				if p, ok := decodePTP(buf[6:6+n], 0); ok && p.Type == "Sync" {
					now := time.Now()
					if ip == "" && now.After(nextNotice[p.Domain]) {
						for _, d := range devices {
							if d.Domain == p.Domain {
								send(append([]byte{3}, net.ParseIP(d.IP).To4()...))
							}
						}
						nextNotice[p.Domain] = now.Add(2 * time.Second)
					}
					// Bound log state to configured devices plus one unknown source.
					for _, d := range devices {
						if d.Domain == p.Domain && (ip == "" || ip == d.IP) && now.After(nextLog[ip]) {
							log.Printf("L2 Sync on %s: MAC=%s source=%s domain=%d neighbor=%q", nic.Name, mac, p.Source, p.Domain, ip)
							nextLog[ip] = now.Add(5 * time.Minute)
							break
						}
					}
				}
			}
			forwardEthernet(buf[:6+n], devices, ip, send)
		}
	}
}
