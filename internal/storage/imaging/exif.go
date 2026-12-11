package imaging

import "encoding/binary"

// jpegOrientation legge il tag Orientation (0x0112) dell'IFD0 nel segmento
// APP1 "Exif" di un JPEG. 1 (nessuna trasformazione) se manca o se i dati
// non sono coerenti: un EXIF rovinato non deve rendere illeggibile la foto.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(b) {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		switch {
		case marker == 0xFF: // riempimento
			i++
			continue
		case marker == 0x01 || marker >= 0xD0 && marker <= 0xD8: // senza lunghezza
			i += 2
			continue
		case marker == 0xDA || marker == 0xD9: // inizio dei dati o fine
			return 1
		}
		l := int(b[i+2])<<8 | int(b[i+3])
		if l < 2 || i+2+l > len(b) {
			return 1
		}
		seg := b[i+4 : i+2+l]
		if marker == 0xE1 && len(seg) >= 6 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + l
	}
	return 1
}

// tiffOrientation legge Orientation dall'intestazione TIFF dell'EXIF.
func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(t[2:]) != 42 {
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := range n {
		e := off + 2 + 12*k
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) != 0x0112 {
			continue
		}
		// Tipo SHORT (3), un valore: sta nei primi due byte del campo.
		if bo.Uint16(t[e+2:]) != 3 {
			return 1
		}
		if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}
