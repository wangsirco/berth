package accesslog

import (
	"math/big"
	"net/netip"
	"sort"
)

// MergePrefixes joins neighbouring and overlapping networks and returns the fewest
// prefixes that cover exactly the same addresses (country lists shrink a lot this way).
func MergePrefixes(in []string) []string {
	type rng struct{ lo, hi *big.Int }
	var v4, v6 []rng
	for _, s := range in {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			continue
		}
		p = p.Masked()
		lo := toInt(p.Addr())
		bits := 32
		if p.Addr().Is6() {
			bits = 128
		}
		size := new(big.Int).Lsh(big.NewInt(1), uint(bits-p.Bits()))
		hi := new(big.Int).Sub(new(big.Int).Add(lo, size), big.NewInt(1))
		if p.Addr().Is4() {
			v4 = append(v4, rng{lo, hi})
		} else {
			v6 = append(v6, rng{lo, hi})
		}
	}
	var out []string
	for fam, l := range [][]rng{v4, v6} {
		sort.Slice(l, func(i, j int) bool { return l[i].lo.Cmp(l[j].lo) < 0 })
		var merged []rng
		for _, r := range l {
			if n := len(merged); n > 0 {
				next := new(big.Int).Add(merged[n-1].hi, big.NewInt(1))
				if r.lo.Cmp(next) <= 0 {
					if r.hi.Cmp(merged[n-1].hi) > 0 {
						merged[n-1].hi = r.hi
					}
					continue
				}
			}
			merged = append(merged, rng{new(big.Int).Set(r.lo), new(big.Int).Set(r.hi)})
		}
		bits := 32
		if fam == 1 {
			bits = 128
		}
		for _, r := range merged {
			out = append(out, rangeToPrefixes(r.lo, r.hi, bits)...)
		}
	}
	return out
}

func toInt(a netip.Addr) *big.Int {
	b := a.AsSlice()
	return new(big.Int).SetBytes(b)
}

func fromInt(n *big.Int, bits int) netip.Addr {
	b := n.FillBytes(make([]byte, bits/8))
	a, _ := netip.AddrFromSlice(b)
	return a
}

// rangeToPrefixes splits lo..hi (inclusive) into aligned prefixes.
func rangeToPrefixes(lo, hi *big.Int, bits int) []string {
	var out []string
	one := big.NewInt(1)
	cur := new(big.Int).Set(lo)
	for cur.Cmp(hi) <= 0 {
		// the largest block that starts at cur (alignment) and stays within hi
		size := 0
		for size < bits {
			blk := new(big.Int).Lsh(one, uint(size+1))
			if new(big.Int).Mod(cur, blk).Sign() != 0 {
				break
			}
			end := new(big.Int).Sub(new(big.Int).Add(cur, blk), one)
			if end.Cmp(hi) > 0 {
				break
			}
			size++
		}
		out = append(out, netip.PrefixFrom(fromInt(cur, bits), bits-size).String())
		cur.Add(cur, new(big.Int).Lsh(one, uint(size)))
	}
	return out
}
