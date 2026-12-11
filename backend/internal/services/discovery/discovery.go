// Package discovery lets HomeFlix apps find the server on the home network
// without anyone typing an IP address.
//
// A client broadcasts the probe text on UDP port 8253; the server answers the
// sender with a short JSON reply naming itself and its HTTP port. The client
// takes the server's address from where the reply came from, so the reply
// never has to guess which of the machine's addresses is the right one.
//
// Only probes from private, loopback and link-local addresses are answered,
// so the responder can't be used to bounce traffic at someone on the internet.
package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultPort is the UDP port clients broadcast to.
	DefaultPort = 8253
	// Probe is the exact payload a client sends.
	Probe = "HOMEFLIX_DISCOVER_V1"
	// Service is the value of "service" in every reply.
	Service = "homeflix"
)

// Reply is what the server sends back to a probe.
type Reply struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	Port    int    `json:"port"`
	APIPath string `json:"api_path"`
}

// Config describes the server being advertised.
type Config struct {
	// UDPPort is where probes are received (DefaultPort when 0).
	UDPPort int
	// HTTPPort is the server's HTTP port, sent in replies.
	HTTPPort int
	// Name is shown to the user when several servers answer (hostname when empty).
	Name string
}

// ConfigFromEnv reads HOMEFLIX_DISCOVERY ("off" disables it),
// HOMEFLIX_DISCOVERY_PORT and HOMEFLIX_SERVER_NAME. ok is false when
// discovery is turned off.
func ConfigFromEnv(httpPort int) (cfg Config, ok bool) {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("HOMEFLIX_DISCOVERY"))) {
	case "off", "false", "0", "no", "disabled":
		return Config{}, false
	}
	cfg = Config{UDPPort: DefaultPort, HTTPPort: httpPort, Name: os.Getenv("HOMEFLIX_SERVER_NAME")}
	if p, err := strconv.Atoi(os.Getenv("HOMEFLIX_DISCOVERY_PORT")); err == nil && p > 0 && p < 65536 {
		cfg.UDPPort = p
	}
	return cfg, true
}

func (c Config) reply() []byte {
	name := strings.TrimSpace(c.Name)
	if name == "" {
		name, _ = os.Hostname()
	}
	if name == "" {
		name = "HomeFlix"
	}
	b, _ := json.Marshal(Reply{Service: Service, Name: name, Port: c.HTTPPort, APIPath: "/api"})
	return b
}

// IsProbe reports whether a datagram is a discovery probe. Surrounding
// whitespace is ignored; anything else is not answered.
func IsProbe(payload []byte) bool {
	return strings.TrimSpace(string(payload)) == Probe
}

// Answerable reports whether a probe from addr may be answered: only
// private (RFC 1918 / ULA), loopback and link-local senders get a reply.
func Answerable(addr net.Addr) bool {
	ua, ok := addr.(*net.UDPAddr)
	if !ok || ua.IP == nil {
		return false
	}
	ip := ua.IP
	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
}

// Serve answers probes on conn until ctx is done or conn is closed.
func Serve(ctx context.Context, conn net.PacketConn, cfg Config) error {
	go func() {
		<-ctx.Done()
		conn.Close()
	}()
	reply := cfg.reply()
	buf := make([]byte, 512)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if !IsProbe(buf[:n]) || !Answerable(from) {
			continue
		}
		_ = conn.SetWriteDeadline(time.Now().Add(time.Second))
		_, _ = conn.WriteTo(reply, from)
	}
}

// Start listens on all interfaces and answers probes in the background.
// Failing to bind is logged, never fatal: discovery is a convenience.
func Start(ctx context.Context, cfg Config) {
	if cfg.UDPPort == 0 {
		cfg.UDPPort = DefaultPort
	}
	conn, err := net.ListenPacket("udp4", ":"+strconv.Itoa(cfg.UDPPort))
	if err != nil {
		log.Printf("📡 LAN discovery off: can't listen on UDP %d: %v", cfg.UDPPort, err)
		return
	}
	log.Printf("📡 LAN discovery: answering HomeFlix apps on UDP %d", cfg.UDPPort)
	go func() {
		if err := Serve(ctx, conn, cfg); err != nil {
			log.Printf("📡 LAN discovery stopped: %v", err)
		}
	}()
}
