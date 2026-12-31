package hostline

import "slices"

// Composing a list of our own order from the lines of an account: each pick
// is one inbound, with a host of ours or with the panel's lines as they are.

// Source is one account's lines and the inbounds they can be from.
type Source struct {
	links    []string
	parsed   []link
	readable []bool
	bound    []int
	inbounds []Inbound
}

// NewSource ties each line to the one inbound it is from, where that can be told.
func NewSource(links []string, inbounds []Inbound) *Source {
	s := &Source{links: links, parsed: make([]link, len(links)), readable: make([]bool, len(links)),
		bound: make([]int, len(links)), inbounds: inbounds}
	for i, raw := range links {
		s.bound[i] = -1
		if IsInfo(raw) {
			continue // a display line is never a base or a real line
		}
		if l, ok := parse(raw); ok {
			s.parsed[i], s.readable[i], s.bound[i] = l, true, bind(l, inbounds)
		}
	}
	return s
}

// of are the lines of the inbound at: those tied to it, else those that could be.
func (s *Source) of(at int) []int {
	var tied, could []int
	for i := range s.links {
		switch {
		case !s.readable[i]:
		case s.bound[i] == at:
			tied = append(tied, i)
		case s.bound[i] < 0 && possible(s.parsed[i], s.inbounds[at]):
			could = append(could, i)
		}
	}
	if len(tied) > 0 {
		return tied
	}
	return could
}

// Plain are the panel's own lines of the inbound at.
func (s *Source) Plain(at int) []string {
	var out []string
	for _, i := range s.of(at) {
		out = append(out, s.links[i])
	}
	return out
}

// Hosted are the lines a host makes of the inbound at: one per kind of line it
// has, built on the line whose port is the inbound's when there is one. None
// when the host is off for this account.
func (s *Source) Hosted(at int, h Host, account Account, pick Rand) []string {
	if len(visible([]Host{h}, account.Status)) == 0 {
		return nil
	}
	if h.Display {
		return []string{DisplayLink(h, account)}
	}
	var order []string
	base := map[string]link{}
	var kept []string
	for _, i := range s.of(at) {
		l := s.parsed[i]
		if _, opaque := l.(opaque); opaque {
			// A host cannot rewrite its connection, but the chosen host's
			// name still stands on it, never the panel's (LAW-BOT-VPN-11).
			line, ok := renameOnly(l, expandedName(h.Remark, l, account))
			if !ok {
				line = neutralLine(s.links[i])
			}
			if !slices.Contains(kept, line) {
				kept = append(kept, line)
			}
			continue
		}
		key := family(l.scheme()) + "|" + transportOf(l)
		old, ok := base[key]
		if !ok {
			order = append(order, key)
		}
		if port := s.inbounds[at].Port; !ok || (l.port() == port && old.port() != port) {
			base[key] = l
		}
	}
	out := kept
	for _, key := range order {
		line := base[key].with(h, account, pick)
		found := false
		for _, have := range out {
			found = found || have == line
		}
		if !found {
			out = append(out, line)
		}
	}
	return out
}
