package main

import (
	"crypto/tls"
	"crypto/x509"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed clock.js clock.css index.html
var assets embed.FS

type Device struct {
	Name, IP, Region, Service              string
	Domain                                 uint8
	MonitorPTP                             *bool
	PTPTransport, PTPInterface, PTPClockID string
}
type Row struct {
	Device
	Observation
	At    int64
	State string
	PTP   ptpStatus
	Hours [24]string
	Now   int64
}
type monitor struct {
	mu                 sync.RWMutex
	rows               []Row
	trackers, ethernet []tracker
	heartbeat, started int64
	past               map[string]*record
	profiles           profileStore
}

func (m *monitor) poll(i int, ip netip.Addr, positions bool) {
	for {
		o, _, _ := Read(ip)
		if !positions {
			o.Position = nil
		}
		state := "正常"
		switch {
		case !o.ST && !o.NTP:
			state = "未响应"
		case o.NTP && o.Stratum == 0:
			state = "拒绝授时"
		case !o.NTP:
			state = "NTP 无响应"
		case o.Stratum >= 16 || o.Leap == 3:
			state = "未同步"
		case !o.ST:
			state = "位置查询失败"
		}
		m.mu.Lock()
		m.rows[i].Observation = o
		m.rows[i].At = time.Now().Unix()
		m.rows[i].State = state
		m.mu.Unlock()
		if o.NTP && o.Stratum == 0 {
			return
		}
		time.Sleep(64 * time.Second)
	}
}

var ptpNIC = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,14}$")

func (m *monitor) configure(f io.Reader, checkOnly bool) error {
	var cfg struct {
		ShowPosition bool
		Devices      []Device
	}
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF || len(cfg.Devices) < 1 || len(cfg.Devices) > 32 {
		return fmt.Errorf("check clock.json (1-32 devices)")
	}
	seen := map[netip.Addr]bool{}
	sources := map[string]bool{}
	for _, d := range cfg.Devices {
		ip, e := netip.ParseAddr(d.IP)
		if e != nil || !ip.Is4() || !ip.IsPrivate() || seen[ip] || strings.TrimSpace(d.Name) == "" || len(d.Name) > 120 || len(d.Region) > 120 || len(d.Service) > 120 {
			return fmt.Errorf("check private IPv4, duplicate IP or display name in clock.json")
		}
		seen[ip] = true
		switch strings.ToUpper(d.PTPTransport) {
		case "", "AUTO", "L4":
			d.PTPTransport = strings.ToUpper(d.PTPTransport)
			if d.PTPTransport == "" {
				d.PTPTransport = "AUTO"
			}
			if d.PTPInterface != "" || d.PTPClockID != "" {
				return fmt.Errorf("Auto/L4 uses HUB_IP: remove PTPInterface and PTPClockID for %s", d.IP)
			}
		case "L2":
			d.PTPTransport = "L2"
			d.PTPClockID = strings.ToLower(strings.ReplaceAll(d.PTPClockID, ".", ""))
			_, err := hex.DecodeString(d.PTPClockID)
			if err != nil || len(d.PTPClockID) != 16 || !ptpNIC.MatchString(d.PTPInterface) {
				return fmt.Errorf("L2 requires PTPInterface and a 16-digit hexadecimal source PTPClockID for %s", d.IP)
			}
			id := fmt.Sprintf("%s/%d/%s", d.PTPInterface, d.Domain, d.PTPClockID)
			if sources[id] {
				return fmt.Errorf("duplicate L2 source %s", id)
			}
			sources[id] = true
		default:
			return fmt.Errorf("PTPTransport must be AUTO, L2 or L4 for %s", d.IP)
		}
		m.rows = append(m.rows, Row{Device: d, State: "首次查询中"})
	}
	if checkOnly {
		return nil
	}
	m.started = time.Now().UnixMilli()
	m.trackers = make([]tracker, len(m.rows))
	m.ethernet = make([]tracker, len(m.rows))
	m.loadHistory()
	if err := m.loadProfiles("/state/profiles.json"); err != nil {
		log.Printf("device profiles unavailable: %v", err)
	}
	for i, d := range cfg.Devices {
		go m.poll(i, netip.MustParseAddr(d.IP), cfg.ShowPosition)
	}
	return nil
}

func plugin(m *monitor, upstream *url.URL, transport http.RoundTripper) http.Handler {
	mux := http.NewServeMux()
	authorized := func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Authorize every read and edit with the existing Hub. Never persist its bearer token.
			ctx := r.Context()
			check, _ := http.NewRequestWithContext(ctx, "GET", upstream.String()+"/api/nodes", nil)
			check.Header.Set("Authorization", r.Header.Get("Authorization"))
			result, e := transport.RoundTrip(check)
			if e != nil {
				http.Error(w, "Hub unavailable", 502)
				return
			}
			defer result.Body.Close()
			io.Copy(io.Discard, result.Body)
			w.Header().Set("Cache-Control", "no-store")
			if result.StatusCode != 200 {
				w.WriteHeader(401)
				return
			}
			next(w, r)
		}
	}
	mux.HandleFunc("PUT /api/devices/{ip}/{domain}", authorized(m.editProfile))
	mux.HandleFunc("DELETE /api/devices/{ip}/{domain}", authorized(m.editProfile))
	mux.HandleFunc("GET /api/history/{ip}/{domain}", authorized(m.history))
	mux.HandleFunc("GET /api/status", authorized(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		rows := m.snapshot(time.Now().UnixMilli(), false)
		json.NewEncoder(w).Encode(rows)
	}))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Pulse-Plugin", "clock")
		w.WriteHeader(204)
	})
	mux.HandleFunc("GET /widget.js", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, assets, "clock.js") })
	mux.HandleFunc("GET /widget.css", func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, assets, "clock.css") })
	mux.Handle("GET /", http.FileServerFS(assets))
	return mux
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "ptp" {
		log.Fatal(listenPTP())
	}
	var pair struct{ Cert, Key string }
	raw, err := os.ReadFile("/dashboard.json")
	if err != nil || json.Unmarshal(raw, &pair) != nil {
		log.Fatal("existing Hub dashboard.json required")
	}
	cert, err := tls.X509KeyPair([]byte(pair.Cert), []byte(pair.Key))
	if err != nil {
		log.Fatal(err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(pair.Cert)) {
		log.Fatal("missing dashboard certificate")
	}
	name := os.Getenv("HUB_IP")
	leaf, err := x509.ParseCertificate(cert.Certificate[0])
	if err != nil {
		log.Fatal(err)
	}
	if err = leaf.VerifyHostname(name); err != nil {
		log.Fatal(err)
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: name, MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 18 * time.Second}
	u, _ := url.Parse("https://hub:8080")
	var m monitor
	f, err := os.Open("/clock.json")
	if err != nil {
		log.Fatal(err)
	}
	checkOnly := len(os.Args) == 2 && os.Args[1] == "check"
	err = m.configure(f, checkOnly)
	f.Close()
	if err != nil {
		log.Fatal(err)
	}
	if checkOnly {
		if err := m.loadProfiles("/state/profiles.json"); err != nil {
			log.Fatal(err)
		}
		tmp, e := os.CreateTemp("/state", "check-")
		if e != nil {
			log.Fatal("plugins/clock/state must be writable by 10001:10001: ", e)
		}
		tmp.Close()
		os.Remove(tmp.Name())
		for _, r := range m.rows {
			if r.PTPTransport != "L4" && (r.MonitorPTP == nil || *r.MonitorPTP) {
				fmt.Println("L2")
				break
			}
		}
		log.Printf("Hub certificate and configuration OK, %d devices", len(m.rows))
		return
	}
	if err := m.receivePTP(); err != nil {
		log.Printf("PTP unavailable: %v", err)
	}
	go m.collect()
	srv := &http.Server{Addr: ":8443", Handler: plugin(&m, u, tr), ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384, TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}}
	log.Printf("PulseHub Clock ready, %d devices", len(m.rows))
	log.Fatal(srv.ListenAndServeTLS("", ""))
}
