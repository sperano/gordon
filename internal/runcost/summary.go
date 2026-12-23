package runcost

import (
	"math/big"
	"slices"
	"strings"

	"github.com/sperano/gordon/internal/store"
)

// Index holds streams and their attempts' usage by Task UID, so a set of
// streams (a run generation's, a merged task's) sums as Of sums a task's.
type Index struct {
	streams map[string]store.RunStreamView
	usage   map[string][]store.AttemptUsage
}

// NewIndex indexes streams and usage.
func NewIndex(streams []store.RunStreamView, usage []store.AttemptUsage) Index {
	x := Index{streams: map[string]store.RunStreamView{}, usage: map[string][]store.AttemptUsage{}}
	for _, s := range streams {
		x.streams[s.TaskUID] = s
	}
	for _, u := range usage {
		x.usage[u.TaskUID] = append(x.usage[u.TaskUID], u)
	}
	return x
}

// Sum is the figures of streams uids, in that order; a uid the index
// does not hold is left out. No stream at all is an unknown cost.
func (x Index) Sum(uids []string) Task {
	v := store.TaskUsageView{}
	for _, uid := range uids {
		s, ok := x.streams[uid]
		if !ok {
			continue
		}
		v.Streams = append(v.Streams, s)
		v.Usage = append(v.Usage, x.usage[uid]...)
	}
	v.Total = len(v.Streams)
	return Of(v)
}

// Summary is a group's figures (a group of runs or merged tasks).
type Summary struct {
	// Status: complete when every part's cost is; unknown when no part
	// has one; partial otherwise.
	Status Status
	// Priced counts the parts with a cost (complete or partial).
	Priced int
	// TotalUSD sums the parts' costs and MedianUSD is their median (a
	// partial cost as its lower bound), decimal strings, "" when
	// unknown.
	TotalUSD  string
	MedianUSD string
	// Tokens sums the parts' counters; nil when no part reported any
	// usage.
	Tokens *store.UsageTokens
}

// Summarize sums parts and takes the median of their known costs.
func Summarize(parts []Task) Summary {
	var s Summary
	var sum costSum
	var costs []string
	for _, p := range parts {
		sum.add(p.CostUSD, p.Status)
		if p.CostUSD != "" {
			costs = append(costs, p.CostUSD)
		}
		if reported(p) {
			if s.Tokens == nil {
				s.Tokens = &store.UsageTokens{}
			}
			addTokens(s.Tokens, p.Tokens)
		}
	}
	s.Status, s.TotalUSD = sum.result(false)
	s.Priced = len(costs)
	s.MedianUSD = median(costs)
	return s
}

// reported says whether any attempt of t reported usage.
func reported(t Task) bool {
	for _, r := range t.Runs {
		for _, a := range r.Attempts {
			if a.Source != SourceNone {
				return true
			}
		}
	}
	return false
}

// median is the median of decimal costs (the mean of the middle two of
// an even count), exact: at their largest scale, or one digit more when
// the mean needs it; "" for none.
func median(costs []string) string {
	if len(costs) == 0 {
		return ""
	}
	vals := make([]*big.Rat, 0, len(costs))
	scale := 0
	for _, c := range costs {
		r, ok := new(big.Rat).SetString(c)
		if !ok {
			continue
		}
		vals = append(vals, r)
		if i := strings.IndexByte(c, '.'); i >= 0 {
			scale = max(scale, len(c)-i-1)
		}
	}
	if len(vals) == 0 {
		return ""
	}
	slices.SortFunc(vals, func(a, b *big.Rat) int { return a.Cmp(b) })
	n := len(vals)
	m := new(big.Rat).Set(vals[n/2])
	if n%2 == 0 {
		m.Add(m, vals[n/2-1])
		m.Quo(m, big.NewRat(2, 1))
	}
	if !exactAt(m, scale) {
		scale++
	}
	return m.FloatString(scale)
}

// decimalBase is the base of a decimal scale.
const decimalBase = 10

// exactAt says whether r has no digit past scale decimals.
func exactAt(r *big.Rat, scale int) bool {
	p := new(big.Int).Exp(big.NewInt(decimalBase), big.NewInt(int64(scale)), nil)
	return new(big.Rat).Mul(r, new(big.Rat).SetInt(p)).IsInt()
}
