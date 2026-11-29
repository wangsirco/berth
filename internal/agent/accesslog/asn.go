package accesslog

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"path/filepath"
	"time"
)

// NewASN: the DB-IP "IP to ASN Lite" database (https://db-ip.com, CC BY 4.0), which says
// which network operator an address belongs to. Used to tell cloud and hosting networks
// (where scanners and bots usually run) from home and mobile connections.
func NewASN(dir string) *Geo {
	return &Geo{Path: filepath.Join(dir, "dbip-asn-lite.mmdb"), URL: func(t time.Time) string {
		return fmt.Sprintf("https://download.db-ip.com/free/dbip-asn-lite-%s.mmdb.gz", t.Format("2006-01"))
	}}
}

// CloudASNs: large cloud and hosting operators. Cloudflare is left out on purpose: people
// browse through its WARP service.
var CloudASNs = map[uint]string{
	16509: "Amazon", 14618: "Amazon", 15169: "Google", 396982: "Google Cloud", 19527: "Google", 8075: "Microsoft", 8068: "Microsoft",
	45102: "Alibaba Cloud", 37963: "Alibaba Cloud", 24429: "Alibaba Cloud", 132203: "Tencent Cloud", 45090: "Tencent Cloud",
	55990: "Huawei Cloud", 136907: "Huawei Cloud", 38365: "Baidu", 135377: "UCloud", 14061: "DigitalOcean", 16276: "OVH",
	24940: "Hetzner", 63949: "Akamai Linode", 20473: "Vultr", 31898: "Oracle Cloud", 51167: "Contabo", 12876: "Scaleway",
	9009: "M247", 60068: "Datacamp", 212238: "Datacamp", 36352: "ColoCrossing", 53667: "FranTech", 55286: "ServerMania",
	46606: "Unified Layer", 26496: "GoDaddy", 202425: "IP Volume", 204428: "SS-Net", 211252: "Akamai Connected Cloud",
}

// ASN returns the operator number of an address (0 when unknown).
func (g *Geo) ASN(ip net.IP) uint {
	g.mu.RLock()
	r := g.r
	g.mu.RUnlock()
	if r == nil {
		return 0
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return 0
	}
	var rec struct {
		Number uint `maxminddb:"autonomous_system_number"`
	}
	if r.Lookup(addr.Unmap()).Decode(&rec) != nil {
		return 0
	}
	return rec.Number
}

// Cloud says whether an address belongs to a cloud or hosting operator.
func (g *Geo) Cloud(ip net.IP) bool {
	_, ok := CloudASNs[g.ASN(ip)]
	return ok
}

// CloudNets lists every network of the cloud operators, merged.
func (g *Geo) CloudNets(ctx context.Context) ([]string, error) {
	if err := g.Refresh(ctx); err != nil {
		return nil, err
	}
	g.mu.RLock()
	r := g.r
	g.mu.RUnlock()
	if r == nil {
		return nil, fmt.Errorf("operator database not loaded")
	}
	var out []string
	for res := range r.Networks() {
		var rec struct {
			Number uint `maxminddb:"autonomous_system_number"`
		}
		if res.Decode(&rec) == nil {
			if _, ok := CloudASNs[rec.Number]; ok {
				p := res.Prefix()
				if p.Addr().Is4In6() {
					p = netip.PrefixFrom(p.Addr().Unmap(), p.Bits()-96)
				}
				out = append(out, p.String())
			}
		}
	}
	return MergePrefixes(out), nil
}
