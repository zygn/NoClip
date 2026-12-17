package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The two choices form one versioned setting. Zero is the original default
// revision so a fresh install cannot overwrite another device's custom values.
type limits struct {
	Count    int
	MiB      int
	Modified int64
}

const maxFiles = 1024
const maxMiB = 1024 * 1024

func defaults() limits         { return limits{32, 64, 0} }
func (l limits) bytes() int64  { return int64(l.MiB) << 20 }
func (l limits) label() string { return fmt.Sprintf("최대 %d개, 총 %d MiB", l.Count, l.MiB) }
func (l limits) valid() bool {
	return l.Count > 0 && l.Count <= maxFiles && l.MiB > 0 && l.MiB <= maxMiB && l.Modified >= 0 && l.Modified < 1<<62
}
func (l limits) newer(other limits) bool {
	if l.Modified != other.Modified {
		return l.Modified > other.Modified
	}
	if l.Count != other.Count {
		return l.Count > other.Count
	}
	return l.MiB > other.MiB
}

// Slider positions are denser near small numbers. Each doubling above 16
// takes the same amount of travel. Typed values are never rounded.
func sliderSteps(upper int) []int {
	var steps []int
	for v := 1; v < upper; {
		steps = append(steps, v)
		step := 1
		for v >= 32*step {
			step *= 2
		}
		v += step
	}
	return append(steps, upper)
}

var countSteps = sliderSteps(maxFiles)
var sizeSteps = sliderSteps(maxMiB)

func stepIndex(steps []int, v int) int {
	i := sort.SearchInts(steps, v)
	if i == len(steps) {
		return i - 1
	}
	if i > 0 && v-steps[i-1] <= steps[i]-v {
		return i - 1
	}
	return i
}
func limitNumber(raw string, upper int) int {
	raw = strings.TrimSpace(raw)
	if len(raw) > 10 {
		return 0
	}
	for _, ch := range raw {
		if ch < '0' || ch > '9' {
			return 0
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > upper {
		return 0
	}
	return n
}
func parseLimits(count, size string) limits {
	return limits{Count: limitNumber(count, maxFiles), MiB: limitNumber(size, maxMiB)}
}

func (a *app) setLimits(next limits) error {
	if !next.valid() {
		return errProtocol
	}
	err := a.change(func(p *preferences) {
		next.Modified = max(time.Now().UnixMilli(), p.Limits.Modified+1)
		p.Limits = next
	})
	if err == nil {
		notify(a.limitsChanged)
		a.show("")
	}
	return err
}
func (a *app) mergeLimits(remote limits) error {
	if !remote.valid() {
		return errProtocol
	}
	changed := false
	err := a.change(func(p *preferences) {
		if remote.newer(p.Limits) {
			p.Limits = remote
			changed = true
		}
	})
	if changed && err == nil {
		a.show("")
	}
	return err
}
func writeLimits(w io.Writer, l limits) error {
	if !l.valid() {
		return errProtocol
	}
	var b [17]byte
	b[0] = 3
	binary.BigEndian.PutUint32(b[1:], uint32(l.Count))
	binary.BigEndian.PutUint32(b[5:], uint32(l.MiB))
	binary.BigEndian.PutUint64(b[9:], uint64(l.Modified))
	_, err := w.Write(b[:])
	return err
}
func readLimits(r io.Reader) (limits, error) {
	var b [16]byte
	if _, err := io.ReadFull(r, b[:]); err != nil {
		return limits{}, err
	}
	l := limits{int(binary.BigEndian.Uint32(b[:])), int(binary.BigEndian.Uint32(b[4:])), int64(binary.BigEndian.Uint64(b[8:]))}
	if !l.valid() {
		return limits{}, errProtocol
	}
	return l, nil
}

// Exchange before either side installs a clipboard listener, including after
// an offline edit. Later changes use the same control message on the live link.
func (a *app) exchangeLimits(c net.Conn, first bool) error {
	c.SetDeadline(time.Now().Add(6 * time.Second))
	defer c.SetDeadline(time.Time{})
	send := func() error { return writeLimits(c, a.settings().Limits) }
	receive := func() error {
		if err := expect(c, 3); err != nil {
			return err
		}
		remote, err := readLimits(c)
		if err != nil {
			return err
		}
		return a.mergeLimits(remote)
	}
	if first {
		if err := send(); err != nil {
			return err
		}
		return receive()
	}
	if err := receive(); err != nil {
		return err
	}
	return send()
}
