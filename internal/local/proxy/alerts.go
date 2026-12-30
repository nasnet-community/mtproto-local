package proxy

import (
	"strings"
	"time"

	"github.com/nasnet-community/mtproto-local/internal/panel"
)

// Alerts is where the owner is told what needs them (*panel.Client satisfies it).
type Alerts interface {
	Raise(panel.Notice)
	Clear(key string)
}

const (
	// steadyFor is how long telemt runs before its crashes count as over, as in supervise,
	// and how long the domestic link is missing before the owner hears of it.
	steadyFor = 2 * time.Minute
	// coverFails is how many checks in a row fail before the owner hears of it.
	coverFails = 2
)

var (
	alertCrash = panel.Notice{
		Key: "proxy-crashing", Severity: panel.Warning, Title: "The Telegram proxy keeps crashing",
		Message: "The proxy stops soon after each start, so people can't connect. Open the plugin and check its log.",
	}
	alertLink = panel.Notice{
		Key: "no-domestic-link", Severity: panel.Warning, Title: "The Telegram proxy is off",
		Message: "The router has no domestic link, which people connect through. The proxy starts again when the link is back.",
	}
	alertCover = panel.Notice{
		Key: "cover-site-down", Severity: panel.Warning, Title: "The Telegram proxy's cover site doesn't work",
		Message: "The site the proxy is disguised as failed its checks. Open the plugin and choose another one if it doesn't recover.",
	}
)

// alert brings the owner's alerts in line with how the proxy is doing. What can't be told
// yet, as after a start, is left as it was.
func (r *Runner) alert() {
	p, st, now := r.cfg.Store.Get(), r.proc.Status(), r.cfg.Now()
	wanted := p.Cover != "" && !p.Stopped && len(p.Users) > 0
	r.mu.Lock()
	held, blocked, since, told := r.held, r.blocked != "", r.blockedAt, r.blockedTold
	check, checked := r.checks[strings.ToLower(p.Cover)]
	r.mu.Unlock()

	switch {
	case held == "" && st.CrashLoop:
		r.cfg.Alerts.Raise(alertCrash)
	case held != "", st.Running && now.Sub(st.Since) >= steadyFor:
		r.cfg.Alerts.Clear(alertCrash.Key)
	}

	switch {
	case !told:
	case !blocked || !wanted:
		r.cfg.Alerts.Clear(alertLink.Key)
	case now.Sub(since) >= steadyFor:
		r.cfg.Alerts.Raise(alertLink)
	}

	switch {
	case p.Cover == "", checked && check.res.OK:
		r.cfg.Alerts.Clear(alertCover.Key)
	case blocked: // the site is reached through the domestic link, which has its own alert
	case checked && check.fails >= coverFails:
		r.cfg.Alerts.Raise(alertCover)
	}
}
