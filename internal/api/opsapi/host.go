package opsapi

import (
	"bufio"
	"context"
	"math"
	"os"
	"strconv"
	"strings"
	"unicode"
)

// SystemHost legge lo stato della macchina come gatherVps della 1.x: su
// Linux carico, memoria e uptime da /proc, il disco della radice con
// statfs. Dove /proc non c'è i valori restano a zero. Da usare solo dove la
// macchina è dell'istituto o nella console della piattaforma: vedi il
// commento del pacchetto.
func SystemHost(_ context.Context) HostStats {
	var hs HostStats
	hs.Hostname, _ = os.Hostname()
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		f := strings.Fields(string(b))
		for i := 0; i < 3 && i < len(f); i++ {
			hs.LoadAvg[i], _ = strconv.ParseFloat(f[i], 64)
		}
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			hs.UptimeSec, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		// os.freemem() di Node su Linux è MemAvailable.
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if !ok {
				continue
			}
			kb, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), " kB"), 10, 64)
			if err != nil {
				continue
			}
			switch k {
			case "MemTotal":
				hs.MemTotal = kb * 1024
			case "MemAvailable":
				hs.MemFree = kb * 1024
			}
		}
	}
	hs.Disk = rootDisk()
	return hs
}

// jsRound è Math.round: all'intero più vicino, le metà verso +∞.
//
// La conversione esplicita float64(x) arrotonda l'argomento prima della
// sottrazione: senza, dopo l'inlining il compilatore può fondere il
// prodotto del chiamante (es. (m/60)*10) con x - floor(x) in una FMA
// (arm64), che non arrotonda il prodotto: 20.5 diventa 20.4999… e
// Math.round(20.5) = 21 diventerebbe 20.
func jsRound(x float64) float64 {
	x = float64(x)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	return r
}

func isJSSpace(r rune) bool {
	return r == '\ufeff' || unicode.IsSpace(r) || unicode.Is(unicode.Zs, r)
}
