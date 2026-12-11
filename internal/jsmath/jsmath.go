// Package jsmath raccoglie le funzioni numeriche che devono dare lo stesso
// risultato di JavaScript (la 1.x è Node): un solo posto, invece di una
// copia per pacchetto.
package jsmath

import "math"

// Round è Math.round di JavaScript: all'intero più vicino, le metà verso +∞
// (Math.round(-2.5) = -2, Math.round(0.49999999999999994) = 0).
//
// La conversione esplicita float64(x) è necessaria: la specifica di Go
// permette di fondere più operazioni in virgola mobile in una sola
// istruzione (FMA su arm64) anche fra funzioni dopo l'inlining, e una
// conversione esplicita impedisce la fusione. Senza, Round((m/60)*10) con
// m = 123 dava 20 invece di 21: il prodotto 20.5 non veniva arrotondato
// prima della sottrazione x - floor(x).
func Round(x float64) float64 {
	x = float64(x)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return x
	}
	r := math.Floor(x)
	if float64(x-r) >= 0.5 {
		r++
	}
	return r
}
