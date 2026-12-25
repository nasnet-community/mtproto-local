// Package router is the plugin's side of the router script: they talk through
// small files in router/ under the data folder. The script runs every minute, and
// writes only what changed, to spare the router's flash.
//
//	router/state    the script: port, IP Cloud name, addresses (key=value lines)
//	router/request  the plugin: "new-port"; the script removes it once done
//	router/host     the plugin: an address devices at home may dial that the script doesn't
//	                know by itself, set by hand or kept from IP Cloud
package router

import (
	"bufio"
	"bytes"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// State is what the router script last wrote.
type State struct {
	Port     int    // the router's port for the proxy, forwarded from the domestic link
	Address  string // the router's IP Cloud name, which links carried before; "" without IP Cloud
	Public   string // the public address IP Cloud sees
	WAN      string // the domestic link's address on the router
	Cloud    string // IP Cloud's status, as RouterOS words it
	Domestic bool   // the router has a domestic link to forward from
	Script   int    // the script's version
	At       time.Time
}

// Where the router's own address in links comes from.
const (
	Domestic = "domestic" // the router's address on the domestic link
	Public   = "public"   // the one IP Cloud saw, for a router behind another one
)

// sharedNet is what providers number their customers from behind CGNAT.
var sharedNet = netip.MustParsePrefix("100.64.0.0/10")

func ipv4(s string) (netip.Addr, bool) {
	a, err := netip.ParseAddr(s)
	return a, err == nil && a.Is4() && !a.IsUnspecified()
}

// BehindNAT is whether another router sits in front of this one: the internet can't
// reach its address on the domestic link. It takes the router alone to tell.
func (s State) BehindNAT() bool {
	a, ok := ipv4(s.WAN)
	return ok && (a.IsPrivate() || sharedNet.Contains(a))
}

// OwnAddr is the router's own address for links, and where it comes from. The router's
// address on the domestic link goes first: it is known without the internet, and
// IP Cloud is not. "" while neither says.
func (s State) OwnAddr() (addr, source string) {
	wan, ok := ipv4(s.WAN)
	if !ok {
		return "", ""
	}
	if !s.BehindNAT() {
		return wan.String(), Domestic
	}
	if public, ok := ipv4(s.Public); ok {
		return public.String(), Public
	}
	return "", ""
}

// Channel reads and writes the files in dir.
type Channel struct{ dir string }

func New(dataDir string) (Channel, error) {
	c := Channel{dir: filepath.Join(dataDir, "router")}
	return c, os.MkdirAll(c.dir, 0o755)
}

func (c Channel) path(name string) string { return filepath.Join(c.dir, name) }

// Read is the router's last word; ok is false until the script has written once.
func (c Channel) Read() (st State, ok bool, err error) {
	f, err := os.Open(c.path("state"))
	if errors.Is(err, os.ErrNotExist) {
		return st, false, nil
	}
	if err != nil {
		return st, false, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err == nil {
		st.At = fi.ModTime()
	}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, found := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !found {
			continue
		}
		switch v = strings.TrimSpace(v); k {
		case "port":
			st.Port, _ = strconv.Atoi(v)
		case "address":
			st.Address = strings.ToLower(v)
		case "public":
			st.Public = v
		case "wan":
			st.WAN = v
		case "cloud":
			st.Cloud = v
		case "domestic":
			st.Domestic = v == "yes"
		case "script":
			st.Script, _ = strconv.Atoi(v)
		}
	}
	return st, true, sc.Err()
}

// AskNewPort leaves the request for the script's next run.
func (c Channel) AskNewPort() error {
	return os.WriteFile(c.path("request"), []byte("new-port\n"), 0o644)
}

// Asked is when a request was left that the script hasn't taken yet.
func (c Channel) Asked() (time.Time, bool) {
	fi, err := os.Stat(c.path("request"))
	if err != nil {
		return time.Time{}, false
	}
	return fi.ModTime(), true
}

// SetHost leaves the script an address devices at home may dial, written only when it changes.
func (c Channel) SetHost(host string) error {
	want := []byte(host)
	if len(want) > 0 {
		want = append(want, '\n')
	}
	if old, err := os.ReadFile(c.path("host")); err == nil && bytes.Equal(old, want) {
		return nil
	}
	return os.WriteFile(c.path("host"), want, 0o644)
}
