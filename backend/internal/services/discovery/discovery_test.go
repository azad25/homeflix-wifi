package discovery

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"
)

func TestIsProbe(t *testing.T) {
	cases := map[string]bool{
		Probe:                    true,
		Probe + "\n":             true,
		"  " + Probe + "  ":      true,
		"HOMEFLIX_DISCOVER_V2":   false,
		"hello":                  false,
		"":                       false,
		Probe + " please answer": false,
	}
	for in, want := range cases {
		if got := IsProbe([]byte(in)); got != want {
			t.Errorf("IsProbe(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestAnswerable(t *testing.T) {
	cases := map[string]bool{
		"192.168.0.109": true,
		"10.1.2.3":      true,
		"172.16.5.4":    true,
		"127.0.0.1":     true,
		"169.254.10.1":  true,
		"fd00::1":       true,
		"8.8.8.8":       false,
		"172.32.0.1":    false,
		"2001:4860::1":  false,
	}
	for ip, want := range cases {
		if got := Answerable(&net.UDPAddr{IP: net.ParseIP(ip), Port: 5000}); got != want {
			t.Errorf("Answerable(%s) = %v, want %v", ip, got, want)
		}
	}
	if Answerable(&net.TCPAddr{IP: net.ParseIP("192.168.0.2")}) {
		t.Error("non-UDP address must not be answered")
	}
}

func TestConfigFromEnv(t *testing.T) {
	t.Setenv("HOMEFLIX_DISCOVERY", "")
	t.Setenv("HOMEFLIX_DISCOVERY_PORT", "")
	cfg, ok := ConfigFromEnv(8252)
	if !ok || cfg.UDPPort != DefaultPort || cfg.HTTPPort != 8252 {
		t.Fatalf("defaults: got %+v ok=%v", cfg, ok)
	}
	t.Setenv("HOMEFLIX_DISCOVERY_PORT", "9999")
	if cfg, _ := ConfigFromEnv(8252); cfg.UDPPort != 9999 {
		t.Errorf("port override: got %d", cfg.UDPPort)
	}
	t.Setenv("HOMEFLIX_DISCOVERY_PORT", "99999")
	if cfg, _ := ConfigFromEnv(8252); cfg.UDPPort != DefaultPort {
		t.Errorf("bad port must fall back to default, got %d", cfg.UDPPort)
	}
	t.Setenv("HOMEFLIX_DISCOVERY", "off")
	if _, ok := ConfigFromEnv(8252); ok {
		t.Error("HOMEFLIX_DISCOVERY=off must disable discovery")
	}
}

// End to end over loopback: a probe gets the reply, other text gets nothing.
func TestServeAnswersProbe(t *testing.T) {
	srv, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no UDP loopback here: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, srv, Config{HTTPPort: 8252, Name: "Living room"}) }()

	cli, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	buf := make([]byte, 512)

	// Not a probe: no answer.
	if _, err := cli.WriteTo([]byte("hello"), srv.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	_ = cli.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	if n, _, err := cli.ReadFrom(buf); err == nil {
		t.Fatalf("answered a non-probe: %q", buf[:n])
	}

	if _, err := cli.WriteTo([]byte(Probe), srv.LocalAddr()); err != nil {
		t.Fatal(err)
	}
	_ = cli.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err := cli.ReadFrom(buf)
	if err != nil {
		t.Fatalf("no reply to probe: %v", err)
	}
	var r Reply
	if err := json.Unmarshal(buf[:n], &r); err != nil {
		t.Fatalf("reply is not JSON: %v (%q)", err, buf[:n])
	}
	want := Reply{Service: Service, Name: "Living room", Port: 8252, APIPath: "/api"}
	if r != want {
		t.Errorf("reply = %+v, want %+v", r, want)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve returned %v after cancel", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("Serve did not stop after cancel")
	}
}
