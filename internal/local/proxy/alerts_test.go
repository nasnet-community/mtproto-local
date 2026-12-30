package proxy

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/nasnet-community/mtproto-local/ctrl"
	"github.com/nasnet-community/mtproto-local/internal/local/store"
	"github.com/nasnet-community/mtproto-local/internal/panel"
	"github.com/nasnet-community/mtproto-local/internal/plugin/users"
)

// board holds what the panel would: true for a problem raised, false for one cleared.
type board map[string]bool

func (b board) Raise(n panel.Notice) { b[n.Key] = true }
func (b board) Clear(key string)     { b[key] = false }

func (b board) want(t *testing.T, what string, want board) {
	t.Helper()
	if !maps.Equal(b, want) {
		t.Fatalf("%s: %v, want %v", what, b, want)
	}
}

// newAlertRig is a proxy that is set up and runs, with a clock the test moves.
func newAlertRig(t *testing.T) (*rig, board, func(time.Duration)) {
	t.Helper()
	g, b, now := newRig(t), board{}, time.Now()
	g.r.cfg.Alerts = b
	g.r.cfg.Now = func() time.Time { return now }
	g.proc.since = now
	g.set(t, func(p *store.Proxy) { p.Cover = "Www.Example.com"; p.Users = []users.User{alice()} })
	return g, b, func(d time.Duration) { now = now.Add(d) }
}

const (
	crashing = "proxy-crashing"
	noLink   = "no-domestic-link"
	site     = "cover-site-down"
)

func TestNothingIsSaidBeforeItIsKnown(t *testing.T) {
	g, b, _ := newAlertRig(t)
	g.r.alert()
	b.want(t, "just started", board{})
}

func TestAHealthyProxyClearsWhatAnEarlierRunLeft(t *testing.T) {
	g, b, pass := newAlertRig(t)
	g.r.SetBlocked("")
	g.r.CheckCover(context.Background(), "www.example.com")
	pass(steadyFor)
	g.r.alert()
	b.want(t, "healthy", board{crashing: false, noLink: false, site: false})
}

func TestACrashLoopIsRaisedUntilTheProxyIsSteady(t *testing.T) {
	g, b, pass := newAlertRig(t)
	g.proc.crashing = true
	g.r.alert()
	b.want(t, "crashing", board{crashing: true})
	// up again, but not for long enough to say it is over
	g.proc.crashing = false
	g.r.alert()
	b.want(t, "just up", board{crashing: true})
	pass(steadyFor)
	g.r.alert()
	b.want(t, "steady", board{crashing: false})
	// stopped by the owner: supervise keeps the mark, but there is nothing to tell
	g.proc.crashing = true
	g.set(t, func(p *store.Proxy) { p.Stopped = true })
	g.r.alert()
	b.want(t, "stopped", board{crashing: false})
}

func TestAMissingLinkIsRaisedOnceItLasts(t *testing.T) {
	g, b, pass := newAlertRig(t)
	g.r.SetBlocked("this router has no domestic link")
	g.r.alert()
	if _, said := b[noLink]; said {
		t.Fatal("a short gap was reported")
	}
	pass(steadyFor)
	g.r.alert()
	if !b[noLink] {
		t.Fatalf("not raised: %v", b)
	}
	g.r.SetBlocked("")
	g.r.alert()
	if b[noLink] {
		t.Fatal("still raised with the link back")
	}
}

func TestAMissingLinkDoesNotMatterToAProxyThatIsNotInUse(t *testing.T) {
	g, b, pass := newAlertRig(t)
	g.set(t, func(p *store.Proxy) { p.Users = nil })
	g.r.SetBlocked("this router has no domestic link")
	pass(time.Hour)
	g.r.alert()
	if b[noLink] {
		t.Fatal("raised for a proxy with no users")
	}
}

func TestTheCoverSiteIsRaisedAfterTwoFailuresInARow(t *testing.T) {
	g, b, _ := newAlertRig(t)
	ctx := context.Background()
	check := func(down bool) {
		g.down = down
		g.r.CheckCover(ctx, "www.example.com")
		g.r.alert()
	}
	check(true)
	b.want(t, "one failure", board{})
	check(false)
	check(true)
	b.want(t, "a failure after a success", board{site: false})
	check(true)
	b.want(t, "two in a row", board{site: true})
	check(false)
	b.want(t, "back", board{site: false})
}

func TestTheCoverSiteIsNotBlamedForAMissingLink(t *testing.T) {
	g, b, _ := newAlertRig(t)
	ctx := context.Background()
	g.down = true
	g.r.SetBlocked("this router has no domestic link")
	for range 3 {
		g.r.CheckCover(ctx, "www.example.com")
		g.r.alert()
	}
	g.r.SetBlocked("")
	g.r.CheckCover(ctx, "www.example.com")
	g.r.alert()
	if b[site] {
		t.Fatal("failures without the link were counted")
	}
}

func TestEveryNoticeHasAKeyAndACode(t *testing.T) {
	seen := []string{}
	for _, n := range []panel.Notice{alertCrash, alertLink, alertCover} {
		if n.Key == "" || slices.Contains(seen, n.Key) || n.Code == "" || n.Severity != panel.Warning {
			t.Errorf("notice %+v", n)
		}
		seen = append(seen, n.Key)
	}
}

func TestACheckThatWasCancelledSaysNothingOfTheSite(t *testing.T) {
	g, b, _ := newAlertRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	g.down = true
	for range 3 {
		g.r.CheckCover(ctx, "www.example.com")
		g.r.alert()
	}
	b.want(t, "cancelled", board{})
}

func TestACheckTheLinkChangedUnderIsNotCounted(t *testing.T) {
	g, b, _ := newAlertRig(t)
	g.down = true
	check := g.r.cfg.Check
	g.r.cfg.Check = func(ctx context.Context, domain string) ctrl.DisguiseResult {
		res := check(ctx, domain)
		g.r.SetBlocked("")
		return res
	}
	for range 3 {
		g.r.SetBlocked("this router has no domestic link")
		g.r.CheckCover(context.Background(), "www.example.com")
		g.r.alert()
	}
	if b[site] {
		t.Fatal("the site was blamed for the link")
	}
}
