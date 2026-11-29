package engines

// Item 323.18 (asks 323 and 331, decision D7): simple forecast methods in
// plain Go, after Hyndman & Athanasopoulos (FPP3) and Vandeput.
//
// Every method is a model that walks a series one day at a time. A day the
// model may not learn from (a stockout, outlier or event day - planning_demand.go)
// moves the clock without teaching it anything. Because a model at day t has
// seen only days before t, one walk through a series gives:
//   - its one-step errors (the in-sample fit that picks a method's parameter,
//     and the spread sigma behind safety stock), and
//   - its forecast at every weekly cut-off of the back-test (323.19), with
//     only the data known at that cut-off.
//
// Methods: mean, naive, seasonal naive (same weekday last week, and the same
// week last year matched by date once there is a year of history), drift, a
// 28-day moving average, simple exponential smoothing, damped trend (Holt),
// and Croston with its Syntetos-Boylan correction for items that sell on few
// days. A method with a parameter is a family: each member walks the series
// and, at any day, the member with the smallest one-step error so far speaks
// for the family.

import (
	"math"
	"time"
)

const (
	fcMethodMean     = "mean"
	fcMethodNaive    = "naive"
	fcMethodSNaive   = "seasonal naive (week)"
	fcMethodSNaive52 = "seasonal naive (year)"
	fcMethodDrift    = "drift"
	fcMethodMA28     = "moving average 28"
	fcMethodSES      = "exponential smoothing"
	fcMethodDamped   = "damped trend"
	fcMethodCroston  = "Croston"
	fcMethodSBA      = "Croston (SBA)"

	fcYear = 365 // history a year-back method needs
)

// fcModel is one fitted member.
type fcModel interface {
	observe(x float64, learn bool) // move one day; learn only from a clean day
	forecast(h int) []float64      // the next h days from here
	next() float64                 // tomorrow alone (forecast(1)[0] without the slice)
}

// fcMethod is a method and its members (one, unless it has a parameter).
type fcMethod struct {
	name    string
	members func(start time.Time) []fcModel
	minDays int // history the method needs before it is tried
}

// fcMethods is every method, in the order reports list them.
func fcMethods() []fcMethod {
	return []fcMethod{
		{fcMethodMean, func(time.Time) []fcModel { return []fcModel{&fcMean{}} }, 7},
		{fcMethodNaive, func(time.Time) []fcModel { return []fcModel{&fcNaive{}} }, 7},
		{fcMethodSNaive, func(time.Time) []fcModel { return []fcModel{newSNaive(7)} }, 14},
		{fcMethodSNaive52, func(start time.Time) []fcModel { return []fcModel{&fcLastYear{start: start}} }, fcYear + 28},
		{fcMethodDrift, func(time.Time) []fcModel { return []fcModel{&fcDrift{}} }, 28},
		{fcMethodMA28, func(time.Time) []fcModel { return []fcModel{newMA(28)} }, 7},
		{fcMethodSES, func(time.Time) []fcModel {
			var m []fcModel
			for _, a := range []float64{0.05, 0.1, 0.2, 0.3, 0.5} {
				m = append(m, &fcSES{alpha: a})
			}
			return m
		}, 14},
		{fcMethodDamped, func(time.Time) []fcModel {
			var m []fcModel
			for _, a := range []float64{0.1, 0.3} {
				for _, b := range []float64{0.02, 0.1} {
					for _, phi := range []float64{0.9, 0.98} {
						m = append(m, &fcDamped{alpha: a, beta: b, phi: phi})
					}
				}
			}
			return m
		}, 28},
		{fcMethodCroston, func(time.Time) []fcModel {
			return []fcModel{&fcCroston{alpha: 0.1}, &fcCroston{alpha: 0.2}, &fcCroston{alpha: 0.3}}
		}, 28},
		{fcMethodSBA, func(time.Time) []fcModel {
			return []fcModel{&fcCroston{alpha: 0.1, sba: true}, &fcCroston{alpha: 0.2, sba: true}, &fcCroston{alpha: 0.3, sba: true}}
		}, 28},
	}
}

func fcMethodByName(name string) (fcMethod, bool) {
	for _, m := range fcMethods() {
		if m.name == name {
			return m, true
		}
	}
	return fcMethod{}, false
}

// fcWalk is one method walking one series.
type fcWalk struct {
	members []fcModel
	sse     []float64 // one-step squared error so far, per member
	seen    int       // clean days observed
}

func newWalk(m fcMethod, start time.Time) *fcWalk {
	ms := m.members(start)
	return &fcWalk{members: ms, sse: make([]float64, len(ms))}
}

// best is the member with the smallest one-step error so far.
func (w *fcWalk) best() int {
	b := 0
	for i := range w.sse {
		if w.sse[i] < w.sse[b] {
			b = i
		}
	}
	return b
}

// step moves every member one day and returns the speaking member's one-step
// error on a clean day (ok=false before the model has seen a clean day).
func (w *fcWalk) step(x float64, learn bool) (err float64, ok bool) {
	if learn && w.seen > 0 {
		b := w.best()
		for i, m := range w.members {
			e := x - math.Max(0, m.next())
			w.sse[i] += e * e
			if i == b {
				err, ok = e, true
			}
		}
	}
	for _, m := range w.members {
		m.observe(x, learn)
	}
	if learn {
		w.seen++
	}
	return err, ok
}

func (w *fcWalk) forecast(h int) []float64 { return w.members[w.best()].forecast(h) }

func clampNonNeg(v []float64) []float64 {
	for i := range v {
		if v[i] < 0 || math.IsNaN(v[i]) || math.IsInf(v[i], 0) {
			v[i] = 0
		}
	}
	return v
}

func flat(v float64, h int) []float64 {
	out := make([]float64, h)
	for i := range out {
		out[i] = v
	}
	return clampNonNeg(out)
}

// fcMean is the mean of every clean day.
type fcMean struct {
	sum float64
	n   int
}

func (m *fcMean) observe(x float64, learn bool) {
	if learn {
		m.sum += x
		m.n++
	}
}
func (m *fcMean) forecast(h int) []float64 {
	if m.n == 0 {
		return flat(0, h)
	}
	return flat(m.sum/float64(m.n), h)
}

// fcNaive repeats the last clean day.
type fcNaive struct{ last float64 }

func (m *fcNaive) observe(x float64, learn bool) {
	if learn {
		m.last = x
	}
}
func (m *fcNaive) forecast(h int) []float64 { return flat(m.last, h) }

// fcSNaive repeats the same day one season back; a day with no clean value
// a season back falls back to the season before, then to the last clean day.
type fcSNaive struct {
	season int
	t      int
	val    []float64
	ok     []bool
	last   float64
}

func newSNaive(season int) *fcSNaive {
	return &fcSNaive{season: season, val: make([]float64, season), ok: make([]bool, season)}
}

func (m *fcSNaive) observe(x float64, learn bool) {
	slot := m.t % m.season
	if learn {
		m.val[slot], m.ok[slot], m.last = x, true, x
	}
	m.t++
}

func (m *fcSNaive) forecast(h int) []float64 {
	out := make([]float64, h)
	for k := 0; k < h; k++ {
		slot := (m.t + k) % m.season
		if m.ok[slot] {
			out[k] = m.val[slot]
		} else {
			out[k] = m.last
		}
	}
	return clampNonNeg(out)
}

// fcDrift draws a line from the first clean day to the last.
type fcDrift struct {
	t             int
	firstT, lastT int
	firstV, lastV float64
	started       bool
}

func (m *fcDrift) observe(x float64, learn bool) {
	if learn {
		if !m.started {
			m.firstT, m.firstV, m.started = m.t, x, true
		}
		m.lastT, m.lastV = m.t, x
	}
	m.t++
}

func (m *fcDrift) forecast(h int) []float64 {
	slope := 0.0
	if m.lastT > m.firstT {
		slope = (m.lastV - m.firstV) / float64(m.lastT-m.firstT)
	}
	out := make([]float64, h)
	gap := m.t - 1 - m.lastT // days since the last clean one
	for k := 0; k < h; k++ {
		out[k] = m.lastV + slope*float64(gap+k+1)
	}
	return clampNonNeg(out)
}

// fcMA is the mean of the last n clean days.
type fcMA struct {
	n    int
	ring []float64
	i, k int
	sum  float64
}

func newMA(n int) *fcMA { return &fcMA{n: n, ring: make([]float64, n)} }

func (m *fcMA) observe(x float64, learn bool) {
	if !learn {
		return
	}
	if m.k == m.n {
		m.sum -= m.ring[m.i]
	} else {
		m.k++
	}
	m.ring[m.i] = x
	m.sum += x
	m.i = (m.i + 1) % m.n
}

func (m *fcMA) forecast(h int) []float64 {
	if m.k == 0 {
		return flat(0, h)
	}
	return flat(m.sum/float64(m.k), h)
}

// fcSES is simple exponential smoothing.
type fcSES struct {
	alpha   float64
	level   float64
	started bool
}

func (m *fcSES) observe(x float64, learn bool) {
	if !learn {
		return
	}
	if !m.started {
		m.level, m.started = x, true
		return
	}
	m.level = m.alpha*x + (1-m.alpha)*m.level
}
func (m *fcSES) forecast(h int) []float64 { return flat(m.level, h) }

// fcDamped is Holt's linear trend, damped so it flattens out.
type fcDamped struct {
	alpha, beta, phi float64
	level, trend     float64
	n                int
}

func (m *fcDamped) observe(x float64, learn bool) {
	if !learn {
		m.level += m.phi * m.trend // the clock moves on
		m.trend *= m.phi
		return
	}
	switch m.n {
	case 0:
		m.level = x
	case 1:
		m.trend = x - m.level
		m.level = x
	default:
		prev := m.level
		m.level = m.alpha*x + (1-m.alpha)*(m.level+m.phi*m.trend)
		m.trend = m.beta*(m.level-prev) + (1-m.beta)*m.phi*m.trend
	}
	m.n++
}

func (m *fcDamped) forecast(h int) []float64 {
	out := make([]float64, h)
	damp := 0.0
	p := 1.0
	for k := 0; k < h; k++ {
		p *= m.phi
		damp += p
		out[k] = m.level + damp*m.trend
	}
	return clampNonNeg(out)
}

// fcCroston smooths the size of a sale and the gap between sales apart; the
// rate is size / gap. SBA takes off the known upward bias.
type fcCroston struct {
	alpha     float64
	sba       bool
	size, gap float64
	since     int
	started   bool
}

func (m *fcCroston) observe(x float64, learn bool) {
	if !learn {
		return // a day with no learnable demand is not a day without a sale
	}
	m.since++
	if x <= 0 {
		return
	}
	if !m.started {
		m.size, m.gap, m.started = x, float64(m.since), true
	} else {
		m.size = m.alpha*x + (1-m.alpha)*m.size
		m.gap = m.alpha*float64(m.since) + (1-m.alpha)*m.gap
	}
	m.since = 0
}

func (m *fcCroston) forecast(h int) []float64 {
	if !m.started || m.gap <= 0 {
		return flat(0, h)
	}
	r := m.size / m.gap
	if m.sba {
		r *= 1 - m.alpha/2
	}
	return flat(r, h)
}

// meanOf is the mean of a forecast path.
func meanOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func (m *fcMean) next() float64 {
	if m.n == 0 {
		return 0
	}
	return m.sum / float64(m.n)
}
func (m *fcNaive) next() float64 { return m.last }
func (m *fcSNaive) next() float64 {
	if slot := m.t % m.season; m.ok[slot] {
		return m.val[slot]
	}
	return m.last
}
func (m *fcDrift) next() float64 {
	slope := 0.0
	if m.lastT > m.firstT {
		slope = (m.lastV - m.firstV) / float64(m.lastT-m.firstT)
	}
	return m.lastV + slope*float64(m.t-m.lastT)
}
func (m *fcMA) next() float64 {
	if m.k == 0 {
		return 0
	}
	return m.sum / float64(m.k)
}
func (m *fcSES) next() float64    { return m.level }
func (m *fcDamped) next() float64 { return m.level + m.phi*m.trend }
func (m *fcCroston) next() float64 {
	if !m.started || m.gap <= 0 {
		return 0
	}
	r := m.size / m.gap
	if m.sba {
		r *= 1 - m.alpha/2
	}
	return r
}

// fcLastYear is the same week last year, matched by date (a year is 52.18
// weeks, so a week number drifts): the mean of the clean days from three days
// before to three days after the same date a year back. With none of those
// clean it says what the last clean day said.
type fcLastYear struct {
	start time.Time
	t     int
	val   []float64
	ok    []bool
	last  float64
}

func (m *fcLastYear) observe(x float64, learn bool) {
	m.val = append(m.val, x)
	m.ok = append(m.ok, learn)
	if learn {
		m.last = x
	}
	m.t++
}

func (m *fcLastYear) at(k int) float64 {
	d := m.start.AddDate(0, 0, m.t+k).AddDate(-1, 0, 0)
	c := int(d.Sub(m.start).Hours() / 24)
	sum, n := 0.0, 0
	for i := c - 3; i <= c+3; i++ {
		if i >= 0 && i < len(m.val) && m.ok[i] {
			sum += m.val[i]
			n++
		}
	}
	if n == 0 {
		return m.last
	}
	return sum / float64(n)
}

func (m *fcLastYear) next() float64 { return m.at(0) }

func (m *fcLastYear) forecast(h int) []float64 {
	out := make([]float64, h)
	for k := range out {
		out[k] = m.at(k)
	}
	return clampNonNeg(out)
}
