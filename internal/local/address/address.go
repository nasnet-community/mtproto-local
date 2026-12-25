// Package address decides where links point: an address set by hand, else the
// router's own. The router's own is kept in the store, so links stay as they are
// while it can't be told, which is what happens to a router behind another one when
// the country is cut off from the internet and IP Cloud with it.
package address

import (
	"github.com/nasnet-community/mtproto-local/internal/local/router"
	"github.com/nasnet-community/mtproto-local/internal/local/store"
)

// Own is the router's own address and where it comes from: what it says now, else what
// it last said.
func Own(p store.Proxy, st router.State) (addr, source string) {
	if addr, source = st.OwnAddr(); addr != "" {
		return addr, source
	}
	return p.AutoHost, p.AutoSource
}

// Link is the host and port links point at; "" and 0 while they aren't known.
func Link(p store.Proxy, st router.State) (host string, port int) {
	if host = p.LinkHost; host == "" {
		host, _ = Own(p, st)
	}
	if port = p.LinkPort; port == 0 {
		port = st.Port
	}
	return host, port
}

// Settle keeps the router's own address from its last report. from is the address links
// carried until now, when they carry another from here on.
func Settle(s *store.Store, st router.State) (from string, err error) {
	addr, source := st.OwnAddr()
	was := s.Get()
	if addr == "" || was.Cover == "" || (was.AutoHost == addr && was.AutoSource == source) {
		return "", nil
	}
	err = s.Mutate(func(p *store.Proxy) error {
		// without an IP Cloud name, links from before carried the public address
		if p.OldHost == store.OldHostDDNS && st.Address == "" && st.Public != "" {
			p.OldHost = st.Public
		}
		p.SetRouterAddr(addr, source)
		return nil
	})
	if err != nil || was.LinkHost != "" || was.AutoHost == addr {
		return "", err
	}
	return was.AutoHost, nil
}

// Tell leaves the router's script the address devices at home may dial that it doesn't know
// by itself: the one set by hand, or the one kept from IP Cloud.
func Tell(ch router.Channel, p store.Proxy) error {
	host := p.LinkHost
	if host == "" && p.AutoSource == router.Public {
		host = p.AutoHost
	}
	return ch.SetHost(host)
}
