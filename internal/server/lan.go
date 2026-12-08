package server

import (
	"net"
	"sort"
	"strings"
)

// DetectLANIP picks the best non-loopback IPv4 LAN address for QR codes and terminal output.
func DetectLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}

	type candidate struct {
		ip    string
		score int
	}
	var candidates []candidate

	virtualPrefixes := []string{"utun", "docker", "br-", "veth", "awdl", "llw", "bridge", "lo", "vmnet", "vboxnet", "tun", "tap"}

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}

		ifaceName := strings.ToLower(iface.Name)
		isVirtual := false
		for _, pfx := range virtualPrefixes {
			if strings.HasPrefix(ifaceName, pfx) {
				isVirtual = true
				break
			}
		}

		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			ipv4 := ip.To4()
			if ipv4 == nil || ipv4.IsLoopback() || ipv4.IsLinkLocalUnicast() {
				continue
			}

			score := 10
			if ipv4[0] == 192 && ipv4[1] == 168 {
				score = 100
			} else if ipv4[0] == 10 {
				score = 90
			} else if ipv4[0] == 172 && ipv4[1] >= 16 && ipv4[1] <= 31 {
				score = 80
			}
			if isVirtual {
				score -= 60
			}
			if strings.HasPrefix(ifaceName, "en") || strings.HasPrefix(ifaceName, "wl") || strings.HasPrefix(ifaceName, "eth") {
				score += 20
			}
			candidates = append(candidates, candidate{ip: ipv4.String(), score: score})
		}
	}

	if len(candidates) == 0 {
		return "127.0.0.1"
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].score > candidates[j].score
	})
	return candidates[0].ip
}
