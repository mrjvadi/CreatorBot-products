package legs

import (
	"context"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// linesTimeout bounds asking a panel while a link is being opened;
	// linesEvery how old stored lines may grow before the job reads them again,
	// linesRetry how soon an account without any is asked again.
	linesTimeout = 3 * time.Second
	linesEvery   = 30 * time.Minute
	linesRetry   = time.Minute
)

// refresh reads an account's lines when they are missing or old. A panel that
// gives none keeps the last known ones.
func (k *Keeper) refresh(ctx context.Context, v store.Service, p store.Panel, a *store.Account) {
	now := k.Now()
	if k.Lines == nil || !a.Made || (a.LinksAt != nil && now.Sub(*a.LinksAt) < linesEvery && len(a.Links) > 0) {
		return
	}
	v.Username, v.SubURL, v.PanelID = a.Username, a.SubURL, a.PanelID
	if got := k.Lines(ctx, v, p); len(got) > 0 {
		a.Links = got
	}
	a.LinksAt = &now
}

// cached are the accounts of a service with their lines; one that has none
// stored is asked now, briefly, all of them at once.
func (k *Keeper) cached(ctx context.Context, v store.Service) (map[int]store.Account, map[int]store.Panel, error) {
	list, err := k.Store.Accounts(ctx, v.ID)
	if err != nil {
		return nil, nil, err
	}
	panels := map[int]store.Panel{}
	var wg sync.WaitGroup
	for i := range list {
		a := &list[i]
		p, err := k.Store.Panel(ctx, a.PanelID)
		if err != nil {
			return nil, nil, err
		}
		panels[p.ID] = p
		if !a.Made || len(a.Links) > 0 || (a.LinksAt != nil && k.Now().Sub(*a.LinksAt) < linesRetry) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, linesTimeout)
			defer cancel()
			k.refresh(cctx, v, p, a)
			if err := k.Store.SaveLines(ctx, *a); err != nil {
				k.Log.Warn("subs: keep lines", "service", v.ID, "err", err)
			}
		}()
	}
	wg.Wait()
	out := map[int]store.Account{}
	for _, a := range list {
		out[a.PanelID] = a
	}
	return out, panels, nil
}

// onPanel is one panel's part of a list: its lines and where each entry of the
// sub sits among their inbounds.
type onPanel struct {
	src *hostline.Source
	at  map[string]int // "config|inbound" to its index
}

func (k *Keeper) source(plan []store.SubEntry, all []store.Config, a store.Account, links []string) onPanel {
	out := onPanel{at: map[string]int{}}
	var in []hostline.Inbound
	for _, c := range all {
		needed := slices.ContainsFunc(plan, func(e store.SubEntry) bool { return e.Config.ID == c.ID })
		if c.PanelID != a.PanelID || (!needed && !slices.Contains(a.Applied.Inbounds, c.Ref)) {
			continue
		}
		for _, l := range c.Listeners() {
			out.at[key(c.ID, l.Key)] = len(in)
			in = append(in, hostline.Inbound{Protocol: l.Protocol, Network: l.Network, Security: l.Security, Path: l.Path, Port: l.Port})
		}
	}
	out.src = hostline.NewSource(links, in)
	return out
}

// SubLines is what the customer of a service with a sub is given: the lines of
// its accounts in the sub's order, with each panel's replacement address
// (rules) applied first. While the sub's accounts are not made yet, the lines
// of the accounts still serving are given. ok is false when the service has no
// sub or nothing of it can be had, and the usual rule applies.
func (k *Keeper) SubLines(ctx context.Context, v store.Service, rules func(store.Panel) linkaddr.Rules) (lines []string, ok bool) {
	plan, err := k.Store.SubFor(ctx, v.ID)
	if err != nil {
		return nil, false
	}
	accounts, panels, err := k.cached(ctx, v)
	if err != nil {
		k.Log.Warn("subs: lines", "service", v.ID, "err", err)
		return nil, false
	}
	if len(plan.Lines) > 0 {
		lines = k.composed(ctx, v, plan, accounts, panels, rules)
	} else if own, have := accounts[v.PanelID]; !have || own.Applied.On {
		return nil, false // the usual rule serves the service's own account
	}
	if len(lines) == 0 {
		lines = serving(accounts, panels, rules)
	}
	return lines, len(lines) > 0
}

// composed are the sub's lines that its made accounts can give, with its
// display lines among them. With no line of a panel there is nothing composed.
func (k *Keeper) composed(ctx context.Context, v store.Service, plan store.Plan, accounts map[int]store.Account,
	panels map[int]store.Panel, rules func(store.Panel) linkaddr.Rules,
) []string {
	all, err := k.Store.Configs(ctx)
	if err != nil {
		return nil
	}
	account := hostline.Account{Username: v.Username, Status: v.Status, Used: v.UsedBytes, Total: v.VolumeBytes,
		Expires: v.ExpiresAt, Now: k.Now()}
	sources := map[int]onPanel{}
	perLine := make([][]string, len(plan.Lines))
	for i, e := range plan.Lines {
		a, have := accounts[e.Config.PanelID]
		if !have || !a.Made {
			continue
		}
		s, seen := sources[a.PanelID]
		if !seen {
			s = k.source(plan.Lines, all, a, rules(panels[a.PanelID]).Links(a.Links))
			sources[a.PanelID] = s
		}
		at, found := s.at[key(e.Config.ID, e.Inbound.Key)]
		if !found {
			continue
		}
		if e.Host == nil {
			perLine[i] = s.src.Plain(at)
		} else {
			// which of several addresses a line gets is load spreading, not a secret
			perLine[i] = s.src.Hosted(at, *e.Host, account, rand.IntN)
		}
	}
	told := account
	told.Status = shownStatus(v, account)
	return woven(perLine, plan.Info, told)
}

// serving are the panels' own lines of the accounts that are switched on.
func serving(accounts map[int]store.Account, panels map[int]store.Panel, rules func(store.Panel) linkaddr.Rules) (lines []string) {
	for _, id := range slices.Sorted(maps.Keys(accounts)) {
		if a := accounts[id]; a.Made && a.Applied.On {
			lines = appendNew(lines, rules(panels[id]).Links(a.Links))
		}
	}
	return lines
}

func appendNew(lines, more []string) []string {
	for _, l := range more {
		if !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	return lines
}

func key(configID int, inbound string) string { return strconv.Itoa(configID) + "|" + inbound }
