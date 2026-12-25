package address

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nasnet-community/mtproto-local/internal/local/router"
	"github.com/nasnet-community/mtproto-local/internal/local/store"
	"github.com/nasnet-community/mtproto-local/internal/plugin/users"
)

const name = "abcd1234.sn.mynetname.net"

func open(t *testing.T, file string) *store.Store {
	t.Helper()
	dir := t.TempDir()
	if file != "" {
		if err := os.WriteFile(filepath.Join(dir, store.FileName), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := store.Open(dir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// shared is a proxy that is set up, with a user who has a link.
func shared(t *testing.T) *store.Store {
	t.Helper()
	s := open(t, "")
	err := s.Mutate(func(p *store.Proxy) error {
		p.Cover, p.Users = "www.example.com", []users.User{{Name: "mom"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func settle(t *testing.T, s *store.Store, st router.State) string {
	t.Helper()
	from, err := Settle(s, st)
	if err != nil {
		t.Fatal(err)
	}
	return from
}

func host(s *store.Store, st router.State) string {
	h, _ := Link(s.Get(), st)
	return h
}

func TestLinksKeepTheirAddressWithoutIPCloud(t *testing.T) {
	s := shared(t)
	behind := router.State{Port: 41873, WAN: "192.168.1.20", Public: "203.0.113.5", Address: name}
	if from := settle(t, s, behind); from != "" || host(s, behind) != "203.0.113.5" {
		t.Fatalf("behind another router: from %q, %+v", from, s.Get())
	}
	// the country is cut off: IP Cloud says nothing, and the links stay
	cut := router.State{Port: 41873, WAN: "192.168.1.20"}
	if from := settle(t, s, cut); from != "" || host(s, cut) != "203.0.113.5" || s.Get().OldHost != "" {
		t.Fatalf("cut off: from %q, %+v", from, s.Get())
	}
	// and so they do before the script has reported
	if host(s, router.State{}) != "203.0.113.5" {
		t.Fatal("the address is lost without a report")
	}
}

func TestANewAddressAsksForTheLinksToBeSharedAgain(t *testing.T) {
	s := shared(t)
	settle(t, s, router.State{WAN: "198.51.100.7"})
	if from := settle(t, s, router.State{WAN: "198.51.100.24"}); from != "198.51.100.7" || s.Get().OldHost != "198.51.100.7" {
		t.Fatalf("from %q, %+v", from, s.Get())
	}
	// most people hold the first one, however often it changes after that
	settle(t, s, router.State{WAN: "198.51.100.30"})
	if s.Get().OldHost != "198.51.100.7" {
		t.Fatalf("after another = %+v", s.Get())
	}
	settle(t, s, router.State{WAN: "198.51.100.7"})
	if s.Get().OldHost != "" {
		t.Fatalf("with the first one back = %+v", s.Get())
	}
}

func TestAnAddressSetByHandStays(t *testing.T) {
	s := shared(t)
	if err := s.Mutate(func(p *store.Proxy) error { p.LinkHost, p.LinkPort = "home.example.com", 443; return nil }); err != nil {
		t.Fatal(err)
	}
	for _, wan := range []string{"198.51.100.7", "198.51.100.24"} {
		st := router.State{Port: 41873, WAN: wan}
		if from := settle(t, s, st); from != "" || s.Get().OldHost != "" {
			t.Fatalf("from %q, %+v", from, s.Get())
		}
		if h, port := Link(s.Get(), st); h != "home.example.com" || port != 443 {
			t.Fatalf("link = %s:%d", h, port)
		}
	}
}

func TestLinksFromBeforeHaveToBeSharedAgain(t *testing.T) {
	const old = `{"version":1,"cover":"www.example.com","users":[{"name":"mom"}]}`
	for _, c := range []struct {
		what string
		file string
		st   router.State
		want string
	}{
		{"carry the IP Cloud name", old, router.State{WAN: "198.51.100.24", Public: "198.51.100.24", Address: name}, store.OldHostDDNS},
		{"IP Cloud silent since the restart", old, router.State{WAN: "198.51.100.24"}, store.OldHostDDNS},
		{"had no name, and carry the same address", old, router.State{WAN: "198.51.100.24", Public: "198.51.100.24"}, ""},
		{"had no name, and carry another address", old, router.State{WAN: "198.51.100.24", Public: "203.0.113.5"}, "203.0.113.5"},
		{"an address set by hand", `{"version":1,"cover":"www.example.com","link_host":"home.example.com","users":[{"name":"mom"}]}`, router.State{WAN: "198.51.100.24", Address: name}, ""},
		{"nobody has one", `{"version":1,"cover":"www.example.com","users":[]}`, router.State{WAN: "198.51.100.24", Address: name}, ""},
	} {
		s := open(t, c.file)
		settle(t, s, c.st)
		if p := s.Get(); p.OldHost != c.want || p.AutoHost != "198.51.100.24" {
			t.Errorf("%s: %+v", c.what, p)
		}
		// it is asked for until it is done, across restarts
		again, err := store.Open(filepath.Dir(s.Path()), time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if again.Get().OldHost != c.want {
			t.Errorf("%s, reopened: %+v", c.what, again.Get())
		}
	}
}

func TestTheScriptIsToldOnlyWhatItDoesNotKnow(t *testing.T) {
	dir := t.TempDir()
	ch, err := router.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    store.Proxy
		want string
	}{
		{store.Proxy{AutoHost: "198.51.100.24", AutoSource: router.Domestic}, ""},
		{store.Proxy{AutoHost: "203.0.113.5", AutoSource: router.Public}, "203.0.113.5\n"},
		{store.Proxy{LinkHost: "home.example.com", AutoHost: "203.0.113.5", AutoSource: router.Public}, "home.example.com\n"},
	} {
		if err := Tell(ch, c.p); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "router", "host")); string(b) != c.want {
			t.Errorf("%+v: host = %q", c.p, b)
		}
	}
}
